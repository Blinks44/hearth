package ops

import (
	"context"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func TestFormatWSLConfigPreservesUnrelatedKeys(t *testing.T) {
	existing := []byte("[wsl2]\nkernel=C:\\custom\\bzImage\nmemory=4GB\nlocalhostForwarding=true\n\n[user]\ndefault=dev\n")
	dns := true
	got, err := FormatWSLConfig(existing, inventory.WSLConfig{
		Memory:            "8GB",
		Processors:        4,
		Swap:              "2GB",
		NetworkingMode:    "mirrored",
		DNSTunneling:      &dns,
		AutoMemoryReclaim: "gradual",
	})
	if err != nil {
		t.Fatalf("FormatWSLConfig: %v", err)
	}
	for _, want := range []string{
		"kernel=C:\\custom\\bzImage",
		"localhostForwarding=true",
		"[user]",
		"default=dev",
		"memory=8GB",
		"processors=4",
		"swap=2GB",
		"networkingMode=mirrored",
		"dnsTunneling=true",
		"[experimental]",
		"autoMemoryReclaim=gradual",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in formatted .wslconfig:\n%s", want, got)
		}
	}
	if strings.Contains(got, "memory=4GB") {
		t.Errorf("old memory value not replaced:\n%s", got)
	}
}

func TestFormatWSLConfigRemovesClearedKeysAndEmptySections(t *testing.T) {
	existing := []byte("[wsl2]\nmemory=8GB\n\n[experimental]\nautoMemoryReclaim=gradual\n")
	got, err := FormatWSLConfig(existing, inventory.WSLConfig{})
	if err != nil {
		t.Fatalf("FormatWSLConfig: %v", err)
	}
	if strings.TrimSpace(got) != "" {
		t.Errorf("expected empty config when all keys cleared, got:\n%s", got)
	}
}

func TestUpdateWSLConfigPlan(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wslconfig")
	p, changed, err := UpdateWSLConfigPlan("wsl.exe", path, nil, false, inventory.WSLConfig{
		Memory:     "8GB",
		Processors: 4,
	}, true, nil)
	if err != nil {
		t.Fatalf("UpdateWSLConfigPlan: %v", err)
	}
	if !changed {
		t.Fatal("expected changed=true for new file")
	}
	if len(p.Steps) != 2 || p.Steps[0].Edit == nil || !slices.Equal(p.Steps[1].Argv, []string{"wsl.exe", "--shutdown"}) {
		t.Fatalf("unexpected steps: %+v", p.Steps)
	}

	// Without restart, adds wsl --shutdown note instead of shutdown step.
	p2, changed2, err := UpdateWSLConfigPlan("wsl.exe", path, []byte(p.Steps[0].Edit.After), true, inventory.WSLConfig{
		Memory:     "8GB",
		Processors: 4,
	}, false, nil)
	if err != nil {
		t.Fatalf("UpdateWSLConfigPlan unchanged: %v", err)
	}
	if changed2 {
		t.Errorf("expected changed=false when content matches")
	}
	if len(p2.Steps) != 1 || len(p2.Notes) != 1 || p2.Notes[0].Tag != "wsl --shutdown" {
		t.Errorf("unexpected no-restart plan: steps=%d notes=%+v", len(p2.Steps), p2.Notes)
	}

	// Windows UTF-8 BOM + CRLF file: unchanged reports changed=false, single edit preserves BOM/CRLF.
	winRaw := []byte("\xEF\xBB\xBF[wsl2]\r\nmemory=4GB\r\nlocalhostForwarding=true\r\n\r\n")
	pSame, chSame, err := UpdateWSLConfigPlan("wsl.exe", path, winRaw, true, inventory.WSLConfig{Memory: "4GB"}, false, nil)
	if err != nil {
		t.Fatalf("UpdateWSLConfigPlan BOM+CRLF unchanged: %v", err)
	}
	if chSame || pSame.Steps[0].Edit.Before != pSame.Steps[0].Edit.After {
		t.Errorf("expected no diff for unchanged BOM+CRLF file: changed=%v before=%q after=%q", chSame, pSame.Steps[0].Edit.Before, pSame.Steps[0].Edit.After)
	}
	pEdit, chEdit, err := UpdateWSLConfigPlan("wsl.exe", path, winRaw, true, inventory.WSLConfig{Memory: "8GB"}, false, nil)
	if err != nil || !chEdit {
		t.Fatalf("UpdateWSLConfigPlan BOM+CRLF edit: changed=%v err=%v", chEdit, err)
	}
	after := pEdit.Steps[0].Edit.After
	if !strings.HasPrefix(after, "\xEF\xBB\xBF[wsl2]\r\n") || !strings.Contains(after, "memory=8GB\r\n") || !strings.Contains(after, "localhostForwarding=true\r\n") {
		t.Errorf("expected BOM+CRLF preserved in edited config, got %q", after)
	}
}

func TestInstallWSLAndDistroPlans(t *testing.T) {
	p := InstallWSLPlan("", false, nil)
	if !slices.Equal(p.Steps[0].Argv, []string{"wsl.exe", "--install", "--no-distribution"}) {
		t.Errorf("InstallWSLPlan argv = %v", p.Steps[0].Argv)
	}
	if !p.Steps[0].Admin || p.Toggle == nil {
		t.Errorf("expected Admin step and web-download toggle")
	}
	pWeb := p.Toggle.Build(true)
	if !slices.Equal(pWeb.Steps[0].Argv, []string{"wsl.exe", "--install", "--no-distribution", "--web-download"}) {
		t.Errorf("InstallWSLPlan web-download argv = %v", pWeb.Steps[0].Argv)
	}
	if pWeb.Toggle == nil || !pWeb.Toggle.Active {
		t.Fatalf("expected active Toggle after enabling --web-download on InstallWSLPlan")
	}
	if pBack := pWeb.Toggle.Build(false); pBack.Toggle == nil || pBack.Toggle.Active || slices.Contains(pBack.Steps[0].Argv, "--web-download") {
		t.Errorf("expected reversible Toggle on InstallWSLPlan, got %+v", pBack)
	}

	dp, err := InstallWSLDistroPlan(`C:\Windows\System32\wsl.exe`, "Ubuntu-24.04", true, nil)
	if err != nil {
		t.Fatalf("InstallWSLDistroPlan: %v", err)
	}
	if !slices.Equal(dp.Steps[0].Argv, []string{`C:\Windows\System32\wsl.exe`, "--install", "-d", "Ubuntu-24.04", "--no-launch", "--web-download"}) {
		t.Errorf("distro argv = %v", dp.Steps[0].Argv)
	}
	if dp.Toggle == nil || !dp.Toggle.Active {
		t.Fatalf("expected active Toggle on InstallWSLDistroPlan")
	}
	if dpOff := dp.Toggle.Build(false); dpOff.Toggle == nil || dpOff.Toggle.Active || slices.Contains(dpOff.Steps[0].Argv, "--web-download") {
		t.Errorf("expected reversible Toggle on InstallWSLDistroPlan, got %+v", dpOff)
	}

	if _, err := InstallWSLDistroPlan("wsl.exe", "bad distro;rm", false, nil); err == nil {
		t.Errorf("expected error for invalid distro name")
	}

	up := UpdateWSLPlan("wsl.exe", false, nil)
	if !slices.Equal(up.Steps[0].Argv, []string{"wsl.exe", "--update"}) || !up.Steps[0].Admin {
		t.Errorf("UpdateWSLPlan = %+v", up.Steps[0])
	}
	if upOn := up.Toggle.Build(true); upOn.Toggle == nil || !upOn.Toggle.Active || !slices.Contains(upOn.Steps[0].Argv, "--web-download") {
		t.Errorf("expected reversible Toggle on UpdateWSLPlan, got %+v", upOn)
	}
}

func TestWSLDistroPlans(t *testing.T) {
	p, err := WSLDistroPlan("wsl.exe", "Ubuntu-24.04", WSLActionTerminate, nil)
	if err != nil || !slices.Equal(p.Steps[0].Argv, []string{"wsl.exe", "--terminate", "Ubuntu-24.04"}) {
		t.Errorf("terminate = %+v, err=%v", p.Steps, err)
	}
	p, err = WSLDistroPlan("wsl.exe", "", WSLActionShutdown, nil)
	if err != nil || !slices.Equal(p.Steps[0].Argv, []string{"wsl.exe", "--shutdown"}) {
		t.Errorf("shutdown = %+v, err=%v", p.Steps, err)
	}
	p, err = WSLDistroPlan("wsl.exe", "Debian", WSLActionSetDefault, nil)
	if err != nil || !slices.Equal(p.Steps[0].Argv, []string{"wsl.exe", "--set-default", "Debian"}) {
		t.Errorf("set-default = %+v, err=%v", p.Steps, err)
	}
}

func TestCleanupPlanWithWSLDisk(t *testing.T) {
	snap := &inventory.Snapshot{
		Tools: []inventory.ToolState{{
			Tool: "docker",
			Docker: &inventory.DockerState{
				WSL: &inventory.WSLState{Path: `C:\Windows\System32\wsl.exe`},
			},
		}},
	}
	cands := []cleanup.Candidate{
		{
			Kind:  cleanup.WSLDisk,
			ID:    "Ubuntu-24.04",
			Paths: []string{`C:\Users\dev\Ubuntu\ext4.vhdx`},
			Role:  "sparse-off",
			Usage: inventory.Usage{Bytes: 18_000_000_000},
			Known: true,
		},
		{
			Kind:  cleanup.WSLDisk,
			ID:    "Debian",
			Paths: []string{`C:\Users\dev\Debian\ext4.vhdx`},
			Role:  "sparse-on",
			Usage: inventory.Usage{Bytes: 4_000_000_000},
			Known: true,
		},
	}
	p, err := CleanupPlan(cands, nil, snap, sysenv.Env{}, DockerTarget{}, nil)
	if err != nil {
		t.Fatalf("CleanupPlan: %v", err)
	}
	// Expect: 1) wsl --shutdown, 2) wsl --manage Ubuntu-24.04 --set-sparse true,
	// 3) Optimize-VHD Ubuntu-24.04, 4) Optimize-VHD Debian (no sparse step since sparse-on).
	if len(p.Steps) != 4 {
		t.Fatalf("got %d steps, want 4: %+v", len(p.Steps), p.Steps)
	}
	if !slices.Equal(p.Steps[0].Argv, []string{`C:\Windows\System32\wsl.exe`, "--shutdown"}) {
		t.Errorf("step[0] = %v", p.Steps[0].Argv)
	}
	if !slices.Equal(p.Steps[1].Argv, []string{`C:\Windows\System32\wsl.exe`, "--manage", "Ubuntu-24.04", "--set-sparse", "true"}) {
		t.Errorf("step[1] = %v", p.Steps[1].Argv)
	}
	if !p.Steps[2].Admin || !p.Steps[3].Admin {
		t.Errorf("expected Admin steps for VHDX compaction")
	}
	hasWSLNote := slices.ContainsFunc(p.Notes, func(n Note) bool { return n.Tag == "wsl --shutdown" })
	if !hasWSLNote {
		t.Errorf("missing wsl --shutdown warning note: %+v", p.Notes)
	}
}

func TestDockerEngineInWSLPlan(t *testing.T) {
	p, err := DockerEngineInWSLPlan("wsl.exe", "", `C:\Windows\winget.exe`, "Ubuntu-24.04", false, nil)
	if err != nil {
		t.Fatalf("DockerEngineInWSLPlan: %v", err)
	}
	if !p.RestartTerminal {
		t.Errorf("expected RestartTerminal=true when docker CLI is installed via winget")
	}
	if len(p.Steps) != 7 {
		t.Fatalf("got %d steps, want 7", len(p.Steps))
	}
	if !slices.Equal(p.Steps[5].Argv, []string{"docker", "context", "create", "wsl-Ubuntu-24.04", "--docker", "host=tcp://127.0.0.1:2375"}) {
		t.Errorf("context create step = %v", p.Steps[5].Argv)
	}

	p2, err := DockerEngineInWSLPlan("wsl.exe", `C:\Program Files\Docker\docker.exe`, "", "Debian", true, nil)
	if err != nil {
		t.Fatalf("DockerEngineInWSLPlan existing CLI: %v", err)
	}
	if p2.RestartTerminal || len(p2.Steps) != 6 {
		t.Fatalf("unexpected existing-CLI plan: RestartTerminal=%v steps=%d", p2.RestartTerminal, len(p2.Steps))
	}
	if !slices.Equal(p2.Steps[4].Argv, []string{`C:\Program Files\Docker\docker.exe`, "context", "update", "wsl-Debian", "--docker", "host=tcp://127.0.0.1:2375"}) {
		t.Errorf("context update step = %v", p2.Steps[4].Argv)
	}
}

type fakeWSLRunner struct {
	code   int
	stderr string
}

func (f fakeWSLRunner) Run(_ context.Context, c run.Cmd) (run.Result, error) {
	if c.Output != nil && f.stderr != "" {
		_, _ = c.Output.Write([]byte(f.stderr))
	}
	return run.Result{ExitCode: f.code, Stderr: []byte(f.stderr)}, nil
}

func TestExplainWSLErrorAndExecute(t *testing.T) {
	cases := []struct {
		name   string
		code   int
		output string
		want   string
	}{
		{"virt", 1, "Error: 0x80370102 Please enable the Virtual Machine Platform", locales.WslErrVirt()},
		{"kernel", 1, "WSL 2 requires an update to its kernel component (0x800701bc)", locales.WslErrKernel()},
		{"reboot", 3010, "The requested operation is successful. Changes will not be effective until the system is rebooted.", locales.WslErrReboot()},
		{"store", 1, "Error: 0x80072ee7 Failed to download from Microsoft Store", locales.WslErrStore()},
		{"uac", 1223, "", locales.AdminDenied()},
		{"other", 1, "some generic error", ""},
	}
	for _, tc := range cases {
		if got := ExplainWSLError(tc.code, tc.output); got != tc.want {
			t.Errorf("%s: ExplainWSLError = %q, want %q", tc.name, got, tc.want)
		}
	}

	p := InstallWSLPlan("wsl.exe", false, nil)
	st := Execute(context.Background(), fakeWSLRunner{code: 1, stderr: "HCS_E_HYPERV_NOT_INSTALLED 0x80370102"}, p, io.Discard, func(State) {})
	if st.Phase != Failed || st.Err != locales.WslErrVirt() {
		t.Errorf("Execute failed state = %+v, want Err=%q", st, locales.WslErrVirt())
	}
}
