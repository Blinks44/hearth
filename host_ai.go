package main

import (
	"context"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/proposals"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/secretstore"
	"github.com/Blinks44/hearth/internal/skillcatalog"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func (h *appHost) wireAI() {
	a := h.app

	a.LoadCatalog = func(repo skillcatalog.Repository, force bool, done func([]skillcatalog.Skill, map[string]string, error)) func() {
		ctx, cancel := context.WithTimeout(h.catalogCtx, 2*time.Minute)
		env := h.scanner.Terminal()
		go func() {
			defer cancel()
			skills, err := h.skillCache.FetchWith(ctx, nil, run.Exec{}, env, repo, force)
			dirs := ai.SkillDirectories(env)
			h.win.Update(func() { done(skills, dirs, err) })
			releaseMemory()
		}()
		return cancel
	}

	a.SearchSkillsSh = func(query string, done func([]skillcatalog.SearchResult, error)) func() {
		ctx, cancel := context.WithTimeout(h.catalogCtx, 20*time.Second)
		go func() {
			defer cancel()
			results, err := skillcatalog.SearchSkillsSh(ctx, nil, query, 20)
			if ctx.Err() != nil {
				return
			}
			h.win.Update(func() { done(results, err) })
		}()
		return cancel
	}

	a.LoadSkill = func(dir string, done func([]inventory.Entry, string, error)) {
		go func() {
			entries, text, err := ai.SkillFolder(dir)
			h.win.Update(func() { done(entries, text, err) })
		}()
	}

	a.LoadSkillFiles = func(dir string, done func([]inventory.Entry, error)) {
		go func() {
			entries, err := ai.SkillFiles(dir)
			h.win.Update(func() { done(entries, err) })
		}()
	}

	a.ReadSkillFile = func(dir, relPath string, done func(string, bool, error)) {
		go func() {
			text, isText, err := ai.SkillFileText(dir, relPath)
			h.win.Update(func() { done(text, isText, err) })
		}()
	}

	a.ReadInstruction = func(path string, done func(string, error)) {
		go func() {
			text, err := ai.InstructionText(path)
			h.win.Update(func() { done(text, err) })
		}()
	}

	a.DiffSkills = func(dirA, dirB string, done func([]ai.SkillFileDiff, error)) {
		go func() {
			diffs, err := ai.SkillDiff(dirA, dirB)
			h.win.Update(func() { done(diffs, err) })
		}()
	}

	a.CheckMCP = func(s inventory.MCPServer, done func(ai.MCPCheck, error)) {
		env := h.scanner.Terminal()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), ai.MCPCheckTimeout)
			defer cancel()
			res, err := ai.CheckMCP(ctx, s, env)
			h.win.Update(func() { done(res, err) })
		}()
	}

	a.InspectOllamaModel = func(ollamaPath, name string, done func(detect.OllamaModelInfo, error)) {
		env := h.scanner.Terminal()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			details, err := detect.InspectOllamaModel(ctx, run.Exec{}, env, ollamaPath, name)
			h.win.Update(func() { done(details, err) })
		}()
	}

	a.RefreshAI = func() {
		env := slices.Clone(h.scanner.Terminal())
		if len(env) == 0 {
			env = sysenv.GUI()
		}
		go func() {
			skills := ai.Skills(env)
			mcp, mcpErrs := ai.MCP(env)
			h.win.Update(func() {
				a.ApplyAIState(skills, mcp, mcpErrs)
			})
		}()
	}

	a.RefreshRadar = func(done func([]inventory.ActiveAgentSession)) {
		if h.cancelRadar != nil {
			h.cancelRadar()
		}
		h.radarSeq++
		seq := h.radarSeq
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		h.cancelRadar = cancel
		env := h.scanner.Terminal()
		home := a.Home
		var recent []inventory.AgentSession
		if a.Snapshot != nil {
			recent = slices.Clone(a.Snapshot.Sessions)
		}
		projectRefs := make([]ai.RadarProjectRef, 0, len(a.Projects))
		for _, p := range a.Projects {
			projectRefs = append(projectRefs, ai.RadarProjectRef{
				Name: filepath.Base(p.Dir),
				Dir:  p.Dir,
			})
		}
		go func() {
			defer cancel()
			sessions, hooks := h.radar.refresh(ctx, run.Exec{}, env, home, recent, projectRefs)
			if ctx.Err() != nil {
				h.win.Update(func() {
					if seq == h.radarSeq {
						a.ClearRadarRefreshing()
					}
				})
				return
			}
			h.win.Update(func() {
				a.RadarHooksInstalled = hooks
				done(sessions)
				if h.tray != nil {
					h.tray.invalidatePopover()
				}
			})
		}()
	}

	a.BuildKeychainSecretPlan = func(s inventory.MCPServer, names func(string) string, done func(ops.Plan, error)) {
		env := h.scanner.Terminal()
		exe := a.HearthExecutable
		var store secretstore.Store
		if h.secrets != nil {
			store = h.secrets.PersistentStore()
		}
		go func() {
			p, err := ops.MCPSecretKeychainPlan(s, exe, store, env, names)
			h.win.Update(func() { done(p, err) })
		}()
	}

	a.OnProposalUpdate = func(id string, status proposals.ProposalStatus, msg string) {
		if h.mcpHub == nil || id == "" {
			return
		}
		h.mcpHub.updateProposal(id, status, msg)
		h.syncPendingMCPToUI()
	}

	h.wireProposalsAndNotifications()
}

func (h *appHost) wireProposalsAndNotifications() {
	a := h.app

	offNotifClick := mygo.App.OnNotificationClick(func(id string) {
		if strings.HasPrefix(id, "mcp-proposal:") {
			h.win.Update(h.showMainWindow)
			return
		}
		if strings.HasPrefix(id, "hearth-quota:") {
			h.win.Update(func() {
				a.OpenQuotas()
				h.showMainWindow()
			})
			return
		}
		if strings.HasPrefix(id, "hearth-usage:") {
			h.win.Update(func() {
				a.OpenUsage()
				h.showMainWindow()
			})
			return
		}
		cwd, ok := h.radar.targetForNotification(id)
		if !ok {
			return
		}
		h.win.Update(func() {
			if cwd != "" {
				cleanCwd := filepath.ToSlash(filepath.Clean(cwd))
				matched := ""
				for _, p := range a.Projects {
					cleanProj := filepath.ToSlash(filepath.Clean(p.Dir))
					if cleanCwd == cleanProj || strings.HasPrefix(cleanCwd, cleanProj+"/") {
						if len(p.Dir) > len(matched) {
							matched = p.Dir
						}
					}
				}
				if matched != "" {
					a.OpenProject(matched)
				} else {
					a.OpenAgents()
				}
			} else {
				a.OpenAgents()
			}
			h.showMainWindow()
		})
	})
	h.win.OnClosed(offNotifClick)

	// Authenticated 127.0.0.1 bridge for Hearth MCP 2.0 and opt-in agent hooks.
	// Secrets and DB credentials never leave the desktop process.
	stopProposals, err := proposals.ListenWithBridge(h.list.dir, proposals.BridgeHandlers{
		Propose:              h.mcpHandleProposal,
		ProposalStatus:       h.mcpProposalStatus,
		Capabilities:         h.currentMCPCapabilities,
		ListDBProfiles:       h.mcpListDBProfiles,
		GetDBSchema:          h.mcpGetDBSchema,
		RunDBQuery:           h.mcpRunDBQuery,
		GetRuntimeLogs:       h.mcpGetRuntimeLogs,
		GetRecentHTTPTraffic: h.mcpGetRecentHTTPTraffic,
		ListKubeContexts:     h.mcpListKubeContexts,
		InspectKube:          h.mcpInspectKube,
		InspectDocker:        h.mcpInspectDocker,
		RuntimeSummary:       h.mcpRuntimeSummary,
		RecordActivity:       h.publishMCPActivity,
		OnAgentEvent: func(ev proposals.AgentEvent) {
			notify, notifID, title, body := h.radar.record(time.Now(), ev)
			if notify && mygo.NotificationsSupported() {
				go func() {
					n := mygo.NewNotification(mygo.NotificationOptions{
						ID:    notifID,
						Title: title,
						Body:  body,
						Group: "hearth-agents",
					})
					if err := n.Show(); err != nil {
						log.Printf("agent notification: %v", err)
					}
				}()
			}
			h.win.Update(func() {
				a.RefreshRadarNow()
			})
		},
	})
	if err != nil {
		log.Print(err)
	} else {
		a.MCPBridgeActive = true
		h.win.OnClosed(stopProposals)
	}
}
