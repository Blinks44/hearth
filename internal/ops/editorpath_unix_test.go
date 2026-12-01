//go:build !windows

package ops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestEditorPathPlanUnix(t *testing.T) {
	home := t.TempDir()
	zshrc := filepath.Join(home, ".zshrc")
	if err := os.WriteFile(zshrc, []byte("export EDITOR=vim\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmdDir := filepath.Join(home, "Library", "Application Support", "JetBrains", "Toolbox", "scripts")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cmdSrc := filepath.Join(cmdDir, "idea")
	if err := os.WriteFile(cmdSrc, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	ed := inventory.Editor{ID: "IU", Name: "IntelliJ IDEA", Command: "idea", CommandSource: cmdSrc}
	env := sysenv.Env{"HOME=" + home, "SHELL=/bin/zsh"}
	terminal := func(context.Context) (sysenv.Env, error) {
		return sysenv.Env{"PATH=" + cmdDir}, nil
	}
	p, err := EditorPathPlan(ed, env, terminal)
	if err != nil {
		t.Fatal(err)
	}
	if !p.RestartTerminal || len(p.Steps) != 1 || p.Steps[0].Edit == nil {
		t.Fatalf("unexpected plan: %+v", p)
	}
	wantLine := `export PATH="$HOME/Library/Application Support/JetBrains/Toolbox/scripts:$PATH"`
	if !strings.Contains(p.Steps[0].Edit.After, wantLine) {
		t.Errorf("after = %q, want %q", p.Steps[0].Edit.After, wantLine)
	}
	got := Execute(t.Context(), &run.Fake{}, p, &strings.Builder{}, func(State) {})
	if got.Phase != Succeeded {
		t.Fatalf("phase = %d, err = %q", got.Phase, got.Err)
	}
	data, err := os.ReadFile(zshrc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), wantLine) {
		t.Errorf(".zshrc missing line: %s", string(data))
	}
}

func TestEditorPathPlanRejectsInvalid(t *testing.T) {
	home := t.TempDir()
	env := sysenv.Env{"HOME=" + home, "SHELL=/bin/zsh"}
	for _, ed := range []inventory.Editor{
		{Command: "", CommandSource: "/a/b"},
		{Command: "code", CommandSource: ""},
		{Command: "code", CommandSource: "relative/code"},
		{Command: "code", CommandSource: "/bad/$HOME/code"},
	} {
		if _, err := EditorPathPlan(ed, env, nil); err == nil {
			t.Errorf("expected error for %+v", ed)
		}
	}
}

func TestEditorPathPlanUpdateStaleSymlink(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "Zed.app", "Contents", "MacOS", "cli")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(bin, "zed")
	if err := os.Symlink("/Applications/OldZed.app/Contents/MacOS/cli", link); err != nil {
		t.Fatal(err)
	}
	ed := inventory.Editor{
		ID:            "zed",
		Name:          "Zed",
		Command:       "zed",
		CommandPath:   link,
		CommandSource: src,
		CommandStale:  true,
	}
	p, err := EditorPathPlan(ed, sysenv.Env{"HOME=" + dir, "SHELL=/bin/zsh"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.RestartTerminal || len(p.Steps) != 1 || p.Steps[0].Admin {
		t.Fatalf("unexpected plan: %+v", p)
	}
	wantArgv := []string{"ln", "-sfn", src, link}
	if strings.Join(p.Steps[0].Argv, "\x00") != strings.Join(wantArgv, "\x00") {
		t.Fatalf("argv = %v, want %v", p.Steps[0].Argv, wantArgv)
	}
}

func TestEditorPathPlanSymlinkInstall(t *testing.T) {
	home := t.TempDir()
	zshrc := filepath.Join(home, ".zshrc")
	if err := os.WriteFile(zshrc, []byte("export EDITOR=vim\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(home, "Applications", "Zed.app", "Contents", "MacOS", "cli")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ed := inventory.Editor{
		ID:            "zed",
		Name:          "Zed",
		Command:       "zed",
		CommandSource: src,
	}
	p, err := EditorPathPlan(ed, sysenv.Env{"HOME=" + home, "SHELL=/bin/zsh", "PATH=/usr/bin"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.RestartTerminal || len(p.Steps) != 3 {
		t.Fatalf("expected mkdir + ln + rc edit, got %+v", p)
	}
	if p.Steps[0].Argv[0] != "mkdir" || p.Steps[1].Argv[0] != "ln" || p.Steps[2].Edit == nil {
		t.Fatalf("unexpected steps: %+v", p.Steps)
	}
	if !strings.Contains(p.Steps[2].Edit.After, `export PATH="$HOME/.local/bin:$PATH"`) {
		t.Fatalf("rc edit missing ~/.local/bin: %s", p.Steps[2].Edit.After)
	}
}
