package main

import (
	"context"
	"time"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/disk"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/termbuf"
	"github.com/Blinks44/hearth/locales"
)

func (h *appHost) wireDocker() {
	a := h.app

	a.WatchDocker = func(t docker.Target, overview bool, got func(docker.Engine, error)) func() {
		env := h.scanner.Terminal()
		ctx, cancel := context.WithCancel(h.dockerCtx)
		h.dockerWG.Go(func() {
			docker.Watch(ctx, run.Exec{}, env, t, overview, func(e docker.Engine, err error) {
				h.updateDocker(func() { got(e, err) })
			})
		})
		return cancel
	}

	a.WatchDockerContainers = func(t docker.Target, got func([]docker.Container, error, error)) func() {
		env := h.scanner.Terminal()
		ctx, cancel := context.WithCancel(h.dockerCtx)
		h.dockerWG.Go(func() {
			docker.WatchContainers(ctx, run.Exec{}, env, t, func(items []docker.Container, err, statsErr error) {
				h.updateDocker(func() { got(items, err, statsErr) })
			})
		})
		return cancel
	}

	a.WatchDockerResources = func(t docker.Target, kind docker.ResourceKind, got func([]docker.Resource, error, error)) func() {
		env := h.scanner.Terminal()
		ctx, cancel := context.WithCancel(h.dockerCtx)
		h.dockerWG.Go(func() {
			docker.WatchResources(ctx, run.Exec{}, env, t, kind, func(items []docker.Resource, err, sizeErr error) {
				h.updateDocker(func() { got(items, err, sizeErr) })
			})
		})
		return cancel
	}

	a.WatchDockerImages = func(t docker.Target, got func([]docker.Image, error)) func() {
		env := h.scanner.Terminal()
		ctx, cancel := context.WithCancel(h.dockerCtx)
		h.dockerWG.Go(func() {
			docker.WatchImages(ctx, run.Exec{}, env, t, func(items []docker.Image, err error) {
				h.updateDocker(func() { got(items, err) })
			})
		})
		return cancel
	}

	a.SearchDockerHub = func(query string, done func([]docker.HubSearchResult, error)) func() {
		ctx, cancel := context.WithTimeout(h.dockerCtx, 15*time.Second)
		h.dockerWG.Go(func() {
			defer cancel()
			timer := time.NewTimer(220 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			results, err := docker.SearchHub(ctx, nil, query, 20)
			if ctx.Err() != nil {
				return
			}
			h.updateDocker(func() {
				if ctx.Err() == nil {
					done(results, err)
				}
			})
		})
		return cancel
	}

	a.LoadDockerHubTags = func(repo string, done func([]docker.HubTag, error)) func() {
		ctx, cancel := context.WithTimeout(h.dockerCtx, 15*time.Second)
		h.dockerWG.Go(func() {
			defer cancel()
			tags, err := docker.ListHubTags(ctx, nil, repo, 30)
			if ctx.Err() != nil {
				return
			}
			h.updateDocker(func() {
				if ctx.Err() == nil {
					done(tags, err)
				}
			})
		})
		return cancel
	}

	a.ReadDockerDetail = func(t docker.Target, id string, done func(docker.ContainerDetail, error)) func() {
		env := h.scanner.Terminal()
		ctx, cancel := context.WithCancel(h.dockerCtx)
		h.dockerWG.Go(func() {
			d, err := docker.ReadContainerDetail(ctx, run.Exec{}, env, t, id)
			h.updateDocker(func() {
				if ctx.Err() == nil {
					done(d, err)
				}
			})
		})
		return cancel
	}

	a.ReadDockerEnv = func(t docker.Target, id, key string, done func([]byte, error)) func() {
		env := h.scanner.Terminal()
		ctx, cancel := context.WithCancel(h.dockerCtx)
		h.dockerWG.Go(func() {
			value, err := docker.ReadContainerEnv(ctx, run.Exec{}, env, t, id, key)
			if ctx.Err() != nil {
				clear(value)
				return
			}
			h.updateDocker(func() {
				if ctx.Err() != nil {
					clear(value)
					return
				}
				done(value, err)
			})
		})
		return cancel
	}

	a.StreamDockerLogs = func(l docker.Logs, got func([]containerlog.LogLine), done func(error)) func() {
		env := h.scanner.Terminal()
		ctx, cancel := context.WithCancel(h.dockerCtx)
		h.dockerWG.Go(func() {
			err := l.Stream(ctx, run.CombinedLines, env, func(batch []containerlog.LogLine) {
				if ctx.Err() == nil {
					h.updateDocker(func() {
						if ctx.Err() == nil {
							got(batch)
						}
					})
				}
			})
			if ctx.Err() == nil {
				h.updateDocker(func() {
					if ctx.Err() == nil {
						done(err)
					}
				})
			}
		})
		return cancel
	}

	a.OpenDockerShell = func(t docker.Target, id string, done func(error)) {
		env, terminal, hint := h.scanner.Terminal(), a.Terminal, locales.KubeShellCloseHint()
		go func() {
			ctx := context.Background()
			cmd, err := docker.ShellCommand(ctx, run.Exec{}, env, t, id)
			if err == nil {
				err = run.OpenTerminal(ctx, run.Exec{}, terminal, cmd.Args, cmd.Env, env.Get("PATH"), env.Get("KUBECONFIG"), hint, "DOCKER_CONTEXT=")
			}
			h.updateDocker(func() { done(err) })
		}()
	}

	a.StartDockerExec = func(spec docker.ExecSpec, onData func([]byte), onExit func(error)) (termbuf.ExecHandle, error) {
		return docker.StartExec(context.Background(), spec, func(chunk []byte) {
			h.updateDocker(func() { onData(chunk) })
		}, func(err error) {
			h.updateDocker(func() { onExit(err) })
		})
	}

	a.OpenDockerLogin = func(argv []string, done func(error)) {
		env, terminal, hint := h.scanner.Terminal(), a.Terminal, locales.KubeShellCloseHint()
		go func() {
			err := run.OpenTerminal(context.Background(), run.Exec{}, terminal, argv, env, env.Get("PATH"), "", hint)
			h.updateDocker(func() { done(err) })
		}()
	}

	a.CountDocker = func(ctx context.Context, env sysenv.Env, s *inventory.Snapshot) ([]inventory.DockerUsage, error) {
		return disk.Docker(ctx, run.Exec{}, env, s)
	}

	a.RefreshDocker = h.refreshDocker
}

func (h *appHost) refreshDocker() {
	h.scanner.Refresh([]string{"docker", "databases"}, func(states []inventory.ToolState) {
		h.updateDocker(func() {
			if h.app.Snapshot == nil {
				return
			}
			for _, st := range states {
				h.app.ApplyToolState(st)
			}
			h.list.watch.Docker(h.app.Snapshot, h.scanner.Terminal())
			if h.tray != nil {
				h.tray.refresh()
				h.tray.refreshContainers()
			}
		})
	})
}
