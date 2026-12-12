package pkgmgr

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
)

// brewAPIBaseURL is the Homebrew JSON API base URL; tests override it.
var brewAPIBaseURL = "https://formulae.brew.sh/api"

var defaultBrewHTTPClient = &http.Client{Timeout: 20 * time.Second}

const (
	brewAPIMaxBody     = 512 << 10
	brewAPIConcurrency = 8
)

type brewAPITarget struct {
	kind    string
	name    string
	rawURL  string // non-empty for third-party tap .rb manifests
	indices []int
}

type brewAPIResult struct {
	version  string
	disabled bool
	notFound bool
	err      error
}

// queryBrewNetwork checks core Homebrew formulae and official casks directly
// against formulae.brew.sh/api, and checks third-party tap packages against
// their remote Ruby definitions, without running brew update or mutating local
// Homebrew taps or caches. Packages whose remote cannot be queried or parsed
// preserve their local brew outdated Available status.
func queryBrewNetwork(ctx context.Context, client *http.Client, m inventory.PackageManager) ([]inventory.SystemPackage, error) {
	out := slices.Clone(m.Packages)
	var targets []brewAPITarget
	byKey := map[[3]string]int{}
	for i, p := range out {
		if p.Pinned {
			out[i].Available = ""
			continue
		}
		var kind, name, rawURL string
		var ok bool
		if kind, name, ok = brewAPIQueryTarget(p); !ok {
			kind, name, rawURL, ok = brewTapQueryTarget(m.Prefix, p)
		}
		if !ok {
			continue
		}
		key := [3]string{kind, name, rawURL}
		if idx, exists := byKey[key]; exists {
			targets[idx].indices = append(targets[idx].indices, i)
			continue
		}
		byKey[key] = len(targets)
		targets = append(targets, brewAPITarget{kind: kind, name: name, rawURL: rawURL, indices: []int{i}})
	}
	if len(targets) == 0 {
		return out, nil
	}
	if client == nil {
		client = defaultBrewHTTPClient
	}

	results := make([]brewAPIResult, len(targets))
	jobs := make(chan int)
	workers := min(brewAPIConcurrency, len(targets))
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for idx := range jobs {
				if ctx.Err() != nil {
					results[idx] = brewAPIResult{err: ctx.Err()}
					continue
				}
				t := targets[idx]
				if t.rawURL != "" {
					results[idx] = fetchBrewTapPackage(ctx, client, t.kind, t.name, t.rawURL)
				} else {
					results[idx] = fetchBrewAPIPackage(ctx, client, t.kind, t.name)
				}
			}
		})
	}
	func() {
		defer close(jobs)
		for i := range targets {
			select {
			case <-ctx.Done():
				return
			case jobs <- i:
			}
		}
	}()
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var succeeded, failed int
	var firstErr error
	for i, target := range targets {
		res := results[i]
		if res.err != nil {
			failed++
			if firstErr == nil {
				firstErr = res.err
			}
			continue
		}
		succeeded++
		if res.notFound {
			continue
		}
		applyBrewAPIResult(out, target, res)
	}
	if failed > 0 && succeeded == 0 {
		return nil, firstErr
	}
	return out, firstErr
}

func brewAPIQueryTarget(p inventory.SystemPackage) (kind, name string, ok bool) {
	name = strings.TrimSpace(p.Name)
	if name == "" || strings.Contains(name, "/") {
		return "", "", false
	}
	switch p.Kind {
	case "cask":
		if p.Tap != "" && p.Tap != "homebrew/cask" {
			return "", "", false
		}
		return "cask", name, true
	case "formula", "":
		if p.Tap != "" && p.Tap != "homebrew/core" {
			return "", "", false
		}
		return "formula", name, true
	default:
		return "", "", false
	}
}

func fetchBrewAPIPackage(ctx context.Context, client *http.Client, kind, name string) brewAPIResult {
	endpoint := brewAPIBaseURL + "/" + kind + "/" + url.PathEscape(name) + ".json"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return brewAPIResult{err: fmt.Errorf("brew api %s/%s: %w", kind, name, err)}
	}
	req.Header.Set("User-Agent", "Hearth")
	resp, err := client.Do(req)
	if err != nil {
		return brewAPIResult{err: fmt.Errorf("brew api %s/%s: %w", kind, name, err)}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return brewAPIResult{notFound: true}
	}
	if resp.StatusCode != http.StatusOK {
		return brewAPIResult{err: fmt.Errorf("brew api %s/%s: %s", kind, name, resp.Status)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, brewAPIMaxBody+1))
	if err != nil {
		return brewAPIResult{err: fmt.Errorf("brew api %s/%s: %w", kind, name, err)}
	}
	if len(body) > brewAPIMaxBody {
		return brewAPIResult{err: fmt.Errorf("brew api %s/%s: response too large", kind, name)}
	}
	if kind == "cask" {
		var doc struct {
			Version  string `json:"version"`
			Disabled bool   `json:"disabled"`
		}
		if err := json.Unmarshal(body, &doc); err != nil {
			return brewAPIResult{err: fmt.Errorf("brew api cask/%s: %w", name, err)}
		}
		return brewAPIResult{version: strings.TrimSpace(doc.Version), disabled: doc.Disabled}
	}
	var doc struct {
		Versions struct {
			Stable string `json:"stable"`
		} `json:"versions"`
		Revision int  `json:"revision"`
		Disabled bool `json:"disabled"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return brewAPIResult{err: fmt.Errorf("brew api formula/%s: %w", name, err)}
	}
	ver := strings.TrimSpace(doc.Versions.Stable)
	if ver != "" && doc.Revision > 0 {
		ver = fmt.Sprintf("%s_%d", ver, doc.Revision)
	}
	return brewAPIResult{version: ver, disabled: doc.Disabled}
}

func applyBrewAPIResult(out []inventory.SystemPackage, target brewAPITarget, res brewAPIResult) {
	if target.kind == "cask" {
		for _, idx := range target.indices {
			out[idx].Available = ""
			if !res.disabled && brewCaskUpdateAvailable(out[idx].Version, res.version) {
				out[idx].Available = res.version
			}
		}
		return
	}
	if res.disabled || res.version == "" {
		for _, idx := range target.indices {
			out[idx].Available = ""
		}
		return
	}
	// Preserve which keg local brew outdated attached to (linked keg) when
	// multiple Cellar kegs exist; otherwise target the highest/last keg.
	targetIdx := -1
	bestIdx := -1
	hasComparable := false
	for _, idx := range target.indices {
		p := out[idx]
		if targetIdx < 0 && p.Available != "" {
			targetIdx = idx
		}
		if isBrewHEAD(p.Version) {
			continue
		}
		c, ok := compareBrewFormulaVersion(p.Version, res.version)
		if !ok {
			continue
		}
		hasComparable = true
		if c >= 0 {
			// An installed keg is already at or newer than the API version.
			for _, j := range target.indices {
				out[j].Available = ""
			}
			return
		}
		if bestIdx < 0 {
			bestIdx = idx
		} else if bc, bok := compareBrewFormulaVersion(out[bestIdx].Version, p.Version); bok && bc <= 0 {
			bestIdx = idx
		}
	}
	for _, idx := range target.indices {
		out[idx].Available = ""
	}
	if !hasComparable {
		return
	}
	if targetIdx < 0 {
		targetIdx = bestIdx
	}
	if targetIdx < 0 {
		targetIdx = target.indices[len(target.indices)-1]
	}
	out[targetIdx].Available = res.version
}

func isBrewHEAD(v string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(v)), "HEAD")
}

// compareBrewFormulaVersion compares two Homebrew formula versions including
// their optional "_revision" suffix (as "24.23.0_1" vs "24.24.0").
func compareBrewFormulaVersion(installed, candidate string) (int, bool) {
	installed = strings.TrimSpace(installed)
	candidate = strings.TrimSpace(candidate)
	if installed == "" || candidate == "" || isBrewHEAD(installed) || isBrewHEAD(candidate) {
		return 0, false
	}
	if installed == candidate {
		return 0, true
	}
	baseA, revA := splitBrewRevision(installed)
	baseB, revB := splitBrewRevision(candidate)
	if c, ok := compareDotVersion(baseA, baseB); ok {
		if c != 0 {
			return c, true
		}
		return cmp.Compare(revA, revB), true
	}
	if c, ok := compareBrewVersionParts(baseA, baseB); ok {
		if c != 0 {
			return c, true
		}
		return cmp.Compare(revA, revB), true
	}
	return 0, false
}

func splitBrewRevision(v string) (base string, rev int) {
	idx := strings.LastIndexByte(v, '_')
	if idx <= 0 || idx == len(v)-1 {
		return v, 0
	}
	suffix := v[idx+1:]
	n, err := strconv.Atoi(suffix)
	if err != nil || n < 0 {
		return v, 0
	}
	return v[:idx], n
}

// brewCaskUpdateAvailable reports whether candidate is newer than installed for
// a Homebrew cask, accounting for self-updated apps (where bundle_short_version
// omits Homebrew's ",build" suffix), build-number bumps, "latest" casks, and
// non-numeric version schemes (such as Warp's dated stable strings).
func brewCaskUpdateAvailable(installed, candidate string) bool {
	installed = strings.TrimSpace(installed)
	candidate = strings.TrimSpace(candidate)
	if installed == "" || candidate == "" ||
		strings.EqualFold(installed, "latest") || strings.EqualFold(candidate, "latest") ||
		isBrewHEAD(installed) || isBrewHEAD(candidate) {
		return false
	}
	if installed == candidate {
		return false
	}
	if c, ok := compareDotVersion(installed, candidate); ok {
		if c != 0 {
			return c < 0
		}
		_, buildA, hasBuildA := strings.Cut(installed, ",")
		_, buildB, hasBuildB := strings.Cut(candidate, ",")
		if !hasBuildA || !hasBuildB {
			return false
		}
		if bc, bok := compareDotVersion(buildA, buildB); bok {
			return bc < 0
		}
		return false
	}
	if c, ok := compareBrewVersionParts(installed, candidate); ok {
		return c < 0
	}
	return false
}

type brewVersionToken struct {
	numeric bool
	num     uint64
	text    string
}

func tokenizeBrewVersion(s string) []brewVersionToken {
	s = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "v"), "V")
	var tokens []brewVersionToken
	for i := 0; i < len(s); {
		ch := s[i]
		if ch == '.' || ch == '-' || ch == '_' || ch == '+' || ch == ',' {
			i++
			continue
		}
		if ch >= '0' && ch <= '9' {
			start := i
			for i < len(s) && s[i] >= '0' && s[i] <= '9' {
				i++
			}
			n, err := strconv.ParseUint(s[start:i], 10, 64)
			if err != nil {
				tokens = append(tokens, brewVersionToken{text: s[start:i]})
			} else {
				tokens = append(tokens, brewVersionToken{numeric: true, num: n})
			}
			continue
		}
		start := i
		for i < len(s) && (s[i] < '0' || s[i] > '9') && s[i] != '.' && s[i] != '-' && s[i] != '_' && s[i] != '+' && s[i] != ',' {
			i++
		}
		tokens = append(tokens, brewVersionToken{text: strings.ToLower(s[start:i])})
	}
	return tokens
}

func compareBrewVersionParts(a, b string) (int, bool) {
	ta := tokenizeBrewVersion(a)
	tb := tokenizeBrewVersion(b)
	if len(ta) == 0 || len(tb) == 0 {
		return 0, false
	}
	n := min(len(ta), len(tb))
	for i := range n {
		xa, xb := ta[i], tb[i]
		switch {
		case xa.numeric && xb.numeric:
			if c := cmp.Compare(xa.num, xb.num); c != 0 {
				return c, true
			}
		case !xa.numeric && !xb.numeric:
			if c := strings.Compare(xa.text, xb.text); c != 0 {
				return c, true
			}
		default:
			return 0, false
		}
	}
	if len(ta) == len(tb) {
		return 0, true
	}
	// Extra numeric segments (e.g. 1.2.3.1 vs 1.2.3) are ordered numerically;
	// extra text suffixes (e.g. -rc1) are left incomparable to avoid false upgrades.
	extra := ta[n:]
	if len(tb) > len(ta) {
		extra = tb[n:]
	}
	if !extra[0].numeric {
		return 0, false
	}
	return cmp.Compare(len(ta), len(tb)), true
}
