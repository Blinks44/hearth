package detect

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestEditorsDarwin(t *testing.T) {
	dir := root(t)
	saved := applications
	applications = filepath.Join(dir, "Applications")
	t.Cleanup(func() { applications = saved })
	home := filepath.Join(dir, "home")
	codeBin := fakeExe(t, filepath.Join(applications, "Visual Studio Code.app", "Contents", "Resources", "app", "bin", "code"))
	writeFile(t, filepath.Join(applications, "Visual Studio Code.app", "Contents", "Resources", "app", "package.json"), `{"name":"Code","version":"1.96.2"}`)
	bin := filepath.Join(dir, "bin")
	fakeExe(t, filepath.Join(bin, "code"))
	// Toolbox 2 puts the IDE in ~/Applications and its script in scripts.
	writeFile(t, filepath.Join(home, "Applications", "IntelliJ IDEA Ultimate.app", "Contents", "Resources", "product-info.json"),
		`{"name":"IntelliJ IDEA","version":"2024.3.1","productCode":"IU","dataDirectoryName":"IntelliJIdea2024.3","launch":[{"launcherPath":"../MacOS/idea"}]}`)
	writeFile(t, filepath.Join(applications, "Android Studio.app", "Contents", "Resources", "product-info.json"),
		`{"name":"Android Studio","productCode":"AI","launch":[{"launcherPath":"../MacOS/studio"}]}`)
	support := filepath.Join(home, "Library", "Application Support", "JetBrains")
	ideaScript := fakeExe(t, filepath.Join(support, "Toolbox", "scripts", "idea"))
	for _, plugin := range []string{"go", "rust", ".DS_Store"} {
		writeFile(t, filepath.Join(support, "IntelliJIdea2024.3", "plugins", plugin, "x"), "")
	}
	writeFile(t, filepath.Join(home, "Library", "Caches", "JetBrains", "IntelliJIdea2024.3", "index", "x"), "")
	env := sysenv.Env{"HOME=" + home, "PATH=" + bin}
	st, err := Editors(t.Context(), &run.Fake{}, env, env)
	if err != nil {
		t.Fatal(err)
	}
	eds := st.Editors.Editors
	if len(eds) != 2 {
		t.Fatalf("%+v", eds)
	}
	code, idea := eds[0], eds[1]
	if code.Version != "1.96.2" || code.CommandPath != filepath.Join(bin, "code") || code.CommandSource != codeBin || code.Extensions != "" {
		t.Fatalf("%+v", code)
	}
	if idea.Name != "IntelliJ IDEA" || idea.Command != "idea" || !idea.Toolbox || idea.CommandPath != "" || idea.CommandSource != ideaScript || len(idea.Installed) != 2 ||
		idea.Caches != filepath.Join(home, "Library", "Caches", "JetBrains", "IntelliJIdea2024.3") || idea.App != filepath.Join(home, "Applications", "IntelliJ IDEA Ultimate.app") {
		t.Fatalf("%+v", idea)
	}
}

// Homebrew's cask of IntelliJ IDEA CE links its command as idea-ce.
func TestEditorsCommunityCommand(t *testing.T) {
	dir := root(t)
	saved := applications
	applications = filepath.Join(dir, "Applications")
	t.Cleanup(func() { applications = saved })
	writeFile(t, filepath.Join(applications, "IntelliJ IDEA CE.app", "Contents", "Resources", "product-info.json"),
		`{"name":"IntelliJ IDEA CE","version":"2025.2.5","productCode":"IC","dataDirectoryName":"IdeaIC2025.2","launch":[{"launcherPath":"../MacOS/idea"}]}`)
	bin := filepath.Join(dir, "bin")
	fakeExe(t, filepath.Join(bin, "idea-ce"))
	env := sysenv.Env{"HOME=" + filepath.Join(dir, "home"), "PATH=" + bin}
	st, _ := Editors(t.Context(), &run.Fake{}, env, env)
	for _, e := range st.Editors.Editors {
		if e.ID == "IC" && (e.Command != "idea-ce" || e.CommandPath != filepath.Join(bin, "idea-ce")) {
			t.Fatalf("%+v", e)
		}
	}
}

// Devin Desktop, Windsurf renamed, keeps VS Code's version in its
// package.json and its own in product.json.
func TestEditorsDevinDesktop(t *testing.T) {
	dir := root(t)
	saved := applications
	applications = filepath.Join(dir, "Applications")
	t.Cleanup(func() { applications = saved })
	res := filepath.Join(applications, "Devin.app", "Contents", "Resources", "app")
	writeFile(t, filepath.Join(res, "package.json"), `{"version":"1.126.0"}`)
	writeFile(t, filepath.Join(res, "product.json"), `{"nameShort":"Devin","windsurfVersion":"3.11.238","dataFolderName":".devin"}`)
	home := filepath.Join(dir, "home")
	writeFile(t, filepath.Join(home, ".devin", "extensions", "extensions.json"), `[]`)
	env := sysenv.Env{"HOME=" + home, "PATH=" + filepath.Join(dir, "bin")}
	st, _ := Editors(t.Context(), &run.Fake{}, env, env)
	for _, e := range st.Editors.Editors {
		if e.ID == "devin-desktop" {
			if e.Version != "3.11.238" || e.Command != "devin-desktop" || e.Extensions != filepath.Join(home, ".devin", "extensions") {
				t.Fatalf("%+v", e)
			}
			return
		}
	}
	t.Fatalf("no Devin Desktop: %+v", st.Editors)
}

func TestEditorsZedNeovimSublimeAndStaleCLI(t *testing.T) {
	dir := root(t)
	saved := applications
	applications = filepath.Join(dir, "Applications")
	t.Cleanup(func() { applications = saved })
	home := filepath.Join(dir, "home")
	bin := filepath.Join(dir, "bin")

	// Zed app with stale/dangling symlink on PATH.
	zedApp := filepath.Join(applications, "Zed.app")
	zedCLI := fakeExe(t, filepath.Join(zedApp, "Contents", "MacOS", "cli"))
	writeFile(t, filepath.Join(zedApp, "Contents", "Info.plist"),
		`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleShortVersionString</key><string>0.175.0</string></dict></plist>`)
	zedCfg := filepath.Join(home, ".config", "zed", "settings.json")
	writeFile(t, zedCfg, `{"theme":"One Dark"}`)
	writeFile(t, filepath.Join(home, "Library", "Application Support", "Zed", "extensions", "installed", "go", "extension.toml"), "")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	zedLink := filepath.Join(bin, "zed")
	if err := os.Symlink("/Applications/OldZed.app/Contents/MacOS/cli", zedLink); err != nil {
		t.Fatal(err)
	}

	// Neovim on PATH with init.lua and lazy.nvim plugins.
	nvimBin := fakeExe(t, filepath.Join(bin, "nvim"))
	nvimCfg := filepath.Join(home, ".config", "nvim", "init.lua")
	writeFile(t, nvimCfg, "-- init\n")
	writeFile(t, filepath.Join(home, ".local", "share", "nvim", "lazy", "telescope.nvim", "README.md"), "")
	writeFile(t, filepath.Join(home, ".local", "share", "nvim", "lazy", "nvim-treesitter", "README.md"), "")

	// Sublime Text app without CLI on PATH.
	sublApp := filepath.Join(applications, "Sublime Text.app")
	sublCLI := fakeExe(t, filepath.Join(sublApp, "Contents", "SharedSupport", "bin", "subl"))
	writeFile(t, filepath.Join(sublApp, "Contents", "Info.plist"),
		`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleShortVersionString</key><string>Build 4189</string></dict></plist>`)
	sublCfg := filepath.Join(home, "Library", "Application Support", "Sublime Text", "Packages", "User", "Preferences.sublime-settings")
	writeFile(t, sublCfg, `{}`)
	writeFile(t, filepath.Join(home, "Library", "Application Support", "Sublime Text", "Installed Packages", "LSP.sublime-package"), "")

	// VS Code with settings.json and a symlink pointing to an older app copy.
	codeApp := filepath.Join(applications, "Visual Studio Code.app")
	codeCLI := fakeExe(t, filepath.Join(codeApp, "Contents", "Resources", "app", "bin", "code"))
	writeFile(t, filepath.Join(codeApp, "Contents", "Resources", "app", "package.json"), `{"version":"1.97.0"}`)
	codeCfg := filepath.Join(home, "Library", "Application Support", "Code", "User", "settings.json")
	writeFile(t, codeCfg, `{}`)
	oldCode := fakeExe(t, filepath.Join(dir, "old-code", "bin", "code"))
	codeLink := filepath.Join(bin, "code")
	if err := os.Symlink(oldCode, codeLink); err != nil {
		t.Fatal(err)
	}

	r := &run.Fake{}
	r.Set(run.Result{Stdout: []byte("NVIM v0.10.4\nBuild type: Release\n")}, nil, nvimBin, "--version")

	env := sysenv.Env{"HOME=" + home, "PATH=" + bin}
	st, err := Editors(t.Context(), r, env, env)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]inventory.Editor{}
	for _, e := range st.Editors.Editors {
		byID[e.ID] = e
	}

	zed, ok := byID["zed"]
	if !ok {
		t.Fatalf("missing zed: %+v", st.Editors.Editors)
	}
	if zed.Version != "0.175.0" || zed.CommandSource != zedCLI || zed.CommandPath != zedLink || !zed.CommandStale || zed.ConfigFile != zedCfg || len(zed.Installed) != 1 || zed.Installed[0] != "go" {
		t.Fatalf("unexpected zed: %+v", zed)
	}

	nvim, ok := byID["nvim"]
	if !ok {
		t.Fatalf("missing nvim: %+v", st.Editors.Editors)
	}
	if nvim.Version != "0.10.4" || nvim.CommandPath != nvimBin || nvim.CommandStale || nvim.ConfigFile != nvimCfg || len(nvim.Installed) != 2 {
		t.Fatalf("unexpected nvim: %+v", nvim)
	}

	subl, ok := byID["sublime"]
	if !ok {
		t.Fatalf("missing sublime: %+v", st.Editors.Editors)
	}
	if subl.Version != "Build 4189" || subl.CommandSource != sublCLI || subl.CommandPath != "" || subl.CommandStale || subl.ConfigFile != sublCfg || len(subl.Installed) != 1 || subl.Installed[0] != "LSP" {
		t.Fatalf("unexpected sublime: %+v", subl)
	}

	code, ok := byID["vscode"]
	if !ok {
		t.Fatalf("missing vscode: %+v", st.Editors.Editors)
	}
	if code.CommandSource != codeCLI || code.CommandPath != codeLink || !code.CommandStale || code.ConfigFile != codeCfg {
		t.Fatalf("unexpected vscode: %+v", code)
	}
}
