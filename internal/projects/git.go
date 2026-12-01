package projects

import (
	"bufio"
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// GitInfo is the read-only Git repository summary for a project directory.
type GitInfo struct {
	Branch       string
	Upstream     string
	Ahead        int
	Behind       int
	Detached     bool
	Dirty        bool
	Modified     int
	Remote       string
	RemoteURL    string
	LastCommit   string
	LastCommitAt time.Time
}

// GitBranch is one local or remote-tracking branch reported by ListGitBranches.
type GitBranch struct {
	Name     string
	Current  bool
	Remote   bool
	Upstream string
	Ahead    int
	Behind   int
	CommitAt time.Time
	Subject  string
}

// GitBranchList is the read-only branch listing for a Git repository.
type GitBranchList struct {
	Current       string
	Detached      bool
	Dirty         bool
	Modified      int
	DefaultBranch string
	DefaultBehind int
	Local         []GitBranch
	Remote        []GitBranch
}

const gitReadTimeout = 1500 * time.Millisecond

// readGitInfo reads basic repository metadata for dir without mutating the
// repository or touching Git index locks.
func readGitInfo(dir string, env sysenv.Env) *GitInfo {
	gitDir, commonDir, ok := findGitDirs(dir)
	if !ok {
		return nil
	}
	info := &GitInfo{}
	info.Branch, info.Detached = readGitHead(gitDir)
	if raw := readGitOriginURL(commonDir); raw != "" {
		info.Remote, info.RemoteURL = parseGitRemote(raw)
	}
	if len(env) > 0 {
		if bin := findRealGit(env); bin != "" {
			enrichGitWithCLI(context.Background(), run.Exec{}, bin, dir, env, info)
		}
	}
	if info.Branch == "" && info.Remote == "" && info.LastCommit == "" && !info.Dirty {
		return nil
	}
	return info
}

// GitBinary returns the first non-stub git executable on env's PATH, or "".
func GitBinary(env sysenv.Env) string {
	return findRealGit(env)
}

func findRealGit(env sysenv.Env) string {
	for _, p := range sysenv.LookPathAll("git", env) {
		if !isGitStub(p) {
			return p
		}
	}
	return ""
}

func enrichGitWithCLI(ctx context.Context, r run.Runner, bin, dir string, env sysenv.Env, info *GitInfo) {
	gitEnv := append(append([]string(nil), env...), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	if res, err := r.Run(ctx, run.Cmd{
		Args:    []string{bin, "--no-optional-locks", "-C", dir, "status", "--porcelain=v1", "-b"},
		Env:     gitEnv,
		Timeout: gitReadTimeout,
	}); err == nil && res.ExitCode == 0 {
		parseGitStatus(string(res.Stdout), info)
	}
	if res, err := r.Run(ctx, run.Cmd{
		Args:    []string{bin, "--no-optional-locks", "-C", dir, "log", "-1", "--format=%ct%x00%s"},
		Env:     gitEnv,
		Timeout: gitReadTimeout,
	}); err == nil && res.ExitCode == 0 {
		parseGitLastCommit(string(res.Stdout), info)
	}
}

func parseGitStatus(out string, info *GitInfo) {
	modified := 0
	info.Ahead, info.Behind, info.Upstream = 0, 0, ""
	for i, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if line == "" {
			continue
		}
		if i == 0 && strings.HasPrefix(line, "## ") {
			header := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			switch {
			case strings.HasPrefix(header, "HEAD (no branch)"):
				info.Detached = true
			case strings.HasPrefix(header, "No commits yet on "):
				info.Branch = strings.TrimSpace(strings.TrimPrefix(header, "No commits yet on "))
				info.Detached = false
			case strings.HasPrefix(header, "Initial commit on "):
				info.Branch = strings.TrimSpace(strings.TrimPrefix(header, "Initial commit on "))
				info.Detached = false
			default:
				branch, rest, hasUp := strings.Cut(header, "...")
				if branch != "" {
					info.Branch = branch
					info.Detached = false
				}
				if hasUp {
					upstream, track, hasTrack := strings.Cut(rest, " [")
					info.Upstream = strings.TrimSpace(upstream)
					if hasTrack {
						parseGitAheadBehind(strings.TrimSuffix(track, "]"), &info.Ahead, &info.Behind)
					}
				}
			}
			continue
		}
		modified++
	}
	info.Modified = modified
	info.Dirty = modified > 0
}

func parseGitAheadBehind(track string, ahead, behind *int) {
	for part := range strings.SplitSeq(track, ",") {
		part = strings.TrimSpace(part)
		if v, ok := strings.CutPrefix(part, "ahead "); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				*ahead = n
			}
		} else if v, ok := strings.CutPrefix(part, "behind "); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				*behind = n
			}
		}
	}
}

func parseGitLastCommit(out string, info *GitInfo) {
	line := strings.TrimRight(out, "\r\n")
	ts, subject, ok := strings.Cut(line, "\x00")
	if !ok {
		return
	}
	if sec, err := strconv.ParseInt(strings.TrimSpace(ts), 10, 64); err == nil && sec > 0 {
		info.LastCommitAt = time.Unix(sec, 0)
	}
	info.LastCommit = strings.TrimSpace(subject)
}

// findGitDirs locates the .git directory and common directory (for worktrees)
// starting at dir and walking up to 4 parent directories.
func findGitDirs(dir string) (gitDir, commonDir string, ok bool) {
	cur := filepath.Clean(dir)
	for range 5 {
		dot := filepath.Join(cur, ".git")
		st, err := os.Stat(dot)
		if err == nil {
			if st.IsDir() {
				return dot, dot, true
			}
			data, rerr := os.ReadFile(dot)
			if rerr != nil {
				return "", "", false
			}
			line := strings.TrimSpace(string(data))
			rest, has := strings.CutPrefix(line, "gitdir:")
			if !has {
				return "", "", false
			}
			target := strings.TrimSpace(rest)
			if !filepath.IsAbs(target) {
				target = filepath.Join(cur, target)
			}
			target = filepath.Clean(target)
			common := target
			if cdata, cerr := os.ReadFile(filepath.Join(target, "commondir")); cerr == nil {
				c := strings.TrimSpace(string(cdata))
				if c != "" {
					if !filepath.IsAbs(c) {
						c = filepath.Join(target, c)
					}
					common = filepath.Clean(c)
				}
			}
			return target, common, true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return "", "", false
}

func readGitHead(gitDir string) (branch string, detached bool) {
	data, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return "", false
	}
	line := strings.TrimSpace(string(data))
	if ref, ok := strings.CutPrefix(line, "ref:"); ok {
		ref = strings.TrimSpace(ref)
		ref = strings.TrimPrefix(ref, "refs/heads/")
		return ref, false
	}
	if len(line) >= 7 {
		return line[:7], true
	}
	return line, line != ""
}

func readGitOriginURL(commonDir string) string {
	f, err := os.Open(filepath.Join(commonDir, "config"))
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	inOrigin := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section := strings.TrimSpace(line[1 : len(line)-1])
			inOrigin = strings.EqualFold(section, `remote "origin"`)
			continue
		}
		if !inOrigin {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && strings.EqualFold(strings.TrimSpace(k), "url") {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// parseGitRemote extracts a credential-free display label and safe browser URL
// (https or http) from a Git remote URL.
func parseGitRemote(raw string) (display, browserURL string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	// SCP-like syntax: git@github.com:org/repo.git
	if !strings.Contains(raw, "://") {
		if at := strings.IndexByte(raw, '@'); at >= 0 {
			rest := raw[at+1:]
			host, path, ok := strings.Cut(rest, ":")
			if ok && host != "" && path != "" && !strings.ContainsAny(host, "/ \t") {
				path = strings.TrimPrefix(strings.TrimSuffix(path, ".git"), "/")
				if path == "" {
					return "", ""
				}
				return host + "/" + path, "https://" + host + "/" + path
			}
		}
		return "", ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", ""
	}
	scheme := strings.ToLower(u.Scheme)
	host := u.Host
	if scheme == "ssh" || scheme == "git" || scheme == "git+ssh" {
		host = u.Hostname()
		scheme = "https"
	}
	if scheme != "https" && scheme != "http" {
		return "", ""
	}
	path := strings.TrimPrefix(strings.TrimSuffix(u.Path, ".git"), "/")
	if path == "" || host == "" {
		return "", ""
	}
	return host + "/" + path, scheme + "://" + host + "/" + path
}

// ListGitBranches returns the read-only local and origin remote branches of dir
// without touching Git index locks or prompting for credentials.
func ListGitBranches(ctx context.Context, r run.Runner, env sysenv.Env, dir string) (GitBranchList, error) {
	var out GitBranchList
	bin := findRealGit(env)
	if bin == "" {
		return out, os.ErrNotExist
	}
	gitEnv := append(append([]string(nil), env...), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")

	// 1. Current branch & dirty state.
	var statusInfo GitInfo
	if res, err := r.Run(ctx, run.Cmd{
		Args:    []string{bin, "--no-optional-locks", "-C", dir, "status", "--porcelain=v1", "-b"},
		Env:     gitEnv,
		Timeout: 3 * time.Second,
	}); err == nil && res.ExitCode == 0 {
		parseGitStatus(string(res.Stdout), &statusInfo)
		out.Current = statusInfo.Branch
		out.Detached = statusInfo.Detached
		out.Dirty = statusInfo.Dirty
		out.Modified = statusInfo.Modified
	}

	// 2. Local branches sorted by most recent commit.
	const sep = "\x1f"
	if res, err := r.Run(ctx, run.Cmd{
		Args: []string{
			bin, "--no-optional-locks", "-C", dir, "for-each-ref",
			"--sort=-committerdate",
			"--format=%(HEAD)" + sep + "%(refname:short)" + sep + "%(upstream:short)" + sep + "%(upstream:track)" + sep + "%(committerdate:unix)" + sep + "%(subject)",
			"refs/heads",
		},
		Env:     gitEnv,
		Timeout: 3 * time.Second,
	}); err == nil && res.ExitCode == 0 {
		out.Local = parseForEachRef(string(res.Stdout), false)
	}

	// 3. Remote-tracking branches under origin (skipping origin/HEAD and branches already local).
	localNames := make(map[string]bool, len(out.Local))
	for _, b := range out.Local {
		localNames[b.Name] = true
	}
	if res, err := r.Run(ctx, run.Cmd{
		Args: []string{
			bin, "--no-optional-locks", "-C", dir, "for-each-ref",
			"--sort=-committerdate",
			"--format=" + sep + "%(refname:short)" + sep + sep + sep + "%(committerdate:unix)" + sep + "%(subject)",
			"refs/remotes/origin",
		},
		Env:     gitEnv,
		Timeout: 3 * time.Second,
	}); err == nil && res.ExitCode == 0 {
		for _, b := range parseForEachRef(string(res.Stdout), true) {
			if b.Name == "origin/HEAD" || b.Name == "origin" {
				continue
			}
			short := strings.TrimPrefix(b.Name, "origin/")
			if short == "" || short == "HEAD" || localNames[short] {
				continue
			}
			b.Name = short
			b.Upstream = "origin/" + short
			out.Remote = append(out.Remote, b)
		}
	}

	// 4. Detect default branch (origin/HEAD -> master -> main) and its behind count.
	if res, err := r.Run(ctx, run.Cmd{
		Args:    []string{bin, "--no-optional-locks", "-C", dir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"},
		Env:     gitEnv,
		Timeout: 2 * time.Second,
	}); err == nil && res.ExitCode == 0 {
		if ref := strings.TrimSpace(string(res.Stdout)); ref != "" {
			out.DefaultBranch = strings.TrimPrefix(ref, "origin/")
		}
	}
	if out.DefaultBranch == "" {
		for _, cand := range []string{"main", "master"} {
			if localNames[cand] {
				out.DefaultBranch = cand
				break
			}
		}
	}
	if out.DefaultBranch != "" {
		for _, b := range out.Local {
			if b.Name == out.DefaultBranch {
				out.DefaultBehind = b.Behind
				break
			}
		}
	}
	return out, nil
}

func parseForEachRef(raw string, remote bool) []GitBranch {
	var out []GitBranch
	for line := range strings.SplitSeq(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\x1f")
		if len(parts) < 6 {
			continue
		}
		name := strings.TrimSpace(parts[1])
		if name == "" {
			continue
		}
		b := GitBranch{
			Name:     name,
			Current:  strings.TrimSpace(parts[0]) == "*",
			Remote:   remote,
			Upstream: strings.TrimSpace(parts[2]),
			Subject:  strings.TrimSpace(parts[5]),
		}
		if track := strings.TrimSpace(parts[3]); track != "" {
			track = strings.TrimPrefix(strings.TrimSuffix(track, "]"), "[")
			parseGitAheadBehind(track, &b.Ahead, &b.Behind)
		}
		if sec, err := strconv.ParseInt(strings.TrimSpace(parts[4]), 10, 64); err == nil && sec > 0 {
			b.CommitAt = time.Unix(sec, 0)
		}
		out = append(out, b)
	}
	return out
}
