package ui

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/versions"
)

// setupApp is a Mac with Node and Claude Code and nothing else, as the
// wizard's choice shows it.
func setupApp(t *testing.T) *App {
	t.Helper()
	g := goos
	t.Cleanup(func() { goos = g })
	goos = "darwin"
	a := NewApp()
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{
		{Tool: "node", Installations: []inventory.Installation{{Tool: "node", Version: "24.11.0", Path: "/usr/local/bin/node", OnPath: 1}}},
		{Tool: "packages"},
	}, Agents: []inventory.Agent{{ID: "claude", Installations: []inventory.Installation{{Tool: "claude", Version: "2.0.1", Path: home + "/.local/bin/claude"}}}}}
	// As the Overview's offer opens it.
	a.setup.wizard = true
	a.router.Push(setupPage)
	return a
}

// Step 1 shows the catalog by group: the base required, what is there
// already, how each installs; switches and the engine change the choice,
// which the note counts with the base.
func TestSetupChoice(t *testing.T) {
	a := setupApp(t)
	tt := newTester(a)
	screenshot(t, tt, "setup-choice")
	hasTexts(t, tt, "Install", "Step 1 of 4 · choice", "Let's set up this computer",
		"Languages and runtimes", "installed: 1 of 12", "Node.js LTS", "installed · 24.11.0", "/usr/local/bin/node", "Python", "via mise", "via rustup, as Rust recommends",
		"Tools", "pnpm", "Docker engine", "Hearth can replace a separate Docker desktop app using open-source Colima", "Git", "via Xcode Command Line Tools",
		"Base · installs first", "Homebrew", "via the official installer", "required", "mise", "via Homebrew",
		"AI agents", "Claude Code", "Codex",
		// Homebrew, mise, Python, pnpm, Git, Colima: Node and Claude Code
		// are there.
		"Chosen 6, with the base. The next step shows the order, the commands and where the administrator's password is needed.")
	if err := tt.Click("Install Python"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Chosen 5, with the base. The next step shows the order, the commands and where the administrator's password is needed.")
	a.setup.engine = "orbstack"
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "OrbStack is paid for work at larger companies")
	if in := a.setupInput(); in.Parts()[len(in.Parts())-1].Method.Package != "orbstack" {
		t.Errorf("the engine chosen: %+v", in.Parts())
	}
}

// Next makes the plan of the choice in the background and shows it on
// step 2; the stepper and Back return to the choice.
func TestSetupNext(t *testing.T) {
	a := setupApp(t)
	goos = runtime.GOOS
	if goos == "windows" {
		a.Snapshot.Tools[1].PackageManagers = []inventory.PackageManager{{ID: "winget", Name: "WinGet", Path: "winget"}}
	}
	built := 0
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		built++
		done(build(sysenv.Env{"HOME=" + t.TempDir(), "SHELL=/bin/zsh"}, nil))
	}
	tt := newTester(a)
	if err := tt.Click("Next: plan"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if built != 1 || a.setup.step != 1 || len(a.setup.parts) == 0 {
		t.Fatalf("built %d, step %d, parts %+v", built, a.setup.step, a.setup.parts)
	}
	if a.setup.back {
		t.Error("the plan comes in as a step back")
	}
	hasTexts(t, tt, "Step 2 of 4 · plan", "Installation order")
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.setup.step != 0 {
		t.Error("Back stays on the plan")
	}
	if !a.setup.back {
		t.Error("the choice comes back in as a step forward")
	}
}

// setupPlan is a plan of the design's kind: Homebrew's package with the
// password, mise hooked into .zshrc, the Command Line Tools with
// Homebrew, Claude Code's installer adding a line to .zshrc too.
func setupPlan() (ops.Plan, []ops.SetupPart) {
	zshrc := home + "/.zshrc"
	first := ops.AddToBlock("", `eval "$(/opt/homebrew/bin/mise activate zsh)"`)
	p := ops.Plan{Title: "Set up this computer", Action: "Install 4", Steps: []ops.Step{
		{Argv: []string{"/bin/sh", "-c", "…"}, Note: "downloads Homebrew's installer"},
		{Argv: []string{"/bin/sh", "-c", "…"}, Note: "checks its signature"},
		{Argv: []string{"/usr/sbin/installer", "-pkg", "/tmp/Homebrew.pkg", "-target", "/"}, Admin: true},
		{Argv: []string{"/opt/homebrew/bin/brew", "install", "mise"}},
		{Edit: &ops.FileEdit{Path: zshrc, After: first, New: true}},
		{Argv: []string{"/bin/sh", "-c", "…"}, Note: "downloads Claude Code's own installer from claude.ai and runs it"},
		{Edit: &ops.FileEdit{Path: zshrc, Before: first, After: ops.AddToBlock(first, `export PATH="$HOME/.local/bin:$PATH"`)}},
	}, Notes: []ops.Note{{Title: "Administrator's password", Text: "once, for Homebrew's installer", Tag: "sudo"}}}
	return p, []ops.SetupPart{
		{Tool: "homebrew", From: 0, To: 3},
		{Tool: "mise", From: 3, To: 5},
		{Tool: "git", From: 5, To: 5, With: "homebrew"},
		{Tool: "claude", From: 5, To: 7},
	}
}

// Step 2 lists the tools in order with what runs and their tags, the file
// both mise and Claude Code change with its diff, and what to know;
// Install runs the plan.
func TestSetupPlanStep(t *testing.T) {
	a := setupApp(t)
	a.setup.plan, a.setup.parts = setupPlan()
	a.setup.step = 1
	var ran *ops.Plan
	a.RunPlan = func(p ops.Plan, update func(ops.State)) func() { ran = &p; return func() {} }
	tt := newTester(a)
	screenshot(t, tt, "setup-plan")
	hasTexts(t, tt, "What installs, and in what order", "Installation order", "4 steps",
		"1  Homebrew", "downloads Homebrew's installer", "password",
		"2  mise", "brew install mise · a line in ~/.zshrc", "changes a file",
		"3  Git", "part of the Command Line Tools, which install with Homebrew",
		"4  Claude Code", "downloads Claude Code's own installer from claude.ai and runs it · a line in ~/.zshrc",
		"Files that will change", "~/.zshrc", "mise, Claude Code · Hearth's block", "show diff",
		"Worth knowing", "Administrator's password", "Install 4")
	if err := tt.Click("show diff"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	screenshot(t, tt, "setup-plan-diff")
	hasTexts(t, tt, "hide diff", `export PATH="$HOME/.local/bin:$PATH"`, `eval "$(/opt/homebrew/bin/mise activate zsh)"`)
	if err := tt.Click("Install 4"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if ran == nil || len(ran.Steps) != 7 || !a.op.running() {
		t.Errorf("Install ran %+v", ran)
	}
}

// installingApp is the wizard on step 3 with the design's plan, whose
// operation update and stopped drive.
func installingApp(t *testing.T) (a *App, tt *ui.Tester, update *func(ops.State), stopped *bool) {
	t.Helper()
	a = setupApp(t)
	a.setup.plan, a.setup.parts = setupPlan()
	a.setup.step = 1
	update, stopped = new(func(ops.State)), new(bool)
	a.RunPlan = func(p ops.Plan, u func(ops.State)) func() {
		*update = u
		return func() { *stopped = true }
	}
	a.OnScan = func() {}
	tt = newTester(a)
	if err := tt.Click("Install 4"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	return a, tt, update, stopped
}

// Step 3 shows each tool as its steps go, the log of the one running and
// what stays; Run in background leaves it to the operation's toast,
// whose Show comes back to the wizard.
func TestSetupInstallStep(t *testing.T) {
	a, tt, update, stopped := installingApp(t)
	if a.setup.step != 2 || a.op.open {
		t.Fatalf("Install shows step %d, the dialog open %v", a.setup.step, a.op.open)
	}
	(*update)(ops.State{Phase: ops.Running, Current: 3,
		Steps: []ops.StepStatus{ops.Done, ops.Done, ops.Done, ops.Busy, ops.Waiting, ops.Waiting, ops.Waiting},
		Log:   []string{"==> Pouring mise--2025.11.0.arm64_sequoia.bottle.tar.gz"}})
	tt.Frame()
	screenshot(t, tt, "setup-install")
	hasTexts(t, tt, "Step 3 of 4 · install", "Installing", "Step 2 of 4 · mise. You can run it in the background: the installation goes on.",
		"1  Homebrew", "done", "2  mise", "running", "3  Git", "waiting", "Log · step 2", "==> Pouring mise--2025.11.0.arm64_sequoia.bottle.tar.gz",
		"The password is no longer needed", "it was asked at step 1", "You can leave this page",
		"Installed already: Homebrew. They stay even if you stop now. If a step fails, Hearth shows why.")
	if tt.HasText("Show") {
		t.Error("the toast shows over the wizard")
	}
	if err := tt.Click("Stop"); err != nil {
		t.Fatal(err)
	}
	if !*stopped {
		t.Error("Stop did not stop the plan")
	}
	if err := tt.Click("Run in background"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	// Away from the header's tooltip, which takes the first click.
	tt.MoveTo(ui.Point{X: 600, Y: 600})
	tt.Advance(time.Second)
	// The toast counts the wizard's tools, as its page.
	hasTexts(t, tt, "Step 2 of 4 · mise")
	if err := tt.Click("Show"); err != nil {
		t.Fatalf("no toast away from the wizard: %v", err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if a.router.Path() != setupPage || a.op.open {
		t.Errorf("Show went to %s, the dialog open %v", a.router.Path(), a.op.open)
	}
}

// A step that failed says so with its output; the plan made again
// leaves out what installed.
func TestSetupInstallFailed(t *testing.T) {
	a, tt, update, _ := installingApp(t)
	built := 0
	a.BuildPlan = func(func(sysenv.Env, ops.Terminal) (ops.Plan, error), func(ops.Plan, error)) { built++ }
	(*update)(ops.State{Phase: ops.Failed, Current: 3, ExitCode: 1,
		Steps: []ops.StepStatus{ops.Done, ops.Done, ops.Done, ops.StepFailed, ops.Skipped, ops.Skipped, ops.Skipped},
		Log:   []string{"Error: No such keg: mise"}})
	if !a.Scanning {
		t.Error("no scan after the installation")
	}
	a.Scanning = false
	a.NotifyAll()
	tt.Frame()
	screenshot(t, tt, "setup-failed")
	hasTexts(t, tt, "Failed to install mise", "Reason: Error: No such keg: mise. Remaining tools were not installed.", "failed", "skipped", "Error: No such keg: mise", "Details",
		"Installed and staying: Homebrew. The plan made again leaves them out.")
	if err := tt.Click("Make the plan again"); err != nil {
		t.Fatal(err)
	}
	if built != 1 {
		t.Error("the plan was not made again")
	}
}

// Once the plan went through, step 4 waits for the scan, which reads the
// terminal's environment again, then shows each tool's version and path
// in it, and a tool it does not find.
func TestSetupCheckStep(t *testing.T) {
	a, tt, update, _ := installingApp(t)
	done := make([]ops.StepStatus, 7)
	for i := range done {
		done[i] = ops.Done
	}
	(*update)(ops.State{Phase: ops.Succeeded, Current: 6, Steps: done})
	tt.Frame()
	tt.Advance(time.Second) // the step comes in once the installation's has gone
	if !a.Scanning || a.setup.step != 3 {
		t.Fatalf("scanning %v, step %d", a.Scanning, a.setup.step)
	}
	hasTexts(t, tt, "Step 4 of 4 · check", "Checking in a new terminal", "checking")
	a.Scanning = false
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{
		{Tool: "packages", PackageManagers: []inventory.PackageManager{{ID: "brew", Name: "Homebrew", Version: "4.4.22", Path: "/opt/homebrew/bin/brew"}}},
		// The scan tells mise by the tools it keeps, not as a copy of its own.
		{Tool: "node", Managers: []inventory.Manager{{Name: "mise", Version: "2025.11.0", Activated: true}}},
	}, Agents: []inventory.Agent{{ID: "claude", Installations: []inventory.Installation{{Tool: "claude", Version: "2.0.1", Path: home + "/.local/bin/claude", OnPath: 1}}}}}
	a.NotifyAll()
	tt.Frame()
	screenshot(t, tt, "setup-check")
	hasTexts(t, tt, "Not everything works yet", "Check in a new terminal", "3 of 4 work",
		"1  Homebrew", "4.4.22 · /opt/homebrew/bin/brew", "works", "2025.11.0 · hooked into the shell",
		"3  Git", "not on the terminal's PATH", "not found", "2.0.1 · ~/.local/bin/claude",
		"What's next", "Open a new terminal", "What changed", "~/.zshrc")
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.setup.op != nil || a.router.Path() != overview.path {
		t.Errorf("Done left the wizard at %s", a.router.Path())
	}
}

// A language only the system brings, as macOS's Ruby 2.6, is not there
// for the wizard, which installs one through mise; a copy of the user's
// own is; on Linux, PHP from the system's manager is.
func TestSetupHaveSystemCopy(t *testing.T) {
	a := setupApp(t)
	system := inventory.Source{Kind: inventory.KindSystem}
	a.Snapshot.Tools = append(a.Snapshot.Tools,
		inventory.ToolState{Tool: "ruby", Installations: []inventory.Installation{{Tool: "ruby", Version: "2.6.10", Path: "/usr/bin/ruby", OnPath: 1, Source: system}}},
		inventory.ToolState{Tool: "php", Installations: []inventory.Installation{{Tool: "php", Version: "8.3.6", Path: "/usr/bin/php", OnPath: 1, Source: system}}},
	)
	if a.setupHave("ruby") {
		t.Error("the system's Ruby counts as installed")
	}
	if !a.setupHave("node") {
		t.Error("Node from an installer does not count")
	}
	goos = "linux"
	if !a.setupHave("php") {
		t.Error("PHP from APT on Linux does not count")
	}
}

// Docker is offered where its first engine is open source; Docker
// Desktop, the one on Windows, waits for the user.
func TestSetupDockerOffered(t *testing.T) {
	a := setupApp(t)
	if !a.setupChosen("docker") {
		t.Error("Colima is not offered on macOS")
	}
	goos = "windows"
	if a.setupChosen("docker") {
		t.Error("Docker Desktop is offered on Windows")
	}
	a.setup.choice = map[string]bool{"docker": true}
	if !a.setupChosen("docker") {
		t.Error("the user's choice does not count")
	}
}

// Docker Engine on Linux refuses the user until they sign in again into
// the docker group: the check says so, and what's next how.
func TestSetupCheckDockerDenied(t *testing.T) {
	a := setupApp(t)
	goos = "linux"
	a.setup.step, a.setup.parts = 3, []ops.SetupPart{{Tool: "docker"}}
	a.setup.op = &operation{started: true, state: ops.State{Phase: ops.Succeeded}}
	a.Snapshot.Tools = append(a.Snapshot.Tools, inventory.ToolState{Tool: "docker",
		Installations: []inventory.Installation{{Tool: "docker", Version: "29.1.3", Path: "/usr/bin/docker", OnPath: 1}},
		Docker:        &inventory.DockerState{Selected: "default", Contexts: []inventory.DockerContext{{Name: "default", Status: "unavailable", Denied: true}}}})
	tt := newTester(a)
	hasTexts(t, tt, "Done, one thing left", "after signing in again", "Sign out and back in", "then docker works without sudo")
}

func TestSetupResultAndInstallVerifyExtended(t *testing.T) {
	a := setupApp(t)
	cliTools := []string{"kubectl", "helm", "kind", "aws", "gcloud", "az", "terraform", "tofu",
		"deno", "zig", "elixir", "jq", "ripgrep", "fzf", "fd", "bat", "just", "direnv", "k9s"}
	var cliIns []inventory.Installation
	for _, cmd := range cliTools {
		cliIns = append(cliIns, inventory.Installation{Tool: cmd, Version: "1.2.3", Path: "/opt/homebrew/bin/" + cmd, OnPath: 1})
	}
	a.Snapshot.Tools = append(a.Snapshot.Tools,
		inventory.ToolState{Tool: "cli", Cli: &inventory.CliState{Tools: cliIns}},
		inventory.ToolState{Tool: "python",
			Managers: []inventory.Manager{{Name: "uv", Version: "0.9.5"}},
			Vars:     map[string]string{"pipx": "/opt/homebrew/bin/pipx"},
		},
		inventory.ToolState{Tool: "ruby", Vars: map[string]string{"bundle": "/opt/homebrew/bin/bundle"}},
		inventory.ToolState{Tool: "java", Vars: map[string]string{"mvn": "/opt/homebrew/bin/mvn", "gradle": "/opt/homebrew/bin/gradle"}},
	)
	for _, id := range append(cliTools, "uv", "pipx", "bundler", "maven", "gradle") {
		in, res := a.setupResult(id)
		if res != checkWorks {
			t.Errorf("setupResult(%q) = %v, want checkWorks", id, res)
		}
		if in.Version == "" && in.Path == "" {
			t.Errorf("setupResult(%q) returned empty version and path", id)
		}
	}
	// Verify ops.CommandFound, ops.ManagerFound, and ops.VarCommandFound pass through installTool:
	// before install the tools are absent from a.Snapshot, and DetectTool returns the post-install snapshot.
	after := a.Snapshot
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{
		{Tool: "packages", PackageManagers: []inventory.PackageManager{{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", Version: "Homebrew 4.6.3"}}},
		{Tool: "python", Installations: []inventory.Installation{{Tool: "python", Version: "3.13.0", Path: "/opt/homebrew/bin/python3", OnPath: 1}}},
		{Tool: "ruby", Installations: []inventory.Installation{{Tool: "ruby", Version: "3.4.1", Path: "/opt/homebrew/bin/ruby", OnPath: 1}}},
		{Tool: "java", Installations: []inventory.Installation{{Tool: "java", Version: "21.0.5", Path: "/opt/homebrew/bin/java", OnPath: 1}}},
	}}
	a.DetectTool = func(_ context.Context, tool string) (inventory.ToolState, error) {
		st, _ := after.Tool(tool)
		return st, nil
	}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		p, err := build(sysenv.Env{"SHELL=/bin/zsh", "HOME=" + home}, nil)
		done(p, err)
	}
	for _, id := range []string{"uv", "pipx", "bundler", "maven", "gradle", "kubectl", "helm", "kind", "jq", "ripgrep", "k9s"} {
		a.op = nil
		a.installTool(id)
		if a.op == nil || a.op.plan.Verify == nil {
			t.Fatalf("installTool(%q) did not produce a plan with Verify (planErr=%q)", id, a.planErr)
		}
		msg, err := a.op.plan.Verify(context.Background())
		if err != nil || msg == "" {
			t.Errorf("installTool(%q).Verify() = (%q, %v), want found message and nil error", id, msg, err)
		}
	}
}

func TestSetupTargetVersionTags(t *testing.T) {
	a := setupApp(t)
	a.setup.wizard = false
	a.Snapshot.Tools = []inventory.ToolState{{Tool: "packages"}}
	a.GoVersions = &versions.Go{Releases: []string{"1.26.2", "1.25.8"}}
	a.PythonVersions = &versions.Python{Lines: []versions.Cycle{
		{Cycle: "3.13", Latest: "3.13.4"},
	}}
	a.RustVersions = &versions.Rust{Lines: []versions.Cycle{
		{Cycle: "1.87", Latest: "1.87.0"},
	}}
	a.router.Push(setupPage)
	tt := newTester(a)
	hasTexts(t, tt, "1.26.2", "3.13.4", "1.87.0")
}

func TestSetupBaseHomebrewChipAndEmptyMise(t *testing.T) {
	a := setupApp(t)
	a.setup.wizard = false
	a.Snapshot.Tools = []inventory.ToolState{
		{Tool: "packages", PackageManagers: []inventory.PackageManager{
			{ID: "brew", Name: "Homebrew", Version: "Homebrew 7.0.16-12-g738cf5a", Path: "/opt/homebrew/bin/brew"},
		}},
		{Tool: "mise", Managers: []inventory.Manager{
			{Name: "mise", Version: "2026.11.12", Activated: true, SwitchOnCD: true},
		}},
	}
	a.router.Push(setupPage)
	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, "Homebrew", "установлен · 7.0.16", "mise", "установлен · 2026.11.12")
	brewText, ok := tt.Find("Homebrew")
	brewChip, chipOK := tt.Find("установлен · 7.0.16")
	if !ok || !chipOK || brewText.W < 60 || brewText.X+brewText.W > brewChip.X {
		t.Fatalf("Homebrew title squeezed by version chip: title=%+v, chip=%+v", brewText, brewChip)
	}
	if _, ok := a.miseManager(); !ok {
		t.Fatal("miseManager() = false for installed mise without tools")
	}
	if got := a.installManager(inventory.ToolState{Tool: "python"}); got != "mise" {
		t.Fatalf("installManager(python) = %q, want mise", got)
	}
}

func TestSetupVersionSelection(t *testing.T) {
	a := setupApp(t)
	a.setup.wizard = false
	a.Snapshot.Tools = []inventory.ToolState{
		{Tool: "packages", PackageManagers: []inventory.PackageManager{
			{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew"},
		}},
		{Tool: "mise", Managers: []inventory.Manager{{Name: "mise", Version: "2026.1.0", Activated: true}}},
	}
	a.setup.choice = map[string]bool{"node": true, "postgresql": true}
	a.setup.versions = map[string]string{"node": "20"}
	a.setup.packages = map[string]string{"postgresql": "postgresql@16"}
	a.router.Push(setupPage)
	tt := newTester(a)
	hasTexts(t, tt, "Node.js LTS", "20", "PostgreSQL", "16")
	in := a.setupInput()
	if in.Versions["node"] != "20" || in.Packages["postgresql"] != "postgresql@16" {
		t.Fatalf("setupInput() versions=%v packages=%v", in.Versions, in.Packages)
	}
}
