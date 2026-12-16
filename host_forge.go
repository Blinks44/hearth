package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/forge"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

type cachedForgeClient struct {
	client  forge.Client
	token   string
	expires time.Time
}

type forgeHostManager struct {
	mu      sync.Mutex
	cancels map[string]context.CancelFunc
	clients map[string]cachedForgeClient
}

func newForgeHostManager() *forgeHostManager {
	return &forgeHostManager{
		cancels: map[string]context.CancelFunc{},
		clients: map[string]cachedForgeClient{},
	}
}

func forgeClientCacheKey(host store.ForgeHost) string {
	return host.ID + "|" + host.Kind + "|" + host.BaseURL + "|" + host.AuthMode + "|" + host.TLSCAPath
}

func (m *forgeHostManager) invalidateHost(hostID string) {
	m.mu.Lock()
	for k := range m.clients {
		if strings.HasPrefix(k, hostID+"|") {
			delete(m.clients, k)
		}
	}
	m.mu.Unlock()
}

func (m *forgeHostManager) setCancel(key string, cancel context.CancelFunc) {
	m.mu.Lock()
	prev := m.cancels[key]
	m.cancels[key] = cancel
	m.mu.Unlock()
	if prev != nil {
		prev()
	}
}

func (m *forgeHostManager) stopKey(key string) {
	m.mu.Lock()
	prev := m.cancels[key]
	delete(m.cancels, key)
	m.mu.Unlock()
	if prev != nil {
		prev()
	}
}

func (m *forgeHostManager) closeAll() {
	m.mu.Lock()
	cancels := m.cancels
	m.cancels = map[string]context.CancelFunc{}
	m.mu.Unlock()
	for _, c := range cancels {
		c()
	}
}

func (h *appHost) wireForge() {
	a := h.app
	if h.forgeMgr == nil {
		h.forgeMgr = newForgeHostManager()
	}
	mgr := h.forgeMgr

	tokenSource := func() forge.TokenSource {
		ts := forge.TokenSource{
			Secrets: h.secrets,
			Runner:  run.Exec{},
			Env:     h.scanner.Terminal(),
		}
		if snap := h.lastFullSnapshot; snap != nil {
			if st, ok := snap.Tool("git"); ok && st.Git != nil {
				if st.Git.GitHub != nil {
					ts.GHPath = st.Git.GitHub.Path
				}
				if st.Git.GitLab != nil {
					ts.GLab = st.Git.GitLab.Path
				}
			}
		}
		return ts
	}

	makeClientWithToken := func(ctx context.Context, host store.ForgeHost, overrideToken string) (forge.Client, string, error) {
		tok := strings.TrimSpace(overrideToken)
		if tok != "" {
			cl, err := forge.NewClient(host, tok)
			return cl, tok, err
		}
		key := forgeClientCacheKey(host)
		mgr.mu.Lock()
		if cached, ok := mgr.clients[key]; ok && time.Now().Before(cached.expires) {
			mgr.mu.Unlock()
			return cached.client, cached.token, nil
		}
		mgr.mu.Unlock()

		var err error
		tok, err = tokenSource().ResolveToken(ctx, host)
		if err != nil {
			return nil, "", err
		}
		cl, err := forge.NewClient(host, tok)
		if err != nil {
			return nil, "", err
		}
		mgr.mu.Lock()
		mgr.clients[key] = cachedForgeClient{
			client:  cl,
			token:   tok,
			expires: time.Now().Add(5 * time.Minute),
		}
		mgr.mu.Unlock()
		return cl, tok, nil
	}

	makeClient := func(ctx context.Context, host store.ForgeHost, overrideToken string) (forge.Client, error) {
		cl, _, err := makeClientWithToken(ctx, host, overrideToken)
		return cl, err
	}

	a.ForgeSaveSecret = func(host store.ForgeHost, token string, done func(bool, error)) {
		mgr.invalidateHost(host.ID)
		go func() {
			if h.secrets == nil {
				if !h.closing.Load() && h.win != nil && done != nil {
					h.updateForge(func() { done(false, errors.New("secret store unavailable")) })
				}
				return
			}
			key := host.TokenSecretKey()
			if key == "" {
				if !h.closing.Load() && h.win != nil && done != nil {
					h.updateForge(func() { done(false, errors.New("forge host has no ID")) })
				}
				return
			}
			persistent, err := h.secrets.Set(key, token, host.RememberToken)
			if !h.closing.Load() && h.win != nil && done != nil {
				h.updateForge(func() { done(persistent, err) })
			}
		}()
	}

	a.ForgeDeleteSecret = func(host store.ForgeHost) {
		mgr.invalidateHost(host.ID)
		if h.secrets == nil {
			return
		}
		key := host.TokenSecretKey()
		go func() {
			_ = h.secrets.Delete(key)
		}()
	}

	a.ForgePickCAFile = func(done func(string)) {
		go func() {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent: h.win,
				Title:  locales.ForgeCAPathLabel(),
				Filters: []mygo.FileFilter{{
					Name:       "PEM Certificates",
					Extensions: []string{"pem", "crt", "cer"},
				}},
			})
			if err != nil || len(paths) == 0 || h.closing.Load() || h.win == nil {
				return
			}
			p := paths[0]
			h.updateForge(func() { done(p) })
		}()
	}

	a.ForgeTestHost = func(host store.ForgeHost, rawToken string, done func(forge.User, error)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
			defer cancel()
			client, err := makeClient(ctx, host, rawToken)
			var u forge.User
			if err == nil {
				u, err = client.CurrentUser(ctx)
			}
			if h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(u, err) })
		}()
	}

	a.ForgeLoadInbox = func(host store.ForgeHost, done func(forge.Inbox, error)) {
		ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
		mgr.setCancel("inbox:"+host.ID, cancel)
		go func() {
			defer cancel()
			client, err := makeClient(ctx, host, "")
			var inbox forge.Inbox
			if err == nil {
				inbox, err = client.ListInbox(ctx)
			}
			if ctx.Err() != nil || h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(inbox, err) })
		}()
	}

	a.ForgeLoadGroups = func(host store.ForgeHost, done func([]forge.Group, error)) {
		ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
		mgr.setCancel("groups:"+host.ID, cancel)
		go func() {
			defer cancel()
			client, err := makeClient(ctx, host, "")
			var groups []forge.Group
			if err == nil {
				groups, err = client.ListGroups(ctx)
			}
			if ctx.Err() != nil || h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(groups, err) })
		}()
	}

	a.ForgeLoadRepos = func(host store.ForgeHost, groupPath, query string, done func([]forge.Repo, error)) {
		ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
		mgr.setCancel("repos:"+host.ID, cancel)
		go func() {
			defer cancel()
			client, err := makeClient(ctx, host, "")
			var repos []forge.Repo
			if err == nil {
				repos, err = client.ListRepos(ctx, groupPath, query)
			}
			if ctx.Err() != nil || h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(repos, err) })
		}()
	}

	a.ForgeLoadPRs = func(host store.ForgeHost, repo string, filter forge.PRFilter, done func([]forge.PullRequest, error)) {
		ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
		mgr.setCancel("prs:"+host.ID+":"+repo, cancel)
		go func() {
			defer cancel()
			client, err := makeClient(ctx, host, "")
			var prs []forge.PullRequest
			if err == nil {
				prs, err = client.ListPullRequests(ctx, repo, filter)
			}
			if ctx.Err() != nil || h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(prs, err) })
		}()
	}

	a.ForgeLoadPRDetail = func(host store.ForgeHost, repo string, number int, done func(forge.PRDetail, error)) {
		ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
		mgr.setCancel("prdetail:"+host.ID+":"+repo, cancel)
		go func() {
			defer cancel()
			client, err := makeClient(ctx, host, "")
			var detail forge.PRDetail
			if err == nil {
				detail, err = client.GetPullRequest(ctx, repo, number)
			}
			if ctx.Err() != nil || h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(detail, err) })
		}()
	}

	a.ForgeCreatePR = func(host store.ForgeHost, repo string, in forge.CreatePRInput, done func(forge.PullRequest, error)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
			defer cancel()
			client, err := makeClient(ctx, host, "")
			var pr forge.PullRequest
			if err == nil {
				pr, err = client.CreatePullRequest(ctx, repo, in)
			}
			if h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(pr, err) })
		}()
	}

	a.ForgeUpdatePR = func(host store.ForgeHost, repo string, number int, in forge.UpdatePRInput, done func(forge.PullRequest, error)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
			defer cancel()
			client, err := makeClient(ctx, host, "")
			var pr forge.PullRequest
			if err == nil {
				pr, err = client.UpdatePullRequest(ctx, repo, number, in)
			}
			if h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(pr, err) })
		}()
	}

	a.ForgeApprovePR = func(host store.ForgeHost, repo string, number int, done func(error)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
			defer cancel()
			client, err := makeClient(ctx, host, "")
			if err == nil {
				err = client.ApprovePullRequest(ctx, repo, number)
			}
			if h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(err) })
		}()
	}

	a.ForgeMergePR = func(host store.ForgeHost, repo string, number int, in forge.MergePRInput, done func(error)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
			defer cancel()
			client, err := makeClient(ctx, host, "")
			if err == nil {
				err = client.MergePullRequest(ctx, repo, number, in)
			}
			if h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(err) })
		}()
	}

	a.ForgeClosePR = func(host store.ForgeHost, repo string, number int, done func(error)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
			defer cancel()
			client, err := makeClient(ctx, host, "")
			if err == nil {
				err = client.ClosePullRequest(ctx, repo, number)
			}
			if h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(err) })
		}()
	}

	a.ForgeLoadPipelines = func(host store.ForgeHost, repo, ref string, done func([]forge.Pipeline, error)) {
		ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
		mgr.setCancel("pipes:"+host.ID+":"+repo, cancel)
		go func() {
			defer cancel()
			client, err := makeClient(ctx, host, "")
			var pipes []forge.Pipeline
			if err == nil {
				pipes, err = client.ListPipelines(ctx, repo, ref)
			}
			if ctx.Err() != nil || h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(pipes, err) })
		}()
	}

	a.ForgeLoadPipelineJobs = func(host store.ForgeHost, repo string, pipelineID int64, done func([]forge.Job, error)) {
		ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
		mgr.setCancel("jobs:"+host.ID+":"+repo, cancel)
		go func() {
			defer cancel()
			client, err := makeClient(ctx, host, "")
			var jobs []forge.Job
			if err == nil {
				jobs, err = client.GetPipelineJobs(ctx, repo, pipelineID)
			}
			if ctx.Err() != nil || h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(jobs, err) })
		}()
	}

	a.ForgeStreamJobLog = func(host store.ForgeHost, repo string, jobID int64, live bool, onLines func([]kube.LogLine), onDone func(error)) func() {
		timeout := 60 * time.Second
		if live {
			timeout = 15 * time.Minute
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		mgr.setCancel("joblog", cancel)
		go func() {
			defer cancel()
			client, err := makeClient(ctx, host, "")
			if err != nil {
				if ctx.Err() == nil && !h.closing.Load() && h.win != nil {
					h.updateForge(func() { onDone(err) })
				}
				return
			}
			var (
				bytesSeen int64
				pending   string
				prevLevel containerlog.Level
			)
			flush := func(lines []kube.LogLine) {
				if len(lines) == 0 || ctx.Err() != nil || h.closing.Load() || h.win == nil {
					return
				}
				h.updateForge(func() { onLines(lines) })
			}
			fetchOnce := func() error {
				reqCtx, reqCancel := context.WithTimeout(ctx, forge.DefaultTimeout)
				defer reqCancel()
				var cursor int64
				ferr := client.StreamJobLog(reqCtx, repo, jobID, func(chunk []byte) {
					n := int64(len(chunk))
					if cursor+n <= bytesSeen {
						cursor += n
						return
					}
					if cursor < bytesSeen {
						chunk = chunk[bytesSeen-cursor:]
					}
					cursor += n
					bytesSeen = cursor
					pending += string(chunk)
					parts := strings.Split(pending, "\n")
					pending = parts[len(parts)-1]
					batch := make([]kube.LogLine, 0, len(parts)-1)
					for _, raw := range parts[:len(parts)-1] {
						cleaned := forge.StripGitLabLogMarkers(strings.TrimSuffix(raw, "\r"))
						if strings.TrimSpace(cleaned) == "" && strings.Contains(raw, "section_") {
							continue
						}
						ln := containerlog.ParseLine(cleaned, prevLevel)
						prevLevel = ln.Level
						batch = append(batch, ln)
					}
					flush(batch)
				})
				return ferr
			}
			err = fetchOnce()
			if err == nil && !live && pending != "" {
				raw := forge.StripGitLabLogMarkers(strings.TrimSuffix(pending, "\r"))
				if raw != "" {
					ln := containerlog.ParseLine(raw, prevLevel)
					flush([]kube.LogLine{ln})
				}
				pending = ""
			}
			if err == nil && live {
				ticker := time.NewTicker(3 * time.Second)
				defer ticker.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-ticker.C:
						if h.closing.Load() || h.win == nil || !h.winVisible.Load() {
							continue
						}
						if ferr := fetchOnce(); ferr != nil {
							err = ferr
							goto finish
						}
					}
				}
			}
		finish:
			if ctx.Err() != nil || h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { onDone(err) })
		}()
		return func() { mgr.stopKey("joblog") }
	}

	a.ForgeRetryJob = func(host store.ForgeHost, repo string, jobID int64, done func(error)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
			defer cancel()
			client, err := makeClient(ctx, host, "")
			if err == nil {
				err = client.RetryJob(ctx, repo, jobID)
			}
			if h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(err) })
		}()
	}

	a.ForgeCancelPipeline = func(host store.ForgeHost, repo string, pipelineID int64, done func(error)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
			defer cancel()
			client, err := makeClient(ctx, host, "")
			if err == nil {
				err = client.CancelPipeline(ctx, repo, pipelineID)
			}
			if h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(err) })
		}()
	}

	a.ForgeTriggerManualJob = func(host store.ForgeHost, repo string, jobID int64, done func(error)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), forge.DefaultTimeout)
			defer cancel()
			client, err := makeClient(ctx, host, "")
			if err == nil {
				err = client.TriggerManualJob(ctx, repo, jobID)
			}
			if h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(err) })
		}()
	}

	a.ForgeStartPipelinePoll = func(host store.ForgeHost, repo string, pipelineID int64, onTick func([]forge.Job, error)) func() {
		ctx, cancel := context.WithCancel(context.Background())
		mgr.setCancel("pipepoll", cancel)
		go func() {
			ticker := time.NewTicker(8 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if h.closing.Load() || h.win == nil || !h.winVisible.Load() {
						continue
					}
					tctx, tcancel := context.WithTimeout(ctx, forge.DefaultTimeout)
					client, err := makeClient(tctx, host, "")
					var jobs []forge.Job
					if err == nil {
						jobs, err = client.GetPipelineJobs(tctx, repo, pipelineID)
					}
					tcancel()
					if ctx.Err() != nil || h.closing.Load() || h.win == nil {
						return
					}
					h.updateForge(func() { onTick(jobs, err) })
				}
			}
		}()
		return func() { mgr.stopKey("pipepoll") }
	}

	a.ForgeFetchImage = func(host store.ForgeHost, repo, imgURL string, done func([]byte, error)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_, tok, _ := makeClientWithToken(ctx, host, "")
			data, err := forge.FetchAsset(ctx, host, tok, repo, imgURL)
			if ctx.Err() != nil || h.closing.Load() || h.win == nil {
				return
			}
			h.updateForge(func() { done(data, err) })
		}()
	}
}
