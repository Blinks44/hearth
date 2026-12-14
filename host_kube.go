package main

import (
	"context"
	"slices"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func (h *appHost) wireKube() {
	a := h.app
	// The cluster view and MCP reads share the cached client-go pool.
	if h.kubeAPI == nil {
		h.kubeAPI = kube.NewAPI()
	}
	api := h.kubeAPI

	a.CheckKube = func(kubectl string, k inventory.KubeContext, done func(detect.KubeAccess)) {
		env := h.scanner.Terminal()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), detect.KubeAccessTimeout)
			defer cancel()
			res := detect.CheckKubeAccess(ctx, run.Exec{}, kubectl, k, env)
			h.win.Update(func() { done(res) })
		}()
	}

	a.WatchCluster = func(t kube.Target, got func(kube.Cluster, error)) func() {
		env := h.scanner.Terminal()
		t.API = api
		ctx, cancel := context.WithCancel(context.Background())
		go kube.Watch(ctx, run.Exec{}, env, t, func(c kube.Cluster, err error) {
			h.win.Update(func() { got(c, err) })
		})
		return cancel
	}

	a.ReadSecretValue = func(t kube.Target, secret kube.Secret, key string, done func([]byte, error)) func() {
		env := h.scanner.Terminal()
		t.API = api
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			value, err := kube.ReadSecretValue(ctx, run.Exec{}, env, t, secret, key)
			if ctx.Err() != nil {
				clear(value)
				return
			}
			h.win.Update(func() {
				if ctx.Err() != nil {
					clear(value)
					return
				}
				done(value, err)
			})
		}()
		return cancel
	}

	a.ReadConfigMapData = func(t kube.Target, namespace, name string, done func(map[string]string, error)) func() {
		env := h.scanner.Terminal()
		t.API = api
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			data, err := kube.ReadConfigMapData(ctx, run.Exec{}, env, t, namespace, name)
			if ctx.Err() != nil {
				return
			}
			h.win.Update(func() {
				if ctx.Err() != nil {
					return
				}
				done(data, err)
			})
		}()
		return cancel
	}

	a.StreamLogs = func(l kube.Logs, got func([]kube.LogLine), done func(error)) func() {
		env := h.scanner.Terminal()
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			err := kube.Stream(ctx, run.Lines, env, l, func(lines []kube.LogLine) {
				if ctx.Err() != nil {
					return
				}
				h.win.Update(func() {
					if ctx.Err() == nil {
						got(lines)
					}
				})
			})
			if ctx.Err() == nil {
				h.win.Update(func() {
					if ctx.Err() == nil {
						done(err)
					}
				})
			}
		}()
		return cancel
	}

	a.OpenKubeShell = func(s kube.Shell, done func(error)) {
		env := h.scanner.Terminal()
		closeHint := locales.KubeShellCloseHint()
		terminal := a.Terminal
		go func() {
			err := run.OpenTerminal(context.Background(), run.Exec{}, terminal, s.Args(), env, env.Get("PATH"), env.Get("KUBECONFIG"), closeHint)
			h.win.Update(func() { done(err) })
		}()
	}

	a.StartKubeExec = func(spec kube.ExecSpec, onData func([]byte), onExit func(error)) (kube.ExecHandle, error) {
		env := h.scanner.Terminal()
		return kube.StartExec(context.Background(), api, env, spec, func(chunk []byte) {
			h.win.Update(func() { onData(chunk) })
		}, func(err error) {
			h.win.Update(func() { onExit(err) })
		})
	}

	a.ListCustomDefinitions = func(t kube.Target, done func(*kube.CustomDefinitions)) func() {
		env := h.scanner.Terminal()
		t.API = api
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			defs := kube.ListCustomDefinitions(ctx, run.Exec{}, env, t)
			if ctx.Err() == nil {
				h.win.Update(func() { done(defs) })
			}
		}()
		return cancel
	}

	a.ProbeCustomPresence = func(t kube.Target, defs []kube.CustomDefinition, done func(map[string]bool)) func() {
		env := h.scanner.Terminal()
		t.API = api
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			present := kube.ProbeCustomPresence(ctx, env, t, defs)
			if ctx.Err() == nil {
				h.win.Update(func() { done(present) })
			}
		}()
		return cancel
	}

	a.SearchKubeCleanup = func(t kube.Target, namespace, query string, extraCRDs []kube.CustomDefinition, done func(kube.CleanupScan, error)) func() {
		env := h.scanner.Terminal()
		t.API = api
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			scan, err := kube.SearchCleanup(ctx, run.Exec{}, env, t, namespace, query, extraCRDs)
			if ctx.Err() == nil {
				h.win.Update(func() { done(scan, err) })
			}
		}()
		return cancel
	}

	a.LoadKubeRelated = func(t kube.Target, root kube.CleanupItem, done func(kube.CleanupScan, error)) func() {
		env := h.scanner.Terminal()
		t.API = api
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			scan, err := kube.RelatedCleanup(ctx, run.Exec{}, env, t, root)
			if ctx.Err() == nil {
				h.win.Update(func() { done(scan, err) })
			}
		}()
		return cancel
	}

	a.ReadHelmHistory = func(t kube.HelmTarget, done func([]kube.HelmRevision, error)) func() {
		env := h.scanner.Terminal()
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			hist, err := kube.HelmHistory(ctx, run.Exec{}, env, t, "")
			if ctx.Err() == nil {
				h.win.Update(func() { done(hist, err) })
			}
		}()
		return cancel
	}

	a.ReadHelmContent = func(t kube.HelmTarget, revision int, manifest bool, done func(string, error)) func() {
		env := h.scanner.Terminal()
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			text, err := kube.HelmContent(ctx, run.Exec{}, env, t, "", revision, manifest)
			if ctx.Err() == nil {
				h.win.Update(func() { done(text, err) })
			}
		}()
		return cancel
	}

	a.ReadResourceYAML = func(t kube.Target, resource kube.Resource, done func(string, error)) func() {
		env := h.scanner.Terminal()
		t.API = api
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			yaml, err := kube.ReadResourceYAML(ctx, run.Exec{}, env, t, resource)
			if ctx.Err() == nil {
				h.win.Update(func() { done(yaml, err) })
			}
		}()
		return cancel
	}

	a.CheckForwardPort = func(port int, done func(int, error)) {
		go func() {
			suggestion, err := ops.CheckForwardPort(port)
			h.win.Update(func() { done(suggestion, err) })
		}()
	}

	a.RunForward = func(f ops.Forward, ready func(kube.ForwardPod), done func(error)) func() {
		env := h.scanner.Terminal()
		ctx, cancel := context.WithCancel(h.forwardCtx)
		h.forwardsWG.Go(func() {
			defer cancel()
			err := ops.RunForwardWithLogs(ctx, run.Exec{}, run.Lines, env, f, func(pod kube.ForwardPod) {
				h.win.Update(func() {
					ready(pod)
					if h.tray != nil {
						h.tray.invalidatePopover()
					}
				})
			}, func(line string) {
				if h.forwardCtx.Err() == nil {
					h.win.Update(func() { a.AppendForwardLog(f.Local, line) })
				}
			})
			if h.forwardCtx.Err() == nil {
				h.win.Update(func() {
					done(err)
					if h.tray != nil {
						h.tray.invalidatePopover()
					}
				})
			}
		})
		return cancel
	}

	a.ListNamespaces = func(t kube.Target, done func([]string, error)) func() {
		env := h.scanner.Terminal()
		t.API = api
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			names, err := kube.Namespaces(ctx, run.Exec{}, env, t)
			if ctx.Err() != nil {
				return
			}
			h.win.Update(func() {
				if ctx.Err() == nil {
					done(names, err)
				}
			})
		}()
		return cancel
	}

	a.RefreshKubeConfig = h.refreshKubeConfig
}

func (h *appHost) refreshKubeConfig() {
	env := slices.Clone(h.scanner.Terminal())
	if len(env) == 0 {
		env = sysenv.GUI()
	}
	go func() {
		ks := detect.ReadKubeConfig(env)
		h.win.Update(func() {
			h.app.ApplyKubeConfig(ks)
			if h.tray != nil {
				h.tray.refresh()
			}
		})
	}()
}
