package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/apiclient"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) apiDialogsView() {
	a.apiEnvDialogView()
	a.apiImportDialogView()
	a.apiNewColDialogView()
	a.apiDeleteColDialogView()
	a.apiExtractDialogView()
	a.apiProdConfirmDialogView()
}

func (a *App) hasKeychain() bool {
	return a.KeychainAvailable != nil && a.KeychainAvailable()
}

func (a *App) openAPIEnvDialog(envID string) {
	envs := a.ensureAPIEnvironments()
	env := apiclient.FindEnvironment(envs, envID)
	d := &a.apiState.envDlg
	d.open = true
	d.envID = env.ID
	d.name = env.Name
	d.kind = env.Kind
	d.autoLocal = env.AutoLocal
	d.confirm = env.ConfirmMutations()
	d.err = ""
	d.addingEnv = false
	d.newName = ""
	d.vars = make([]apiEnvVarDraft, 0, len(env.Variables))
	for _, v := range env.Variables {
		hasStored := false
		if v.Secret && a.GetAPISecret != nil {
			if val, ok := a.GetAPISecret(env.ID, v.Name, v.Remember); ok && val != "" {
				hasStored = true
			}
		}
		d.vars = append(d.vars, apiEnvVarDraft{
			Name:      v.Name,
			Value:     v.Value,
			Secret:    v.Secret,
			Remember:  v.Remember || a.hasKeychain(),
			HasStored: hasStored,
		})
	}
	a.NotifyAPI()
}

func (a *App) apiSyncBool(ptr *bool) *ui.Signal[bool] {
	sig := ui.NewSignal(*ptr)
	ui.Watch(a.readAPI, func(_, _ uint64) { sig.Set(*ptr) })
	return sig
}

func (a *App) apiEnvDialogView() {
	d := &a.apiState.envDlg
	openSig := a.apiSyncBool(&d.open)

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		ui.OnCleanup(func() { d.open = false })
		styleDialogPanel(backdrop, panel, 760)

		panel.Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				dialogHeader(locales.ApiEnvDialogTitle(), locales.ApiEnvDialogSubtitle(), "api-env-close", func() {
					d.open = false
					a.NotifyAPI()
				})

				ui.Row().Style(s.Width(s.Fill), s.MinHeight(310), s.Align(s.Stretch)).Children(func() {
					// Left rail: environments list + on-demand new environment input.
					ui.Column().Style(s.Width(180), s.NoShrink(true), s.Padding(12, 10), s.Gap(4), s.BorderColor(pal.Line), s.BorderWidth(0, 1, 0, 0)).Children(func() {
						ui.Dynamic(func() {
							a.readAPI()
							envs := a.ensureAPIEnvironments()
							for _, env := range envs {
								active := env.ID == d.envID
								_, fg := apiEnvColors(env.Kind)
								isBuiltIn := env.ID == "local" || env.ID == "staging" || env.ID == "prod"

								rowStyle := s.Of(
									s.Width(s.Fill), s.Height(32), s.Padding(0, 6, 0, 0),
									s.Radius(8), s.Gap(4), s.Align(s.Center), colorFade,
								)
								if active {
									rowStyle = s.Of(rowStyle, s.Background(pal.AccentSoft))
								} else {
									rowStyle = s.Of(rowStyle, s.Hover(s.Background(pal.RowHover)))
								}
								ui.Row().Style(rowStyle).Children(func() {
									b := ui.ButtonBase().Key("api-env-side:"+env.ID).
										Label(env.Name).
										Style(s.Direction(s.Horizontal), s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Padding(0, 4, 0, 10), s.Gap(8), s.Align(s.Center)).
										OnClick(func() {
											a.openAPIEnvDialog(env.ID)
										})
									b.Children(func() {
										ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(fg), s.NoShrink(true))
										ui.Text(env.Name).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
									})
									if !isBuiltIn {
										del := ui.ButtonBase().Key("api-env-del:"+env.ID).
											Label(locales.ApiDeleteColAction()).Tooltip(locales.ApiDeleteColAction()).
											Style(
												s.Width(20), s.Height(20), s.Radius(5),
												s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
												s.TextColor(s.Palette.TextMuted),
												s.Hover(s.Background(pal.DangerSoft), s.TextColor(s.Palette.Danger)),
												colorFade,
											).
											OnClick(func() {
												a.deleteCustomAPIEnvironment(env.ID)
											})
										del.Children(func() {
											ui.Icon(Icon("trash-2")).Style(s.Width(11), s.Height(11))
										})
									} else {
										ui.Textf("%d", len(env.Variables)).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.Padding(0, 2, 0, 0), s.NoShrink(true))
									}
								})
							}
						})

						ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(pal.Line), s.Margin(6, 0))
						ui.Show(func() bool { a.readAPI(); return d.addingEnv }, func() {
							newNameSig := ui.NewSignal(d.newName)
							ui.TextInput(newNameSig).
								Placeholder(locales.ApiEnvAddEnv()).
								OnSubmit(func() { a.createNewAPIEnvironment() }).
								Key("api-env-new-name").
								Style(s.Width(s.Fill), s.Height(28)).
								OnChange(func() { d.newName = newNameSig.Peek() })

							ui.Row().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
								ui.PrimaryButton(locales.SettingsSave()).Key("api-env-add-btn").Style(s.Height(26), s.Grow(1)).
									Disabled(func() bool { return strings.TrimSpace(newNameSig.Get()) == "" }).
									OnClick(func() {
										a.createNewAPIEnvironment()
									})
								ui.Button(locales.Cancel()).Key("api-env-add-cancel").Style(s.Height(26)).OnClick(func() {
									d.addingEnv = false
									d.newName = ""
									a.NotifyAPI()
								})
							})
						}, func() {
							addBtn := ui.ButtonBase().Key("api-env-show-add").
								Label(locales.ApiEnvAddEnv()).
								Style(
									s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(30),
									s.Padding(0, 10), s.Radius(8), s.Gap(6), s.Align(s.Center),
									s.Hover(s.Background(pal.RowHover)), colorFade,
								).
								OnClick(func() {
									d.addingEnv = true
									d.newName = ""
									a.NotifyAPI()
								})
							addBtn.Children(func() {
								ui.Icon(Icon("plus")).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								ui.Text(locales.ApiEnvAddEnv()).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
							})
						})
					})

					// Right side: selected environment header, guard/auto-local banner, and structured variables table.
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(14, 16), s.Gap(10)).Children(func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
							ui.Box().Style(
								s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true),
								s.Background(func() s.Color {
									a.readAPI()
									_, efg := apiEnvColors(d.kind)
									return efg
								}),
							)
							ui.Text(func() string { a.readAPI(); return d.name }).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true))
							ui.Spacer()
							ui.Text(func() string { a.readAPI(); return locales.ApiVarCount(len(d.vars)) }).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint))
						})

						ui.DynamicOn(func() string { a.readAPI(); return d.kind }, func(kind string) {
							switch kind {
							case store.APIEnvLocal:
								ui.Row().Style(s.Padding(9, 12), s.Radius(9), s.Background(pal.SuccessSoft), s.Gap(10), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
										ui.Text(locales.ApiEnvAutoLocal()).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(pal.SuccessText))
										ui.Text(locales.ApiEnvAutoLocalHint()).Style(s.FontSize(11), s.TextColor(pal.SuccessText))
									})
									toggleAction("api-env-autolocal", func() bool {
										a.readAPI()
										return d.autoLocal
									}, func(v bool) {
										d.autoLocal = v
										a.NotifyAPI()
									}).Label(locales.ApiEnvAutoLocal())
								})
							case store.APIEnvProd:
								ui.Row().Style(s.Padding(9, 12), s.Radius(9), s.Background(pal.DangerSoft), s.Gap(10), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
									ui.Icon(Icon("shield")).Style(s.Width(14), s.Height(14), s.TextColor(pal.DangerText), s.NoShrink(true))
									ui.Text(locales.ApiEnvProdConfirm()).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(pal.DangerText), s.Grow(1), s.MinWidth(0))
									toggleAction("api-env-prod-confirm", func() bool {
										a.readAPI()
										return d.confirm
									}, func(v bool) {
										d.confirm = v
										a.NotifyAPI()
									}).Label(locales.ApiEnvProdConfirm())
								})
							}
						})

						// Structured variables table island (white header matching all Hearth tables).
						ui.Column().Style(s.Width(s.Fill), s.Radius(10), s.Overflow(s.Clip), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
							ui.Row().Style(s.Padding(9, 12), s.Gap(8), s.Align(s.Center), s.Background(s.Palette.Background), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
								ui.Text(locales.ApiKeyPlaceholder()).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Width(124), s.NoShrink(true), s.SingleLine(true))
								ui.Text(locales.ApiValuePlaceholder()).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
								ui.Text(locales.ApiEnvColType()).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Width(92), s.NoShrink(true), s.SingleLine(true))
								ui.Box().Style(s.Width(26), s.NoShrink(true))
							})

							ui.ScrollView().Key("api-env-vars-scroll").Style(s.MaxHeight(220), s.Width(s.Fill)).Children(func() {
								type varsKey struct {
									envID string
									count int
								}
								ui.DynamicOn(func() varsKey {
									a.readAPI()
									return varsKey{envID: d.envID, count: len(d.vars)}
								}, func(vk varsKey) {
									ui.Column().Style(s.Width(s.Fill)).Children(func() {
										for i := 0; i < vk.count; i++ {
											idx := i
											rk := fmt.Sprintf("api-ev-%s-%d", vk.envID, idx)
											rowStyle := s.Of(s.Padding(8, 12), s.Gap(8), s.Align(s.Center), s.Width(s.Fill))
											if idx > 0 {
												rowStyle = s.Of(rowStyle, s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.Line))
											}

											var initName, initVal string
											if idx < len(d.vars) {
												initName = d.vars[idx].Name
												initVal = d.vars[idx].Value
											}
											nameSig := ui.NewSignal(initName)
											valSig := ui.NewSignal(initVal)

											ui.Row().Style(rowStyle).Children(func() {
												ui.TextInput(nameSig).
													Placeholder(locales.ApiKeyPlaceholder()).
													Key(rk+":n").
													Style(s.Font(FontMono), s.Width(124), s.Height(controlHeight)).
													OnChange(func() {
														if idx < len(d.vars) {
															d.vars[idx].Name = nameSig.Peek()
														}
													})

												ui.TextInput(valSig).
													Placeholder(func() string {
														a.readAPI()
														if idx < len(d.vars) {
															v := &d.vars[idx]
															if v.Secret && v.HasStored && !v.DirtyValue {
																return apiclient.RedactedPlaceholder
															}
														}
														return locales.ApiValuePlaceholder()
													}).
													Password(func() bool {
														a.readAPI()
														if idx < len(d.vars) {
															return d.vars[idx].Secret && !d.vars[idx].Reveal
														}
														return false
													}).
													Key(rk+":v").
													Style(s.Font(FontMono), s.Grow(1), s.MinWidth(0), s.Height(controlHeight)).
													OnChange(func() {
														if idx < len(d.vars) {
															d.vars[idx].Value = valSig.Peek()
															d.vars[idx].DirtyValue = true
														}
													})

												// Single compact type toggle pill: Plain vs Keychain/Session.
												isSecret := func() bool {
													a.readAPI()
													return idx < len(d.vars) && d.vars[idx].Secret
												}
												secBtn := ui.ButtonBase().Key(rk+":sec").
													Label(locales.ApiEnvSecretToggle()).
													Tooltip(locales.ApiEnvSecretToggle()).
													Style(
														s.Direction(s.Horizontal), s.Width(92), s.Height(controlHeight),
														s.Padding(0, 8), s.Radius(7), s.Gap(5),
														s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
														s.BorderWidth(1), s.BorderColor(pal.Line), colorFade,
														s.Background(func() s.Color {
															if isSecret() {
																return pal.AccentSoft
															}
															return pal.Subtle
														}),
														s.TextColor(func() s.Color {
															if isSecret() {
																return pal.AccentInk
															}
															return s.Palette.TextMuted
														}),
													).
													OnClick(func() {
														if idx < len(d.vars) {
															d.vars[idx].Secret = !d.vars[idx].Secret
															a.NotifyAPI()
														}
													})
												secBtn.Children(func() {
													ui.Show(isSecret, func() {
														ui.Icon(Icon("key-round")).Style(s.Width(11), s.Height(11), s.NoShrink(true))
														txt := locales.ApiEnvSessionBadge()
														if a.hasKeychain() {
															txt = locales.ApiEnvSecretBadge()
														}
														ui.Text(txt).Style(s.FontSize(11), s.FontWeight(600), s.SingleLine(true))
													}, func() {
														ui.Icon(Icon("file-text")).Style(s.Width(11), s.Height(11), s.NoShrink(true))
														ui.Text(locales.ApiEnvPlainBadge()).Style(s.FontSize(11), s.FontWeight(600), s.SingleLine(true))
													})
												})

												delBtn := ui.ButtonBase().Key(rk+":del").
													Label(locales.KubeBulkDelete()).Tooltip(locales.KubeBulkDelete()).
													Style(
														s.Width(26), s.Height(26), s.Radius(6),
														s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
														s.TextColor(s.Palette.TextMuted),
														s.Hover(s.Background(pal.DangerSoft), s.TextColor(s.Palette.Danger)),
														colorFade,
													).
													OnClick(func() {
														if idx >= 0 && idx < len(d.vars) {
															d.vars = slices.Delete(d.vars, idx, idx+1)
															a.NotifyAPI()
														}
													})
												delBtn.Children(func() {
													ui.Icon(Icon("trash-2")).Style(s.Width(14), s.Height(14))
												})
											})
										}
									})
								})
							})

							addVarBtn := ui.ButtonBase().Key("api-env-add-var").
								Label(locales.ApiEnvAddVar()).
								Style(
									s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(8, 10),
									s.Gap(6), s.Align(s.Center),
									s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0),
									s.Hover(s.Background(pal.RowHover)), colorFade,
								).
								OnClick(func() {
									d.vars = append(d.vars, apiEnvVarDraft{Remember: a.hasKeychain()})
									a.NotifyAPI()
								})
							addVarBtn.Children(func() {
								ui.Icon(Icon("plus")).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
								ui.Text(locales.ApiEnvAddVar()).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.TextMuted))
							})
						})

						ui.Show(func() bool { a.readAPI(); return d.err != "" }, func() {
							ui.Text(func() string { a.readAPI(); return d.err }).Style(s.FontSize(11.5), s.TextColor(pal.DangerText))
						})
					})
				})

				dialogFooter(func() {
					ui.Text(locales.ApiEnvFooterNote()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
					ui.Button(locales.Cancel()).Key("api-env-cancel").Style(s.Height(controlHeight)).OnClick(func() {
						d.open = false
						a.NotifyAPI()
					})
					ui.PrimaryButton(locales.SettingsSave()).Key("api-env-save").Style(s.Height(controlHeight)).OnClick(func() {
						a.saveAPIEnvDialog()
					})
				})
			})
		})
	})
}

func (a *App) deleteCustomAPIEnvironment(envID string) {
	if envID == "local" || envID == "staging" || envID == "prod" {
		return
	}
	a.APIEnvironments = store.DeleteAPIEnvironment(a.ensureAPIEnvironments(), envID)
	if a.APIActiveEnvID == envID {
		a.APIActiveEnvID = "local"
	}
	a.savePreferences()
	if a.apiState.envDlg.envID == envID {
		a.openAPIEnvDialog("local")
		return
	}
	a.NotifyAPI()
}

func (a *App) createNewAPIEnvironment() {
	d := &a.apiState.envDlg
	name := strings.TrimSpace(d.newName)
	if name == "" {
		return
	}
	id := fmt.Sprintf("env-%d", time.Now().UnixNano())
	kind := store.APIEnvStaging
	if strings.Contains(strings.ToLower(name), "prod") {
		kind = store.APIEnvProd
	} else if strings.Contains(strings.ToLower(name), "local") {
		kind = store.APIEnvLocal
	}
	env := store.APIEnvironment{
		ID:   id,
		Name: name,
		Kind: kind,
		Variables: []store.APIEnvVar{
			{Name: "baseUrl", Value: ""},
		},
	}
	a.APIEnvironments = store.UpsertAPIEnvironment(a.ensureAPIEnvironments(), env)
	a.savePreferences()
	a.openAPIEnvDialog(id)
}

func (a *App) saveAPIEnvDialog() {
	d := &a.apiState.envDlg
	env := apiclient.FindEnvironment(a.ensureAPIEnvironments(), d.envID)
	env.AutoLocal = d.autoLocal
	confirm := d.confirm
	env.ConfirmProdMutations = &confirm
	env.Variables = nil

	for _, v := range d.vars {
		name := strings.TrimSpace(v.Name)
		if name == "" {
			continue
		}
		if v.Secret {
			remember := v.Remember && a.hasKeychain()
			if v.DirtyValue && a.SetAPISecret != nil {
				if v.Value == "" {
					if a.DeleteAPISecret != nil {
						_ = a.DeleteAPISecret(env.ID, name)
					}
				} else if err := a.SetAPISecret(env.ID, name, v.Value, remember); err != nil {
					d.err = err.Error()
					a.NotifyAPI()
					return
				}
			}
			// Never persist secret values into settings.json.
			env.Variables = append(env.Variables, store.APIEnvVar{
				Name:     name,
				Secret:   true,
				Remember: remember,
			})
		} else {
			env.Variables = append(env.Variables, store.APIEnvVar{
				Name:  name,
				Value: v.Value,
			})
		}
	}

	a.APIEnvironments = store.UpsertAPIEnvironment(a.ensureAPIEnvironments(), env)
	a.savePreferences()
	d.open = false
	a.NotifyAPI()
}

func (a *App) apiImportDialogView() {
	d := &a.apiState.importDlg
	openSig := a.apiSyncBool(&d.open)

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		ui.OnCleanup(func() { d.open = false })
		styleDialogPanel(backdrop, panel, 600)
		tabSig := ui.NewSignal(d.tab)
		inputSig := ui.NewSignal(d.input)

		panel.Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				dialogHeader(locales.ApiImportDialogTitle(), "", "api-imp-close", func() {
					d.open = false
					a.NotifyAPI()
				})
				ui.Column().Style(s.Padding(14, dialogPadX), s.Gap(10), s.Width(s.Fill)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						segments("api-imp-tabs", tabSig, []segment{
							{locales.ApiImportTabCurl(), ""},
							{locales.ApiImportTabOpenAPI(), ""},
							{locales.ApiImportTabPostman(), ""},
						}).OnChange(func() {
							v := tabSig.Peek()
							if d.tab != v {
								d.tab = v
								d.err = ""
								a.NotifyAPI()
							}
						})
						ui.Spacer()
						ui.Show(func() bool { return tabSig.Get() > 0 && a.PickAPIImportFile != nil }, func() {
							ui.Button(locales.ApiImportLoadFile()).Key("api-imp-file").Style(s.Height(controlHeight)).OnClick(func() {
								a.PickAPIImportFile(func(content string, err error) {
									if err != nil {
										d.err = err.Error()
										a.NotifyAPI()
										return
									}
									if content != "" {
										d.input = content
										inputSig.Set(content)
										d.err = ""
										a.NotifyAPI()
									}
								})
							})
						})
					})

					ui.TextInput(inputSig).
						Placeholder(locales.ApiImportPastePlaceholder()).
						Multiline(true).
						Key("api-imp-input").
						Style(s.Font(FontMono), s.Width(s.Fill), s.Height(150)).
						OnChange(func() { d.input = inputSig.Peek() })

					ui.Show(func() bool { a.readAPI(); return d.err != "" }, func() {
						ui.Text(func() string { a.readAPI(); return d.err }).Style(s.FontSize(11.5), s.TextColor(pal.DangerText))
					})
				})

				dialogFooter(func() {
					ui.Button(locales.Cancel()).Key("api-imp-cancel").Style(s.Height(controlHeight)).OnClick(func() {
						d.open = false
						a.NotifyAPI()
					})
					ui.PrimaryButton(locales.ApiImportAction()).Key("api-imp-apply").Style(s.Height(controlHeight)).
						Disabled(func() bool { return strings.TrimSpace(inputSig.Get()) == "" }).
						OnClick(func() {
							a.applyAPIImport()
						})
				})
			})
		})
	})
}

func (a *App) applyAPIImport() {
	d := &a.apiState.importDlg
	raw := strings.TrimSpace(d.input)
	if raw == "" {
		return
	}
	switch d.tab {
	case 0: // curl
		req, err := apiclient.ParseCurl(raw)
		if err != nil {
			d.err = err.Error()
			a.NotifyAPI()
			return
		}
		d.open = false
		a.openAPIRequestTab(req, "curl")
		a.NotifyAPI()
		a.router.Push(apiWorkspacePage)
	case 1: // OpenAPI
		col, err := apiclient.ImportOpenAPI([]byte(raw))
		if err != nil {
			d.err = err.Error()
			a.NotifyAPI()
			return
		}
		a.APICollections = store.UpsertAPICollection(a.APICollections, col)
		a.savePreferences()
		d.open = false
		a.openAPISource(apiSourceItem{
			id:           "col:" + col.ID,
			kind:         apiSourceCollection,
			name:         col.Name,
			collectionID: col.ID,
			requestCount: len(col.Requests),
		})
		a.NotifyAPI()
	case 2: // Postman
		col, err := apiclient.ImportPostman([]byte(raw))
		if err != nil {
			d.err = err.Error()
			a.NotifyAPI()
			return
		}
		a.APICollections = store.UpsertAPICollection(a.APICollections, col)
		a.savePreferences()
		d.open = false
		a.openAPISource(apiSourceItem{
			id:           "col:" + col.ID,
			kind:         apiSourceCollection,
			name:         col.Name,
			collectionID: col.ID,
			requestCount: len(col.Requests),
		})
		a.NotifyAPI()
	}
}

func (a *App) apiNewColDialogView() {
	d := &a.apiState.newColDlg
	openSig := a.apiSyncBool(&d.open)

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		ui.OnCleanup(func() { d.open = false })
		styleDialogPanel(backdrop, panel, 420)
		nameSig := ui.NewSignal(d.name)

		panel.Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				dialogHeader(locales.ApiNewColDialogTitle(), "", "api-newcol-close", func() {
					d.open = false
					a.NotifyAPI()
				})
				ui.Column().Style(s.Padding(14, dialogPadX), s.Gap(8), s.Width(s.Fill)).Children(func() {
					ui.TextInput(nameSig).
						Placeholder(locales.ApiNewColNamePlaceholder()).
						OnSubmit(func() { a.submitNewAPICollection() }).
						Key("api-newcol-name").
						Style(s.Width(s.Fill), s.Height(controlHeight)).
						OnChange(func() { d.name = nameSig.Peek() })
				})
				dialogFooter(func() {
					ui.Button(locales.Cancel()).Key("api-newcol-cancel").Style(s.Height(controlHeight)).OnClick(func() {
						d.open = false
						a.NotifyAPI()
					})
					ui.PrimaryButton(locales.SettingsSave()).Key("api-newcol-save").Style(s.Height(controlHeight)).
						Disabled(func() bool { return strings.TrimSpace(nameSig.Get()) == "" }).
						OnClick(func() { a.submitNewAPICollection() })
				})
			})
		})
	})
}

func (a *App) apiDeleteColDialogView() {
	d := &a.apiState.deleteColDlg
	openSig := a.apiSyncBool(&d.open)

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		ui.OnCleanup(func() { d.open = false })
		styleDialogPanel(backdrop, panel, 420)
		panel.Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				dialogHeaderColored(locales.ApiDeleteColTitle(), "", pal.DangerText, "api-delcol-close", func() {
					d.open = false
					a.NotifyAPI()
				})
				ui.Column().Style(s.Padding(14, dialogPadX), s.Gap(8), s.Width(s.Fill)).Children(func() {
					ui.Text(func() string { a.readAPI(); return locales.ApiDeleteColBody(d.name) }).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text))
				})
				dialogFooter(func() {
					ui.Button(locales.Cancel()).Key("api-delcol-cancel").Style(s.Height(controlHeight)).OnClick(func() {
						d.open = false
						a.NotifyAPI()
					})
					btn := ui.ButtonBase().Key("api-delcol-confirm").
						Label(locales.ApiDeleteColAction()).
						Style(s.Height(controlHeight), s.Padding(0, 14), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Palette.Danger)).
						OnClick(func() {
							a.APICollections = store.DeleteAPICollection(a.APICollections, d.colID)
							if a.apiState.activeColID == d.colID {
								a.apiState.activeColID = ""
								a.apiState.activeSourceID = ""
								a.apiState.activeSourceName = ""
								a.apiState.activeRequests = nil
							}
							a.savePreferences()
							d.open = false
							a.NotifyAPI()
						})
					btn.Children(func() {
						ui.Text(locales.ApiDeleteColAction()).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.AccentText))
					})
				})
			})
		})
	})
}

func (a *App) submitNewAPICollection() {
	d := &a.apiState.newColDlg
	name := strings.TrimSpace(d.name)
	if name == "" {
		return
	}
	col := store.APICollection{
		ID:   fmt.Sprintf("col-%d", time.Now().UnixNano()),
		Name: name,
		Requests: []store.APISavedRequest{{
			ID:       "req-1",
			Name:     "/health",
			Protocol: apiclient.ProtocolHTTP,
			Method:   "GET",
			URL:      "{{baseUrl}}/health",
			BodyType: apiclient.BodyNone,
		}},
	}
	a.APICollections = store.UpsertAPICollection(a.APICollections, col)
	a.savePreferences()
	d.open = false
	a.openAPISource(apiSourceItem{
		id:           "col:" + col.ID,
		kind:         apiSourceCollection,
		name:         col.Name,
		collectionID: col.ID,
		requestCount: len(col.Requests),
	})
	a.NotifyAPI()
}

func (a *App) openAPIExtractDialog(tab *apiOpenTab) {
	a.apiState.extractDlg = apiExtractDlgState{
		open:     true,
		tabID:    tab.id,
		jsonPath: "$.access_token",
		varName:  "token",
		asSecret: true,
	}
	a.NotifyAPI()
}

func (a *App) evalAPIExtract(tabID, jsonPath string) (string, string) {
	var respBody []byte
	for _, tb := range a.apiState.tabs {
		if tb.id == tabID && tb.lastResp != nil {
			respBody = tb.lastResp.Body
			break
		}
	}
	preview, perr := apiclient.ExtractJSONPath(respBody, jsonPath)
	if perr != nil {
		return "", perr.Error()
	}
	return preview, ""
}

func (a *App) apiExtractDialogView() {
	d := &a.apiState.extractDlg
	openSig := a.apiSyncBool(&d.open)

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		ui.OnCleanup(func() { d.open = false })
		styleDialogPanel(backdrop, panel, 460)
		jsonPathSig := ui.NewSignal(d.jsonPath)
		varNameSig := ui.NewSignal(d.varName)
		asSecretSig := ui.NewSignal(d.asSecret)

		panel.Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				dialogHeader(locales.ApiExtractTitle(), "", "api-ext-close", func() {
					d.open = false
					a.NotifyAPI()
				})
				ui.Column().Style(s.Padding(14, dialogPadX), s.Gap(10), s.Width(s.Fill)).Children(func() {
					ui.TextInput(jsonPathSig).
						Placeholder(locales.ApiExtractPath()).
						Key("api-ext-path").
						Style(s.Font(FontMono), s.Width(s.Fill), s.Height(controlHeight)).
						OnChange(func() { d.jsonPath = jsonPathSig.Peek() })
					ui.TextInput(varNameSig).
						Placeholder(locales.ApiExtractVarName()).
						Key("api-ext-var").
						Style(s.Font(FontMono), s.Width(s.Fill), s.Height(controlHeight)).
						OnChange(func() { d.varName = varNameSig.Peek() })
					ui.Checkbox(asSecretSig, locales.ApiExtractSaveKeychain()).
						Key("api-ext-secret").
						OnChange(func() { d.asSecret = asSecretSig.Peek() })

					ui.Dynamic(func() {
						a.readAPI()
						preview, errMsg := a.evalAPIExtract(d.tabID, jsonPathSig.Get())
						if errMsg != "" {
							ui.Text(errMsg).Style(s.FontSize(11.5), s.TextColor(pal.DangerText))
							return
						}
						ui.Box().Style(s.Padding(8, 10), s.Radius(8), s.Background(pal.SuccessSoft), s.Width(s.Fill)).Children(func() {
							ui.Text(func() string {
								shown := preview
								if asSecretSig.Get() && len(shown) > 6 {
									shown = shown[:3] + "••••••" + shown[len(shown)-2:]
								}
								return "{{" + varNameSig.Get() + "}} = " + shown
							}).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.SuccessText))
						})
					})
				})
				dialogFooter(func() {
					ui.Button(locales.Cancel()).Key("api-ext-cancel").Style(s.Height(controlHeight)).OnClick(func() {
						d.open = false
						a.NotifyAPI()
					})
					ui.PrimaryButton(locales.ApiExtractApply()).Key("api-ext-apply").Style(s.Height(controlHeight)).
						Disabled(func() bool {
							a.readAPI()
							_, errMsg := a.evalAPIExtract(d.tabID, jsonPathSig.Get())
							return errMsg != "" || strings.TrimSpace(varNameSig.Get()) == ""
						}).
						OnClick(func() {
							a.applyAPIExtract()
						})
				})
			})
		})
	})
}

func (a *App) applyAPIExtract() {
	d := &a.apiState.extractDlg
	varName := strings.TrimSpace(d.varName)
	preview, errMsg := a.evalAPIExtract(d.tabID, d.jsonPath)
	d.preview = preview
	d.err = errMsg
	if varName == "" || errMsg != "" {
		a.NotifyAPI()
		return
	}
	env := a.activeAPIEnv()
	if d.asSecret && a.SetAPISecret != nil {
		remember := a.hasKeychain()
		_ = a.SetAPISecret(env.ID, varName, preview, remember)
		found := false
		for i := range env.Variables {
			if env.Variables[i].Name == varName {
				env.Variables[i].Secret = true
				env.Variables[i].Remember = remember
				env.Variables[i].Value = ""
				found = true
				break
			}
		}
		if !found {
			env.Variables = append(env.Variables, store.APIEnvVar{Name: varName, Secret: true, Remember: remember})
		}
		a.APIEnvironments = store.UpsertAPIEnvironment(a.ensureAPIEnvironments(), env)
		a.savePreferences()
	} else {
		if a.apiState.sessionVars == nil {
			a.apiState.sessionVars = map[string]map[string]string{}
		}
		if a.apiState.sessionVars[env.ID] == nil {
			a.apiState.sessionVars[env.ID] = map[string]string{}
		}
		a.apiState.sessionVars[env.ID][varName] = preview
	}
	d.open = false
	a.NotifyAPI()
}

func (a *App) apiProdConfirmDialogView() {
	d := &a.apiState.prodConfirm
	openSig := a.apiSyncBool(&d.open)

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		ui.OnCleanup(func() { d.open = false })
		styleDialogPanel(backdrop, panel, 460)
		panel.Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				dialogHeaderColored(locales.ApiProdConfirmTitle(d.method), "", pal.DangerText, "api-prod-close", func() {
					d.open = false
					a.NotifyAPI()
				})
				ui.Column().Style(s.Padding(14, dialogPadX), s.Gap(10), s.Width(s.Fill)).Children(func() {
					ui.Text(func() string { a.readAPI(); return locales.ApiProdConfirmBody(d.method, d.url) }).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text))
				})
				dialogFooter(func() {
					ui.Button(locales.ApiProdUnlockSession()).Key("api-prod-unlock").Style(s.Height(controlHeight)).OnClick(func() {
						a.apiState.prodUnlocked = true
						d.open = false
						if tab := a.findAPITab(d.tabID); tab != nil {
							a.executeAPITab(tab, a.activeAPIEnv())
						}
						a.NotifyAPI()
					})
					ui.Button(locales.Cancel()).Key("api-prod-cancel").Style(s.Height(controlHeight)).OnClick(func() {
						d.open = false
						a.NotifyAPI()
					})
					btn := ui.ButtonBase().Key("api-prod-confirm").
						Label(locales.ApiProdConfirmAction()).
						Style(s.Height(controlHeight), s.Padding(0, 14), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Palette.Danger)).
						OnClick(func() {
							d.open = false
							if tab := a.findAPITab(d.tabID); tab != nil {
								a.executeAPITab(tab, a.activeAPIEnv())
							}
							a.NotifyAPI()
						})
					btn.Children(func() {
						ui.Text(locales.ApiProdConfirmAction()).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.AccentText))
					})
				})
			})
		})
	})
}

func (a *App) findAPITab(id string) *apiOpenTab {
	for _, tb := range a.apiState.tabs {
		if tb.id == id {
			return tb
		}
	}
	return nil
}
