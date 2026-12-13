package detect

import (
	"encoding/binary"
	"slices"
	"testing"
	"unicode/utf16"

	"github.com/Blinks44/hearth/internal/inventory"
)

func encodeUTF16LE(s string, bom bool) []byte {
	u := utf16.Encode([]rune(s))
	off := 0
	if bom {
		off = 2
	}
	out := make([]byte, off+len(u)*2)
	if bom {
		out[0], out[1] = 0xFF, 0xFE
	}
	for i, r := range u {
		binary.LittleEndian.PutUint16(out[off+i*2:], r)
	}
	return out
}

func TestDecodeWSLOutput(t *testing.T) {
	sample := "  NAME            STATE           VERSION\r\n* Ubuntu-24.04    Running         2\r\n"
	cases := []struct {
		name string
		raw  []byte
	}{
		{"utf8", []byte(sample)},
		{"utf8-bom", append([]byte{0xEF, 0xBB, 0xBF}, []byte(sample)...)},
		{"utf16le-bom", encodeUTF16LE(sample, true)},
		{"utf16le-nobom", encodeUTF16LE(sample, false)},
	}
	want := "  NAME            STATE           VERSION\n* Ubuntu-24.04    Running         2\n"
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DecodeWSLOutput(tc.raw); got != want {
				t.Fatalf("DecodeWSLOutput(%s) = %q, want %q", tc.name, got, want)
			}
		})
	}
}

func TestParseWSLListVerbose(t *testing.T) {
	en := encodeUTF16LE(
		"  NAME                   STATE           VERSION\r\n"+
			"* Ubuntu-24.04           Running         2\r\n"+
			"  Debian                 Stopped         2\r\n"+
			"  docker-desktop-data    Stopped         2\r\n",
		false,
	)
	got := ParseWSLListVerbose(en)
	want := []inventory.WSLDistro{
		{Name: "Ubuntu-24.04", State: "Running", Version: 2, Default: true},
		{Name: "Debian", State: "Stopped", Version: 2},
		{Name: "docker-desktop-data", State: "Stopped", Version: 2, System: true},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ParseWSLListVerbose(en) =\n%#v\nwant:\n%#v", got, want)
	}

	ru := []byte("  ИМЯ            СОСТОЯНИЕ       ВЕРСИЯ\r\n* Ubuntu         Выполняется     2\r\n  Alpine Linux   Остановлено     1\r\n")
	gotRU := ParseWSLListVerbose(ru)
	wantRU := []inventory.WSLDistro{
		{Name: "Ubuntu", State: "Running", Version: 2, Default: true},
		{Name: "Alpine Linux", State: "Stopped", Version: 1},
	}
	if !slices.Equal(gotRU, wantRU) {
		t.Fatalf("ParseWSLListVerbose(ru) =\n%#v\nwant:\n%#v", gotRU, wantRU)
	}

	empty := encodeUTF16LE("Windows Subsystem for Linux has no installed distributions.\r\n", true)
	if distros := ParseWSLListVerbose(empty); len(distros) != 0 {
		t.Fatalf("expected 0 distros for empty message, got %#v", distros)
	}
}

func TestParseWSLVersionAndStatus(t *testing.T) {
	verOut := encodeUTF16LE(
		"WSL version: 2.4.11.0\r\n"+
			"Kernel version: 5.15.167.4-1\r\n"+
			"WSLg version: 1.0.65\r\n"+
			"Windows version: 10.0.26100.3476\r\n",
		false,
	)
	wslV, kernV := ParseWSLVersion(verOut)
	if wslV != "2.4.11.0" || kernV != "5.15.167.4-1" {
		t.Fatalf("ParseWSLVersion = (%q, %q), want (2.4.11.0, 5.15.167.4-1)", wslV, kernV)
	}

	ruVer := []byte("Версия WSL: 2.4.11.0\nВерсия ядра: 5.15.167.4-1\nВерсия WSLg: 1.0.65\n")
	wslV, kernV = ParseWSLVersion(ruVer)
	if wslV != "2.4.11.0" || kernV != "5.15.167.4-1" {
		t.Fatalf("ParseWSLVersion(ru) = (%q, %q)", wslV, kernV)
	}

	st := ParseWSLStatus([]byte("Default Distribution: Ubuntu-24.04\nDefault Version: 2\n"))
	if st.DefaultDistro != "Ubuntu-24.04" || st.DefaultVersion != 2 {
		t.Fatalf("ParseWSLStatus = %#v", st)
	}

	upd := ParseWSLStatus([]byte("WSL 2 requires an update to its kernel component. Run wsl --update.\n"))
	if !upd.NeedsUpdate {
		t.Fatalf("expected NeedsUpdate=true, got %#v", upd)
	}

	reb := ParseWSLStatus([]byte("The requested operation requires a reboot.\n"))
	if !reb.NeedsReboot {
		t.Fatalf("expected NeedsReboot=true, got %#v", reb)
	}

	ruStub := encodeUTF16LE("Этот подсистема Windows для Linux не установлен. Для установки выполните команду \"wsl.exe --install\".\r\nДополнительные сведения см. в https://aka.ms/wslinstall\r\n", false)
	notInst := ParseWSLStatus(ruStub)
	if !notInst.NotInstalled {
		t.Fatalf("expected NotInstalled=true for Russian Win11 stub, got %#v", notInst)
	}
}

func TestClassifyWSLStatus(t *testing.T) {
	cases := []struct {
		name       string
		found      bool
		distros    []inventory.WSLDistro
		info       WSLStatusInfo
		listCode   int
		statusCode int
		want       inventory.WSLStatus
	}{
		{"missing exe", false, nil, WSLStatusInfo{}, 1, 1, inventory.WSLNotInstalled},
		{"needs reboot", true, nil, WSLStatusInfo{NeedsReboot: true}, 1, 1, inventory.WSLNeedsReboot},
		{"needs update", true, nil, WSLStatusInfo{NeedsUpdate: true}, 1, 1, inventory.WSLNeedsUpdate},
		{"ready", true, []inventory.WSLDistro{{Name: "Ubuntu", Version: 2}}, WSLStatusInfo{DefaultVersion: 2}, 0, 0, inventory.WSLReady},
		{"no distros", true, nil, WSLStatusInfo{DefaultVersion: 2, Version: "2.4.11.0"}, 0, 0, inventory.WSLNoDistros},
		{"stub not enabled", true, nil, WSLStatusInfo{}, 1, 1, inventory.WSLNotInstalled},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyWSLStatus(tc.found, tc.distros, tc.info, tc.listCode, tc.statusCode); got != tc.want {
				t.Fatalf("ClassifyWSLStatus = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseWSLConfig(t *testing.T) {
	raw := []byte(`
[wsl2]
memory=8GB
processors=4
swap=2GB
networkingMode=mirrored
dnsTunneling=true

[experimental]
autoMemoryReclaim=dropcache
`)
	cfg := ParseWSLConfig(raw)
	if cfg.Memory != "8GB" || cfg.Processors != 4 || cfg.Swap != "2GB" ||
		cfg.NetworkingMode != "mirrored" || cfg.AutoMemoryReclaim != "dropcache" ||
		cfg.DNSTunneling == nil || !*cfg.DNSTunneling {
		t.Fatalf("ParseWSLConfig = %#v", cfg)
	}
}

func TestDockerContextLoopbackWSL(t *testing.T) {
	local := dockerContext("wsl-ubuntu", "tcp://127.0.0.1:2375")
	if !local.Local || local.Endpoint != "tcp://127.0.0.1:2375" || local.Engine != "Docker Engine (WSL2)" {
		t.Fatalf("local WSL context = %#v", local)
	}
	remote := dockerContext("prod", "tcp://10.0.0.5:2376")
	if remote.Local || remote.Endpoint != "tcp://…" {
		t.Fatalf("remote context must stay redacted and non-local: %#v", remote)
	}
}
