package inventory

// WSLStatus classifies the Windows Subsystem for Linux state read-only.
type WSLStatus string

const (
	WSLNotInstalled WSLStatus = "not-installed"
	WSLNeedsReboot  WSLStatus = "needs-reboot"
	WSLNeedsUpdate  WSLStatus = "needs-update"
	WSLNoDistros    WSLStatus = "no-distros"
	WSLReady        WSLStatus = "ready"
)

// WSLState describes Windows Subsystem for Linux on Windows. Nil on non-Windows.
type WSLState struct {
	Path           string      `json:",omitempty"` // path to wsl.exe when present
	Status         WSLStatus   `json:",omitempty"`
	Version        string      `json:",omitempty"` // e.g. "2.4.11.0"
	KernelVersion  string      `json:",omitempty"` // e.g. "5.15.167.4-1"
	DefaultVersion int         `json:",omitempty"` // 1 or 2
	DefaultDistro  string      `json:",omitempty"`
	Distros        []WSLDistro `json:",omitempty"`
	Config         WSLConfig   `json:",omitzero"`
	ConfigPath     string      `json:",omitempty"` // %USERPROFILE%\.wslconfig
	ConfigExists   bool        `json:",omitempty"`
	ConfigRaw      string      `json:"-"`          // raw .wslconfig contents for zero-I/O UI diff previews
	WindowsBuild   int         `json:",omitempty"` // e.g. 26100; < 19041 lacks wsl --install
	Error          string      `json:",omitempty"`
}

// WSLDistro describes one installed WSL distribution without waking stopped VMs.
type WSLDistro struct {
	Name      string
	State     string // "Running", "Stopped", "Installing", or raw token
	Version   int    // 1 or 2
	Default   bool   `json:",omitempty"`
	BasePath  string `json:",omitempty"` // from HKCU\Software\Microsoft\Windows\CurrentVersion\Lxss
	VHDXPath  string `json:",omitempty"` // ext4.vhdx path when present
	VHDXBytes int64  `json:",omitempty"` // file size on disk
	Sparse    bool   `json:",omitempty"` // FILE_ATTRIBUTE_SPARSE_FILE
	System    bool   `json:",omitempty"` // managed by Docker Desktop / Rancher Desktop / Podman
}

// WSLConfig holds the key settings read from %USERPROFILE%\.wslconfig.
type WSLConfig struct {
	Memory            string `json:",omitempty"` // e.g. "8GB"
	Processors        int    `json:",omitempty"` // e.g. 4
	Swap              string `json:",omitempty"` // e.g. "2GB" or "0"
	AutoMemoryReclaim string `json:",omitempty"` // "dropcache", "gradual", "disabled", or ""
	NetworkingMode    string `json:",omitempty"` // "mirrored", "nat", or ""
	DNSTunneling      *bool  `json:",omitempty"`
}

// WSLTotalVHDXBytes returns the total disk usage of detected WSL2 ext4.vhdx files.
func (w *WSLState) WSLTotalVHDXBytes() int64 {
	if w == nil {
		return 0
	}
	var total int64
	for _, d := range w.Distros {
		if d.VHDXBytes > 0 {
			total += d.VHDXBytes
		}
	}
	return total
}

// RunningCount returns the number of currently running WSL distributions.
func (w *WSLState) RunningCount() int {
	if w == nil {
		return 0
	}
	n := 0
	for _, d := range w.Distros {
		if d.State == "Running" {
			n++
		}
	}
	return n
}

// PreferredDockerDistro returns the best non-system WSL2 distribution for
// running native Docker Engine (preferring Ubuntu/Debian, then the default WSL2 distro).
func (w *WSLState) PreferredDockerDistro() (WSLDistro, bool) {
	if w == nil {
		return WSLDistro{}, false
	}
	var fallback *WSLDistro
	for i := range w.Distros {
		d := w.Distros[i]
		if d.System || d.Version != 2 {
			continue
		}
		if d.Default {
			return d, true
		}
		if fallback == nil {
			fallback = &w.Distros[i]
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return WSLDistro{}, false
}
