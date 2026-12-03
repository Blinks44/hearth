// Package watch follows the files that change what Hearth shows: the
// project files, which it reads again, and the shells' startup files,
// after which the computer is scanned again. It also follows the
// containers of the Docker engine a scan found answering.
package watch

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// Watcher is a running watch of a file or folder, as mygo.FileWatcher.
type Watcher interface {
	Next(ctx context.Context) ([]mygo.FileEvent, error)
	Close() error
}

// Service keeps the watches. Its methods are safe from any goroutine; the
// callbacks run on the watches' goroutines.
type Service struct {
	// Start starts watching the file or folder at path; main passes
	// mygo.WatchFiles, with a debounce.
	Start func(ctx context.Context, path string) (Watcher, error)
	// Project is given a project read again after its files changed.
	Project func(p projects.Project)
	// Shell is called after a shell startup file changed.
	Shell func()
	// KubeConfig is called after a kubeconfig file changed; falls back to
	// Shell when nil.
	KubeConfig func()
	// Lines runs docker events; main passes run.Lines.
	Lines func(ctx context.Context, c run.Cmd, line func(string)) error
	// Containers is called a moment after the Docker engine's containers
	// changed, or after it stopped or started answering.
	Containers func()
	// Err is told of a watch that could not start or stopped; nil drops
	// it.
	Err func(err error)
	// Env returns the terminal environment used when re-reading projects.
	Env func() sysenv.Env

	mu              sync.Mutex
	closed          bool
	watches         map[string]context.CancelFunc // by kind and path
	startupPaths    []string
	startupTargets  map[string][]string // watched dir -> full startup file paths
	kubePaths       []string
	kubeTargets     map[string][]string // watched dir -> full kubeconfig file paths
	dockerAvailable atomic.Bool
	wg              sync.WaitGroup
}

// Projects watches the project folders dirs, not the folders in them, and
// stops watching the projects not among them.
func (s *Service) Projects(dirs []string) {
	s.set("project:", dirs, func(ctx context.Context, dir string) {
		s.run(ctx, dir, func(events []mygo.FileEvent) {
			if touches(events) {
				var env sysenv.Env
				if s.Env != nil {
					env = slices.Clone(s.Env())
				}
				s.Project(projects.ReadWithEnv(dir, env))
			}
		})
	})
}

// StartupFiles watches the shells' startup files at paths, and stops
// watching the others. Watching their directory also catches files created
// after Hearth starts and files replaced by an editor's atomic save.
// Paths sharing the same existing parent directory share a single watcher.
func (s *Service) StartupFiles(paths []string) {
	s.setFileGroup("shell:", paths, &s.startupPaths, &s.startupTargets, func() {
		if s.Shell != nil {
			s.Shell()
		}
	})
}

// KubeConfigFiles watches kubeconfig files at paths and notifies KubeConfig
// (or Shell when KubeConfig is nil) without triggering a full system scan.
func (s *Service) KubeConfigFiles(paths []string) {
	s.setFileGroup("kube:", paths, &s.kubePaths, &s.kubeTargets, func() {
		if s.KubeConfig != nil {
			s.KubeConfig()
		} else if s.Shell != nil {
			s.Shell()
		}
	})
}

func (s *Service) setFileGroup(prefix string, paths []string, stored *[]string, targetsMap *map[string][]string, onMatch func()) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	*stored = slices.Clone(paths)
	s.mu.Unlock()
	s.syncFileGroup(prefix, stored, targetsMap, onMatch)
}

func (s *Service) syncFileGroup(prefix string, stored *[]string, targetsMap *map[string][]string, onMatch func()) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	paths := slices.Clone(*stored)
	s.mu.Unlock()

	targets := make(map[string][]string)
	for _, p := range paths {
		dir := existingWatchDir(p)
		if dir == "" {
			continue
		}
		if !slices.Contains(targets[dir], p) {
			targets[dir] = append(targets[dir], p)
		}
	}
	dirs := make([]string, 0, len(targets))
	for dir := range targets {
		dirs = append(dirs, dir)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !slices.Equal(*stored, paths) {
		return
	}
	*targetsMap = targets
	s.setLocked(prefix, dirs, func(ctx context.Context, dir string) {
		s.watchFileGroupDir(ctx, prefix, dir, stored, targetsMap, onMatch)
	})
}

func (s *Service) watchFileGroupDir(ctx context.Context, prefix, dir string, stored *[]string, targetsMap *map[string][]string, onMatch func()) {
	s.run(ctx, dir, func(events []mygo.FileEvent) {
		s.mu.Lock()
		targets := slices.Clone((*targetsMap)[dir])
		s.mu.Unlock()

		matched := false
		resync := false
		for _, p := range targets {
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				s.report(err)
				continue
			}
			rel = filepath.ToSlash(rel)
			for _, e := range events {
				if matchesStartupRel(e.Path, rel) || matchesStartupRel(e.OldPath, rel) {
					matched = true
					// A missing parent may now exist: follow the closer directory.
					if dir != filepath.Dir(p) && existingWatchDir(p) != dir {
						resync = true
					}
					break
				}
			}
		}
		if matched && ctx.Err() == nil {
			onMatch()
		}
		if resync {
			s.syncFileGroup(prefix, stored, targetsMap, onMatch)
		}
	})
}

func existingWatchDir(p string) string {
	dir := filepath.Dir(p)
	for {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func matchesStartupRel(eventPath, rel string) bool {
	return eventPath == "." || eventPath == rel || eventPath != "" && strings.HasPrefix(rel, eventPath+"/")
}

// How long docker events stays quiet before Containers is called, so that
// compose up starting several containers refreshes once; how long a live
// stream must stay open to consider a previously unavailable engine recovered;
// and the reconnect backoff bounds.
var (
	dockerSettle  = 300 * time.Millisecond
	dockerUpGrace = time.Second
	dockerRetry   = 5 * time.Second
	dockerMaxWait = 30 * time.Second
)

// Docker follows the selected local Docker engine by docker events in the
// terminal's environment env; with no local (and permitted) engine it stops
// following. When the engine is unavailable, the watcher stays alive with
// bounded backoff (up to 30s) and triggers Containers only on real state
// transitions (engine goes down or comes back up) or container events.
func (s *Service) Docker(snap *inventory.Snapshot, env sysenv.Env) {
	var keys []string
	exe, endpoint, available := dockerEngine(snap)
	s.dockerAvailable.Store(available)
	if exe != "" {
		keys = []string{exe + "\n" + endpoint}
	}
	s.set("docker:", keys, func(ctx context.Context, key string) {
		exe, endpoint, _ := strings.Cut(key, "\n")
		cmd := run.Cmd{Args: []string{exe, "--host", endpoint, "events", "--format", "{{.Action}}",
			"--filter", "type=container", "--filter", "event=create", "--filter", "event=start", "--filter", "event=die",
			"--filter", "event=destroy", "--filter", "event=pause", "--filter", "event=unpause", "--filter", "event=rename"},
			Env: append(slices.Clone(env), "DOCKER_CONTEXT=")}
		retry := dockerRetry
		for {
			start := time.Now()
			events := make(chan struct{}, 1)
			stopTimers := make(chan struct{})
			timersDone := make(chan struct{})
			needUpGrace := !s.dockerAvailable.Load()
			go func() {
				defer close(timersDone)
				var upTimer *time.Timer
				var upCh <-chan time.Time
				if needUpGrace {
					upTimer = time.NewTimer(dockerUpGrace)
					defer upTimer.Stop()
					upCh = upTimer.C
				}
				var settleTimer *time.Timer
				var settleCh <-chan time.Time
				defer func() {
					if settleTimer != nil {
						settleTimer.Stop()
					}
				}()
				for {
					select {
					case <-ctx.Done():
						return
					case <-stopTimers:
						return
					case <-upCh:
						upCh = nil
						if ctx.Err() == nil && s.dockerAvailable.CompareAndSwap(false, true) {
							s.Containers()
						}
					case <-events:
						if upTimer != nil {
							upTimer.Stop()
							upCh = nil
						}
						if settleTimer == nil {
							settleTimer = time.NewTimer(dockerSettle)
							settleCh = settleTimer.C
						} else {
							if !settleTimer.Stop() {
								select {
								case <-settleTimer.C:
								default:
								}
							}
							settleTimer.Reset(dockerSettle)
						}
					case <-settleCh:
						settleCh = nil
						if ctx.Err() == nil {
							s.Containers()
						}
					}
				}
			}()
			err := s.Lines(ctx, cmd, func(string) {
				s.dockerAvailable.Store(true)
				select {
				case events <- struct{}{}:
				default:
				}
			})
			close(stopTimers)
			<-timersDone
			if ctx.Err() != nil {
				return
			}
			wasUp := s.dockerAvailable.Swap(false)
			if wasUp {
				if err != nil {
					s.report(err)
				}
				s.Containers()
				retry = dockerRetry
			} else if time.Since(start) > retry {
				retry = dockerRetry
			} else {
				retry = min(2*retry, dockerMaxWait)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(retry):
			}
		}
	})
}

// dockerEngine returns the Docker CLI, endpoint, and current availability of
// the selected local engine (skipping remote or permission-denied contexts).
func dockerEngine(snap *inventory.Snapshot) (exe, endpoint string, available bool) {
	if snap == nil {
		return "", "", false
	}
	st, ok := snap.Tool("docker")
	if !ok || st.Docker == nil {
		return "", "", false
	}
	active := inventory.TerminalCopy(st.Installations)
	if active < 0 {
		return "", "", false
	}
	for _, c := range st.Docker.Contexts {
		if c.Name == st.Docker.Selected && c.Local && !c.Denied && c.Endpoint != "" {
			return st.Installations[active].Path, c.Endpoint, c.Status == "available"
		}
	}
	return "", "", false
}

// Close stops every watch and waits for them.
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	for _, cancel := range s.watches {
		cancel()
	}
	s.watches = nil
	s.startupPaths = nil
	s.startupTargets = nil
	s.kubePaths = nil
	s.kubeTargets = nil
	s.mu.Unlock()
	s.wg.Wait()
}

// set makes the watches of a kind, by its key prefix, the ones of paths:
// it starts the new ones with start and stops the rest.
func (s *Service) set(kind string, paths []string, start func(ctx context.Context, path string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.setLocked(kind, paths, start)
}

func (s *Service) setLocked(kind string, paths []string, start func(ctx context.Context, path string)) {
	if s.watches == nil {
		s.watches = map[string]context.CancelFunc{}
	}
	for key, cancel := range s.watches {
		if p, ok := strings.CutPrefix(key, kind); ok && !slices.Contains(paths, p) {
			cancel()
			delete(s.watches, key)
		}
	}
	for _, p := range paths {
		if _, ok := s.watches[kind+p]; ok {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		s.watches[kind+p] = cancel
		s.wg.Go(func() { start(ctx, p) })
	}
}

// run watches p until ctx ends or the watch does, giving changed every
// batch of changes.
func (s *Service) run(ctx context.Context, p string, changed func([]mygo.FileEvent)) {
	w, err := s.Start(ctx, p)
	if err != nil {
		s.report(err)
		return
	}
	defer func() { _ = w.Close() }() // ctx has ended, or the watch did
	for {
		events, err := w.Next(ctx)
		if len(events) > 0 && ctx.Err() == nil {
			changed(events)
		}
		if err != nil {
			if ctx.Err() == nil {
				s.report(err)
			}
			return
		}
	}
}

func (s *Service) report(err error) {
	if s.Err != nil {
		s.Err(err)
	}
}

// touches reports that events of a project folder, watched without the
// folders in it, change what projects.Read reads: one of its files, by
// name or by the name it was renamed from, or the folder itself.
func touches(events []mygo.FileEvent) bool {
	names := append(projects.Names(), ".")
	for _, e := range events {
		if slices.Contains(names, e.Path) || slices.Contains(names, e.OldPath) {
			return true
		}
	}
	return false
}
