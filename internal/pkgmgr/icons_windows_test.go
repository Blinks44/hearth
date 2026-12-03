//go:build windows

package pkgmgr

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
)

func TestSplitWindowsIconLocation(t *testing.T) {
	cases := []struct {
		raw      string
		wantPath string
		wantIdx  int
	}{
		{`"C:\Users\me\OneDrive.App.exe",1`, `C:\Users\me\OneDrive.App.exe`, 1},
		{`C:\Users\me\OneDriveSetup.exe,-101`, `C:\Users\me\OneDriveSetup.exe`, -101},
		{`C:\Program Files (x86)\Microsoft\Edge\msedge.exe,0`, `C:\Program Files (x86)\Microsoft\Edge\msedge.exe`, 0},
		{`"C:\Program Files\VS\setup.exe"`, `C:\Program Files\VS\setup.exe`, 0},
		{`C:\Program Files\Git\git-for-windows.ico`, `C:\Program Files\Git\git-for-windows.ico`, 0},
		{`C:\Apps\Foo, Bar\app.exe`, `C:\Apps\Foo, Bar\app.exe`, 0},
	}
	for _, tc := range cases {
		p, idx := splitWindowsIconLocation(tc.raw)
		if p != tc.wantPath || idx != tc.wantIdx {
			t.Errorf("splitWindowsIconLocation(%q) = (%q, %d), want (%q, %d)", tc.raw, p, idx, tc.wantPath, tc.wantIdx)
		}
	}
}

func TestIsUsableWindowsIconPath(t *testing.T) {
	if isUsableWindowsIconPath(`C:\ProgramData\Package Cache\{abc}\dotnet-sdk.exe`) {
		t.Errorf("Package Cache installer exe should be skipped")
	}
	if isUsableWindowsIconPath(`C:\Users\me\AppData\Local\Programs\Ollama\unins000.exe`) {
		t.Errorf("unins000.exe should be skipped")
	}
	if !isUsableWindowsIconPath(`C:\Users\me\AppData\Local\Programs\cursor\Cursor.exe`) {
		t.Errorf("Cursor.exe should be usable")
	}
}

func TestMatchWindowsUninstallEntry(t *testing.T) {
	raw := []struct {
		id, name, icon, loc string
	}{
		{"", "Cursor (User)", `C:\cursor\Cursor.exe`, `C:\cursor`},
		{"", "Devin (User)", `C:\Devin\Devin.exe`, `C:\Devin`},
		{"", "IntelliJ IDEA 2025.3", `C:\IDEA\bin\idea64.exe`, `C:\IDEA`},
		{"", "Microsoft Visual Studio Code (User)", `C:\VSCode\Code.exe`, `C:\VSCode`},
		{"", "Git", `C:\Git\git-for-windows.ico`, `C:\Git`},
		{"", "NVM for Windows 1.2.2", `C:\nvm\nvm.ico`, `C:\nvm`},
		{"", "Visual Studio Build Tools 2022", `C:\VS\devenv.ico`, `C:\VS`},
		{"jdx.mise", "mise-en-place", "", `C:\WinGet\jdx.mise`},
	}
	var entries []winUninstallEntry
	for _, r := range raw {
		toks := winNameTokens(r.name)
		entries = append(entries, winUninstallEntry{
			wingetID:        r.id,
			displayName:     r.name,
			displayIcon:     r.icon,
			installLocation: r.loc,
			normName:        joinTokens(toks),
			tokens:          toks,
		})
	}

	cases := []struct {
		pkgName  string
		wantIcon string
	}{
		{"Anysphere.Cursor", `C:\cursor\Cursor.exe`},
		{"CognitionAI.DevinDesktop", `C:\Devin\Devin.exe`},
		{"JetBrains.IntelliJIDEA", `C:\IDEA\bin\idea64.exe`},
		{"Microsoft.VisualStudioCode", `C:\VSCode\Code.exe`},
		{"Git.Git", `C:\Git\git-for-windows.ico`},
		{"CoreyButler.NVMforWindows", `C:\nvm\nvm.ico`},
		{"Microsoft.VisualStudio.2022.BuildTools", `C:\VS\devenv.ico`},
	}
	for _, tc := range cases {
		got, ok := matchWindowsUninstallEntry(entries, inventory.SystemPackage{Name: tc.pkgName})
		if !ok || got.displayIcon != tc.wantIcon {
			t.Errorf("matchWindowsUninstallEntry(%q) = (%q, %v), want %q", tc.pkgName, got.displayIcon, ok, tc.wantIcon)
		}
	}
}

func joinTokens(toks []string) string {
	var out string
	for _, t := range toks {
		out += t
	}
	return out
}

func TestScoopShortcutTargets(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"version":"1.0","shortcuts":[["app\\MyApp.exe","My App"]]}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	targets := scoopShortcutTargets(dir)
	if len(targets) != 1 || targets[0] != `app\MyApp.exe` {
		t.Fatalf("scoopShortcutTargets = %v, want [app\\MyApp.exe]", targets)
	}
}
