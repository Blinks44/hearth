package ui

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/catalog"
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// cliPage is "CLI & clouds": cloud CLIs, infrastructure tools and mise tools
// without a page of their own.
const cliPage = "/tools/cli"

// cliGroups are the table's groups of known commands, in its order;
// Kubernetes' core tools (kubectl, helm, kind) have their own page.
var cliGroups = []struct {
	title    func() string
	commands []string
}{
	{locales.CliGroupClouds, []string{"aws", "gcloud", "az", "vercel", "flyctl", "wrangler"}},
	{locales.CliGroupInfra, []string{"terraform", "tofu", "pulumi", "vault", "sops", "ansible"}},
	{locales.CliGroupUtils, []string{"gh", "glab", "kubectx", "kubens", "jq", "ripgrep", "fzf", "fd", "bat", "just", "direnv", "k9s"}},
}

// cloudCommands are the cloud provider CLIs with profile/context management and on-demand auth checks.
var cloudCommands = []string{"aws", "gcloud", "az"}

// cliProducts name what a missing command comes with; mise's copies of
// them are left to their pages.
var cliProducts = map[string]string{
	"kubectl": "Kubernetes", "helm": "Helm", "kind": "kind",
	"aws": "AWS CLI", "gcloud": "Google Cloud CLI", "az": "Azure CLI",
	"vercel": "Vercel CLI", "flyctl": "Fly.io CLI", "wrangler": "Wrangler",
	"terraform": "Terraform", "tofu": "OpenTofu",
	"pulumi": "Pulumi", "vault": "HashiCorp Vault", "sops": "SOPS", "ansible": "Ansible",
	"gh": "GitHub CLI", "glab": "GitLab CLI", "kubectx": "kubectx", "kubens": "kubens",
	"jq": "jq", "ripgrep": "ripgrep", "fzf": "fzf", "fd": "fd",
	"bat": "bat", "just": "just", "direnv": "direnv", "k9s": "k9s",
}

// cliTabs are the page's tabs after All: the groups by cliGroups' index,
// then mise's (-1).
var cliTabs = []int{0, 1, 2, -1}

// cloudAuthEntry stores an in-memory on-demand provider auth check result.
type cloudAuthEntry struct {
	checking  bool
	checked   bool
	res       detect.CloudAuth
	checkedAt time.Time
	seq       int
}

// cliInfraReq summarizes one added project's Terraform or OpenTofu requirement.
type cliInfraReq struct {
	projectName string
	projectDir  string
	tool        string
	toolTitle   string
	want        string
	file        string
	installed   string
	met         bool
	err         string
}

func isCLICommand(id string) bool {
	for _, g := range cliGroups {
		if slices.Contains(g.commands, id) {
			return true
		}
	}
	return false
}

// isCLIHidden reports whether the user hid command cmd from the CLI & clouds table.
func (a *App) isCLIHidden(cmd string) bool {
	return slices.Contains(a.HiddenCLIs, cmd)
}

// toggleCLIHidden hides or unhides a known CLI command and persists settings.
func (a *App) toggleCLIHidden(cmd string) {
	if i := slices.Index(a.HiddenCLIs, cmd); i >= 0 {
		a.HiddenCLIs = slices.Delete(slices.Clone(a.HiddenCLIs), i, i+1)
		if len(a.HiddenCLIs) == 0 {
			a.cliShowHidden = false
		}
	} else {
		a.HiddenCLIs = append(slices.Clone(a.HiddenCLIs), cmd)
	}
	if a.OnSettings != nil {
		a.OnSettings()
	}
	a.Notify()
}

// showAllHiddenCLIs clears all hidden CLI commands and persists settings.
func (a *App) showAllHiddenCLIs() {
	if len(a.HiddenCLIs) == 0 {
		return
	}
	a.HiddenCLIs = nil
	a.cliShowHidden = false
	if a.OnSettings != nil {
		a.OnSettings()
	}
	a.Notify()
}

// hiddenCLIsInGroups returns hidden commands present in cliGroups in table order.
func (a *App) hiddenCLIsInGroups() []string {
	if len(a.HiddenCLIs) == 0 {
		return nil
	}
	var out []string
	for _, g := range cliGroups {
		for _, cmd := range g.commands {
			if a.isCLIHidden(cmd) {
				out = append(out, cmd)
			}
		}
	}
	return out
}

// cliSSOTimeoutSoon is the threshold below which an AWS SSO session is highlighted as expiring soon.
const cliSSOTimeoutSoon = 30 * time.Minute

// cliState is what the CLI detector found; empty before a scan.
func (a *App) cliState() inventory.CliState {
	if st, _ := a.Snapshot.Tool("cli"); st.Cli != nil {
		return *st.Cli
	}
	return inventory.CliState{}
}

// cliCopy is the copy of a command the terminal runs, else the first the
// apps find; ok is false when none was found.
func cliCopy(cli inventory.CliState, command string) (inventory.Installation, bool) {
	var ins []inventory.Installation
	for _, in := range cli.Tools {
		if in.Tool == command {
			ins = append(ins, in)
		}
	}
	if len(ins) == 0 {
		return inventory.Installation{}, false
	}
	if i := inventory.TerminalCopy(ins); i >= 0 {
		return ins[i], true
	}
	return ins[0], true
}

// cliFound counts the commands of a group found.
func cliFound(cli inventory.CliState, commands []string) int {
	n := 0
	for _, cmd := range commands {
		if _, ok := cliCopy(cli, cmd); ok {
			n++
		}
	}
	return n
}

// cliVisibleFound counts non-hidden commands of a group found (or all when showing hidden).
func (a *App) cliVisibleFound(cli inventory.CliState, commands []string) int {
	n := 0
	for _, cmd := range commands {
		if a.isCLIHidden(cmd) {
			continue
		}
		if _, ok := cliCopy(cli, cmd); ok {
			n++
		}
	}
	return n
}

// cliCount is the sidebar's number: the visible commands found and mise's tools.
func (a *App) cliCount() int {
	n := len(a.miseTools())
	cli := a.cliState()
	for _, g := range cliGroups {
		n += a.cliVisibleFound(cli, g.commands)
	}
	return n
}

// miseTools are the tools mise installed without a page of their own;
// the table's own commands (including opentofu, shown as tofu) are left to
// their groups.
func (a *App) miseTools() []inventory.MiseTool {
	st, _ := a.Snapshot.Tool("mise")
	return slices.DeleteFunc(slices.Clone(st.MiseTools), func(mt inventory.MiseTool) bool {
		if mt.Name == "opentofu" {
			return true
		}
		_, known := cliProducts[mt.Name]
		return known
	})
}

// cliContext is the current context of a tool, nil when none was read.
func cliContext(cli inventory.CliState, tool string) *inventory.CliContext {
	for i := range cli.Contexts {
		if cli.Contexts[i].Tool == tool {
			return &cli.Contexts[i]
		}
	}
	return nil
}

// cliContextText says where a tool points in a concise one-line form.
func cliContextText(cc inventory.CliContext) string {
	switch cc.Tool {
	case "kubectl":
		return locales.CliContext(cc.Name)
	case "aws":
		var parts []string
		if cc.Name != "" {
			parts = append(parts, locales.CliProfile(cc.Name))
		} else {
			parts = append(parts, locales.CliTargetNoProfile())
		}
		if cc.Region != "" {
			parts = append(parts, cc.Region)
		}
		return strings.Join(parts, " · ")
	case "gcloud":
		var parts []string
		if cc.Name != "" {
			parts = append(parts, cc.Name)
		}
		if cc.Project != "" {
			parts = append(parts, locales.CliProject(cc.Project))
		} else {
			parts = append(parts, locales.CliNoProject())
		}
		return strings.Join(parts, " · ")
	case "az":
		if cc.Name == "" {
			return locales.CliNoSubscription()
		}
		return locales.CliSubscription(cc.Name)
	}
	return cc.Name
}

// cliIssueText describes a missing, invalid, or ambiguous cloud context issue.
func cliIssueText(cc inventory.CliContext) string {
	switch cc.Issue {
	case "config_missing":
		return locales.CliIssueConfigMissing()
	case "profile_missing":
		return locales.CliIssueProfileMissing()
	case "config_invalid":
		return locales.CliIssueConfigInvalid()
	case "env_creds":
		return locales.CliIssueEnvCreds()
	case "profile_conflict":
		return locales.CliIssueProfileConflict()
	case "region_conflict":
		return locales.CliIssueRegionConflict()
	case "active_config_missing":
		return locales.CliIssueActiveConfigMissing()
	case "project_override":
		return locales.CliIssueProjectOverride(cmp.Or(cc.ProjectSource, "CLOUDSDK_CORE_PROJECT"))
	case "multiple_defaults":
		return locales.CliIssueMultipleDefaults()
	}
	return ""
}

// cliInfraReqs collects Terraform and OpenTofu requirements across added projects.
func (a *App) cliInfraReqs() []cliInfraReq {
	if a.Snapshot == nil || len(a.Projects) == 0 {
		return nil
	}
	var out []cliInfraReq
	for _, p := range a.Projects {
		statuses := projects.Resolve(p, a.Snapshot, nil)
		for _, st := range statuses {
			if st.Tool != "terraform" && st.Tool != "tofu" {
				continue
			}
			if len(st.Checks) == 0 {
				continue
			}
			chosen := st.Checks[0]
			if unmet, ok := st.Unmet(); ok {
				chosen = unmet
			} else {
				for _, ch := range st.Checks {
					if ch.Err != "" {
						chosen = ch
						break
					}
					if ch.Want != "" {
						chosen = ch
						break
					}
				}
			}
			installed := ""
			if st.Terminal != nil {
				installed = st.Terminal.Version
			}
			out = append(out, cliInfraReq{
				projectName: filepath.Base(p.Dir),
				projectDir:  p.Dir,
				tool:        st.Tool,
				toolTitle:   cliProducts[st.Tool],
				want:        chosen.Want,
				file:        chosen.File,
				installed:   installed,
				met:         chosen.Met,
				err:         chosen.Err,
			})
		}
	}
	return out
}

func (a *App) cliView(p page) {
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.cliTab },
		func(v int) { a.cliTab = v; a.Notify() },
	)
	filterSig := boundSignal(
		func() string { a.readGeneral(); return a.cliFilter },
		func(v string) { a.cliFilter = v; a.Notify() },
	)
	isNarrow := narrowReader()

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			a.refreshScanButton("cli-refresh")
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				a.cliInstallMenu(a.cliState())
			})
		}})
		a.cloudSwitchView()
		a.cloudLoginView()

		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(14), s.Padding(20, 28, 24, 28)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true), s.Wrap(isNarrow)).Children(func() {
				segs := make([]toolSegment, 0, 1+len(cliTabs))
				segs = append(segs, toolSegment{
					label: locales.TabAll(),
					count: func() string {
						a.readSnap()
						a.readGeneral()
						return strconv.Itoa(a.cliCount())
					},
				})
				for _, g := range cliTabs {
					grp := g
					if grp < 0 {
						segs = append(segs, toolSegment{
							label: locales.CliFromMise(),
							count: func() string {
								a.readSnap()
								return strconv.Itoa(len(a.miseTools()))
							},
						})
					} else {
						segs = append(segs, toolSegment{
							label: cliGroups[grp].title(),
							count: func() string {
								a.readSnap()
								a.readGeneral()
								return strconv.Itoa(a.cliVisibleFound(a.cliState(), cliGroups[grp].commands))
							},
						})
					}
				}
				toolSegments("cli-tabs", tabSig, segs)
				ui.Box().Style(s.Grow(1), s.Height(1))
				ui.Show(func() bool {
					a.readGeneral()
					return len(a.hiddenCLIsInGroups()) > 0
				}, func() {
					ui.Button(func() string {
						a.readGeneral()
						return locales.CliHiddenToggle(len(a.hiddenCLIsInGroups()))
					}).Key("cli-hidden-toggle").Style(
						s.Height(controlHeight), s.NoShrink(true),
						s.When(func() bool { a.readGeneral(); return a.cliShowHidden },
							s.Background(pal.AccentSoft), s.BorderColor(Accent), s.TextColor(pal.AccentInk)),
					).OnClick(func() {
						a.cliShowHidden = !a.cliShowHidden
						a.Notify()
					})
				})
				ui.SearchField(filterSig).Placeholder(locales.CleanupFilter()).
					Key("cli-filter").Ref(&a.filterField).Style(s.Height(controlHeight), s.Width(200))
			})
			ui.Show(func() bool {
				a.readSnap()
				return a.Snapshot == nil
			}, func() {
				toolNote(locales.CleanupWaiting())
			}, func() {
				ui.Show(isNarrow, func() {
					a.canvasScroll("cli-narrow-scroll", func() {
						ui.Column().Style(s.Gap(14)).Children(func() {
							ui.Dynamic(func() {
								a.readSnap()
								a.readGeneral()
								a.readOps()
								cli := a.cliState()
								tools := a.miseTools()
								infraReqs := a.cliInfraReqs()
								a.cliTableBody(cli, tools, infraReqs)
								a.cliSideCards(cli, infraReqs)
							})
						})
					})
				}, func() {
					ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Gap(18), s.Align(s.Stretch)).Children(func() {
						a.canvasScroll("cli-table-scroll", func() {
							ui.Column().Style(s.Gap(12)).Children(func() {
								ui.Dynamic(func() {
									a.readSnap()
									a.readGeneral()
									a.readOps()
									a.cliTableBody(a.cliState(), a.miseTools(), a.cliInfraReqs())
								})
							})
						})
						ui.ScrollView().Key("cli-side-scroll").Style(s.Width(320), s.NoShrink(true), s.MinHeight(0)).Children(func() {
							ui.Column().Style(s.Gap(12)).Children(func() {
								ui.Dynamic(func() {
									a.readSnap()
									a.readGeneral()
									a.readOps()
									a.cliSideCards(a.cliState(), a.cliInfraReqs())
								})
							})
						})
					})
				})
			})
		})
	})
}

func (a *App) cliSideCards(cli inventory.CliState, infraReqs []cliInfraReq) {
	cloudFound := 0
	for _, cmd := range cloudCommands {
		if _, ok := cliCopy(cli, cmd); ok {
			cloudFound++
		}
	}
	a.cliTargetCard(cli)
	if cloudFound > 0 {
		a.cliWhoCard(cli)
	}
	a.cliInfraCard(infraReqs)
}

// cliInstallMenu renders the top-right "Install…" menu for CLIs on this page.
func (a *App) cliInstallMenu(cli inventory.CliState) {
	if a.Snapshot == nil || a.BuildPlan == nil {
		return
	}
	in := a.setupHere()
	var ids []string
	for _, g := range cliGroups {
		ids = append(ids, g.commands...)
	}
	hasOffer := false
	for _, id := range ids {
		if e, ok := catalog.Find(id); ok {
			if _, found := cliCopy(cli, id); found || slices.ContainsFunc(e.On(goos), in.Usable) {
				hasOffer = true
				break
			}
		}
	}
	if !hasOffer {
		return
	}
	trigger := ui.PrimaryButton(locales.CliInstallMenu()).Key("cli-install").Style(s.Height(controlHeight), s.NoShrink(true))
	rowMenu(trigger, func(m *ui.Menu) {
		m.MaxWidth(300)
		for _, id := range ids {
			e, ok := catalog.Find(id)
			if !ok {
				continue
			}
			title := setupTitle(id)
			item := m.Item(title).ID(id)
			var subtitle string
			if copyIn, found := cliCopy(cli, id); found {
				item.Disabled(true).Trailing(locales.InstalledVersion(cmp.Or(copyIn.Version, locales.UnknownVersion())))
			} else {
				ms := e.On(goos)
				i := slices.IndexFunc(ms, in.Usable)
				if i < 0 {
					item.Disabled(true)
				} else {
					subtitle = locales.SetupVia(managerTitle(ms[i]))
					installID := id
					item.OnClick(func() {
						a.installTool(installID)
					})
				}
			}
			iconID := id
			sub := subtitle
			item.Content(func(mc ui.MenuItemContent) {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					logoBox := ui.Box().Style(s.Width(18), s.Height(18), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
					if mc.Disabled {
						logoBox.Style(s.Opacity(0.45))
					}
					logoBox.Children(func() {
						iconOrLogo("brand/"+iconID, 16, s.Palette.TextMuted)
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
						textColor := s.Palette.Text
						if mc.Disabled {
							textColor = pal.TextFaint
						}
						ui.Text(title).Style(s.TextColor(textColor), s.SingleLine(true))
						if sub != "" {
							ui.Text(sub).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						}
					})
				})
			})
		}
	})
}

func cliConfigOpenable(cmd string, cc *inventory.CliContext) string {
	if cc == nil || cc.File == "" || cc.Issue == "config_missing" || cc.Issue == "active_config_missing" {
		return ""
	}
	if cmd == "aws" && cc.NameSource != "file" && len(cc.Choices) == 0 && cc.Issue != "config_invalid" {
		return ""
	}
	return cc.File
}

// cliTargetCard renders the "Cloud profiles" card for AWS, gcloud, and Azure.
func (a *App) cliTargetCard(cli inventory.CliState) {
	now := time.Now()
	type targetRow struct {
		cmd   string
		found bool
		in    inventory.Installation
		cc    *inventory.CliContext
	}
	var rows []targetRow
	totalProfiles := 0
	for _, cmd := range cloudCommands {
		in, found := cliCopy(cli, cmd)
		cc := cliContext(cli, cmd)
		if !found && cc == nil {
			continue
		}
		if cc != nil {
			totalProfiles += len(cc.Choices)
		}
		rows = append(rows, targetRow{cmd: cmd, found: found, in: in, cc: cc})
	}
	aside := ""
	if totalProfiles > 0 {
		aside = locales.CliProfilesCount(totalProfiles)
	}
	listCard(locales.CliProfilesTitle(), aside, func() {
		if len(rows) == 0 {
			cardNote(locales.CliTargetEmpty())
			return
		}
		for _, r := range rows {
			cmd, cc, in, found := r.cmd, r.cc, r.in, r.found
			canSwitch := a.BuildPlan != nil && (cmd == "aws" || found)
			cfgFile := cliConfigOpenable(cmd, cc)
			hasOpen := cfgFile != "" && a.canOpenFile()

			// When choices exist and the config itself isn't broken/missing, show grouped profile rows.
			if cc != nil && len(cc.Choices) > 0 && cc.Status != "invalid" {
				a.cliProfileGroup(cmd, in, found, cc, canSwitch, cfgFile, hasOpen, now)
				continue
			}

			// Fallback single summary row for missing/invalid/empty configs.
			title, caption, warn, danger, chooseLabel := a.cliTargetRowText(cmd, cc)
			var captionColor s.Color
			switch {
			case danger:
				captionColor = pal.DangerText
			case warn:
				captionColor = pal.WarningText
			default:
				captionColor = pal.TextFaint
			}
			ui.Row().Key("target:"+cmd).Style(s.Gap(8), s.MinHeight(46), s.Padding(8, 12, 8, 14), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
					clipped(title).Style(s.FontSize(13), s.FontWeight(500))
					if caption != "" {
						clipped(caption).Style(s.FontSize(11.5), s.TextColor(captionColor))
					}
				})
				if canSwitch {
					ui.Button(chooseLabel).Key("switch:"+cmd).Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
						a.openCloudSwitch(cmd, cc)
					})
				}
				if canSwitch && hasOpen {
					rowActionDivider()
				}
				if hasOpen {
					iconButton("external-link", locales.OpenInEditor()).OnClick(func() {
						a.openFile(cfgFile)
					})
				}
			})
		}
	})
}

func (a *App) cliProfileGroup(cmd string, in inventory.Installation, found bool, cc *inventory.CliContext, canSwitch bool, cfgFile string, hasOpen bool, now time.Time) {
	// Subheader: e.g. "AWS · ~/.aws/config" with open-file icon button.
	header := strings.ToUpper(cloudProviderName(cmd))
	if cc.File != "" {
		shown := cc.File
		if cmd == "gcloud" && filepath.Base(filepath.Dir(shown)) == "configurations" {
			shown = filepath.Dir(filepath.Dir(shown))
		}
		header += " · " + tilde(shown, a.Home)
	}
	ui.Row().Key("prof-head:"+cmd).Style(s.Gap(6), s.Padding(6, 12, 6, 14), s.Align(s.Center), s.Background(s.Palette.
		Background), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		clipped(header).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
		if canSwitch {
			iconButton("sliders-horizontal", locales.CliTargetSwitch()).OnClick(func() {
				a.openCloudSwitch(cmd, cc)
			})
		}
		if hasOpen {
			iconButton("external-link", locales.OpenInEditor()).OnClick(func() {
				a.openFile(cfgFile)
			})
		}
	})

	// Preserve source/override/issue context line if non-standard.
	var metaParts []string
	if cc.NameSource != "" && cc.NameSource != "file" && cc.NameSource != "default" {
		metaParts = append(metaParts, locales.CliTargetFromEnv(cc.NameSource))
	}
	if cc.ConfigEnv != "" {
		metaParts = append(metaParts, locales.CliTargetConfigEnv(cc.ConfigEnv))
	}
	if issue := cliIssueText(*cc); issue != "" {
		metaParts = append(metaParts, issue)
	}
	if len(metaParts) > 0 {
		metaColor := pal.TextFaint
		if cc.Status == "missing" || cc.Status == "ambiguous" {
			metaColor = pal.WarningText
		}
		ui.Row().Key("prof-meta:"+cmd).Style(s.Padding(5, 14), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
			clipped(strings.Join(metaParts, " · ")).Style(s.FontSize(11), s.TextColor(metaColor), s.Grow(1), s.MinWidth(0))
		})
	}

	// Render each profile/configuration/subscription choice.
	for i, ch := range cc.Choices {
		choice := ch
		isActive := cliChoiceActive(cmd, cc, choice)
		label := cmp.Or(choice.Name, choice.ID)

		var subParts []string
		subColor := pal.TextFaint
		ssoUrgent := false
		switch cmd {
		case "aws":
			if choice.Region != "" {
				subParts = append(subParts, choice.Region)
			}
			if choice.HasSSO && !choice.SSOExpiresAt.IsZero() {
				rem := choice.SSOExpiresAt.Sub(now)
				if rem <= 0 {
					subParts = append(subParts, locales.CliAwsSsoSessionExpired())
					subColor = pal.DangerText
					ssoUrgent = true
				} else {
					subParts = append(subParts, locales.CliAwsSsoExpiresIn(span(rem)))
					if rem <= cliSSOTimeoutSoon {
						subColor = pal.WarningText
						ssoUrgent = true
					}
				}
			}
		case "gcloud":
			if choice.Project != "" {
				subParts = append(subParts, locales.CliProject(choice.Project))
			} else {
				subParts = append(subParts, locales.CliNoProject())
			}
			if choice.Region != "" {
				subParts = append(subParts, choice.Region)
			}
		case "az":
			if choice.ID != "" {
				subParts = append(subParts, detect.MaskID(choice.ID))
			}
		}

		ui.Row().Key("prof:"+cmd+":"+strconv.Itoa(i)+":"+label).Style(s.Gap(8), s.MinHeight(46), s.Padding(8, 12, 8, 14), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					clipped(label).Style(s.FontSize(13), s.FontWeight(500))
					if isActive {
						cliPill(locales.CliProfileActive(), pal.SuccessSoft, pal.SuccessText)
					}
				})
				if len(subParts) > 0 {
					clipped(strings.Join(subParts, " · ")).Style(s.FontSize(11), s.TextColor(subColor))
				}
			})
			if cmd == "aws" && choice.HasSSO && found {
				if isActive && ssoUrgent {
					ui.PrimaryButton(locales.CliAwsSsoLogin()).Key("sso:"+choice.Name).Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
						a.openCloudLoginForProfile("aws", in, cc, choice.Name, true)
					})
				} else {
					ui.Button(locales.CliAwsSsoLogin()).Key("sso:"+choice.Name).Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
						a.openCloudLoginForProfile("aws", in, cc, choice.Name, true)
					})
				}
			}
			if !isActive && canSwitch {
				ui.Button(locales.CliProfileSelect()).Key("select:"+cmd+":"+strconv.Itoa(i)).Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
					a.openCloudSwitchTo(cmd, cc, choice)
				})
			}
		})
	}
}

func cliChoiceActive(cmd string, cc *inventory.CliContext, ch inventory.CliChoice) bool {
	if cc == nil {
		return false
	}
	switch cmd {
	case "az":
		if cc.SubscriptionID != "" && ch.ID != "" {
			return cc.SubscriptionID == ch.ID
		}
		return cc.Name != "" && cc.Name == ch.Name
	case "gcloud":
		active := cmp.Or(cc.Name, "default")
		return ch.Name == active
	default:
		return cc.Name != "" && ch.Name == cc.Name
	}
}

func (a *App) cliTargetRowText(cmd string, cc *inventory.CliContext) (title, caption string, warn, danger bool, buttonLabel string) {
	buttonLabel = locales.CliTargetSwitch()
	if cc == nil {
		switch cmd {
		case "aws":
			return "aws · " + locales.CliTargetNoProfile(), locales.CliIssueConfigMissing(), true, false, locales.CliTargetChoose()
		case "gcloud":
			return "gcloud · " + locales.CliNoProject(), locales.CliIssueConfigMissing(), true, false, locales.CliTargetChoose()
		default:
			return "az · " + locales.CliNoSubscription(), locales.CliIssueConfigMissing(), true, false, locales.CliTargetChoose()
		}
	}
	var namePart string
	switch cmd {
	case "aws":
		namePart = cmp.Or(cc.Name, locales.CliTargetNoProfile())
		if cc.Name == "" {
			buttonLabel = locales.CliTargetChoose()
		}
	case "gcloud":
		namePart = cmp.Or(cc.Name, "default")
		if cc.Project == "" {
			buttonLabel = locales.CliTargetChoose()
		}
	case "az":
		if cc.Name != "" {
			namePart = cc.Name
		} else {
			namePart = locales.CliNoSubscription()
			buttonLabel = locales.CliTargetChoose()
		}
	}
	title = cmd + " · " + namePart

	var parts []string
	switch cc.NameSource {
	case "", "file":
		if cc.File != "" {
			shown := cc.File
			if cmd == "gcloud" && filepath.Base(filepath.Dir(shown)) == "configurations" {
				shown = filepath.Dir(filepath.Dir(shown))
			}
			parts = append(parts, locales.CliContextFrom(tilde(shown, a.Home)))
		}
	case "default":
		parts = append(parts, locales.CliTargetFromDefault())
	default:
		parts = append(parts, locales.CliTargetFromEnv(cc.NameSource))
	}

	switch cmd {
	case "aws":
		if cc.Region != "" {
			r := cc.Region
			if cc.RegionSource != "" && cc.RegionSource != "file" {
				r += " (" + cc.RegionSource + ")"
			}
			parts = append(parts, r)
		}
	case "gcloud":
		if cc.Project != "" {
			parts = append(parts, cc.Project)
		} else {
			parts = append(parts, locales.CliNoProject())
		}
		if cc.Region != "" {
			parts = append(parts, cc.Region)
		}
	case "az":
		if cc.SubscriptionID != "" {
			parts = append(parts, detect.MaskID(cc.SubscriptionID))
		}
	}

	if cc.ConfigEnv != "" {
		parts = append(parts, locales.CliTargetConfigEnv(cc.ConfigEnv))
	}
	if issue := cliIssueText(*cc); issue != "" {
		parts = append(parts, issue)
	}

	switch cc.Status {
	case "invalid":
		danger = true
	case "missing", "ambiguous":
		warn = true
	}
	caption = strings.Join(parts, " · ")
	return title, caption, warn, danger, buttonLabel
}

// cliWhoCard renders "Who the provider sees" with explicit on-demand auth
// verification and native browser sign-in trigger.
func (a *App) cliWhoCard(cli inventory.CliState) {
	anyChecked := false
	anyChecking := false
	listCard(locales.CliWhoTitle(), "", func() {
		for _, cmd := range cloudCommands {
			in, found := cliCopy(cli, cmd)
			if !found {
				continue
			}
			entry := a.cloudAuth[cmd]
			if entry.checked {
				anyChecked = true
			}
			if entry.checking {
				anyChecking = true
			}
			var title, caption string
			titleColor := s.Palette.Text
			captionColor := pal.TextFaint
			switch {
			case entry.checking:
				title = cmd + ": " + locales.CliWhoChecking()
			case !entry.checked:
				title = cmd + ": " + locales.CliWhoNotChecked()
			case entry.res.State == detect.CloudAuthVerified:
				title = cmd + ": " + cmp.Or(entry.res.Identity, locales.CliWhoBadgeVerified())
				if entry.res.Account != "" {
					caption = locales.CliWhoVerifiedCaption(ago(entry.checkedAt), entry.res.Account)
				} else {
					caption = locales.CliWhoVerifiedNoAccount(ago(entry.checkedAt))
				}
			case entry.res.State == detect.CloudAuthNotLoggedIn:
				title = cmd + ": " + locales.CliWhoNotLoggedIn()
				caption = locales.CliWhoNotLoggedInCaption()
				titleColor = pal.WarningText
			case entry.res.State == detect.CloudAuthExpired:
				title = cmd + ": " + locales.CliWhoExpired()
				caption = cmp.Or(entry.res.Detail, locales.CliWhoNotLoggedInCaption())
				titleColor = pal.WarningText
			case entry.res.State == detect.CloudAuthNetwork:
				title = cmd + ": " + locales.CliWhoNetwork()
				caption = cmp.Or(entry.res.Detail, locales.CliWhoNotLoggedInCaption())
				titleColor = pal.WarningText
			default:
				title = cmd + ": " + locales.CliWhoUnknown()
				caption = cmp.Or(entry.res.Detail, locales.CliWhoNotLoggedInCaption())
				titleColor = pal.WarningText
			}

			cc := cliContext(cli, cmd)
			tool, bin := cmd, in.Path
			ui.Row().Key("who:"+tool).Style(s.Gap(8), s.MinHeight(46), s.Padding(8, 12, 8, 14), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
					clipped(title).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(titleColor))
					if caption != "" {
						clipped(caption).Style(s.FontSize(11.5), s.TextColor(captionColor))
					}
				})
				switch {
				case entry.checking:
					// Busy state shown in title; no competing button.
				case !entry.checked:
					if a.CheckCloudAuth != nil {
						ui.Button(locales.CliWhoCheck()).Key("check:" + tool).Style(s.NoShrink(true)).OnClick(func() {
							a.checkCloudAuth(tool, bin)
						})
					}
				case entry.res.State != detect.CloudAuthVerified:
					ui.Button(locales.CliWhoSignIn()).Key("login:" + tool).Style(s.NoShrink(true)).OnClick(func() {
						a.openCloudLogin(tool, in, cc)
					})
				}
			})
		}

		// Footer row: check all installed cloud CLIs on demand.
		btnLabel := locales.KubeCheckAll()
		if anyChecked {
			btnLabel = locales.CliWhoCheckAgain()
		}
		footer := ui.Row().Key("who-check-all").Style(s.Gap(8), s.MinHeight(46), s.Padding(8, 12, 8, 14), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0))
		footer.Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				clipped(btnLabel).Style(s.FontSize(13), s.FontWeight(500))
				clipped(locales.CliWhoNotCheckedCaption()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
			})
			if a.CheckCloudAuth != nil {
				iconButton("refresh-cw", btnLabel).Disabled(anyChecking).OnClick(func() {
					a.checkAllCloudAuth(cli)
				})
			}
		})
	})
}

// cliInfraCard renders the "Needed by projects" card for Terraform and OpenTofu.
func (a *App) cliInfraCard(reqs []cliInfraReq) {
	listCard(locales.CliInfraCardTitle(), "", func() {
		if len(reqs) == 0 {
			cardNote(locales.CliInfraCardEmpty())
		}
		for i, r := range reqs {
			title := r.projectName + ": " + r.toolTitle
			if r.want != "" {
				title += " " + r.want
			}
			var caption string
			captionColor := pal.TextFaint
			switch {
			case r.err != "":
				caption = locales.CliInfraInvalidConstraint()
				captionColor = pal.WarningText
			case r.installed == "":
				caption = locales.CliInfraNotInstalled()
				captionColor = pal.WarningText
			case r.met:
				caption = locales.CliInfraMet(r.installed)
			default:
				caption = locales.CliInfraMismatch(r.installed)
				captionColor = pal.WarningText
			}
			req := r
			ui.Row().Key("infra-req:"+strconv.Itoa(i)+":"+req.projectDir+":"+req.tool).Style(s.Gap(8), s.MinHeight(46), s.Padding(8, 12, 8, 14), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				link := ui.ButtonBase().Key("infra-proj:"+strconv.Itoa(i)).Style(s.Grow(1), s.MinWidth(0), s.Radius(6), s.Padding(2, 4), s.Justify(s.Start)).Label(title).Tooltip(tilde(req.projectDir, a.Home)).
					OnClick(func() { a.router.Push(projectPath(req.projectDir)) })
				link.Style(s.Hover(s.Background(pal.Subtle)))
				link.Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
						clipped(title).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(pal.AccentInk))
						clipped(caption).Style(s.FontSize(11.5), s.TextColor(captionColor))
					})
				})
				if !req.met && req.err == "" && a.BuildPlan != nil {
					spec := ops.MiseSpecForConstraint(req.want)
					ui.Button(locales.CliInfraInstallVersion(spec)).Key("infra-install:" + strconv.Itoa(i)).Style(s.NoShrink(true)).OnClick(func() {
						a.installInfraVersion(req.tool, req.toolTitle, req.want)
					})
				}
			})
		}
		listRow(locales.CliInfraNoExec(), false, locales.CliInfraNoExecCaption(), func() {})
	})
}

// ClearCloudAuth drops cached per-provider cloud auth check results, e.g.
// after a full rescan when external CLI state may have changed.
func (a *App) ClearCloudAuth() {
	a.cloudAuth = nil
	a.Notify()
}

func (a *App) checkCloudAuth(tool, bin string) {
	if a.CheckCloudAuth == nil || bin == "" {
		return
	}
	if a.cloudAuth == nil {
		a.cloudAuth = map[string]cloudAuthEntry{}
	}
	entry := a.cloudAuth[tool]
	entry.checking = true
	entry.seq++
	seq := entry.seq
	a.cloudAuth[tool] = entry
	a.Notify()
	a.CheckCloudAuth(tool, bin, func(res detect.CloudAuth) {
		cur := a.cloudAuth[tool]
		if cur.seq != seq {
			return
		}
		a.cloudAuth[tool] = cloudAuthEntry{
			checking:  false,
			checked:   true,
			res:       res,
			checkedAt: time.Now(),
			seq:       seq,
		}
		a.Notify()
	})
}

func (a *App) checkAllCloudAuth(cli inventory.CliState) {
	for _, cmd := range cloudCommands {
		if in, ok := cliCopy(cli, cmd); ok {
			a.checkCloudAuth(cmd, in.Path)
		}
	}
}

func (a *App) installInfraVersion(tool, title, want string) {
	if a.BuildPlan == nil {
		return
	}
	setup := a.setupHere()
	detectFn := a.detect("cli")
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.InfraVersionPlan(tool, title, want, setup, env, detectFn)
	}, a.proposeOrSay)
}

// cliTableBody renders the groups and rows of the chosen tab inside the table
// scroll container.
func (a *App) cliTableBody(cli inventory.CliState, tools []inventory.MiseTool, infraReqs []cliInfraReq) {
	filter := strings.ToLower(strings.TrimSpace(a.cliFilter))
	match := func(name string) bool {
		if filter == "" {
			return true
		}
		if strings.Contains(strings.ToLower(name), filter) {
			return true
		}
		if product := cliProducts[name]; product != "" && strings.Contains(strings.ToLower(product), filter) {
			return true
		}
		return false
	}
	isNeeded := func(cmd string) bool {
		for i := range infraReqs {
			if infraReqs[i].tool == cmd && !infraReqs[i].met && infraReqs[i].err == "" {
				return true
			}
		}
		return false
	}
	tab := -2 // All
	if a.cliTab > 0 && a.cliTab <= len(cliTabs) {
		tab = cliTabs[a.cliTab-1]
	}
	shown := 0
	var hiddenInTab []string
	var available []string
	for i, g := range cliGroups {
		if tab != -2 && tab != i {
			continue
		}
		var commands []string
		for _, cmd := range g.commands {
			if !match(cmd) {
				continue
			}
			if a.isCLIHidden(cmd) && !a.cliShowHidden {
				hiddenInTab = append(hiddenInTab, cmd)
				continue
			}
			if tab == -2 {
				_, found := cliCopy(cli, cmd)
				if !found && !isNeeded(cmd) && (!a.cliShowHidden || !a.isCLIHidden(cmd)) {
					available = append(available, cmd)
					continue
				}
			}
			commands = append(commands, cmd)
		}
		if len(commands) == 0 {
			continue
		}
		title := g.title()
		foundN := cliFound(cli, commands)
		cmds := commands
		titledGroupIsland("cli-group:"+strconv.Itoa(i), nil, title, func() {
			ui.Text(strconv.Itoa(foundN)).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
		}, func() {
			for _, cmd := range cmds {
				a.cliRowWithReqs(cli, cmd, infraReqs)
			}
		})
		shown += len(commands)
	}
	if tab == -2 || tab == -1 {
		rows := slices.DeleteFunc(slices.Clone(tools), func(mt inventory.MiseTool) bool { return !match(mt.Name) })
		if len(rows) > 0 {
			titledGroupIsland("cli-group:mise", nil, locales.CliGroupMise(), func() {
				ui.Text(strconv.Itoa(len(rows))).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
			}, func() {
				for _, mt := range rows {
					a.miseToolRow(mt)
				}
			})
		}
		shown += len(rows)
	}
	if len(available) > 0 {
		expanded := a.cliShowAvailable || filter != ""
		title := locales.CliAvailableToInstall(len(available))
		chev := "chevron-right"
		if expanded {
			chev = "chevron-down"
		}
		groupIsland("cli-group:available", func() {
			hdr := ui.ButtonBase().Key("cli-available-toggle").Style(
				s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(8),
				s.Padding(11, 16, 10, 16), s.Background(s.Palette.Background),
				s.Align(s.Center), s.Hover(s.Background(pal.RowHover)), colorFade,
			).Label(title).OnClick(func() {
				a.cliShowAvailable = !expanded
				a.Notify()
			})
			if expanded {
				hdr.Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.Line))
			}
			hdr.Children(func() {
				ui.Icon(Icon(chev)).Style(s.Width(14), s.Height(14), s.TextColor(pal.TextFaint), s.NoShrink(true))
				ui.Text(title).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13.5), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true))
			})
			if expanded {
				for _, cmd := range available {
					a.cliRowWithReqs(cli, cmd, infraReqs)
				}
			}
		})
		shown += len(available)
	}
	if shown == 0 && len(hiddenInTab) == 0 {
		groupIsland("cli-none", func() {
			cardNote(locales.NothingMatches())
		})
	}
	if !a.cliShowHidden && len(hiddenInTab) > 0 {
		preview := strings.Join(hiddenInTab, ", ")
		if len(hiddenInTab) > 4 {
			preview = strings.Join(hiddenInTab[:4], ", ") + "…"
		}
		groupIsland("cli-hidden-footer", func() {
			ui.Row().Style(s.Gap(12), s.Padding(10, 16), s.Background(s.Palette.Background), s.Align(s.Center)).Children(func() {
				clipped(locales.CliHiddenFooter(len(hiddenInTab), preview)).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
				ui.ButtonBase().Key("cli-show-all-hidden").Label(locales.CliShowAllHidden()).
					Style(s.Padding(2, 6), s.Radius(5), s.NoShrink(true), s.Hover(s.Background(pal.AccentSoft)), colorFade).
					OnClick(func() { a.showAllHiddenCLIs() }).Children(func() {
					ui.Text(locales.CliShowAllHidden()).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(pal.AccentInk), s.SingleLine(true))
				})
			})
		})
	}
}

// cliRow is a known command: where it came from, where it points and an
// update its package manager has, or that it was not found.
func (a *App) cliRow(cli inventory.CliState, cmd string) {
	a.cliRowWithReqs(cli, cmd, nil)
}

func (a *App) cliRowWithReqs(cli inventory.CliState, cmd string, infraReqs []cliInfraReq) {
	in, found := cliCopy(cli, cmd)
	cc := cliContext(cli, cmd)
	var parts []string
	version := "–"
	aboutColor := pal.TextFaint
	var firstUnmet *cliInfraReq
	for i := range infraReqs {
		if infraReqs[i].tool == cmd && !infraReqs[i].met && infraReqs[i].err == "" {
			firstUnmet = &infraReqs[i]
			break
		}
	}

	if found {
		parts = append(parts, sourceName(in.Source))
		if cc != nil {
			parts = append(parts, cliContextText(*cc))
			if issue := cliIssueText(*cc); issue != "" {
				parts = append(parts, issue)
				switch cc.Status {
				case "invalid":
					aboutColor = pal.DangerText
				case "missing", "ambiguous":
					aboutColor = pal.WarningText
				}
			}
		}
		if cmd == "helm" && cli.HelmRepos > 0 {
			parts = append(parts, locales.CliHelmRepos(cli.HelmRepos))
		}
		if entry, ok := a.cloudAuth[cmd]; ok && entry.checked {
			if entry.res.State == detect.CloudAuthVerified {
				parts = append(parts, locales.CliWhoBadgeVerified())
			} else {
				parts = append(parts, locales.CliWhoBadgeNotSignedIn())
			}
		}
		if firstUnmet != nil {
			if firstUnmet.want != "" {
				parts = append(parts, locales.CliProjectAsks(firstUnmet.projectName, firstUnmet.want))
			} else {
				parts = append(parts, locales.CliProjectNeeds(firstUnmet.projectName))
			}
			aboutColor = pal.WarningText
		}
		if u, _ := a.packageUpdate(in); u != "" {
			parts = append(parts, u)
		}
		version = in.Version
		if version == "" {
			version = locales.UnknownVersion()
		}
	} else {
		switch {
		case firstUnmet != nil:
			parts = append(parts, locales.CliMissingNeeded(cliProducts[cmd], firstUnmet.projectName))
			aboutColor = pal.WarningText
		case isCLICommand(cmd):
			parts = append(parts, locales.CliMissingNotNeeded(cliProducts[cmd]))
		default:
			parts = append(parts, locales.CliMissing(cliProducts[cmd]))
		}
	}

	var beforeVersion func()
	if !found && !isCLICommand(cmd) {
		version = ""
		beforeVersion = func() {
			aiTag(locales.ChipNotInstalled(), pal.Muted, s.Palette.TextMuted)
		}
	} else if cmd == "aws" && found && cc != nil && cc.HasSSO {
		now := time.Now()
		beforeVersion = func() {
			ssoUrgent := false
			if !cc.SSOExpiresAt.IsZero() {
				rem := cc.SSOExpiresAt.Sub(now)
				switch {
				case rem <= 0:
					cliPill(locales.CliAwsSsoExpired(), pal.DangerSoft, pal.DangerText)
					ssoUrgent = true
				case rem <= cliSSOTimeoutSoon:
					cliPill(locales.CliAwsSsoIn(span(rem)), pal.WarningSoft, pal.WarningText)
					ssoUrgent = true
				default:
					cliPill(locales.CliAwsSsoIn(span(rem)), pal.SuccessSoft, pal.SuccessText)
				}
			}
			if ssoUrgent {
				btn := ui.ButtonBase().Key("aws-sso-btn").Style(s.Width(rowControlHeight), s.Height(rowControlHeight), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(s.Palette.
					Text)).Label(locales.CliAwsSsoLogin()).Tooltip(locales.CliAwsSsoLogin()).
					OnClick(func() { a.openCloudLogin("aws", in, cc) })
				btn.Children(func() {
					ui.Icon(Icon("log-in")).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.Background))
				})
			} else {
				iconButton("log-in", locales.CliAwsSsoLogin()).OnClick(func() {
					a.openCloudLogin("aws", in, cc)
				})
			}
		}
	}

	cliTableRowIcon(cliIconKey(cmd), cmd, strings.Join(parts, " · "), aboutColor, beforeVersion, version, func() {
		if isCLICommand(cmd) {
			if a.isCLIHidden(cmd) {
				iconButton("eye", locales.CliUnhideTool()).OnClick(func() {
					a.toggleCLIHidden(cmd)
				})
			} else {
				iconButton("eye-off", locales.CliHideTool()).OnClick(func() {
					a.toggleCLIHidden(cmd)
				})
			}
		}
		if !found {
			if a.canInstallTool(cmd) {
				a.installToolIconButton(cmd)
			} else {
				disabledIconButton("download", locales.Install())
			}
		} else if m, pkg, ok := a.copyPackage(in); ok && a.packageCan(m, pkg) {
			rowMenu(iconButton("ellipsis", locales.MoreActions()), func(menu *ui.Menu) { a.packageItems(menu, m, pkg) })
		} else {
			disabledIconButton("ellipsis", locales.MoreActions())
		}
	})
}

func cliPill(label string, bg, text s.Color) {
	ui.Text(label).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(text), s.SingleLine(true), s.NoShrink(true), s.Padding(2, 6), s.Radius(5), s.Background(bg))
}

// cliTableRowIcon is a row of the CLI/Kubernetes table with a leading icon tile,
// command name, subtitle, version/status slot, and trailing actions.
func cliTableRowIcon(iconKey, name, about string, aboutColor s.Color, beforeVersion func(), version string, actions func()) {
	ui.Row().Key("cli-row:"+name).Style(s.Gap(10), s.Padding(8, 16), s.MinHeight(50), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		if iconKey != "" {
			entityTile(iconKey, 28)
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			clipped(name).Style(s.Font(FontMono), s.FontSize(13), s.FontWeight(500))
			clipped(about).Style(s.FontSize(11), s.TextColor(aboutColor))
		})
		if beforeVersion != nil {
			beforeVersion()
		}
		if version != "" {
			ui.Text(version).Style(s.Font(FontMono), s.FontSize(12), s.NoShrink(true), s.SingleLine(true))
		}
		if actions != nil {
			ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(actions)
		}
	})
}

// miseToolRow is a tool of mise's: its name, where it stands and its other
// versions, and the version that runs, else the default, else the newest.
func (a *App) miseToolRow(mt inventory.MiseTool) {
	c := ui.Current()
	shown := 0
	for i, in := range mt.Installations {
		if in.OnPath > 0 {
			shown = i
			break
		}
		if in.Default {
			shown = i
		}
	}
	in := mt.Installations[shown]
	parts := []string{"mise"}
	switch {
	case in.OnPath > 0:
		parts = append(parts, locales.ChipInPath())
	case in.Default:
		parts = append(parts, locales.CliDefault())
	default:
		parts = append(parts, locales.CliNotSet())
	}
	if n := len(mt.Installations) - 1; n > 0 {
		var others []string
		for i, o := range mt.Installations {
			if i != shown {
				others = append(others, o.Version)
			}
		}
		parts = append(parts, locales.CliMoreVersions(n, strings.Join(others, ", ")))
	}
	target := ops.VersionTarget{
		Tool:    mt.Name,
		Title:   mt.Name,
		Manager: "mise",
		Version: cmp.Or(in.Source.Version, in.Version),
		Label:   in.Version,
		Root:    in.Source.Root,
	}
	detectFn := a.detectMiseTool(mt.Name)
	var upgradePlan ops.Plan
	var upgradeVersion string
	var canUpgrade bool
	if out, ok := a.miseOutdated(mt.Name); ok {
		if out.InRange != "" && out.InRange != in.Version {
			upgradeVersion = out.InRange
			upgradePlan, canUpgrade = ops.VersionUpdatePlan(ops.VersionUpdate{
				From: target,
				To:   ops.VersionTarget{Version: out.InRange},
				Mise: mt.Name,
			}, detectFn)
		} else if out.Latest != "" && out.Latest != in.Version {
			upgradeVersion = out.Latest
			upgradePlan, canUpgrade = ops.VersionPlan(ops.VersionInstall, ops.VersionTarget{
				Tool:    mt.Name,
				Title:   mt.Name,
				Manager: "mise",
				Version: out.Latest,
			}, detectFn)
		}
	}
	defPlan, canDefault := ops.VersionPlan(ops.VersionDefault, target, detectFn)
	if in.Default {
		canDefault = false
	}
	removePlan, canRemove := ops.VersionPlan(ops.VersionUninstall, target, detectFn)
	hasActions := canUpgrade || canDefault || canRemove || in.Path != ""
	var actions func()
	if hasActions {
		actions = func() {
			rowMenu(iconButton("ellipsis", locales.MoreActions()), func(m *ui.Menu) {
				hasTop := false
				if in.Path != "" {
					hasTop = true
					m.Item(locales.CopyPath()).Icon(menuIcon("copy")).OnClick(func() {
						c.WriteClipboard(in.Path)
						c.Toast(locales.PathCopied())
					})
					if a.Shell != nil {
						m.Item(showInFolder()).Icon(menuIcon("folder-open")).OnClick(func() {
							a.Shell.ShowItemInFolder(in.Path)
						})
					}
				}
				if canUpgrade {
					hasTop = true
					m.Item(locales.PkgUpgradeTo(upgradeVersion)).Icon(menuIcon("circle-arrow-up")).OnClick(func() {
						a.Propose(upgradePlan)
					})
				}
				if canDefault {
					hasTop = true
					m.Item(locales.MakeDefault()).Icon(menuIcon("star")).OnClick(func() {
						a.Propose(defPlan)
					})
				}
				if canRemove {
					if hasTop {
						m.Separator()
					}
					dangerItem(m.Item(locales.RemoveEllipsis()).Icon(menuIcon("trash-2"))).OnClick(func() {
						a.Propose(removePlan)
					})
				}
			})
		}
	}
	cliTableRowIcon(cliIconKey(mt.Name), mt.Name, strings.Join(parts, " · "), pal.TextFaint, nil, in.Version, actions)
}
