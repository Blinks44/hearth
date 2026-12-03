package pkgmgr

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"go.yaml.in/yaml/v3"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// PackageInfo holds read-only catalog metadata fetched on demand when a user
// inspects a package in the Install tab before installing it.
type PackageInfo struct {
	Name        string
	Kind        string
	Version     string
	Description string
	Homepage    string
	License     string
	Origin      string
	Size        string
	KegOnly     bool
	Deprecated  bool
	Disabled    bool
	DependsOn   []string
	BuildDeps   []string
	Conflicts   []string
	Caveats     string
	Artifacts   []string
}

// validInfoName allows package identifiers across supported managers while
// rejecting leading dashes, whitespace, and control characters.
var validInfoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+@/:\-]{0,199}$`)

// ErrInvalidPackageName is returned when a package identifier cannot safely
// be passed to a package manager CLI.
var ErrInvalidPackageName = errors.New("invalid package name")

// Info fetches detailed read-only metadata for target from m's catalog.
// It must only be called on explicit user action (clicking a search result).
func Info(ctx context.Context, r run.Runner, term sysenv.Env, m inventory.PackageManager, target SearchResult) (PackageInfo, error) {
	name := strings.TrimSpace(target.Name)
	if name == "" || !validInfoName.MatchString(name) {
		return PackageInfo{}, ErrInvalidPackageName
	}
	if !CanSearch(m.ID) {
		return PackageInfo{}, fmt.Errorf("info unsupported for %s", m.ID)
	}
	if m.ID != "winget" && m.Path == "" {
		return PackageInfo{}, fmt.Errorf("info %s: missing executable path", m.ID)
	}
	env := catalogEnv(term)
	runInfo := func(label string, args ...string) ([]byte, error) {
		res, err := r.Run(ctx, run.Cmd{
			Args:      args,
			Env:       env,
			Timeout:   20 * time.Second,
			MaxOutput: 4 << 20,
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		if res.ExitCode != 0 {
			return nil, fmt.Errorf("%s: exit %d", label, res.ExitCode)
		}
		return res.Stdout, nil
	}

	var (
		info PackageInfo
		out  []byte
		err  error
	)
	switch m.ID {
	case "brew":
		args := []string{m.Path, "info", "--json=v2"}
		if target.Kind == "formula" || target.Kind == "cask" {
			args = append(args, "--"+target.Kind)
		}
		args = append(args, "--", name)
		if out, err = runInfo("brew info", args...); err == nil {
			info, err = parseBrewCatalogInfo(out, target.Kind)
		}
	case "apt":
		aptCache := "apt-cache"
		if filepath.IsAbs(m.Path) {
			aptCache = filepath.Join(filepath.Dir(m.Path), "apt-cache")
		}
		if out, err = runInfo("apt-cache show", aptCache, "show", "--", name); err == nil {
			info = parseAPTInfo(string(out))
		}
	case "dnf":
		if out, err = runInfo("dnf info", m.Path, "info", "-q", "--", name); err == nil {
			info = parseDNFInfo(string(out))
		}
	case "pacman":
		if out, err = runInfo("pacman -Si", m.Path, "-Si", "--", name); err == nil {
			info = parsePacmanInfo(string(out))
		}
	case "zypper":
		if out, err = runInfo("zypper info", m.Path, "--non-interactive", "info", "--", name); err == nil {
			info = parseZypperInfo(string(out))
		}
	case "apk":
		if out, err = runInfo("apk info", m.Path, "info", "-a", "--", name); err == nil {
			info = parseAPKInfo(string(out))
		}
	case "flatpak":
		remote := cmp.Or(strings.TrimSpace(target.Origin), "flathub")
		if !validInfoName.MatchString(remote) {
			return PackageInfo{}, ErrInvalidPackageName
		}
		if out, err = runInfo("flatpak remote-info", m.Path, "remote-info", "--", remote, name); err == nil {
			info = parseFlatpakInfo(string(out), name, remote)
		}
	case "snap":
		if out, err = runInfo("snap info", m.Path, "info", "--", name); err == nil {
			info = parseSnapInfo(string(out))
		}
	case "winget":
		if out, err = runInfo("winget show", "winget", "show", "--id", name, "--exact", "--source", "winget", "--disable-interactivity", "--accept-source-agreements"); err == nil {
			info = parseWinGetInfo(string(out), name)
		}
	case "scoop":
		if out, err = runInfo("scoop info", "powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", m.Path, "info", name); err == nil {
			info = parseScoopInfo(string(out))
		}
	case "choco":
		if out, err = runInfo("choco info", m.Path, "info", name); err == nil {
			info = parseChocoInfo(string(out), name)
		}
	default:
		return PackageInfo{}, fmt.Errorf("info unsupported for %s", m.ID)
	}
	if err != nil {
		return PackageInfo{}, err
	}
	info.Name = cmp.Or(info.Name, name)
	info.Kind = cmp.Or(info.Kind, target.Kind)
	info.Version = cmp.Or(info.Version, target.Version)
	info.Description = cmp.Or(info.Description, target.Description)
	info.Origin = cmp.Or(info.Origin, target.Origin)
	return info, nil
}

type brewCatalogFormula struct {
	Name     string `json:"name"`
	FullName string `json:"full_name"`
	Tap      string `json:"tap"`
	Desc     string `json:"desc"`
	License  string `json:"license"`
	Homepage string `json:"homepage"`
	Versions struct {
		Stable string `json:"stable"`
	} `json:"versions"`
	KegOnly           bool     `json:"keg_only"`
	Deprecated        bool     `json:"deprecated"`
	Disabled          bool     `json:"disabled"`
	Dependencies      []string `json:"dependencies"`
	BuildDependencies []string `json:"build_dependencies"`
	ConflictsWith     []string `json:"conflicts_with"`
	Caveats           string   `json:"caveats"`
}

type brewCatalogCask struct {
	Token      string            `json:"token"`
	FullToken  string            `json:"full_token"`
	Tap        string            `json:"tap"`
	Name       []string          `json:"name"`
	Desc       string            `json:"desc"`
	Homepage   string            `json:"homepage"`
	Version    string            `json:"version"`
	Deprecated bool              `json:"deprecated"`
	Disabled   bool              `json:"disabled"`
	Caveats    string            `json:"caveats"`
	Artifacts  []json.RawMessage `json:"artifacts"`
	DependsOn  struct {
		Formula []string `json:"formula"`
		Cask    []string `json:"cask"`
	} `json:"depends_on"`
	ConflictsWith struct {
		Formula []string `json:"formula"`
		Cask    []string `json:"cask"`
	} `json:"conflicts_with"`
}

func parseBrewCatalogInfo(data []byte, kind string) (PackageInfo, error) {
	var parsed struct {
		Formulae []brewCatalogFormula `json:"formulae"`
		Casks    []brewCatalogCask    `json:"casks"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return PackageInfo{}, fmt.Errorf("brew info parse: %w", err)
	}
	if kind == "cask" && len(parsed.Casks) > 0 {
		return buildBrewCaskInfo(parsed.Casks[0]), nil
	}
	if len(parsed.Formulae) > 0 {
		return buildBrewFormulaInfo(parsed.Formulae[0]), nil
	}
	if len(parsed.Casks) > 0 {
		return buildBrewCaskInfo(parsed.Casks[0]), nil
	}
	return PackageInfo{}, fmt.Errorf("brew info: package not found")
}

func buildBrewFormulaInfo(f brewCatalogFormula) PackageInfo {
	return PackageInfo{
		Name:        cmp.Or(f.Name, f.FullName),
		Kind:        "formula",
		Version:     strings.TrimSpace(f.Versions.Stable),
		Description: strings.TrimSpace(f.Desc),
		Homepage:    strings.TrimSpace(f.Homepage),
		License:     strings.TrimSpace(f.License),
		Origin:      strings.TrimSpace(f.Tap),
		KegOnly:     f.KegOnly,
		Deprecated:  f.Deprecated,
		Disabled:    f.Disabled,
		DependsOn:   cleanList(f.Dependencies),
		BuildDeps:   cleanList(f.BuildDependencies),
		Conflicts:   cleanList(f.ConflictsWith),
		Caveats:     strings.TrimSpace(f.Caveats),
	}
}

func buildBrewCaskInfo(ck brewCatalogCask) PackageInfo {
	deps := slices.Concat(ck.DependsOn.Formula, ck.DependsOn.Cask)
	conflicts := slices.Concat(ck.ConflictsWith.Formula, ck.ConflictsWith.Cask)
	desc := strings.TrimSpace(ck.Desc)
	if desc == "" && len(ck.Name) > 0 {
		desc = strings.TrimSpace(ck.Name[0])
	}
	return PackageInfo{
		Name:        cmp.Or(ck.Token, ck.FullToken),
		Kind:        "cask",
		Version:     strings.TrimSpace(ck.Version),
		Description: desc,
		Homepage:    strings.TrimSpace(ck.Homepage),
		Origin:      strings.TrimSpace(ck.Tap),
		Deprecated:  ck.Deprecated,
		Disabled:    ck.Disabled,
		DependsOn:   cleanList(deps),
		Conflicts:   cleanList(conflicts),
		Caveats:     strings.TrimSpace(ck.Caveats),
		Artifacts:   caskApps(ck.Artifacts),
	}
}

func parseAPTInfo(out string) PackageInfo {
	out = strings.ReplaceAll(ansi.Strip(out), "\r\n", "\n")
	// Only inspect the first stanza (highest priority candidate).
	if first, _, ok := strings.Cut(strings.TrimSpace(out), "\n\n"); ok {
		out = first
	}
	kv := parseColonBlocks(out)
	desc := firstNonEmpty(kv["description-en"], kv["description"])
	size := ""
	if kb := kv["installed-size"]; kb != "" {
		size = kb + " KiB"
	} else if b := kv["size"]; b != "" {
		size = b + " B"
	}
	return PackageInfo{
		Name:        kv["package"],
		Kind:        "package",
		Version:     kv["version"],
		Description: cleanMultiline(desc),
		Homepage:    kv["homepage"],
		Origin:      kv["section"],
		Size:        size,
		DependsOn:   parseDebDepList(kv["depends"]),
		Conflicts:   parseDebDepList(kv["conflicts"]),
	}
}

func parseDNFInfo(out string) PackageInfo {
	kv := parseColonBlocks(firstStanza(out, "Name"))
	ver := kv["version"]
	if rel := kv["release"]; rel != "" && ver != "" {
		ver += "-" + rel
	}
	desc := firstNonEmpty(kv["description"], kv["summary"])
	return PackageInfo{
		Name:        kv["name"],
		Kind:        "package",
		Version:     ver,
		Description: cleanMultiline(desc),
		Homepage:    kv["url"],
		License:     kv["license"],
		Origin:      firstNonEmpty(kv["repository"], kv["from repo"]),
		Size:        firstNonEmpty(kv["installed size"], kv["size"]),
	}
}

func parsePacmanInfo(out string) PackageInfo {
	kv := parseColonBlocks(firstStanza(out, "Repository"))
	return PackageInfo{
		Name:        kv["name"],
		Kind:        "package",
		Version:     kv["version"],
		Description: cleanMultiline(kv["description"]),
		Homepage:    kv["url"],
		License:     kv["licenses"],
		Origin:      kv["repository"],
		Size:        firstNonEmpty(kv["installed size"], kv["download size"]),
		DependsOn:   parseSpaceDepList(kv["depends on"]),
		Conflicts:   parseSpaceDepList(kv["conflicts with"]),
	}
}

func parseZypperInfo(out string) PackageInfo {
	kv := parseColonBlocks(firstStanza(out, "Repository"))
	return PackageInfo{
		Name:        kv["name"],
		Kind:        "package",
		Version:     kv["version"],
		Description: cleanMultiline(firstNonEmpty(kv["description"], kv["summary"])),
		Origin:      kv["repository"],
		Size:        kv["installed size"],
	}
}

func parseAPKInfo(out string) PackageInfo {
	out = strings.ReplaceAll(ansi.Strip(out), "\r\n", "\n")
	var info PackageInfo
	info.Kind = "package"
	for block := range strings.SplitSeq(strings.TrimSpace(out), "\n\n") {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		if len(lines) < 2 {
			continue
		}
		header := strings.TrimSpace(lines[0])
		if pkgVer, rest, ok := strings.Cut(header, " "); ok {
			if info.Name == "" {
				n, v := splitAPKNameVersion(pkgVer)
				info.Name, info.Version = n, v
			}
			body := strings.TrimSpace(strings.Join(lines[1:], "\n"))
			switch strings.TrimSuffix(strings.TrimSpace(rest), ":") {
			case "description":
				info.Description = body
			case "webpage":
				info.Homepage = strings.TrimSpace(lines[1])
			case "installed size":
				info.Size = strings.TrimSpace(lines[1])
			case "depends on":
				info.DependsOn = cleanList(lines[1:])
			case "license":
				info.License = strings.TrimSpace(lines[1])
			}
		}
	}
	return info
}

func parseFlatpakInfo(out, name, remote string) PackageInfo {
	clean := strings.ReplaceAll(ansi.Strip(out), "\r\n", "\n")
	var desc string
	for line := range strings.SplitSeq(clean, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.Contains(trimmed, ":") {
			continue
		}
		if _, after, ok := strings.Cut(trimmed, " - "); ok {
			desc = strings.TrimSpace(after)
			break
		}
	}
	kv := parseColonBlocks(clean)
	return PackageInfo{
		Name:        cmp.Or(kv["id"], name),
		Kind:        "app",
		Version:     cmp.Or(kv["version"], kv["branch"]),
		Description: desc,
		License:     kv["license"],
		Origin:      cmp.Or(kv["origin"], remote),
		Size:        firstNonEmpty(kv["installed"], kv["download"]),
	}
}

func parseSnapInfo(out string) PackageInfo {
	clean := strings.ReplaceAll(ansi.Strip(out), "\r\n", "\n")
	var doc struct {
		Name        string            `yaml:"name"`
		Summary     string            `yaml:"summary"`
		Publisher   string            `yaml:"publisher"`
		StoreURL    string            `yaml:"store-url"`
		Contact     string            `yaml:"contact"`
		License     string            `yaml:"license"`
		Description string            `yaml:"description"`
		Channels    map[string]string `yaml:"channels"`
	}
	if err := yaml.Unmarshal([]byte(clean), &doc); err != nil {
		kv := parseColonBlocks(clean)
		return PackageInfo{
			Name:        kv["name"],
			Kind:        "snap",
			Description: cleanMultiline(firstNonEmpty(kv["description"], kv["summary"])),
			Homepage:    firstNonEmpty(kv["store-url"], kv["contact"]),
			License:     kv["license"],
			Origin:      kv["publisher"],
		}
	}
	ver := snapChannelVersion(doc.Channels)
	return PackageInfo{
		Name:        strings.TrimSpace(doc.Name),
		Kind:        "snap",
		Version:     ver,
		Description: cleanMultiline(firstNonEmpty(doc.Description, doc.Summary)),
		Homepage:    firstNonEmpty(doc.StoreURL, doc.Contact),
		License:     strings.TrimSpace(doc.License),
		Origin:      strings.TrimSpace(doc.Publisher),
	}
}

func snapChannelVersion(channels map[string]string) string {
	extract := func(val string) string {
		fields := strings.Fields(val)
		if len(fields) == 0 || fields[0] == "↑" || fields[0] == "^" || fields[0] == "--" {
			return ""
		}
		return fields[0]
	}
	if v, ok := channels["latest/stable"]; ok {
		if ver := extract(v); ver != "" {
			return ver
		}
	}
	for _, ch := range slices.Sorted(maps.Keys(channels)) {
		if strings.Contains(ch, "stable") {
			if ver := extract(channels[ch]); ver != "" {
				return ver
			}
		}
	}
	return ""
}

func parseWinGetInfo(out, name string) PackageInfo {
	kv := parseColonBlocks(out)
	return PackageInfo{
		Name:        name,
		Kind:        "package",
		Version:     firstNonEmpty(kv["version"], kv["версия"], kv["versión"], kv["版本"]),
		Description: cleanMultiline(firstNonEmpty(kv["description"], kv["описание"], kv["beschreibung"], kv["descripción"], kv["描述"])),
		Homepage: firstNonEmpty(
			kv["homepage"], kv["домашняя страница"], kv["página principal"], kv["page d’accueil"], kv["page d'accueil"], kv["主页"],
			kv["publisher url"], kv["url-адрес издателя"], kv["herausgeber-url"], kv["dirección url del editor"], kv["url de l’éditeur"], kv["url de l'éditeur"], kv["发布者 url"],
		),
		License: firstNonEmpty(kv["license"], kv["лицензия"], kv["lizenz"], kv["licencia"], kv["licence"], kv["许可证"]),
		Origin:  firstNonEmpty(kv["publisher"], kv["издатель"], kv["herausgeber"], kv["editor"], kv["éditeur"], kv["发布者"], "winget"),
	}
}

func parseScoopInfo(out string) PackageInfo {
	kv := parseColonBlocks(out)
	return PackageInfo{
		Name:        kv["name"],
		Kind:        "app",
		Version:     kv["version"],
		Description: cleanMultiline(kv["description"]),
		Homepage:    kv["website"],
		License:     kv["license"],
		Origin:      firstNonEmpty(kv["bucket"], kv["source"]),
		DependsOn:   parseCommaOrSpaceList(kv["dependencies"]),
		Caveats:     cleanMultiline(kv["notes"]),
	}
}

func parseChocoInfo(out, name string) PackageInfo {
	clean := strings.ReplaceAll(ansi.Strip(out), "\r\n", "\n")
	var version string
	var unindented []string
	for line := range strings.SplitSeq(clean, "\n") {
		unindented = append(unindented, strings.TrimPrefix(line, " "))
		if version != "" {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "Chocolatey ") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) >= 2 && strings.EqualFold(fields[0], name) {
			version = fields[1]
		}
	}
	kv := parseColonBlocks(strings.Join(unindented, "\n"))
	return PackageInfo{
		Name:        name,
		Kind:        "package",
		Version:     version,
		Description: cleanMultiline(firstNonEmpty(kv["description"], kv["summary"])),
		Homepage:    firstNonEmpty(kv["software site"], kv["project url"], kv["documentation"]),
		License:     kv["software license"],
		DependsOn:   parseCommaOrSpaceList(kv["dependencies"]),
	}
}

// firstStanza trims multi-package output to the first record starting with key.
func firstStanza(out, key string) string {
	clean := strings.ReplaceAll(ansi.Strip(out), "\r\n", "\n")
	lines := strings.Split(clean, "\n")
	start := -1
	prefix := strings.ToLower(key)
	for i, line := range lines {
		k, _, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.ToLower(strings.TrimSpace(k)) == prefix && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			if start < 0 {
				start = i
			} else {
				return strings.Join(lines[start:i], "\n")
			}
		}
	}
	if start >= 0 {
		return strings.Join(lines[start:], "\n")
	}
	return clean
}

// parseColonBlocks parses RFC822 / CLI `Key : Value` output with indented
// continuation lines. Keys are lowercased.
func parseColonBlocks(out string) map[string]string {
	clean := strings.ReplaceAll(ansi.Strip(out), "\r\n", "\n")
	kv := map[string]string{}
	var curKey string
	for raw := range strings.SplitSeq(clean, "\n") {
		if raw == "" {
			continue
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		// DNF continuation lines use `            : text`.
		if (raw[0] == ' ' || raw[0] == '\t') && strings.HasPrefix(trimmed, ":") && curKey != "" {
			val := strings.TrimSpace(strings.TrimPrefix(trimmed, ":"))
			if val != "" {
				if kv[curKey] == "" {
					kv[curKey] = val
				} else {
					kv[curKey] += "\n" + val
				}
			}
			continue
		}
		if (raw[0] == ' ' || raw[0] == '\t') && curKey != "" {
			// Indented continuation line (or right-aligned key in flatpak).
			if k, v, ok := splitSimpleKV(trimmed); ok && !isMultilineValueKey(curKey) {
				if _, exists := kv[k]; !exists && v != "" {
					kv[k] = v
				}
				continue
			}
			if trimmed == "." {
				kv[curKey] += "\n"
			} else if kv[curKey] == "" {
				kv[curKey] = trimmed
			} else {
				kv[curKey] += "\n" + trimmed
			}
			continue
		}
		k, v, ok := splitSimpleKV(raw)
		if !ok {
			curKey = ""
			continue
		}
		curKey = k
		if _, exists := kv[k]; !exists {
			kv[k] = v
		}
	}
	return kv
}

func isMultilineValueKey(key string) bool {
	switch key {
	case "description", "description-en", "описание", "beschreibung", "descripción", "描述", "channels", "notes", "release notes", "заметки о выпуске":
		return true
	default:
		return false
	}
}

func splitSimpleKV(line string) (key, val string, ok bool) {
	k, v, found := strings.Cut(line, ":")
	if !found {
		return "", "", false
	}
	k = strings.ToLower(strings.TrimSpace(k))
	if k == "" || utf8.RuneCountInString(k) > 40 || strings.Contains(k, "://") || strings.HasPrefix(k, "http") {
		return "", "", false
	}
	return k, strings.TrimSpace(v), true
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" && !strings.EqualFold(s, "none") && s != "n/a" {
			return s
		}
	}
	return ""
}

func cleanMultiline(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var lines []string
	for line := range strings.SplitSeq(s, "\n") {
		lines = append(lines, strings.TrimSpace(line))
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func cleanList(in []string) []string {
	var out []string
	seen := make(map[string]bool, len(in))
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" || strings.EqualFold(s, "none") || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func parseDebDepList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		// Take first alternative before '|' and strip version constraint '(>= ...)'.
		alt, _, _ := strings.Cut(part, "|")
		name, _, _ := strings.Cut(strings.TrimSpace(alt), " ")
		if name != "" {
			out = append(out, name)
		}
	}
	return cleanList(out)
}

func parseSpaceDepList(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "none") {
		return nil
	}
	var out []string
	for field := range strings.FieldsSeq(s) {
		// Strip pacman version operators like foo>=1.2.
		for _, op := range []string{">=", "<=", "=", ">", "<"} {
			if before, _, ok := strings.Cut(field, op); ok {
				field = before
				break
			}
		}
		if field != "" {
			out = append(out, field)
		}
	}
	return cleanList(out)
}

func parseCommaOrSpaceList(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "none") {
		return nil
	}
	s = strings.ReplaceAll(s, "\n", ",")
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, p)
		}
	}
	return cleanList(out)
}
