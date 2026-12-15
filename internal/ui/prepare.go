package ui

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/versions"
	"github.com/Blinks44/hearth/locales"
)

const uvProjectGuideURL = "https://docs.astral.sh/uv/guides/projects/"

// preparing belongs to one request. Workers publish only through BuildPlan's
// UI callback; replacing the request cancels it and rejects its stale result.
type preparing struct {
	dir    string
	open   bool
	cancel context.CancelFunc
}

type projectOutcomeKind int

const (
	outcomePlan projectOutcomeKind = iota
	outcomeRunning
	outcomeChecking
	outcomeReady
	outcomeNeedsAction
	outcomeAlreadyInstalled
	outcomeConflict
	outcomeUnknown
	outcomeReadErr
	outcomeNoRequirements
	outcomeFailed
	outcomeStopped
	outcomeUnverified
)

type statusTone int

const (
	statusOK statusTone = iota
	statusWarn
	statusError
	statusSkipped
	statusFile
	statusBusy
)

type statusRowAction struct {
	key     string
	label   string
	onClick func()
}

type statusRow struct {
	key     string
	tone    statusTone
	title   string
	detail  string
	cmd     []string
	cmdHome string
	mono    string
	actions []statusRowAction
}

// CancelPreparation ends a pending read when the window closes.
func (a *App) CancelPreparation() {
	if a.preparing != nil {
		a.preparing.cancel()
		a.preparing = nil
		a.NotifyOps()
	}
}

func (a *App) prepareProject(dir string) {
	a.prepareProjectWithOrigin(dir, "")
}

func (a *App) prepareProjectWithOrigin(dir, origin string) {
	if a.op.running() {
		a.op.open = true
		a.NotifyOps()
		return
	}
	if a.BuildPlan == nil || a.Snapshot == nil {
		return
	}
	a.CancelPreparation()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	request := &preparing{dir: dir, open: true, cancel: cancel}
	a.preparing = request
	a.NotifyOps()
	// Capture immutable data now. No view state is read from the worker.
	snapshot := *a.Snapshot
	input := ops.ProjectInput{Snapshot: &snapshot, Releases: a.projectReleases(), Lines: a.nodeLines(), Setup: a.setupHere(), Title: toolTitle, Detect: a.DetectTool}
	var requestResult ops.ProjectPreparation
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		defer cancel()
		input.Project = projects.Read(dir)
		if len(input.Project.Errs) > 0 {
			return ops.Plan{}, input.Project.Errs[0]
		}
		if input.Detect != nil {
			var tools []string
			for _, req := range input.Project.Requirements {
				if !slices.Contains(tools, req.Tool) {
					tools = append(tools, req.Tool)
				}
			}
			// Never mutate the snapshot owned by the UI.
			snapshot.Tools = slices.Clone(snapshot.Tools)
			for _, tool := range tools {
				if ctx.Err() != nil {
					return ops.Plan{}, ctx.Err()
				}
				st, err := input.Detect(ctx, tool)
				st.Tool = tool
				if err != nil {
					st.Err = err.Error()
				}
				i := slices.IndexFunc(snapshot.Tools, func(s inventory.ToolState) bool { return s.Tool == tool })
				if i < 0 {
					snapshot.Tools = append(snapshot.Tools, st)
				} else {
					snapshot.Tools[i] = st
				}
				input.Setup.Have[tool] = len(st.Installations) > 0 && st.Err == ""
			}
		}
		result, err := ops.PrepareProject(input, env)
		if ctx.Err() != nil {
			return ops.Plan{}, ctx.Err()
		}
		// The result is delivered by the completion callback, before the dialog
		// becomes visible; no application state crosses the worker boundary.
		requestResult = result
		return result.Plan, err
	}, func(p ops.Plan, err error) {
		if a.preparing != request {
			return
		}
		a.preparing = nil
		a.NotifyOps()
		if !request.open {
			return
		}
		if slices.IndexFunc(a.Projects, func(p projects.Project) bool { return p.Dir == dir }) < 0 {
			a.planErr = locales.PrepareMissingProject()
			a.Notify()
			return
		}
		if err != nil {
			// Keep the folder and retry actions available even when parsing fails.
			why := locales.PrepareReadErrors()
			if origin != "" {
				why = origin + "\n\n" + why
			}
			p = ops.Plan{Title: locales.PrepareTitle(filepath.Base(dir)), Why: why}
			a.Propose(p)
			a.op.project = &ops.ProjectPreparation{
				Project: projects.Project{Dir: dir},
				ReadErr: err.Error(),
				Items:   []ops.ProjectItem{{Title: locales.PrepareReadErrors(), Text: err.Error(), Kind: ops.ProjectUnknown}},
			}
			a.NotifyOps()
			return
		}
		if origin != "" {
			if p.Why != "" {
				p.Why = origin + "\n\n" + p.Why
			} else {
				p.Why = origin
			}
		}
		a.Propose(p)
		a.op.project = &requestResult
		a.NotifyOps()
	})
}

func (a *App) projectReleases() map[string][]string {
	out := map[string][]string{}
	if a.NodeVersions != nil {
		for _, r := range a.NodeVersions.Releases {
			out["node"] = append(out["node"], r.Version)
		}
	}
	if a.GoVersions != nil {
		out["go"] = slices.Clone(a.GoVersions.Releases)
	}
	for _, c := range []struct {
		tool   string
		cycles *versions.Cycles
	}{{"python", a.PythonVersions}, {"php", a.PHPVersions}, {"ruby", a.RubyVersions}, {"java", a.JavaVersions}, {"rust", a.RustVersions}} {
		if c.cycles != nil {
			for _, l := range c.cycles.Lines {
				out[c.tool] = append(out[c.tool], l.Latest)
			}
		}
	}
	if a.BunLatest != nil {
		out["bun"] = []string{a.BunLatest.Version}
	}
	if a.JSVersions != nil {
		out["npm"] = []string{a.JSVersions.Npm.Version}
		out["pnpm"] = []string{a.JSVersions.Pnpm.Version}
		out["yarn"] = []string{a.JSVersions.Yarn.Version}
	}
	if a.DotnetVersions != nil {
		for _, l := range a.DotnetVersions.Lines {
			if l.Version != "" {
				out["dotnet"] = append(out["dotnet"], l.Version)
			}
		}
	}
	return out
}

func (a *App) projectPostAssessment(op *operation) *ops.ProjectPreparation {
	if op.project == nil || !op.started || !op.state.Phase.Over() || op.rescanning(a) || !op.hasFreshSnapshot(a) {
		return nil
	}
	proj := op.project.Project
	if i := slices.IndexFunc(a.Projects, func(p projects.Project) bool { return p.Dir == proj.Dir }); i >= 0 {
		proj = a.Projects[i]
	}
	assessed := ops.AssessProject(ops.ProjectInput{
		Project:  proj,
		Snapshot: a.Snapshot,
		Releases: a.projectReleases(),
		Lines:    a.nodeLines(),
		Title:    toolTitle,
	})
	return &assessed
}

func (a *App) projectOutcome(op *operation) (projectOutcomeKind, *ops.ProjectPreparation) {
	if op.project == nil {
		return outcomePlan, nil
	}
	if !op.started {
		if len(op.plan.Steps) > 0 {
			return outcomePlan, op.project
		}
		if op.project.ReadErr != "" {
			return outcomeReadErr, op.project
		}
		if len(op.project.Items) == 0 {
			return outcomeNoRequirements, op.project
		}
		return classifyItemsOutcome(op.project.Items, false), op.project
	}
	if !op.state.Phase.Over() {
		return outcomeRunning, op.project
	}
	post := a.projectPostAssessment(op)
	switch op.state.Phase {
	case ops.NotVerified:
		return outcomeUnverified, post
	case ops.Failed:
		return outcomeFailed, post
	case ops.Stopped:
		return outcomeStopped, post
	case ops.Succeeded:
		if op.rescanning(a) {
			return outcomeChecking, nil
		}
		if post == nil {
			// Successful commands alone never prove project readiness.
			return outcomeUnverified, nil
		}
		if len(post.Items) == 0 {
			return outcomeNoRequirements, post
		}
		return classifyItemsOutcome(post.Items, true), post
	}
	return outcomeUnverified, post
}

func classifyItemsOutcome(items []ops.ProjectItem, afterRun bool) projectOutcomeKind {
	allReady := len(items) > 0
	hasConflict := false
	hasUnknown := false
	hasNeedsSelection := false
	for _, item := range items {
		switch item.Kind {
		case ops.ProjectReady:
		case ops.ProjectConflict:
			allReady, hasConflict = false, true
		case ops.ProjectUnknown, ops.ProjectUnchecked:
			allReady, hasUnknown = false, true
		case ops.ProjectNeedsSelection:
			allReady, hasNeedsSelection = false, true
		default:
			allReady = false
		}
	}
	if allReady {
		return outcomeReady
	}
	if afterRun {
		return outcomeNeedsAction
	}
	switch {
	case hasConflict:
		return outcomeConflict
	case hasUnknown:
		return outcomeUnknown
	case hasNeedsSelection:
		return outcomeAlreadyInstalled
	default:
		return outcomeNeedsAction
	}
}

func (a *App) projectTitle(op *operation) string {
	outcome, _ := a.projectOutcome(op)
	switch outcome {
	case outcomeReady:
		return locales.PrepareResultReadyTitle()
	case outcomeNeedsAction:
		if op.started {
			return locales.PrepareResultActionsTitle()
		}
		return op.plan.Title
	case outcomeAlreadyInstalled:
		return locales.PrepareAlreadyInstalledTitle()
	case outcomeConflict:
		return locales.PrepareConflictTitle()
	case outcomeUnknown:
		return locales.PrepareUnknownTitle()
	case outcomeChecking:
		return locales.PrepareResultCheckingTitle()
	case outcomeUnverified:
		return locales.PrepareResultUnverifiedTitle()
	case outcomeStopped:
		return locales.PrepareResultStoppedTitle()
	case outcomeFailed:
		if slices.Contains(op.state.Steps, ops.Done) {
			return locales.PrepareResultPartialTitle()
		}
		return locales.PrepareResultFailedTitle()
	default:
		return op.plan.Title
	}
}

func (a *App) projectCaption(op *operation) string {
	name := filepath.Base(op.project.Project.Dir)
	outcome, _ := a.projectOutcome(op)
	switch outcome {
	case outcomePlan:
		return op.plan.Why
	case outcomeReady:
		return locales.PrepareResultReadySubtitle(name)
	case outcomeNeedsAction:
		if op.started {
			return locales.PrepareResultActionsSubtitle(name)
		}
		return op.plan.Why
	case outcomeAlreadyInstalled:
		return locales.PrepareAlreadyInstalledSubtitle(name)
	case outcomeConflict:
		return locales.PrepareConflictSubtitle(name)
	case outcomeUnknown:
		return locales.PrepareUnknownSubtitle(name)
	case outcomeReadErr:
		return locales.PrepareReadErrors()
	case outcomeNoRequirements:
		return locales.PrepareNoRequirements()
	case outcomeChecking:
		return locales.PrepareResultCheckingSubtitle(name)
	case outcomeUnverified:
		if op.state.Err != "" {
			return name + " · " + op.state.Err
		}
		return locales.PrepareResultUnverifiedSubtitle(name)
	case outcomeFailed:
		n := op.state.Current + 1
		if op.state.FileChanged {
			return locales.OpFileChanged()
		}
		return name + " · " + locales.OpFailed(n, failReason(op.state))
	case outcomeStopped:
		n := op.state.Current + 1
		if !slices.Contains(op.state.Steps, ops.StepStopped) {
			return name + " · " + locales.OpCheckStopped()
		}
		return name + " · " + locales.OpStopped(n)
	default:
		return op.plan.Why
	}
}

func (a *App) preparationView() {
	openSig := boundSignal(func() bool {
		a.readOps()
		return a.preparing != nil && a.preparing.open
	}, func(v bool) {
		if !v && a.preparing != nil {
			a.preparing.open = false
			a.CancelPreparation()
		}
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		request := a.preparing
		if request == nil {
			return
		}
		closePrep := func() {
			request.open = false
			a.CancelPreparation()
		}
		styleDialogPanel(backdrop, panel, 440)
		ui.Column().Children(func() {
			dialogHeader(locales.PrepareTitle(filepath.Base(request.dir)), "", "prepare-x", closePrep)
			ui.Row().Style(style.Padding(16, dialogPadX), style.Gap(8), style.Align(style.Center)).Children(func() {
				spinIcon("refresh-cw", 14, style.Palette.Accent, true)
				ui.Text(locales.PrepareChecking()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
			})
			dialogFooter(func() {
				ui.Button(locales.Cancel()).Key("prepare-cancel").Style(style.Height(controlHeight)).
					OnClick(closePrep)
			})
		})
	})
}

func (a *App) projectPreparationItems(p *ops.ProjectPreparation, before bool) {
	dialogSection(locales.PrepareItems())
	if before {
		ui.Text(locales.PrepareBefore()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Padding(4, 20, 8, 20))
	}
	if len(p.Items) == 0 {
		ui.Text(locales.PrepareNoRequirements()).Style(style.FontSize(12), style.Padding(10, 20))
		return
	}
	rows := a.itemStatusRows(p, before)
	statusListCard("", rows)
}

func (a *App) projectNoPlanBody(op *operation) {
	outcome, p := a.projectOutcome(op)
	if p == nil {
		return
	}
	switch outcome {
	case outcomeReadErr:
		dialogSection(strings.ToUpper(locales.PrepareResultSection()))
		statusListCard("", []statusRow{{
			key:    "read-err",
			tone:   statusError,
			title:  locales.PrepareReadErrors(),
			detail: p.ReadErr,
		}})
		return
	case outcomeNoRequirements:
		dialogSection(locales.PrepareItems())
		statusListCard("", []statusRow{{
			key:   "no-req",
			tone:  statusWarn,
			title: locales.PrepareNoRequirements(),
		}})
		return
	case outcomeReady:
		a.projectReadyBody(p, false)
		return
	}
	// Source files with direct Open buttons, then item statuses, then Worth Knowing.
	if srcRows := a.projectSourceRows(p); len(srcRows) > 0 {
		dialogSection(strings.ToUpper(locales.PrepareSourcesSection()))
		statusListCard("", srcRows)
	}
	dialogSection(locales.PrepareItems())
	statusListCard("", a.itemStatusRows(p, false))
	var notes []ops.Note
	switch outcome {
	case outcomeConflict:
		notes = append(notes, ops.Note{Title: locales.PrepareConflictNoteTitle(), Text: locales.PrepareConflictNoteText()})
	case outcomeAlreadyInstalled:
		notes = append(notes, a.selectionSummaryNotes(p.Items)...)
		notes = append(notes, ops.Note{Title: locales.PrepareGlobalUnchangedTitle(), Text: locales.PrepareGlobalUnchangedText()})
	default:
		notes = append(notes, a.selectionSummaryNotes(p.Items)...)
	}
	notes = append(notes, ops.Note{Title: locales.PrepareDepsNoteTitle(), Text: locales.PrepareDepsNoteText()})
	worthKnowingList(notes)
}

func (a *App) projectResultView(op *operation) {
	outcome, post := a.projectOutcome(op)
	s := op.state
	switch outcome {
	case outcomeChecking:
		dialogSection(strings.ToUpper(locales.PrepareResultSection()))
		rows := a.stepStatusRows(op.plan.Steps, s)
		rows = append(rows, statusRow{
			key:   "rescan-busy",
			tone:  statusBusy,
			title: locales.PrepareResultCheckingTitle(),
		})
		statusListCard(locales.PrepareCommandsNotReadiness(), rows)
	case outcomeReady:
		a.projectReadyBody(post, true)
	case outcomeNeedsAction:
		dialogSection(strings.ToUpper(locales.PrepareResultSection()))
		statusListCard(locales.PrepareConfirmedCaption(), a.itemStatusRows(post, false))
		notes := a.selectionSummaryNotes(post.Items)
		notes = append(notes,
			ops.Note{Title: locales.PrepareTerminalNoteTitle(), Text: locales.PrepareTerminalNoteText()},
			ops.Note{Title: locales.PrepareDepsNoteTitle(), Text: locales.PrepareDepsNoteText()},
		)
		worthKnowingList(notes)
	case outcomeNoRequirements:
		dialogSection(strings.ToUpper(locales.PrepareResultSection()))
		statusListCard(locales.PrepareConfirmedCaption(), []statusRow{{
			key:   "no-req-post",
			tone:  statusWarn,
			title: locales.PrepareNoRequirements(),
		}})
	case outcomeUnverified:
		dialogSection(strings.ToUpper(locales.PrepareResultSection()))
		rows := a.stepStatusRows(op.plan.Steps, s)
		if s.Err != "" {
			rows = append(rows, statusRow{
				key:   "verify-err",
				tone:  statusError,
				title: s.Err,
			})
		}
		statusListCard(locales.PrepareCommandsNotReadiness(), rows)
		if len(s.Log) > 0 {
			dialogSection(locales.OpLastLines())
			logBlock(lastLines(s.Log, 5), pal.DangerText, locales.OpFullLog(), true)
		}
		notes := []ops.Note{
			{Title: locales.PrepareUnverifiedNoteTitle(), Text: locales.PrepareUnverifiedNoteText()},
		}
		if len(s.Restored)+len(s.Undone) > 0 {
			notes = append(notes, ops.Note{Title: locales.OpLeft(), Text: strings.Join(a.restored(s), "\n")})
		}
		notes = append(notes, ops.Note{Title: locales.PrepareDepsNoteTitle(), Text: locales.PrepareDepsNoteText()})
		worthKnowingList(notes)
	case outcomeFailed:
		dialogSection(strings.ToUpper(locales.PrepareResultSection()))
		rows := a.stepStatusRows(op.plan.Steps, s)
		if post != nil {
			rows = append(rows, a.itemStatusRows(post, false)...)
		} else {
			rows = append(rows, a.itemToolShortcutRows(op.project)...)
		}
		statusListCard("", rows)
		if len(s.Log) > 0 {
			dialogSection(locales.OpLastLines())
			logBlock(lastLines(s.Log, 5), pal.DangerText, locales.OpFullLog(), true)
		}
		var notes []ops.Note
		if slices.Contains(s.Steps, ops.Done) {
			notes = append(notes, ops.Note{Title: locales.PrepareKeepInstalledNoteTitle(), Text: locales.PrepareKeepInstalledNoteText()})
		}
		if len(s.Restored)+len(s.Undone) > 0 {
			notes = append(notes, ops.Note{Title: locales.OpLeft(), Text: strings.Join(a.restored(s), "\n")})
		}
		notes = append(notes, ops.Note{Title: locales.PrepareContinueNoteTitle(), Text: locales.PrepareContinueNoteText()})
		worthKnowingList(notes)
	case outcomeStopped:
		dialogSection(strings.ToUpper(locales.PrepareResultSection()))
		rows := a.stepStatusRows(op.plan.Steps, s)
		if post != nil {
			rows = append(rows, a.itemStatusRows(post, false)...)
		}
		statusListCard("", rows)
		var notes []ops.Note
		if slices.Contains(s.Steps, ops.Done) {
			notes = append(notes, ops.Note{Title: locales.PrepareKeepInstalledNoteTitle(), Text: locales.PrepareKeepInstalledNoteText()})
		}
		if len(s.Restored)+len(s.Undone) > 0 {
			notes = append(notes, ops.Note{Title: locales.OpLeft(), Text: strings.Join(a.restored(s), "\n")})
		}
		notes = append(notes, ops.Note{Title: locales.PrepareContinueNoteTitle(), Text: locales.PrepareContinueNoteText()})
		worthKnowingList(notes)
	}
}

func (a *App) projectReadyBody(p *ops.ProjectPreparation, afterRun bool) {
	dialogSection(strings.ToUpper(locales.PrepareConfirmedSection()))
	caption := ""
	if afterRun {
		caption = locales.PrepareConfirmedCaption()
	}
	statusListCard(caption, a.itemStatusRows(p, false))
	notes := []ops.Note{
		{Title: locales.PrepareTerminalNoteTitle(), Text: locales.PrepareTerminalNoteText()},
		{Title: locales.PrepareDepsNoteTitle(), Text: locales.PrepareDepsNoteText()},
	}
	worthKnowingList(notes)
}

func (a *App) projectSourceRows(p *ops.ProjectPreparation) []statusRow {
	var rows []statusRow
	seen := map[string]bool{}
	for _, item := range p.Items {
		for i, src := range item.Sources {
			key := src.File + "|" + src.Key + "|" + src.Want
			if seen[key] {
				continue
			}
			seen[key] = true
			title := src.File
			if src.Key != "" {
				title += " · " + src.Key
			}
			if src.Want != "" {
				title += " → " + src.Want
			}
			var actions []statusRowAction
			if a.Shell != nil {
				file := src.File
				actions = append(actions, statusRowAction{
					key:     "source-open:" + item.Tool + ":" + file + ":" + strconv.Itoa(i),
					label:   locales.PrepareOpenSource(),
					onClick: func() { a.openFile(filepath.Join(p.Project.Dir, file)) },
				})
			}
			rows = append(rows, statusRow{
				key:     "source:" + item.Tool + ":" + fileKey(src, i),
				tone:    statusFile,
				title:   title,
				detail:  src.Err,
				actions: actions,
			})
		}
	}
	return rows
}

func fileKey(src ops.ProjectSource, i int) string {
	return src.File + ":" + src.Key + ":" + strconv.Itoa(i)
}

func (a *App) itemStatusRows(p *ops.ProjectPreparation, before bool) []statusRow {
	c := ui.Current()
	rows := make([]statusRow, 0, len(p.Items))
	for i, item := range p.Items {
		tone := itemStatusTone(item, before)
		title := itemStatusTitle(item)
		var detailParts []string
		if src := ops.ProjectSources(p.Project, item.Tool); src != "" {
			detailParts = append(detailParts, src)
		}
		if item.Kind == ops.ProjectNeedsSelection {
			if item.Selected != "" {
				detailParts = append(detailParts, locales.PrepareFolderCurrentlySelects(item.Title, item.Selected))
			} else {
				detailParts = append(detailParts, locales.PrepareFolderNoneSelected(item.Title))
			}
		}
		if item.Text != "" && item.Text != title {
			detailParts = append(detailParts, item.Text)
		}
		if item.Tool == "python" && item.Kind != ops.ProjectReady {
			detailParts = append(detailParts, locales.PreparePythonNote())
		}
		mono := item.Config
		var actions []statusRowAction
		if len(item.Command) > 0 {
			command := ops.Command(item.Command)
			actions = append(actions, statusRowAction{
				key:     "prepare-copy:" + item.Tool + ":" + strconv.Itoa(i),
				label:   locales.PrepareCopy(),
				onClick: func() { c.WriteClipboard(command); c.Toast(locales.PrepareCopied()) },
			})
		}
		if item.Config != "" {
			cfg := item.Config
			actions = append(actions, statusRowAction{
				key:     "prepare-setting:" + item.Tool + ":" + strconv.Itoa(i),
				label:   locales.PrepareCopySetting(),
				onClick: func() { c.WriteClipboard(cfg); c.Toast(locales.PrepareSettingCopied()) },
			})
		}
		if item.Tool == "python" {
			actions = append(actions, statusRowAction{
				key:     "prepare-python-guide:" + strconv.Itoa(i),
				label:   locales.PrepareGuide(),
				onClick: func() { c.OpenURL(uvProjectGuideURL) },
			})
		}
		if item.Tool != "" && item.Kind != ops.ProjectReady {
			tool := item.Tool
			actions = append(actions, statusRowAction{
				key:   "prepare-tool:" + tool + ":" + strconv.Itoa(i),
				label: locales.PrepareOpenTool(),
				onClick: func() {
					if a.op != nil {
						a.op.open = false
						a.NotifyOps()
					}
					a.Go(projectToolPath(tool))
				},
			})
		}
		if a.Shell != nil && before {
			for _, file := range item.Files {
				actions = append(actions, statusRowAction{
					key:     "prepare-file:" + item.Tool + ":" + file,
					label:   file,
					onClick: func() { a.openFile(filepath.Join(p.Project.Dir, file)) },
				})
			}
		}
		rows = append(rows, statusRow{
			key:     "prepare-item:" + item.Tool + ":" + strconv.Itoa(i),
			tone:    tone,
			title:   title,
			detail:  strings.Join(detailParts, "\n"),
			cmd:     item.Command,
			cmdHome: a.Home,
			mono:    mono,
			actions: actions,
		})
	}
	return rows
}

func (a *App) itemToolShortcutRows(p *ops.ProjectPreparation) []statusRow {
	var rows []statusRow
	for i, item := range p.Items {
		if item.Tool == "" || item.Kind == ops.ProjectReady {
			continue
		}
		tool := item.Tool
		rows = append(rows, statusRow{
			key:   "fail-tool:" + tool + ":" + strconv.Itoa(i),
			tone:  statusWarn,
			title: item.Title + withSpace(item.Version),
			actions: []statusRowAction{{
				key:   "fail-open-tool:" + tool + ":" + strconv.Itoa(i),
				label: locales.PrepareOpenTool(),
				onClick: func() {
					if a.op != nil {
						a.op.open = false
						a.NotifyOps()
					}
					a.Go(projectToolPath(tool))
				},
			}},
		})
	}
	return rows
}

func itemStatusTone(item ops.ProjectItem, before bool) statusTone {
	if before {
		return statusWarn
	}
	switch item.Kind {
	case ops.ProjectReady:
		return statusOK
	case ops.ProjectConflict, ops.ProjectUnknown, ops.ProjectUnchecked:
		return statusError
	default:
		return statusWarn
	}
}

func itemStatusTitle(item ops.ProjectItem) string {
	switch item.Kind {
	case ops.ProjectReady:
		if item.Tool == "docker" {
			if item.SelectedEngine != "" {
				return locales.PrepareDockerEngineAnswers(item.SelectedEngine)
			}
			return locales.PrepareDockerReady()
		}
		if item.Selected != "" {
			return locales.PrepareFolderSelects(item.Title, item.Selected)
		}
		return locales.PrepareReady(item.Title + withSpace(item.Version))
	case ops.ProjectNeedsSelection:
		if item.Manager != "" && item.Version != "" {
			return locales.PrepareInstalledVia(item.Manager, item.Title, item.Version)
		}
		return item.Title + withSpace(item.Version)
	case ops.ProjectPythonAvailable:
		if item.Version != "" {
			return locales.PrepareInstalledVia("uv", item.Title, item.Version)
		}
		return item.Title
	default:
		return item.Title + withSpace(item.Version)
	}
}

func (a *App) stepStatusRows(steps []ops.Step, s ops.State) []statusRow {
	rows := make([]statusRow, 0, len(steps))
	for i, step := range steps {
		label := stepLabel(step, a.Home)
		st := ops.Waiting
		if i < len(s.Steps) {
			st = s.Steps[i]
		}
		row := statusRow{key: "step-res:" + strconv.Itoa(i)}
		switch st {
		case ops.Done:
			row.tone = statusOK
			row.title = locales.PrepareStepDone(label)
		case ops.StepFailed:
			row.tone = statusError
			row.title = locales.PrepareStepFailed(label)
			if reason := failReason(s); reason != "" {
				row.detail = reason
			}
		case ops.StepStopped:
			row.tone = statusWarn
			row.title = locales.PrepareStepStopped(label)
		case ops.Skipped, ops.Waiting:
			row.tone = statusSkipped
			row.title = locales.PrepareStepSkipped(label)
		case ops.Busy:
			row.tone = statusBusy
			row.title = label
		}
		rows = append(rows, row)
	}
	return rows
}

func stepLabel(step ops.Step, home string) string {
	command := displayCommandText(step.Shown(), home)
	if e, _, edit := stepEdit(step); edit {
		command = locales.OpEditStep(tilde(e.Path, home))
	}
	if step.Skill != nil {
		command = locales.SkillInstallStep(tilde(step.Skill.Path, home))
	}
	if step.Remove != "" {
		command = locales.OpRemoveStep(tilde(step.Remove, home))
	}
	if step.Note != "" {
		command += " · " + step.Note
	}
	return command
}

func (a *App) selectionSummaryNotes(items []ops.ProjectItem) []ops.Note {
	var notes []ops.Note
	for _, item := range items {
		if item.Kind != ops.ProjectNeedsSelection {
			continue
		}
		title := locales.PrepareFolderNoneSelected(item.Title)
		if item.Selected != "" {
			title = locales.PrepareFolderCurrentlySelects(item.Title, item.Selected)
		}
		text := locales.PrepareCommandInFolder()
		if len(item.Command) > 0 {
			text = displayCommandText(item.Command, a.Home) + " · " + text
		}
		notes = append(notes, ops.Note{Title: title, Text: text})
	}
	return notes
}

func statusListCard(caption string, rows []statusRow) {
	ui.Column().Style(style.Gap(2), style.Padding(6), style.Margin(0, 20, 14, 20), style.Radius(9), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		if caption != "" {
			ui.Text(caption).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.Padding(4, 10, 4, 10))
		}
		for _, r := range rows {
			hasMono := r.mono != "" || len(r.cmd) > 0
			inlineActions := len(r.actions) > 0 && (r.tone == statusFile || (r.detail == "" && !hasMono))
			align := style.Start
			iconTop := float32(2)
			if inlineActions && r.detail == "" && !hasMono {
				align = style.Center
				iconTop = 0
			}
			ui.Row().Key(r.key).Style(style.Gap(10), style.Padding(8, 10), style.Radius(6), style.Align(align), style.Background(style.Palette.Background)).Children(func() {
				iconName, iconColor := statusIcon(r.tone)
				if r.tone == statusBusy {
					ui.Box().Style(style.Margin(iconTop, 0, 0, 0), style.NoShrink(true)).Children(func() {
						spinIcon(iconName, 15, iconColor, true)
					})
				} else {
					ui.Icon(Icon(iconName)).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(iconColor), style.Margin(iconTop, 0, 0, 0))
				}
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					titleColor := style.Palette.Text
					if r.tone == statusSkipped {
						titleColor = style.Palette.TextMuted
					}
					ui.Text(r.title).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(titleColor))
					if r.detail != "" {
						ui.Text(r.detail).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
					}
					if len(r.cmd) > 0 {
						commandRichText(r.cmd, r.cmdHome, style.Palette.Text, false, 11.5)
					}
					if r.mono != "" {
						ui.Text(r.mono).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.MonoText)).Selectable()
					}
					if len(r.actions) > 0 && !inlineActions {
						ui.Row().Style(style.Gap(6), style.Wrap(true), style.Margin(3, 0, 0, 0)).Children(func() {
							for _, act := range r.actions {
								ui.Button(act.label).Key(act.key).Style(style.Height(controlHeight)).OnClick(act.onClick)
							}
						})
					}
				})
				if inlineActions {
					ui.Row().Style(style.Gap(6), style.NoShrink(true)).Children(func() {
						for _, act := range r.actions {
							ui.Button(act.label).Key(act.key).Style(style.Height(controlHeight)).OnClick(act.onClick)
						}
					})
				}
			})
		}
	})
}

func statusIcon(tone statusTone) (string, style.Color) {
	switch tone {
	case statusOK:
		return "circle-check", style.Palette.Success
	case statusError:
		return "circle-alert", style.Palette.Danger
	case statusWarn:
		return "triangle-alert", style.Palette.Warning
	case statusSkipped:
		return "minus", pal.TextFaint
	case statusFile:
		return "file-text", style.Palette.TextMuted
	case statusBusy:
		return "refresh-cw", style.Palette.Accent
	}
	return "info", style.Palette.TextMuted
}

func worthKnowingList(notes []ops.Note) {
	c := ui.Current()
	if len(notes) == 0 {
		return
	}
	dialogSection(strings.ToUpper(locales.OpWorthKnowing()))
	for i, n := range notes {
		bottom := float32(8)
		if i == len(notes)-1 {
			bottom = 14
		}
		ui.Row().Style(style.Gap(12), style.Padding(8, 20, bottom, 20), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				ui.Text(n.Title).Style(style.FontSize(13))
				if n.Text != "" {
					ui.Text(n.Text).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
				}
			})
			switch {
			case n.URL != "":
				ui.Button(locales.OpOpenLink() + " ↗").Key("note:" + n.URL).OnClick(func() { c.OpenURL(n.URL) })
			case n.Tag != "":
				ui.Text(n.Tag).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			}
		})
	}
}

func projectToolPath(tool string) string {
	switch tool {
	case "pnpm", "yarn", "npm":
		return "/tools/jspm"
	case "composer":
		return "/tools/php"
	case "uv", "pipx":
		return "/tools/python"
	case "bundler":
		return "/tools/ruby"
	case "maven", "gradle":
		return "/tools/java"
	case "git":
		return gitPage
	case "cpp":
		return cppPage
	case "docker":
		return "/tools/docker"
	case "kubectl", "helm", "kind":
		return kubePage
	}
	for _, l := range languages {
		if l.id == tool {
			return "/tools/" + tool
		}
	}
	return cliPage
}

func singleManualCommand(items []ops.ProjectItem) string {
	cmd := ""
	for _, item := range items {
		if item.Kind == ops.ProjectReady || len(item.Command) == 0 {
			continue
		}
		if cmd != "" {
			return ""
		}
		cmd = ops.Command(item.Command)
	}
	return cmd
}

func (a *App) projectPreparationButtons(op *operation) {
	c := ui.Current()
	dir := op.project.Project.Dir
	outcome, active := a.projectOutcome(op)
	closeOp := func() {
		op.open = false
		a.NotifyOps()
	}
	ui.Button(locales.OpClose()).Key("prepare-close").Style(style.Height(controlHeight)).OnClick(closeOp)
	if outcome == outcomeFailed && (len(op.state.Log) > 0 || op.state.Err != "") {
		ui.Button(locales.OpCopyLog()).Key("prepare-copy-log").Style(style.Height(controlHeight)).OnClick(func() {
			log := strings.Join(op.state.Log, "\n")
			if log == "" {
				log = tilde(op.state.Err, a.Home)
			}
			c.WriteClipboard(log)
			c.Toast(locales.OpLogCopied())
		})
	}
	if a.canOpenFile() {
		ui.Button(locales.PrepareOpenFolder()).Key("prepare-folder").Style(style.Height(controlHeight)).OnClick(func() { a.openFile(dir) })
	}
	if outcome == outcomeReady {
		if active != nil && active.Project.Readme != "" && a.canOpenFile() {
			readme := active.Project.Readme
			ui.Button(locales.PrepareOpenReadme(readme)).Key("prepare-readme").Style(style.Height(controlHeight)).OnClick(func() { a.openFile(filepath.Join(dir, readme)) })
		}
		ui.PrimaryButton(locales.PrepareToProject()).Key("prepare-to-project").Style(style.Height(controlHeight)).OnClick(func() {
			op.open = false
			a.NotifyOps()
			a.Go(projectPath(dir))
		})
		return
	}
	if (outcome == outcomeNeedsAction || outcome == outcomeAlreadyInstalled) && active != nil {
		if cmd := singleManualCommand(active.Items); cmd != "" {
			ui.Button(locales.PrepareCopyExact(cmd)).Key("prepare-copy-footer").Style(style.Height(controlHeight)).OnClick(func() {
				c.WriteClipboard(cmd)
				c.Toast(locales.PrepareCopied())
			})
		}
	}
	label := locales.PrepareAgain()
	if outcome == outcomeFailed || outcome == outcomeStopped {
		label = locales.PrepareContinue()
	}
	ui.PrimaryButton(label).Key("prepare-again").Style(style.Height(controlHeight)).
		Disabled(a.BuildPlan == nil || outcome == outcomeChecking).
		OnClick(func() {
			op.open = false
			a.NotifyOps()
			a.prepareProject(dir)
		})
}
