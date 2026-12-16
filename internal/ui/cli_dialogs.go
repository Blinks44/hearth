package ui

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// cloudSwitchDialog switches the active local selection for aws, gcloud, or az
// via a previewed ops.Plan.
type cloudSwitchDialog struct {
	open           bool
	tool           string
	fromName       string
	fromProject    string
	fromSubID      string
	choices        []inventory.CliChoice
	selectedName   string
	selectedSubID  string
	selectedSub    string
	region         string
	project        string
	remoteProjects []string
	loadingProj    bool
	projErr        string
	seq            int
}

// cloudLoginDialog is Frame 99: explains the native browser sign-in command
// before running it through ops.Plan (or opening a terminal for aws configure sso).
type cloudLoginDialog struct {
	open    bool
	tool    string
	bin     string
	version string
	source  string
	profile string
	config  string
	dir     string
	hasSSO  bool
}

func (a *App) openCloudSwitch(tool string, cc *inventory.CliContext) {
	d := &a.cloudSwitch
	d.seq++
	*d = cloudSwitchDialog{
		open: true,
		tool: tool,
		seq:  d.seq,
	}
	if cc != nil {
		d.fromName = cc.Name
		d.fromProject = cc.Project
		d.fromSubID = cc.SubscriptionID
		d.choices = slices.Clone(cc.Choices)
		d.selectedName = cc.Name
		d.selectedSubID = cc.SubscriptionID
		d.selectedSub = cc.Name
		d.region = cc.Region
		d.project = cc.Project
	}
	if tool == "aws" && d.selectedName == "" {
		d.selectedName = "default"
	}
	if tool == "aws" && !slices.ContainsFunc(d.choices, func(c inventory.CliChoice) bool { return c.Name == "default" }) {
		d.choices = append([]inventory.CliChoice{{Name: "default"}}, d.choices...)
	}
	if tool == "gcloud" && d.selectedName == "" {
		d.selectedName = "default"
	}
	a.Notify()
}

func (a *App) openCloudSwitchTo(tool string, cc *inventory.CliContext, ch inventory.CliChoice) {
	a.openCloudSwitch(tool, cc)
	d := &a.cloudSwitch
	switch tool {
	case "aws":
		d.selectedName = ch.Name
		d.region = ch.Region
	case "gcloud":
		d.selectedName = ch.Name
		d.project = ch.Project
	case "az":
		d.selectedSubID = ch.ID
		d.selectedSub = ch.Name
	}
	a.Notify()
}

func (a *App) openCloudLogin(tool string, in inventory.Installation, cc *inventory.CliContext) {
	profile := "default"
	hasSSO := false
	if cc != nil {
		if cc.Name != "" {
			profile = cc.Name
		}
		hasSSO = cc.HasSSO
	}
	a.openCloudLoginForProfile(tool, in, cc, profile, hasSSO)
}

func (a *App) openCloudLoginForProfile(tool string, in inventory.Installation, cc *inventory.CliContext, profile string, hasSSO bool) {
	dir := cloudDefaultDir(tool, a.Home, goos)
	cfg := "default"
	if profile == "" {
		profile = "default"
	}
	if cc != nil {
		if cc.File != "" {
			switch {
			case tool == "aws" || tool == "az":
				dir = filepath.Dir(cc.File)
			case tool == "gcloud" && filepath.Base(filepath.Dir(cc.File)) == "configurations":
				dir = filepath.Dir(filepath.Dir(cc.File))
			default:
				dir = cc.File
			}
		}
		if cc.Name != "" {
			cfg = cc.Name
		}
	}
	a.cloudLogin = cloudLoginDialog{
		open:    true,
		tool:    tool,
		bin:     in.Path,
		version: cmp.Or(in.Version, locales.UnknownVersion()),
		source:  sourceName(in.Source),
		profile: profile,
		config:  cfg,
		dir:     tilde(dir, a.Home),
		hasSSO:  hasSSO,
	}
	a.Notify()
}

func cloudDefaultDir(tool, home, goos string) string {
	switch tool {
	case "aws":
		if home != "" {
			return filepath.Join(home, ".aws")
		}
		return "~/.aws"
	case "gcloud":
		if goos == "windows" {
			return `%APPDATA%\gcloud`
		}
		if home != "" {
			return filepath.Join(home, ".config", "gcloud")
		}
		return "~/.config/gcloud"
	case "az":
		if home != "" {
			return filepath.Join(home, ".azure")
		}
		return "~/.azure"
	}
	return ""
}

func cloudProviderName(tool string) string {
	switch tool {
	case "aws":
		return "AWS"
	case "gcloud":
		return "Google Cloud"
	case "az":
		return "Azure"
	}
	return tool
}

func (a *App) cloudSwitchView() {
	d := &a.cloudSwitch
	openSig := boundSignal(
		func() bool { a.readGeneral(); return d.open },
		func(v bool) { d.open = v; a.Notify() },
	)
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 500)

		closeDlg := func() {
			d.open = false
			a.Notify()
		}

		nameSig := boundSignal(
			func() string { a.readGeneral(); return d.selectedName },
			func(v string) { d.selectedName = v; a.Notify() },
		)
		regionSig := boundSignal(
			func() string { a.readGeneral(); return d.region },
			func(v string) { d.region = v; a.Notify() },
		)
		projectSig := boundSignal(
			func() string { a.readGeneral(); return d.project },
			func(v string) { d.project = v; a.Notify() },
		)

		cli := a.cliState()
		in, found := cliCopy(cli, d.tool)

		choiceRegion := func() string {
			if d.tool != "aws" {
				return ""
			}
			wantName := strings.TrimSpace(d.selectedName)
			for _, ch := range d.choices {
				if ch.Name == wantName {
					return ch.Region
				}
			}
			return ""
		}

		var title, lead string
		switch d.tool {
		case "aws":
			title = locales.CloudAwsSwitchTitle()
			lead = locales.CloudAwsSwitchWhy()
		case "gcloud":
			title = locales.CloudGcloudSwitchTitle()
			lead = locales.CloudGcloudSwitchWhy()
		case "az":
			title = locales.CloudAzSwitchTitle()
			lead = locales.CloudAzSwitchWhy()
		}

		canApplyFn := func() bool {
			a.readGeneral()
			if a.BuildPlan == nil {
				return false
			}
			switch d.tool {
			case "aws":
				toName := strings.TrimSpace(d.selectedName)
				toRegion := strings.TrimSpace(d.region)
				profileChanged := toName != "" && toName != cmp.Or(d.fromName, "default")
				regionChanged := toRegion != "" && toRegion != choiceRegion()
				return toName != "" && (profileChanged || (found && regionChanged))
			case "gcloud":
				cfgChanged := strings.TrimSpace(d.selectedName) != "" && strings.TrimSpace(d.selectedName) != d.fromName
				projChanged := strings.TrimSpace(d.project) != "" && strings.TrimSpace(d.project) != d.fromProject
				return found && (cfgChanged || projChanged)
			case "az":
				target := cmp.Or(strings.TrimSpace(d.selectedSubID), strings.TrimSpace(d.selectedSub))
				return found && target != "" && (d.selectedSubID != d.fromSubID || d.selectedSub != d.fromName)
			}
			return false
		}

		apply := func() {
			if !canApplyFn() {
				return
			}
			tool := d.tool
			fromName, fromProj := d.fromName, d.fromProject
			toName := strings.TrimSpace(d.selectedName)
			region := strings.TrimSpace(d.region)
			if tool == "aws" && region == choiceRegion() {
				region = ""
			}
			project := strings.TrimSpace(d.project)
			subID := strings.TrimSpace(d.selectedSubID)
			subName := strings.TrimSpace(d.selectedSub)
			bin := in.Path
			closeDlg()
			a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
				switch tool {
				case "aws":
					return ops.AWSProfilePlan(bin, fromName, toName, region, env, run.Exec{})
				case "gcloud":
					return ops.GcloudSwitchPlan(bin, fromName, toName, fromProj, project, env, run.Exec{})
				case "az":
					return ops.AzSubscriptionPlan(bin, fromName, subID, subName, env, run.Exec{})
				}
				return ops.Plan{}, nil
			}, a.proposeThen(func() {
				a.refreshCloudAfter(tool)
			}))
		}

		ui.Column().Children(func() {
			dialogHeader(title, lead, "cloud-switch-x", closeDlg)
			ui.ScrollView().Style(s.MaxHeight(400)).Children(func() {
				ui.Column().Style(s.Gap(10), s.Padding(16, dialogPadX)).Children(func() {
					switch d.tool {
					case "aws":
						if len(d.choices) > 0 {
							ui.Text(locales.CloudAwsProfileLabel()).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(s.Palette.TextMuted))
							ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
								for _, ch := range d.choices {
									choice := ch
									ui.Button(choice.Name).Key("aws-choice:"+choice.Name).Style(
										s.Height(28),
										s.When(func() bool { a.readGeneral(); return d.selectedName == choice.Name },
											s.Background(pal.AccentSoft), s.BorderColor(Accent), s.TextColor(pal.AccentInk)),
									).OnClick(func() {
										d.selectedName = choice.Name
										d.region = choice.Region
										a.Notify()
									})
								}
							})
						}
						ui.TextInput(nameSig).Placeholder("default").OnSubmit(apply).
							Key("aws-profile-input").Label(locales.CloudAwsProfileLabel())
						ui.TextInput(regionSig).Placeholder("eu-central-1").OnSubmit(apply).
							Key("aws-region-input").Label(locales.CloudAwsRegionLabel())

					case "gcloud":
						if len(d.choices) > 0 {
							ui.Text(locales.CloudGcloudConfigLabel()).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(s.Palette.TextMuted))
							ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
								for _, ch := range d.choices {
									choice := ch
									ui.Button(choice.Name).Key("gcloud-choice:"+choice.Name).Style(
										s.Height(28),
										s.When(func() bool { a.readGeneral(); return d.selectedName == choice.Name },
											s.Background(pal.AccentSoft), s.BorderColor(Accent), s.TextColor(pal.AccentInk)),
									).OnClick(func() {
										d.selectedName = choice.Name
										d.project = choice.Project
										a.Notify()
									})
								}
							})
						}
						ui.TextInput(projectSig).Placeholder("my-gcp-project").OnSubmit(apply).
							Key("gcloud-project-input").Label(locales.CloudGcloudProjectLabel())
						if a.ListGcloudProjects != nil && found {
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Button(locales.CloudGcloudLoadProjects()).Key("gcloud-load-projects").
									Disabled(func() bool { a.readGeneral(); return d.loadingProj }).
									OnClick(func() {
										d.loadingProj = true
										d.projErr = ""
										d.seq++
										seq := d.seq
										a.Notify()
										a.ListGcloudProjects(in.Path, func(list []string, err error) {
											if d.seq != seq {
												return
											}
											d.loadingProj = false
											if err != nil {
												d.projErr = err.Error()
												a.Notify()
												return
											}
											d.remoteProjects = list
											a.Notify()
										})
									})
								ui.Show(func() bool { a.readGeneral(); return d.loadingProj }, func() {
									ui.Text(locales.CliWhoChecking()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
								})
							})
							ui.Dynamic(func() {
								a.readGeneral()
								if d.projErr != "" {
									ui.Text(d.projErr).Style(s.FontSize(11.5), s.TextColor(pal.WarningText))
								}
								if len(d.remoteProjects) > 0 {
									ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
										for _, pid := range d.remoteProjects {
											id := pid
											ui.Button(id).Key("gcloud-proj:"+id).Style(
												s.Height(26),
												s.When(func() bool { a.readGeneral(); return d.project == id },
													s.Background(pal.AccentSoft), s.BorderColor(Accent), s.TextColor(pal.AccentInk)),
											).OnClick(func() {
												d.project = id
												a.Notify()
											})
										}
									})
								}
							})
						}

					case "az":
						ui.Text(locales.CloudAzSubLabel()).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(s.Palette.TextMuted))
						if len(d.choices) == 0 {
							ui.Text(locales.CloudNoChoices()).Style(s.FontSize(12), s.TextColor(pal.TextFaint))
						} else {
							ui.Column().Style(s.Radius(10), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
								for i, ch := range d.choices {
									choice := ch
									isActive := func() bool {
										a.readGeneral()
										return (d.selectedSubID != "" && d.selectedSubID == choice.ID) || (d.selectedSubID == "" && d.selectedSub == choice.Name)
									}
									label := cmp.Or(choice.Name, choice.ID)
									ui.ButtonBase().Key("az-sub:"+strconv.Itoa(i)).Label(label).
										Style(
											s.Gap(8), s.Padding(8, 12), s.Align(s.Center),
											s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0),
											s.Hover(s.Background(pal.RowHover)),
											s.When(isActive, s.Background(pal.ActiveRow)),
											colorFade,
										).OnClick(func() {
										d.selectedSubID = choice.ID
										d.selectedSub = choice.Name
										a.Notify()
									}).Children(func() {
										ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
											clipped(label).Style(s.FontSize(13), s.FontWeight(500))
											if choice.ID != "" {
												clipped(detect.MaskID(choice.ID)).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint))
											}
										})
										ui.Show(isActive, func() {
											ui.Icon(Icon("check")).Style(s.Width(14), s.Height(14), s.TextColor(Accent))
										})
									})
								}
							})
						}
					}
				})
			})

			dialogFooter(func() {
				ui.Button(locales.Cancel()).Style(s.Height(controlHeight)).OnClick(closeDlg)
				ui.PrimaryButton(locales.CloudSwitchApply()).Style(s.Height(controlHeight)).
					Disabled(func() bool { return !canApplyFn() }).OnClick(apply)
			})
		})
	})
}

// cloudLoginView renders Frame 99: explains the native sign-in command and
// launches it without ever touching passwords or storing tokens.
func (a *App) cloudLoginView() {
	d := &a.cloudLogin
	openSig := boundSignal(
		func() bool { a.readGeneral(); return d.open },
		func(v bool) { d.open = v; a.Notify() },
	)
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		c := ui.Current()
		styleDialogPanel(backdrop, panel, 640)

		closeDlg := func() {
			d.open = false
			a.Notify()
		}

		provider := cloudProviderName(d.tool)
		step1Cmd, step2Cmd, step3Title, step3Desc := cloudLoginSteps(d)
		awsNeedsSetup := d.tool == "aws" && !d.hasSSO

		runSignIn := func() {
			tool, bin, profile, hasSSO := d.tool, d.bin, d.profile, d.hasSSO
			closeDlg()
			if tool == "aws" && !hasSSO {
				if a.OpenCloudLogin != nil && bin != "" {
					a.OpenCloudLogin([]string{bin, "configure", "sso"}, func(err error) {
						if err != nil {
							a.planErr = err.Error()
							a.NotifyOps()
							a.Notify()
						}
					})
				}
				return
			}
			if a.BuildPlan == nil {
				return
			}
			a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
				return ops.CloudLoginPlan(tool, bin, profile, hasSSO, env, run.Exec{})
			}, func(p ops.Plan, err error) {
				if err != nil {
					a.planErr = err.Error()
					a.NotifyOps()
					a.Notify()
					return
				}
				a.Propose(p)
				if a.op != nil && !a.op.started {
					a.op.after = func() { a.checkCloudAuth(tool, bin) }
					if a.RunPlan != nil {
						a.startOperation()
					}
				}
			})
		}

		ui.Column().Children(func() {
			lead := locales.CloudLoginLead(d.tool, d.dir)
			step1Desc := locales.CloudLoginStep1Desc(d.dir)
			if awsNeedsSetup {
				lead = locales.CloudLoginLeadTerminal(d.tool, d.dir)
				step1Desc = locales.CloudLoginStep1DescTerminal(d.dir)
			}
			dialogHeader(locales.CloudLoginTitle(provider), lead, "cloud-login-x", closeDlg)

			ui.Column().Style(s.Gap(14), s.Padding(16, dialogPadX)).Children(func() {
				// Numbered steps card (matching Frame 99)
				ui.Column().Style(s.Radius(10), s.Overflow(s.Clip), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
					cloudLoginStepRow(1, step1Cmd, true, step1Desc, false)
					cloudLoginStepRow(2, step2Cmd, true, locales.CloudLoginStep2Desc(d.tool), true)
					cloudLoginStepRow(3, step3Title, false, step3Desc, true)
				})

				// Banner (blue info banner for browser login, warning for non-SSO AWS)
				bannerBg := pal.InfoSoft
				bannerColor := pal.InfoText
				bannerIcon := "info"
				bannerText := locales.CloudLoginBanner()
				if awsNeedsSetup {
					bannerBg = pal.WarningSoft
					bannerColor = pal.WarningText
					bannerIcon = "triangle-alert"
					bannerText = locales.CloudLoginAwsNoSso(d.profile)
				}
				ui.Row().Style(s.Gap(10), s.Padding(10, 12), s.Radius(8), s.Background(bannerBg), s.Align(s.Start)).Children(func() {
					ui.Icon(Icon(bannerIcon)).Style(s.Width(16), s.Height(16), s.TextColor(bannerColor), s.Margin(1, 0, 0, 0), s.NoShrink(true))
					ui.Text(bannerText).Style(s.FontSize(12), s.TextColor(bannerColor), s.Grow(1), s.MinWidth(0))
				})
			})

			// Footer: mono tool/version/source on left, Cancel + primary button on right
			ui.Row().Style(s.Gap(actionButtonGap), s.Padding(12, dialogPadX), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				meta := d.tool + " " + d.version
				if d.source != "" {
					meta += " · " + d.source
				}
				clipped(meta).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
				ui.Button(locales.Cancel()).Key("cloud-login-cancel").Style(s.Height(controlHeight)).OnClick(closeDlg)

				if awsNeedsSetup {
					if a.OpenCloudLogin != nil {
						ui.PrimaryButton("").Key("cloud-login-terminal").Style(s.Height(controlHeight)).
							Label(locales.CloudLoginOpenTerminal()).OnClick(runSignIn).Children(func() {
							ui.Icon(Icon("terminal")).Style(s.Width(14), s.Height(14))
							ui.Text(locales.CloudLoginOpenTerminal()).Style(s.FontWeight(500), s.SingleLine(true))
						})
					} else {
						ui.PrimaryButton("").Key("cloud-login-copy").Style(s.Height(controlHeight)).
							Label(locales.CloudLoginCopyCommand()).OnClick(func() {
							c.WriteClipboard(step1Cmd)
							c.Toast(locales.PrepareCopied())
							closeDlg()
						}).Children(func() {
							ui.Icon(Icon("copy")).Style(s.Width(14), s.Height(14))
							ui.Text(locales.CloudLoginCopyCommand()).Style(s.FontWeight(500), s.SingleLine(true))
						})
					}
				} else if a.BuildPlan != nil {
					ui.PrimaryButton("").Key("cloud-login-go").Style(s.Height(controlHeight)).
						Label(locales.CloudLoginOpenBrowser()).OnClick(runSignIn).Children(func() {
						ui.Icon(Icon("external-link")).Style(s.Width(14), s.Height(14))
						ui.Text(locales.CloudLoginOpenBrowser()).Style(s.FontWeight(500), s.SingleLine(true))
					})
				}
			})
		})
	})
}

func cloudLoginStepRow(num int, title string, mono bool, desc string, topBorder bool) {
	row := ui.Row().Style(s.Gap(12), s.Padding(12, 16), s.Align(s.Start))
	if topBorder {
		row.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.Line))
	}
	row.Children(func() {
		ui.Box().Style(s.Width(22), s.Height(22), s.Radius(11), s.Background(pal.Muted), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Margin(1, 0, 0, 0)).Children(func() {
			ui.Text(strconv.Itoa(num)).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			txt := ui.Text(title).Style(s.FontSize(13), s.FontWeight(500))
			if mono {
				txt.Style(s.Font(FontMono))
			}
			ui.Text(desc).Style(s.FontSize(12), s.TextColor(pal.TextFaint))
		})
	})
}

func cloudLoginSteps(d *cloudLoginDialog) (step1, step2, step3Title, step3Desc string) {
	switch d.tool {
	case "gcloud":
		return "gcloud auth login",
			"gcloud auth list",
			locales.CloudLoginStep3TitleGcloud(),
			locales.CloudLoginStep3DescGcloud(cmp.Or(d.config, "default"))
	case "az":
		return "az login",
			"az ad signed-in-user show",
			locales.CloudLoginStep3TitleAz(),
			locales.CloudLoginStep3DescAz()
	case "aws":
		cmd := "aws sso login"
		if !d.hasSSO {
			cmd = "aws configure sso"
		} else if d.profile != "" && d.profile != "default" {
			cmd = "aws sso login --profile " + d.profile
		}
		return cmd,
			"aws sts get-caller-identity",
			locales.CloudLoginStep3TitleAws(),
			locales.CloudLoginStep3DescAws(cmp.Or(d.profile, "default"))
	}
	return d.tool, d.tool, "", ""
}
