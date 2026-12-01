//go:build !windows

package ops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// EditorPathPlan returns the plan that installs or repairs an editor's CLI
// command on Unix: updating a stale symlink in place, creating a symlink in
// ~/.local/bin when the bundled binary has a different name (such as Zed's
// Contents/MacOS/cli), or adding the command's directory to Hearth's managed
// block in the user's shell startup file.
func EditorPathPlan(e inventory.Editor, env sysenv.Env, terminal Terminal) (Plan, error) {
	if e.Command == "" || e.CommandSource == "" || !filepath.IsAbs(e.CommandSource) {
		return Plan{}, ErrNoFix
	}
	if strings.ContainsAny(e.Command, "/\\\"$`\n \t") {
		return Plan{}, ErrNoFix
	}
	if e.CommandStale && e.CommandPath != "" && filepath.IsAbs(e.CommandPath) {
		return editorUpdateSymlinkPlan(e)
	}
	if filepath.Base(e.CommandSource) != e.Command {
		return editorSymlinkInstallPlan(e, env, terminal)
	}
	dir := filepath.Dir(e.CommandSource)
	steps, err := editorPathRCSteps(env, dir)
	if err != nil {
		return Plan{}, err
	}
	return editorPathPlan(steps, locales.EditorsAddPathWhy(dir, e.Command), e.Command, dir, terminal), nil
}

func editorUpdateSymlinkPlan(e inventory.Editor) (Plan, error) {
	parent := filepath.Dir(e.CommandPath)
	admin := unix.Access(parent, unix.W_OK) != nil
	p := Plan{
		Title:   locales.EditorsUpdateCliTitle(e.Command),
		Why:     locales.EditorsUpdateCliWhy(e.CommandPath, e.CommandSource),
		Steps:   []Step{{Argv: []string{"ln", "-sfn", e.CommandSource, e.CommandPath}, Admin: admin}},
		Changes: []string{locales.EditorsUpdateCliChange(e.CommandPath, e.CommandSource)},
	}
	if admin {
		p.Notes = []Note{AdminNote()}
	}
	wantReal, err := sysenv.RealPath(e.CommandSource)
	if err != nil {
		wantReal = filepath.Clean(e.CommandSource)
	}
	p.Verify = func(context.Context) (string, error) {
		gotReal, err := sysenv.RealPath(e.CommandPath)
		if err != nil || filepath.Clean(gotReal) != filepath.Clean(wantReal) {
			return "", errors.New(locales.EditorsUpdateCliCheckFail(e.Command, e.CommandSource))
		}
		return locales.EditorsUpdateCliCheckOk(e.Command, e.CommandSource), nil
	}
	return p, nil
}

func editorSymlinkInstallPlan(e inventory.Editor, env sysenv.Env, terminal Terminal) (Plan, error) {
	home := env.Get("HOME")
	if home == "" || !filepath.IsAbs(home) {
		return Plan{}, ErrNoFix
	}
	localBin := filepath.Join(home, ".local", "bin")
	linkPath := filepath.Join(localBin, e.Command)
	var steps []Step
	if info, err := os.Stat(localBin); err != nil || !info.IsDir() {
		steps = append(steps, Step{Argv: []string{"mkdir", "-p", localBin}})
	}
	steps = append(steps, Step{Argv: []string{"ln", "-sfn", e.CommandSource, linkPath}})
	changes := []string{locales.EditorsInstallCliChange(linkPath, e.CommandSource)}
	onPath := slices.ContainsFunc(filepath.SplitList(env.Get("PATH")), func(d string) bool {
		return filepath.Clean(d) == filepath.Clean(localBin)
	})
	restartTerminal := false
	if !onPath {
		rcSteps, err := editorPathRCSteps(env, localBin)
		if err != nil {
			return Plan{}, err
		}
		steps = append(steps, rcSteps...)
		changes = append(changes, locales.EditorsAddPathChange(localBin))
		restartTerminal = true
	}
	p := Plan{
		Title:           locales.EditorsInstallCliTitle(e.Command),
		Why:             locales.EditorsInstallCliWhy(e.Command, localBin),
		Steps:           steps,
		Changes:         changes,
		RestartTerminal: restartTerminal,
	}
	if terminal != nil {
		p.Verify = func(ctx context.Context) (string, error) {
			fresh, err := terminal(ctx)
			if err != nil {
				return "", err
			}
			if paths := sysenv.LookPathAll(e.Command, fresh); len(paths) > 0 {
				return locales.EditorsAddPathCheckOk(e.Command, paths[0]), nil
			}
			return "", errors.New(locales.EditorsAddPathCheckFail(e.Command))
		}
	}
	return p, nil
}

func editorPathRCSteps(env sysenv.Env, dir string) ([]Step, error) {
	if strings.ContainsAny(dir, "\"$`\\\n") {
		return nil, ErrNoFix
	}
	home := env.Get("HOME")
	named := dir
	if home != "" && strings.HasPrefix(dir, home+"/") {
		named = "$HOME" + strings.TrimPrefix(dir, home)
	}
	shell := filepath.Base(env.Get("SHELL"))
	file := rcFile(env, shell)
	line := `export PATH="` + named + `:$PATH"`
	switch shell {
	case "zsh", "bash":
	case "fish":
		line = `set -gx PATH "` + named + `" $PATH`
	default:
		return nil, errors.New(locales.MiseShellUnsupported(shell))
	}
	step, err := firstLineStep(file, line, true)
	if err != nil {
		return nil, err
	}
	steps := []Step{step}
	if login := bashLogin(home); shell == "bash" && login != "" {
		step, err := firstLineStep(login, line, false)
		if err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	return steps, nil
}
