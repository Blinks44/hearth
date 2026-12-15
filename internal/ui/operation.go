package ui

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/proposals"
	"github.com/Blinks44/hearth/locales"
)

// operation is a plan the operation dialog shows, and how it goes once
// the user confirmed it.
type operation struct {
	project          *ops.ProjectPreparation
	plan             ops.Plan
	state            ops.State
	started          bool   // confirmed: state says how it goes
	open             bool   // the dialog shows; hidden while it runs, a toast does
	stop             func() // stops it while it runs
	told             bool   // the toast of its end showed
	after            func() // runs once it succeeds; nil when nothing waits for it
	chooseManifest   func()
	beforeSnapshot   *inventory.Snapshot // snapshot before startOperation; detects R-33 post-scan
	rescanTriggered  bool                // OnScan was started after Phase.Over()
	proposalID       string              // non-empty when proposed via Hearth MCP 2.0
	proposalReported bool                // terminal status already reported to OnProposalUpdate
}

// running reports that the operation was confirmed and is not over.
func (op *operation) kubeChange() *ops.KubeChange {
	if len(op.plan.Steps) == 1 {
		return op.plan.Steps[0].Kube
	}
	return nil
}

func (op *operation) running() bool { return op != nil && op.started && !op.state.Phase.Over() }

func (op *operation) rescanning(a *App) bool {
	return op != nil && op.rescanTriggered && a.Scanning
}

func (op *operation) hasFreshSnapshot(a *App) bool {
	return op != nil && a.Snapshot != nil && a.Snapshot != op.beforeSnapshot
}

func (op *operation) needsTerminalRestart() bool {
	if op.plan.RestartTerminal {
		return true
	}
	for _, s := range op.plan.Steps {
		if s.UserPath != nil || s.UserVar != nil {
			return true
		}
	}
	return false
}

// OperationRunning reports whether an operation is currently executing.
func (a *App) OperationRunning() bool { return a.op.running() }

// Propose shows p in the operation dialog, for the user to read and
// confirm. While another operation runs, that one shows instead: one
// change to the system at a time.
func (a *App) Propose(p ops.Plan) {
	if a.op.running() {
		a.op.open = true
		a.NotifyOps()
		return
	}
	a.op = &operation{plan: p, open: true}
	a.NotifyOps()
}

// canRunDirect reports whether p is a reversible, non-elevated service or
// dev-server control plan that may run immediately without a confirmation modal.
// Plans that elevate, edit/remove files, change PATH/registry, mutate Kubernetes,
// or remove Docker resources always require confirmation through Propose.
func canRunDirect(p ops.Plan) bool {
	if len(p.Steps) == 0 || p.RestartTerminal || p.KubeBulk {
		return false
	}
	switch p.DockerAction {
	case "", ops.DockerStart, ops.DockerStop, ops.DockerRestart, ops.DockerPause, ops.DockerUnpause:
	default:
		return false
	}
	for _, s := range p.Steps {
		if s.Admin || s.Askpass || s.Edit != nil || s.CopyFile != nil || s.Skill != nil ||
			s.Instructions != nil || s.UserPath != nil || s.UserVar != nil ||
			s.Remove != "" || s.Mkdir != "" || s.Kube != nil || s.Action != nil {
			return false
		}
	}
	return true
}

// RunDirect executes a validated routine service/dev-server plan immediately
// without opening the confirmation modal when safe and idle. Otherwise it falls
// back to Propose so elevated, file-editing, or busy plans still show the modal.
// Returns true when started directly, or false when it fell back to the dialog.
func (a *App) RunDirect(p ops.Plan, after func()) bool {
	if a.op.running() || a.RunPlan == nil || !canRunDirect(p) {
		a.Propose(p)
		if a.op != nil && !a.op.started && after != nil {
			a.op.after = after
		}
		return false
	}
	a.op = &operation{plan: p, open: false, after: after}
	a.startOperation()
	return true
}

// runDirectOrSay runs p directly when safe, showing planErr on build error or
// falling back to Propose when confirmation is required.
func (a *App) runDirectOrSay(p ops.Plan, err error) {
	if err != nil {
		a.planErr = err.Error()
		a.NotifyOps()
		a.Notify()
		return
	}
	a.RunDirect(p, nil)
}

// proposeThen proposes the plan built, as proposeOrSay does, and runs
// after once the plan succeeds.
func (a *App) proposeThen(after func()) func(ops.Plan, error) {
	return func(p ops.Plan, err error) {
		a.proposeOrSay(p, err)
		if err == nil && a.op != nil && !a.op.started {
			a.op.after = after
		}
	}
}

func (a *App) reportOperationProposal(op *operation, status proposals.ProposalStatus, msg string) {
	if op == nil || op.proposalID == "" || op.proposalReported || a.OnProposalUpdate == nil {
		return
	}
	op.proposalReported = true
	a.OnProposalUpdate(op.proposalID, status, msg)
}

// startOperation runs the operation shown, which the user confirmed, and
// scans again once it is over: whatever it did, the system changed.
func (a *App) startOperation() {
	op := a.op
	if !op.canConfirm() {
		return
	}
	if op.plan.KubeBulk {
		a.cluster.bulk.clear()
		a.NotifyKube()
	}
	if op.plan.DockerContainers() {
		a.engine.containers.bulk.clear()
		a.NotifyDocker()
	}
	if op.plan.DockerAction == ops.DockerImageRemove || op.plan.DockerAction == ops.DockerImageUntag {
		a.engine.images.bulk.clear()
		a.NotifyDocker()
	}
	if op.plan.DockerAction == ops.DockerResourceRemove {
		a.engine.resources.slots[0].bulk.clear()
		a.engine.resources.slots[1].bulk.clear()
		a.NotifyDocker()
	}
	op.started, op.told = true, false
	op.beforeSnapshot = a.Snapshot
	op.rescanTriggered = false
	op.state = ops.State{Phase: ops.Running, Steps: make([]ops.StepStatus, len(op.plan.Steps))}
	a.NotifyOps()
	op.stop = a.RunPlan(op.plan, func(s ops.State) {
		if a.op != op || op.state.Phase.Over() {
			return
		}
		op.state = s
		if op.plan.KubeBulk && s.Phase.Over() {
			a.cluster.refresh++
			a.cluster.custom.catalog.invalidatePresence()
			a.NotifyKube()
		}
		if s.Phase == ops.Succeeded {
			a.reportOperationProposal(op, proposals.StatusApproved, cmp.Or(s.Verified, "operation succeeded"))
			if op.after != nil {
				op.after()
				if a.router.Path() == kubeClusterPage {
					a.cluster.custom.catalog.invalidatePresence()
					a.NotifyKube()
				}
			}
		} else if s.Phase.Over() {
			a.reportOperationProposal(op, proposals.StatusFailed, cmp.Or(s.Err, "operation did not complete"))
		}
		if s.Phase.Over() && op.plan.DockerAction != "" {
			a.engine.refresh++
			a.NotifyDocker()
		}
		if s.Phase.Over() && a.OnScan != nil {
			// Cached sizes describe the system before this operation. Do not
			// offer them again while the automatic refresh is running.
			op.rescanTriggered = true
			a.Sizes = nil
			a.Counting = true
			a.Scanning = true
			a.NotifyScan()
			a.OnScan()
		}
		a.NotifyOps()
	})
}

// operationView shows the operation: its dialog, or while it runs hidden,
// a toast of its progress, and the toast of its end.
func (a *App) operationView() {
	c := ui.Current()
	openSig := boundSignal(func() bool {
		a.readOps()
		return a.op != nil && a.op.open
	}, func(v bool) {
		if a.op != nil {
			wasOpen := a.op.open
			a.op.open = v
			if !v && wasOpen && !a.op.started {
				a.reportOperationProposal(a.op, proposals.StatusRejected, "dismissed by user")
			}
			a.NotifyOps()
		}
	})
	a.operationDialog(openSig)

	showToast := ui.NewMemo(func() bool {
		a.readOps()
		a.readNav()
		op := a.op
		if op == nil {
			return false
		}
		wizard := op == a.setup.op && a.router.Path() == setupPage
		return !op.open && op.started && !wizard && !op.state.Phase.Over()
	})
	ui.Show(showToast.Get, func() {
		a.operationToast()
	})

	ui.Effect(func() {
		a.readOps()
		a.readNav()
		op := a.op
		if op == nil {
			return
		}
		// The wizard shows its installation on its page.
		wizard := op == a.setup.op && a.router.Path() == setupPage
		if op.open || !op.started || wizard {
			if op.state.Phase.Over() {
				op.told = true
			}
			return
		}
		if op.state.Phase.Over() && !op.told {
			op.told = true
			toast := ui.Toast{
				Title:    locales.OpToastDone(op.plan.Title),
				Type:     "success",
				Action:   locales.OpShow(),
				OnAction: func() { a.showOperation(op) },
			}
			// What went wrong waits for the user.
			if op.state.Phase != ops.Succeeded {
				toast.Title, toast.Type, toast.Action, toast.Timeout = locales.OpToastFailed(op.plan.Title), "error", locales.OpDetails(), -1
			}
			if op.state.Phase == ops.Stopped {
				toast.Title = locales.OpToastStopped(op.plan.Title)
			}
			c.AddToast(toast)
		}
	})
}

// showOperation shows op again: the wizard's installation on its page,
// another in its dialog.
func (a *App) showOperation(op *operation) {
	if op == a.setup.op {
		a.Go(setupPage)
		return
	}
	op.open = true
	a.NotifyOps()
}

// operationDialog is "What will change" before the user confirms, then
// the steps as they run, and how it ended.
func (a *App) operationDialog(openSig *ui.Signal[bool]) {
	closeOp := func() {
		if a.op != nil {
			a.op.open = false
			if !a.op.started {
				a.reportOperationProposal(a.op, proposals.StatusRejected, "dismissed by user")
			}
			a.NotifyOps()
		}
	}
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 640)
		ui.Column().Children(func() {
			ui.Column().Style(style.Gap(4), style.Padding(16, dialogPadX, 14, dialogPadX), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(func() string {
							a.readOps()
							a.readSnap()
							a.readGeneral()
							if a.op == nil {
								return ""
							}
							return a.operationTitle(a.op)
						}).Style(style.FontSize(dialogTitlePx), style.FontWeight(600))
						ui.Text(func() string {
							a.readOps()
							a.readSnap()
							a.readGeneral()
							if a.op == nil {
								return ""
							}
							return a.operationCaption(a.op)
						}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted)).ContentTransition(ui.ContentTransition{})
					})
					dialogCloseButton("op-x", locales.OpClose(), closeOp)
				})
				ui.Show(func() bool {
					a.readOps()
					return a.op != nil && a.op.started
				}, func() {
					a.operationProgressFor(func() *operation { return a.op }).Style(style.Margin(10, 0, 0, 0))
				})
			})
			ui.ScrollView().Key("op-dialog-scroll").Style(style.MaxHeight(440)).Children(func() {
				ui.Dynamic(func() {
					a.readOps()
					a.readSnap()
					a.readGeneral()
					op := a.op
					if op == nil {
						return
					}
					if !op.started {
						if op.project != nil && len(op.plan.Steps) == 0 {
							a.projectNoPlanBody(op)
							return
						}
						if change := op.kubeChange(); change != nil && change.Manifests != nil {
							a.manifestPreview(op, change.Manifests)
							return
						}
						if op.plan.KubeBulk {
							kubeBulkPreview(op.plan.Steps)
						}
						if change := op.kubeChange(); change != nil {
							if len(change.Diff) > 0 {
								ui.Row().Style(style.Gap(6), style.Margin(14, 20, 4, 20), style.Padding(8, 12), style.Radius(9), style.Align(style.Center), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
									iconOrLogo("brand/kubernetes", 13, style.Palette.TextMuted)
									ui.Text(change.Target()).Style(style.FontSize(11.5), style.Font(FontMono), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
								})
								operationDiff(change.Resource(), change.Diff)
							} else {
								kind, resTarget, ok := strings.Cut(change.Resource(), " ")
								ui.Column().Style(style.Gap(6), style.Margin(14, 20, 12, 20), style.Padding(10, 12), style.Radius(9), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
									ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
										iconOrLogo("brand/kubernetes", 13, style.Palette.TextMuted)
										ui.Text(change.Target()).Style(style.FontSize(11.5), style.Font(FontMono), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
									})
									ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
										if ok && kind != "" {
											aiTag(kind, pal.Muted, style.Palette.TextMuted).Style(style.NoShrink(true))
											ui.Text(resTarget).Style(style.FontSize(12.5), style.Font(FontMono), style.FontWeight(500), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
										} else {
											ui.Text(change.Resource()).Style(style.FontSize(12.5), style.Font(FontMono), style.FontWeight(500), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
										}
									})
								})
							}
						}
						if op.project != nil {
							a.projectPreparationItems(op.project, false)
						}
						a.operationPlanBody(op.plan, func(next ops.Plan) {
							if len(next.Env) == 0 && len(op.plan.Env) > 0 {
								next.Env = op.plan.Env
							}
							op.plan = next
							a.NotifyOps()
						})
						return
					}
					if op.project != nil && op.state.Phase.Over() {
						a.projectResultView(op)
						return
					}
					dialogSection(strings.ToUpper(locales.OpSteps()))
					operationSteps(op.plan.Steps, op.state, a.Home)
					a.operationResult(op)
				})
			})
			ui.Row().Style(style.Gap(8), style.Padding(12, 20), style.Justify(style.End), style.Wrap(true), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Dynamic(func() {
					a.readOps()
					a.readSnap()
					a.readGeneral()
					if a.op != nil {
						a.operationButtons(a.op)
					}
				})
			})
		})
	})
}

func (a *App) operationTitle(op *operation) string {
	if op.project != nil && (!op.started || op.state.Phase.Over()) {
		return a.projectTitle(op)
	}
	return op.plan.Title
}

// operationCaption says, under the title, why before the user confirms,
// then where the operation is and how it ended.
func (a *App) operationCaption(op *operation) string {
	if op.project != nil && (!op.started || op.state.Phase.Over()) {
		return a.projectCaption(op)
	}
	s := op.state
	n, total := s.Current+1, len(op.plan.Steps)
	switch {
	case !op.started:
		return op.plan.Why
	case s.Phase == ops.Running:
		return locales.OpStepOf(n, total)
	case s.Phase == ops.Verifying:
		return locales.OpVerifying()
	case s.Phase == ops.Succeeded && s.Verified != "":
		return locales.OpVerified(s.Verified)
	case s.Phase == ops.Succeeded:
		return locales.OpSucceeded()
	case s.Phase == ops.Failed && s.FileChanged:
		return locales.OpFileChanged()
	case s.Phase == ops.Failed:
		return locales.OpFailed(n, failReason(s))
	case s.Phase == ops.NotVerified && (op.kubeChange() != nil || op.plan.KubeBulk || op.plan.DockerContainers()):
		return s.Err
	case s.Phase == ops.NotVerified:
		return locales.OpNotVerified(s.Err)
	}
	if !slices.Contains(s.Steps, ops.StepStopped) {
		return locales.OpCheckStopped()
	}
	return locales.OpStopped(n)
}

// operationProgressFor is the bar of the steps done, colored as it ended.
func (a *App) operationProgressFor(getOp func() *operation) ui.Element {
	progressValue := ui.NewMemo(func() float32 {
		a.readOps()
		a.readSnap()
		op := getOp()
		if op == nil {
			return 0
		}
		done := 0
		for _, st := range op.state.Steps {
			if st == ops.Done || (op.plan.KubeBulk && st == ops.StepFailed) {
				done++
			}
		}
		value := 1.0
		if len(op.state.Steps) > 0 {
			value = float64(done) / float64(len(op.state.Steps))
		}
		// The step it is at, or ended at, counts for half: the bar moves as a
		// step starts.
		if i := op.state.Current; !op.state.Phase.Over() && i >= 0 && i < len(op.state.Steps) && op.state.Steps[i] != ops.Done {
			value += 0.5 / float64(len(op.state.Steps))
		}
		return float32(min(value, 1))
	})
	barColor := func() style.Color {
		a.readOps()
		a.readSnap()
		op := getOp()
		if op == nil {
			return style.Palette.Accent
		}
		if op.project != nil && op.state.Phase.Over() {
			outcome, _ := a.projectOutcome(op)
			switch outcome {
			case outcomeReady:
				return style.Palette.Success
			case outcomeChecking:
				return style.Palette.Accent
			case outcomeFailed:
				return style.Palette.Danger
			default:
				return style.Palette.Warning
			}
		}
		switch op.state.Phase {
		case ops.Succeeded:
			return style.Palette.Success
		case ops.Failed, ops.NotVerified:
			return style.Palette.Danger
		}
		return style.Palette.Accent
	}
	// ui.Progress fills with the accent only: the bar is two parts that
	// share its width.
	return ui.Row().Style(style.Height(4), style.Align(style.Stretch), style.Radius(2), style.Overflow(style.Clip), style.Background(pal.Muted)).Children(func() {
		ui.Box().Style(style.Grow(progressValue.Get), style.Background(barColor), barMotion)
		ui.Box().Style(style.Grow(func() float32 { return 1 - progressValue.Get() }))
	})
}

// operationPlan is what will change: the commands in order and what is
// worth knowing first.
func (a *App) operationPlan(p ops.Plan) {
	a.operationPlanBody(p, nil)
}

func (a *App) operationPlanBody(p ops.Plan, onToggle func(ops.Plan)) {
	// A plan that only edits files shows their changes alone.
	c := ui.Current()
	notes := p.Notes
	commands := false
	for _, step := range p.Steps {
		_, _, edit := stepEdit(step)
		commands = commands || (!edit && step.Kube == nil)
	}
	if commands {
		dialogSection(strings.ToUpper(locales.OpCommands()))
		operationSteps(p.Steps, ops.State{Steps: make([]ops.StepStatus, len(p.Steps)), Current: -1}, a.Home)
	}
	if p.Toggle != nil && p.Toggle.Build != nil && onToggle != nil {
		a.operationToggle(p.Toggle, onToggle)
	}
	for _, step := range p.Steps {
		e, setting, ok := stepEdit(step)
		if !ok {
			continue
		}
		a.editDiff(e, setting)
		// A setting's value that was goes to the log, as Why says.
		if !e.New && !setting {
			backup := tilde(e.Path, a.Home) + ".hearth-" + c.Now().Format("2006-01-02") + "….bak"
			text := locales.OpBackupText(backup)
			if e.DropCopy {
				text = locales.OpBackupDropText(backup)
			}
			notes = append(notes, ops.Note{Title: locales.OpBackup(), Text: text, Tag: locales.OpTagBackup()})
		}
	}
	worthKnowingList(notes)
}

func (a *App) operationToggle(toggle *ops.PlanToggle, onToggle func(ops.Plan)) {
	on := ui.NewSignal(toggle.Active)
	ui.Column().Style(style.Gap(8), style.Padding(12, 20), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Checkbox(on, toggle.Label).Key("plan-toggle").OnChange(func() {
			onToggle(toggle.Build(on.Peek()))
		})
		if toggle.Caption != "" {
			ui.Text(toggle.Caption).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.Padding(0, 0, 0, 24))
		}
		if toggle.Active && len(toggle.Paths) > 0 {
			const maxShown = 8
			shown := toggle.Paths
			extra := 0
			if len(shown) > maxShown {
				extra = len(shown) - maxShown
				shown = shown[:maxShown]
			}
			ui.Column().Style(style.Gap(3), style.Padding(8, 12), style.Margin(2, 0, 0, 24), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
				ui.Text(locales.PkgPurgePathsTitle()).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(pal.TextFaint))
				for _, p := range shown {
					clipped(tilde(p, a.Home)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText))
				}
				if extra > 0 {
					ui.Text(locales.PkgPurgeMorePaths(extra)).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
				}
			})
		}
	})
}

// stepEdit is the change step makes to a file or, setting, to a setting
// of the user's, as its diff shows it: the user's Path in the Windows
// registry, an entry a line, or a variable there; false for a step that
// runs a command.
func stepEdit(step ops.Step) (e ops.FileEdit, setting, ok bool) {
	switch {
	case step.Instructions != nil:
		if step.Instructions.SharedCreatedInPlan {
			return ops.FileEdit{}, false, false
		}
		return step.Instructions.Preview(), false, true
	case step.Edit != nil:
		return *step.Edit, false, true
	case step.UserPath != nil:
		lines := func(value string) string { return strings.ReplaceAll(value, ";", "\n") }
		before, after := lines(step.UserPath.Before), lines(step.UserPath.After)
		if before == "" && after == "" && step.UserPath.Add != "" {
			after = step.UserPath.Add + "\n"
		}
		return ops.FileEdit{Path: ops.UserPathName, Before: before, After: after}, true, true
	case step.UserVar != nil:
		v := step.UserVar
		e := ops.FileEdit{Path: ops.UserVarsName + `\` + v.Name}
		if v.Before != "" {
			e.Before = v.Name + "=" + v.Before + "\n"
		}
		if !v.Delete {
			e.After = v.Name + "=" + v.Value + "\n"
		}
		if !v.Public {
			if v.Before != "" {
				e.Hide = append(e.Hide, v.Before)
			}
			if v.Value != "" {
				e.Hide = append(e.Hide, v.Value)
			}
		}
		return e, true, true
	}
	return ops.FileEdit{}, false, false
}

// operationOpenableFile returns the edited or created file path when a plan
// writes a single non-setting file, or "" otherwise.
func operationOpenableFile(steps []ops.Step) string {
	path := ""
	for _, step := range steps {
		e, setting, ok := stepEdit(step)
		if !ok || setting || e.Path == "" {
			continue
		}
		if path != "" && path != e.Path {
			return ""
		}
		path = e.Path
	}
	return path
}

// editDiff is a file a plan edits: its path, a button that opens it, and
// the lines that change, numbered, removed in red and added in green.
func (a *App) editDiff(e ops.FileEdit, setting bool) {
	path := tilde(e.Path, a.Home)
	diff := e.PreviewDiff()
	ui.Row().Style(style.Gap(8), style.Padding(0, 20, 12, 20), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Padding(6, 10), style.Radius(7), style.Align(style.Center), style.BorderWidth(1), style.BorderColor(pal.ControlBorder)).Children(func() {
			ui.Icon(Icon("folder-open")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
			clipped(path).Style(style.FontSize(12.5))
		})
		if a.canOpenFile() && !e.New && !setting {
			ui.Button(locales.OpOpenFile()).Key("open:" + e.Path).OnClick(func() { a.openFile(e.Path) })
		}
	})
	operationDiff(path, diff)
}

func operationDiff(path string, diff []ops.DiffLine) {
	// A line replaced counts once, as the user sees it.
	removed, added := 0, 0
	for _, d := range diff {
		if d.Added {
			added++
		} else {
			removed++
		}
	}
	dialogSection(strings.ToUpper(locales.OpWillChange(max(removed, added))))
	operationDiffCard(path, diff)
}

func operationDiffCard(path string, diff []ops.DiffLine) {
	ui.Column().Style(style.Gap(2), style.Padding(6), style.Margin(0, 20, 14, 20), style.Radius(9), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line), style.Font(FontMono)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Padding(4, 10, 4, 10)).Children(func() {
			ui.Text("$").Style(style.FontSize(12), style.TextColor(pal.TextFaint))
			ui.Text(path).Style(style.FontSize(12))
		})
		diffRows(diff)
	})
}

// compareDiffCard renders a read-only line diff card for comparing two existing files.
func compareDiffCard(header string, diff []ops.DiffLine) {
	ui.Column().Style(style.Gap(2), style.Padding(6), style.Radius(9), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line), style.Font(FontMono)).Children(func() {
		if header != "" {
			ui.Row().Style(style.Gap(6), style.Padding(4, 10, 4, 10)).Children(func() {
				ui.Text(header).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
			})
		}
		diffRows(diff)
	})
}

func diffRows(diff []ops.DiffLine) {
	for _, d := range diff {
		mark, bg, fg := "-", pal.DangerSoft, pal.DangerText
		if d.Added {
			mark, bg, fg = "+", pal.SuccessSoft, pal.SuccessText
		}
		ui.Row().Style(style.Gap(10), style.Padding(7, 10), style.Radius(6), style.Align(style.Center), style.Background(bg)).Children(func() {
			ui.Text(strconv.Itoa(d.Line)).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.Width(24), style.NoShrink(true))
			tipIfTruncated(clipped(mark+" "+d.Text).Style(style.FontSize(12), style.TextColor(fg), style.Grow(1), style.MinWidth(0)), d.Text)
		})
	}
}

// kubeBulkPreview renders a compact, scrollable target list for bulk Kubernetes
// operations so long lists (e.g. 50+ resources) stay legible and keep the
// warning notes visible below without clipping against the dialog footer.
func kubeBulkPreview(steps []ops.Step) {
	if len(steps) == 0 || steps[0].Kube == nil {
		return
	}
	ui.Row().Style(style.Gap(8), style.Padding(14, 20, 8, 20), style.Align(style.Center)).Children(func() {
		ui.Text(strings.ToUpper(locales.KubeBulkTargets())).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
		ui.Text(strconv.Itoa(len(steps))).Style(style.FontSize(11), style.Font(FontMono), style.TextColor(pal.TextFaint))
		ui.Box().Style(style.Grow(1))
		ui.Row().Style(style.Gap(5), style.Padding(2, 8), style.Radius(6), style.Align(style.Center), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
			iconOrLogo("brand/kubernetes", 12, style.Palette.TextMuted)
			ui.Text(steps[0].Kube.Context()).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		})
	})
	numW := float32(20)
	if len(steps) >= 10 {
		numW = 26
	}
	ui.Column().Style(style.Margin(0, 20, 12, 20), style.Radius(9), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		ui.ScrollView().Key("op-kube-bulk-targets").Style(style.MaxHeight(260)).Children(func() {
			ui.Column().Children(func() {
				for i, step := range steps {
					if step.Kube == nil {
						continue
					}
					kind, target, ok := strings.Cut(step.Kube.Resource(), " ")
					if !ok {
						kind, target = "", step.Kube.Resource()
					}
					uid := step.Kube.UID()
					shortUID := uid
					if len(shortUID) > 8 {
						shortUID = shortUID[:8]
					}
					row := ui.Row().Key("kube-bulk-target-"+strconv.Itoa(i)).Style(style.Gap(8), style.Padding(7, 12), style.Align(style.Center))
					if i < len(steps)-1 {
						row.Style(style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line))
					}
					row.Children(func() {
						ui.Text(strconv.Itoa(i+1)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.Width(numW), style.NoShrink(true))
						if kind != "" {
							aiTag(kind, pal.Muted, style.Palette.TextMuted)
						}
						clippedTip(target, "", 12, 500).Style(style.Font(FontMono), style.Grow(1), style.MinWidth(0))
						if shortUID != "" {
							el := ui.Text(shortUID).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true), style.SingleLine(true))
							if uid != shortUID {
								el.Tooltip(uid)
							}
						}
					})
				}
			})
		})
	})
}

// operationSteps are the commands, numbered, each with its status once
// the operation started.
func operationSteps(steps []ops.Step, s ops.State, home string) {
	sharedDir := commonStepDir(steps)
	numW := float32(16)
	if len(steps) >= 10 {
		numW = 24
	}
	ui.Column().Style(style.Gap(2), style.Padding(6), style.Radius(9), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line), style.Margin(0, 20, 14, 20)).Children(func() {
		if sharedDir != "" {
			ui.Row().Style(style.Gap(6), style.Padding(4, 10, 6, 10), style.Align(style.Center)).Children(func() {
				ui.Icon(Icon("folder-open")).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(pal.TextFaint))
				clipped(tilde(sharedDir, home)).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
			})
		}
		for i, step := range steps {
			status := s.Steps[i]
			color := style.Palette.Text
			muted := s.Current >= 0 && (status == ops.Waiting || status == ops.Skipped)
			if muted {
				color = style.Palette.TextMuted
			}
			row := ui.Row().Style(style.Gap(10), style.Padding(8, 10), style.Radius(6), style.Align(style.Start))
			if s.Current < 0 || (!s.Phase.Over() && i == s.Current) {
				row.Style(style.Background(style.Palette.Background))
			}
			row.Children(func() {
				ui.Text(strconv.Itoa(i+1)).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint), style.Width(numW), style.NoShrink(true), style.Margin(2, 0, 0, 0))
				e, _, edit := stepEdit(step)
				shown := step.Shown()
				isCommand := !edit && step.Kube == nil && step.Skill == nil && step.Remove == "" &&
					(step.Instructions == nil || !step.Instructions.SharedCreatedInPlan) && len(shown) > 0
				command := displayCommandText(shown, home)
				if edit {
					command = locales.OpEditStep(tilde(e.Path, home))
				}
				if step.Instructions != nil && step.Instructions.SharedCreatedInPlan {
					native := tilde(step.Instructions.Observed.Native.Path, home)
					shared := tilde(step.Instructions.Observed.Shared.Path, home)
					if step.Instructions.Mode == "migrate-link" {
						command = locales.SharedInstructionsMigrateStep(native, shared)
					} else {
						command = locales.SharedInstructionsLinkStep(native, shared)
					}
				}
				if step.Skill != nil {
					command = locales.SkillInstallStep(tilde(step.Skill.Path, home))
				}
				if step.Remove != "" {
					command = locales.OpRemoveStep(tilde(step.Remove, home))
				}

				if step.Kube != nil && (s.Current < 0 || len(s.StepDetails) != 0) {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
						ui.Text(step.Kube.Resource()).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(color)).Selectable()
						text := step.Kube.UID()
						if i < len(s.StepDetails) && s.StepDetails[i] != "" {
							text = s.StepDetails[i]
						}
						ui.Text(text).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint)).Selectable()
					})
				} else {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
						if isCommand {
							commandRichText(shown, home, color, muted, 12)
						} else if command != "" {
							ui.Text(command).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(color)).Selectable()
						} else if step.Note != "" {
							ui.Text(step.Note).Style(style.FontSize(12), style.TextColor(color)).Selectable()
						}
						if step.Note != "" && (isCommand || command != "") {
							ui.Text(step.Note).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
						}
						if step.Dir != "" && sharedDir == "" {
							ui.Text(tilde(step.Dir, home)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
						}
						if i < len(s.StepDetails) && s.StepDetails[i] != "" {
							ui.Text(s.StepDetails[i]).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.DangerText)).Selectable()
						}
					})
				}

				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					if step.Admin && s.Current < 0 {
						aiTag(locales.OpTagAdmin(), pal.WarningSoft, pal.WarningText)
					}
					if edit && s.Current < 0 {
						aiTag(locales.OpTagFile(), pal.Muted, style.Palette.TextMuted)
					}
					if step.Remove != "" && s.Current < 0 {
						aiTag(locales.OpTagRemove(), pal.WarningSoft, pal.WarningText)
					}
					if s.Current < 0 && isCommand {
						commandCopyButton("op-copy-cmd:"+strconv.Itoa(i), shown)
					}
					if s.Current >= 0 {
						label, bg, fg := stepTag(status)
						aiTag(label, bg, fg).Style(colorFade)
					}
				})
			})
		}
	})
}

// stepTag is the label of a step's status and its colors.
func stepTag(st ops.StepStatus) (label string, bg, fg style.Color) {
	switch st {
	case ops.Busy:
		return locales.OpTagRunning(), pal.InfoSoft, pal.InfoText
	case ops.Done:
		return locales.OpTagDone(), pal.SuccessSoft, pal.SuccessText
	case ops.StepFailed:
		return locales.OpTagFailed(), pal.DangerSoft, pal.DangerText
	case ops.StepStopped:
		return locales.OpTagStopped(), pal.WarningSoft, pal.WarningText
	case ops.Skipped:
		return locales.OpTagSkipped(), pal.Muted, style.Palette.TextMuted
	}
	return locales.OpTagWaiting(), pal.Muted, style.Palette.TextMuted
}

// operationResult is below the steps: the output of the step running,
// the last lines of the one that failed, what changed or what stays.
func (a *App) operationResult(op *operation) {
	s := op.state
	if op.plan.KubeBulk {
		return
	}
	switch s.Phase {
	case ops.Running, ops.Verifying:
		command := ""
		if s.Current < len(op.plan.Steps) {
			command = displayCommandText(op.plan.Steps[s.Current].Shown(), a.Home)
		}
		dialogSection(locales.OpLog(command))
		logBlock(lastLines(s.Log, 8), style.Palette.TextMuted, "", false)
	case ops.Failed, ops.NotVerified:
		// A plan of file edits alone has no output to show.
		if len(s.Log) > 0 {
			dialogSection(locales.OpLastLines())
			logBlock(lastLines(s.Log, 5), pal.DangerText, locales.OpFullLog(), true)
		} else if s.Phase == ops.NotVerified && s.Err != "" && len(s.Restored)+len(s.Undone) == 0 {
			dialogSection(strings.ToUpper(locales.PrepareResultSection()))
			logBlock([]string{locales.OpNotVerifiedSummary(), s.Err}, pal.DangerText, "", true)
		}
	case ops.Succeeded:
		if len(op.plan.Changes) > 0 {
			dialogSection(strings.ToUpper(locales.OpChanged()))
			logBlock(op.plan.Changes, style.Palette.Text, "", true)
		}
		if op.needsTerminalRestart() {
			worthKnowingList([]ops.Note{{
				Title: locales.OpRestartTerminalTitle(),
				Text:  locales.OpRestartTerminalText(),
			}})
		}
	case ops.Stopped:
		done := 0
		for _, st := range s.Steps {
			if st == ops.Done {
				done++
			}
		}
		dialogSection(strings.ToUpper(locales.OpLeft()))
		var left []string
		switch {
		case len(s.Restored) > 0 || len(s.Undone) > 0:
		case done > 0:
			left = append(left, locales.OpLeftSteps(done))
		default:
			left = append(left, locales.OpLeftNone())
		}
		logBlock(append(left, a.restored(s)...), style.Palette.Text, "", true)
	}
	if (s.Phase == ops.Failed || s.Phase == ops.NotVerified) && len(s.Restored)+len(s.Undone) > 0 {
		dialogSection(strings.ToUpper(locales.OpLeft()))
		logBlock(a.restored(s), style.Palette.Text, "", true)
	}
}

// restored says which files came back from their copies and which
// undo commands ran.
func (a *App) restored(s ops.State) []string {
	var lines []string
	for _, path := range s.Restored {
		lines = append(lines, locales.OpRestored(tilde(path, a.Home)))
	}
	for _, cmd := range s.Undone {
		lines = append(lines, locales.OpUndone(cmd))
	}
	return lines
}

// logLine is a line of output: whole when wrap, else cut to one line.
func logLine(line string, wrap bool) ui.Element {
	if wrap {
		return ui.Text(line)
	}
	return clipped(line)
}

// offlineRe finds the host curl could not reach in its error.
var offlineRe = regexp.MustCompile(`(?:Failed to connect to|Could not resolve host:) ([^\s:]+)`)

// failReason says why the plan's step failed: the error, the line its
// command printed last, or its exit code. A download that found no
// network says so.
func failReason(s ops.State) string {
	if s.Err != "" {
		return s.Err
	}
	for _, line := range slices.Backward(s.Log) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "$ ") {
			break
		}
		// Docker's and kubectl's usage hint after any error says nothing.
		if line == "" || strings.HasSuffix(line, "--help' for more information") {
			continue
		}
		if m := offlineRe.FindStringSubmatch(line); m != nil {
			return locales.OpOffline(m[1])
		}
		return strings.TrimSuffix(line, ".")
	}
	return exitCode(s.ExitCode)
}

// exitCode says a step's exit code, in hex where it is one of Windows'
// HRESULTs, as WinGet's 0x8a150110, which its documentation lists so.
func exitCode(code int) string {
	if code < 0 || code > 255 {
		hex := fmt.Sprintf("%#x", uint32(code))
		if why := wingetError(uint32(code)); why != "" {
			return why + " (" + hex + ")"
		}
		return locales.OpExitCodeHex(hex)
	}
	return locales.OpExitCode(code)
}

// wingetError says what WinGet's install error code means, as its
// documentation lists them; "" for the others. A Windows permission
// prompt nobody answered ends as a cancel.
func wingetError(code uint32) string {
	switch code {
	case 0x8a15010c:
		return locales.WingetCancelled()
	case 0x8a150110, 0x8a150104:
		return locales.WingetDependencies()
	case 0x8a150107:
		return locales.WingetNoNetwork()
	case 0x8a150101, 0x8a150103, 0x8a150111:
		return locales.WingetInUse()
	case 0x8a150109, 0x8a15010a:
		return locales.WingetReboot()
	case 0x8a150105:
		return locales.WingetDiskFull()
	}
	return ""
}

// lastLines returns the last n of lines.
func lastLines(lines []string, n int) []string {
	return lines[max(len(lines)-n, 0):]
}

// logBlock is lines of output in a mono block, with a footnote under them;
// wrap shows each line whole, as a step's error, where output that runs
// keeps a line each.
func logBlock(lines []string, color style.Color, footnote string, wrap bool) {
	ui.Column().Style(style.Gap(6), style.Padding(12, 14), style.Margin(0, 20, 14, 20), style.Radius(9), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line), style.Font(FontMono)).Children(func() {
		if len(lines) == 0 {
			ui.Text("…").Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
		}
		for _, line := range lines {
			logLine(line, wrap).Style(style.FontSize(11.5), style.TextColor(color))
		}
		if footnote != "" {
			ui.Text(footnote).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
		}
	})
}

// operationButtons are the dialog's actions for where the operation is.
func (a *App) operationButtons(op *operation) {
	c := ui.Current()
	if op.project != nil && (!op.started && len(op.plan.Steps) == 0 || op.started && op.state.Phase.Over()) {
		a.projectPreparationButtons(op)
		return
	}
	openJournal := func() {
		if a.canOpenFile() && a.JournalPath != "" {
			a.openFile(a.JournalPath)
		}
	}
	hide := func() {
		op.open = false
		if !op.started {
			a.reportOperationProposal(op, proposals.StatusRejected, "dismissed by user")
		}
		a.NotifyOps()
	}
	switch {
	case !op.started && op.blockedDockerRemoval():
		ui.PrimaryButton(locales.OpClose()).Key("op-close").Style(style.Height(controlHeight)).OnClick(hide)
	case !op.started:
		ui.Button(locales.Cancel()).Key("op-cancel").Style(style.Height(controlHeight)).OnClick(hide)
		action := op.plan.Action
		if action == "" {
			action = locales.OpRun()
		}
		canRun := a.RunPlan != nil && op.canConfirm()
		button := ui.PrimaryButton(action).Key("op-run").Style(style.Height(controlHeight)).Disabled(!canRun).
			OnClick(a.startOperation)
		if (op.kubeChange() != nil && op.kubeChange().DeletesResource()) ||
			op.plan.DockerAction == ops.DockerResourceRemove ||
			(op.plan.KubeBulk && len(op.plan.Steps) > 0 && op.plan.Steps[0].Kube != nil && op.plan.Steps[0].Kube.DeletesResource()) {
			button.Style(
				style.Background(style.Palette.Danger),
				style.Hover(style.Background(style.Palette.Danger.Alpha(0.88))),
				style.Disabled(style.Background(style.Palette.Danger)),
			)
		}
	case !op.state.Phase.Over():
		ui.Button(locales.OpHide()).Key("op-hide").Style(style.Height(controlHeight)).OnClick(hide)
		ui.Button(locales.OpStop()).Key("op-stop").Style(style.Height(controlHeight), style.TextColor(style.Palette.Danger)).
			Disabled(op.state.Phase.Over() || op.stop == nil).OnClick(func() {
			if op.stop != nil {
				op.stop()
			}
		})
	case op.state.Phase == ops.Succeeded:
		if path := operationOpenableFile(op.plan.Steps); path != "" && a.canOpenFile() {
			ui.Button(locales.OpenInEditor()).Key("op-open-file").Style(style.Height(controlHeight)).OnClick(func() { a.openFile(path) })
		}
		if a.JournalPath != "" && a.canOpenFile() {
			ui.Button(locales.OpOpenJournal()).Key("op-journal").Style(style.Height(controlHeight)).OnClick(openJournal)
		}
		ui.PrimaryButton(locales.OpDone()).Key("op-done").Style(style.Height(controlHeight)).OnClick(hide)
	case op.kubeChange() != nil || op.plan.KubeBulk || op.plan.DockerContainers() || op.plan.DockerAction == ops.DockerResourceRemove:
		ui.PrimaryButton(locales.OpClose()).Key("op-close").Style(style.Height(controlHeight)).OnClick(hide)
	case op.state.Phase == ops.Stopped:
		ui.Button(locales.OpClose()).Key("op-close").Style(style.Height(controlHeight)).OnClick(hide)
		ui.PrimaryButton(locales.OpRestart()).Key("op-again").Style(style.Height(controlHeight)).OnClick(a.startOperation)
	default:
		if op.state.InstructionCopyAvailable && a.BuildPlan != nil {
			if agent := op.instructionAgent(); agent != "" {
				ui.Button(locales.GlobalInstructionsCopy()).Key("op-instructions-copy").Style(style.Height(controlHeight)).OnClick(func() { a.globalInstructionPlan(agent, "copy", "") })
			}
		}
		ui.Button(locales.OpCopyLog()).Key("op-copy").Style(style.Height(controlHeight)).OnClick(func() {
			log := strings.Join(op.state.Log, "\n")
			if log == "" && op.state.FileChanged {
				log = tilde(op.state.Err, a.Home)
			}
			c.WriteClipboard(log)
			c.Toast(locales.OpLogCopied())
		})
		if op.state.FileChanged {
			ui.PrimaryButton(locales.OpClose()).Key("op-close").Style(style.Height(controlHeight)).OnClick(hide)
		} else {
			ui.PrimaryButton(locales.OpRetry()).Key("op-again").Style(style.Height(controlHeight)).OnClick(a.startOperation)
		}
	}
}

func (op *operation) blockedDockerRemoval() bool {
	return len(op.plan.Steps) == 0 && (op.plan.DockerAction == ops.DockerImageRemove || op.plan.DockerAction == ops.DockerResourceRemove)
}

func (op *operation) instructionAgent() string {
	for _, s := range op.plan.Steps {
		if s.Instructions != nil {
			if s.Instructions.Agent != "" {
				return s.Instructions.Agent
			}
			return "codex"
		}
	}
	return ""
}

func (op *operation) canConfirm() bool {
	if op.blockedDockerRemoval() {
		return false
	}
	change := op.kubeChange()
	return change == nil || change.Manifests == nil || change.Manifests.Changes() > 0
}

// operationToast is the operation running hidden: its step and progress,
// to show it again or stop it.
func (a *App) operationToast() {
	ui.Overlay(func() {
		ui.Column().Key("op-toast").Style(
			style.Position(style.Absolute), style.Right(16), style.Bottom(16), style.Width(360),
			style.Gap(8), style.Padding(14, 16), style.Radius(12),
			style.BorderWidth(1), style.BorderColor(pal.Divider),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: colorMenuShadowFar}),
			bulkBarEnter,
		).Material(glass.Glass{Tint: pal.SidebarTint}).Children(func() {
			ui.Row().Style(style.Gap(12), style.Align(style.Start)).Children(func() {
				ui.Box().Style(style.Width(28), style.Height(28), style.Radius(7), style.Background(pal.InfoSoft), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
					spinIcon("refresh-cw", 15, pal.Info, true)
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(func() string {
						a.readOps()
						if a.op == nil {
							return ""
						}
						return a.op.plan.Title + "…"
					}).Style(style.FontSize(13.5), style.FontWeight(600))
					ui.Text(func() string {
						a.readOps()
						a.readGeneral()
						op := a.op
						if op == nil {
							return ""
						}
						// The wizard's installation counts its tools, as its page.
						if op == a.setup.op && len(a.setup.parts) > 0 {
							i := a.setupCurrent()
							return locales.SetupToastStep(i+1, len(a.setup.parts), setupTitle(a.setup.parts[i].Tool))
						}
						return a.operationCaption(op)
					}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					a.operationProgressFor(func() *operation { return a.op }).Style(style.Margin(6, 0, 4, 0))
					ui.Row().Style(style.Gap(8)).Children(func() {
						ui.Button(locales.OpShow()).Key("op-toast-show").Style(style.Height(controlHeight)).OnClick(func() {
							if a.op != nil {
								a.showOperation(a.op)
							}
						})
						ui.Button(locales.OpStop()).Key("op-toast-stop").Style(style.Height(controlHeight)).
							Disabled(func() bool {
								a.readOps()
								return a.op == nil || a.op.state.Phase.Over() || a.op.stop == nil
							}).OnClick(func() {
							if a.op != nil && a.op.stop != nil {
								a.op.stop()
							}
						})
					})
				})
			})
		})
	})
}
