package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/apiclient"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) apiDialogsView(c *ui.Context) {
	a.apiEnvDialogView(c)
	a.apiImportDialogView(c)
	a.apiNewColDialogView(c)
	a.apiDeleteColDialogView(c)
	a.apiExtractDialogView(c)
	a.apiProdConfirmDialogView(c)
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
}

func (a *App) apiEnvDialogView(c *ui.Context) {
	d := &a.apiState.envDlg
	if !d.open {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	envs := a.ensureAPIEnvironments()

	dialogBase(c, &d.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 760)
		panel.Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				dialogHeader(c, locales.ApiEnvDialogTitle(), locales.ApiEnvDialogSubtitle(), "api-env-close", func() {
					d.open = false
				})

				ui.Row(c).FillWidth().MinHeight(310).AlignItems(ui.Stretch).Children(func() {
					// Left rail: environments list + on-demand new environment input.
					ui.Column(c).Width(180).Shrink(0).Padding(12, 10).Gap(4).
						BorderWidth(0, 1, 0, 0).BorderColor(pal.Line).Children(func() {
						for _, env := range envs {
							active := env.ID == d.envID
							_, fg := apiEnvColors(t, env.Kind)
							isBuiltIn := env.ID == "local" || env.ID == "staging" || env.ID == "prod"
							delClicked := false
							b := ui.ButtonBase(c.Key("api-env-side:"+env.ID)).Row().FillWidth().Height(32).Padding(0, 8, 0, 10).Radius(8).
								Gap(8).AlignItems(ui.Center).Label(env.Name).Transition(colorFade)
							switch {
							case active:
								b.Background(pal.AccentSoft)
							case b.Hovered():
								b.Background(pal.RowHover)
							}
							b.Children(func() {
								ui.Box(c).Size(7, 7).Radius(4).Background(fg).Shrink(0)
								ui.Text(c, env.Name).FontSize(12.5).FontWeight(500).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
								if !isBuiltIn {
									del := ui.ButtonBase(c.Key("api-env-del:"+env.ID)).Size(20, 20).Radius(5).Center().Shrink(0).
										Label(locales.ApiDeleteColAction()).Tooltip(locales.ApiDeleteColAction()).Transition(colorFade).OnClick(func() {
										delClicked = true
										a.deleteCustomAPIEnvironment(env.ID)
									})
									delFg := t.TextMuted
									if del.Hovered() {
										del.Background(pal.DangerSoft)
										delFg = t.Danger
									}
									del.Children(func() {
										ui.Icon(c, Icon("trash-2")).Size(11, 11).TextColor(delFg)
									})
								} else {
									ui.Text(c, fmt.Sprintf("%d", len(env.Variables))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Shrink(0)
								}
							})
							if b.Clicked() && !delClicked {
								a.openAPIEnvDialog(env.ID)
							}
						}

						ui.Box(c).Height(1).FillWidth().Background(pal.Line).Margin(6, 0)
						if d.addingEnv {
							ui.TextInput(c.Key("api-env-new-name"), &d.newName).
								Placeholder(locales.ApiEnvAddEnv()).FillWidth().Height(28).
								OnSubmit(func() { a.createNewAPIEnvironment() })
							ui.Row(c).Gap(6).FillWidth().Children(func() {
								ui.PrimaryButton(c.Key("api-env-add-btn"), locales.SettingsSave()).Height(26).Grow(1).
									Disabled(strings.TrimSpace(d.newName) == "").OnClick(func() {
									a.createNewAPIEnvironment()
								})
								ui.Button(c.Key("api-env-add-cancel"), locales.Cancel()).Height(26).OnClick(func() {
									d.addingEnv = false
									d.newName = ""
								})
							})
						} else {
							addBtn := ui.ButtonBase(c.Key("api-env-show-add")).Row().FillWidth().Height(30).Padding(0, 10).Radius(8).
								Gap(6).AlignItems(ui.Center).Label(locales.ApiEnvAddEnv()).Transition(colorFade).OnClick(func() {
								d.addingEnv = true
								d.newName = ""
							})
							if addBtn.Hovered() {
								addBtn.Background(pal.RowHover)
							}
							addBtn.Children(func() {
								ui.Icon(c, Icon("plus")).Size(13, 13).TextColor(t.TextMuted).Shrink(0)
								ui.Text(c, locales.ApiEnvAddEnv()).FontSize(12).FontWeight(500).TextColor(t.TextMuted).SingleLine()
							})
						}
					})

					// Right side: selected environment header, guard/auto-local banner, and structured variables table.
					ui.Column(c).Grow(1).MinWidth(0).Padding(14, 16).Gap(10).Children(func() {
						_, efg := apiEnvColors(t, d.kind)
						ui.Row(c).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
							ui.Box(c).Size(8, 8).Radius(4).Background(efg).Shrink(0)
							ui.Text(c, d.name).FontSize(14).FontWeight(600).TextColor(t.Text).SingleLine()
							ui.Spacer(c)
							ui.Text(c, locales.ApiVarCount(len(d.vars))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
						})

						switch d.kind {
						case store.APIEnvLocal:
							ui.Row(c).Padding(9, 12).Radius(9).Background(pal.SuccessSoft).Gap(10).AlignItems(ui.Center).FillWidth().Children(func() {
								ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
									ui.Text(c, locales.ApiEnvAutoLocal()).FontSize(12).FontWeight(600).TextColor(pal.SuccessText)
									ui.Text(c, locales.ApiEnvAutoLocalHint()).FontSize(11).TextColor(pal.SuccessText).Wrap()
								})
								toggle(c, "api-env-autolocal", &d.autoLocal).
									Label(locales.ApiEnvAutoLocal())
							})
						case store.APIEnvProd:
							ui.Row(c).Padding(9, 12).Radius(9).Background(pal.DangerSoft).Gap(10).AlignItems(ui.Center).FillWidth().Children(func() {
								ui.Icon(c, Icon("shield")).Size(14, 14).TextColor(pal.DangerText).Shrink(0)
								ui.Text(c, locales.ApiEnvProdConfirm()).FontSize(12).FontWeight(500).TextColor(pal.DangerText).Grow(1).MinWidth(0).Wrap()
								toggle(c, "api-env-prod-confirm", &d.confirm).
									Label(locales.ApiEnvProdConfirm())
							})
						}

						// Structured variables table island (white header matching all Hearth tables).
						ui.Column(c).FillWidth().Radius(10).Clip().Background(t.Background).
							BorderWidth(1).BorderColor(pal.Line).Children(func() {
							ui.Row(c).Padding(9, 12).Gap(8).AlignItems(ui.Center).Background(t.Background).
								BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
								ui.Text(c, locales.ApiKeyPlaceholder()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Width(124).Shrink(0).SingleLine()
								ui.Text(c, locales.ApiValuePlaceholder()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Grow(1).MinWidth(0).SingleLine()
								ui.Text(c, locales.ApiEnvColType()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Width(92).Shrink(0).SingleLine()
								ui.Box(c).Width(26).Shrink(0)
							})

							ui.Scroll(c.Key("api-env-vars-scroll")).MaxHeight(220).FillWidth().Children(func() {
								ui.Column(c).FillWidth().Children(func() {
									for i := range d.vars {
										v := &d.vars[i]
										rk := fmt.Sprintf("api-ev-%s-%d", d.envID, i)
										row := ui.Row(c).Padding(8, 12).Gap(8).AlignItems(ui.Center).FillWidth()
										if i > 0 {
											row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
										}
										row.Children(func() {
											ui.TextInput(c.Key(rk+":n"), &v.Name).Placeholder(locales.ApiKeyPlaceholder()).
												Font(FontMono).Width(124).Height(controlHeight)
											valPlaceholder := locales.ApiValuePlaceholder()
											if v.Secret && v.HasStored && !v.DirtyValue {
												valPlaceholder = apiclient.RedactedPlaceholder
											}
											in := ui.TextInput(c.Key(rk+":v"), &v.Value).Placeholder(valPlaceholder).
												Font(FontMono).Grow(1).MinWidth(0).Height(controlHeight).
												OnChange(func() { v.DirtyValue = true })
											if v.Secret && !v.Reveal {
												in.Password()
											}

											// Single compact type toggle pill: Plain vs Keychain/Session.
											secBg, secFg, secTxt, secIcon := pal.Subtle, t.TextMuted, locales.ApiEnvPlainBadge(), "file-text"
											if v.Secret {
												secBg, secFg, secIcon = pal.AccentSoft, pal.AccentInk, "key-round"
												if a.hasKeychain() {
													secTxt = locales.ApiEnvSecretBadge()
												} else {
													secTxt = locales.ApiEnvSessionBadge()
												}
											}
											secBtn := ui.ButtonBase(c.Key(rk+":sec")).Row().Width(92).Height(controlHeight).Padding(0, 8).Radius(7).
												Gap(5).AlignItems(ui.Center).Center().Shrink(0).
												Background(secBg).BorderWidth(1).BorderColor(pal.Line).
												Label(secTxt).Tooltip(locales.ApiEnvSecretToggle()).Transition(colorFade).
												OnClick(func() { v.Secret = !v.Secret })
											secBtn.Children(func() {
												ui.Icon(c, Icon(secIcon)).Size(11, 11).TextColor(secFg).Shrink(0)
												ui.Text(c, secTxt).FontSize(11).FontWeight(600).TextColor(secFg).SingleLine()
											})

											idx := i
											delBtn := ui.ButtonBase(c.Key(rk+":del")).Size(26, 26).Radius(6).Center().Shrink(0).
												Label(locales.KubeBulkDelete()).Tooltip(locales.KubeBulkDelete()).Transition(colorFade).
												OnClick(func() {
													if idx >= 0 && idx < len(d.vars) {
														d.vars = slices.Delete(d.vars, idx, idx+1)
													}
												})
											delFg := t.TextMuted
											if delBtn.Hovered() {
												delBtn.Background(pal.DangerSoft)
												delFg = t.Danger
											}
											delBtn.Children(func() {
												ui.Icon(c, Icon("trash-2")).Size(14, 14).TextColor(delFg)
											})
										})
									}
								})
							})

							addVarBtn := ui.ButtonBase(c.Key("api-env-add-var")).Row().FillWidth().Padding(8, 10).Gap(6).
								AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
								Label(locales.ApiEnvAddVar()).Transition(colorFade).OnClick(func() {
								d.vars = append(d.vars, apiEnvVarDraft{Remember: a.hasKeychain()})
							})
							if addVarBtn.Hovered() {
								addVarBtn.Background(pal.RowHover)
							}
							addVarBtn.Children(func() {
								ui.Icon(c, Icon("plus")).Size(13, 13).TextColor(t.TextMuted)
								ui.Text(c, locales.ApiEnvAddVar()).FontSize(12).FontWeight(500).TextColor(t.TextMuted)
							})
						})

						if d.err != "" {
							ui.Text(c, d.err).FontSize(11.5).TextColor(pal.DangerText)
						}
					})
				})

				dialogFooter(c, func() {
					ui.Text(c, locales.ApiEnvFooterNote()).FontSize(11).TextColor(t.TextMuted).Grow(1).MinWidth(0).Wrap()
					ui.Button(c.Key("api-env-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() {
						d.open = false
					})
					ui.PrimaryButton(c.Key("api-env-save"), locales.SettingsSave()).Height(controlHeight).OnClick(func() {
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
	}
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
}

func (a *App) apiImportDialogView(c *ui.Context) {
	d := &a.apiState.importDlg
	if !d.open {
		return
	}
	t := c.Theme()
	pal := Colors(t)

	dialogBase(c, &d.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 600)
		panel.Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				dialogHeader(c, locales.ApiImportDialogTitle(), "", "api-imp-close", func() {
					d.open = false
				})
				ui.Column(c).Padding(14, dialogPadX).Gap(10).FillWidth().Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						prevTab := d.tab
						segments(c, "api-imp-tabs", &d.tab, []segment{
							{locales.ApiImportTabCurl(), ""},
							{locales.ApiImportTabOpenAPI(), ""},
							{locales.ApiImportTabPostman(), ""},
						})
						if d.tab != prevTab {
							d.err = ""
						}
						ui.Spacer(c)
						if d.tab > 0 && a.PickAPIImportFile != nil {
							ui.Button(c.Key("api-imp-file"), locales.ApiImportLoadFile()).Height(controlHeight).OnClick(func() {
								a.PickAPIImportFile(func(content string, err error) {
									if err != nil {
										d.err = err.Error()
										return
									}
									if content != "" {
										d.input = content
										d.err = ""
									}
								})
							})
						}
					})

					ui.TextInput(c.Key("api-imp-input"), &d.input).
						Placeholder(locales.ApiImportPastePlaceholder()).
						Font(FontMono).FillWidth().Height(150).Multiline(true)

					if d.err != "" {
						ui.Text(c, d.err).FontSize(11.5).TextColor(pal.DangerText).Wrap()
					}
				})

				dialogFooter(c, func() {
					ui.Button(c.Key("api-imp-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() {
						d.open = false
					})
					ui.PrimaryButton(c.Key("api-imp-apply"), locales.ApiImportAction()).Height(controlHeight).
						Disabled(strings.TrimSpace(d.input) == "").OnClick(func() {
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
			return
		}
		d.open = false
		a.openAPIRequestTab(req, "curl")
		a.router.Push(apiWorkspacePage)
	case 1: // OpenAPI
		col, err := apiclient.ImportOpenAPI([]byte(raw))
		if err != nil {
			d.err = err.Error()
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
	case 2: // Postman
		col, err := apiclient.ImportPostman([]byte(raw))
		if err != nil {
			d.err = err.Error()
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
	}
}

func (a *App) apiNewColDialogView(c *ui.Context) {
	d := &a.apiState.newColDlg
	if !d.open {
		return
	}
	t := c.Theme()
	dialogBase(c, &d.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 420)
		panel.Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				dialogHeader(c, locales.ApiNewColDialogTitle(), "", "api-newcol-close", func() { d.open = false })
				ui.Column(c).Padding(14, dialogPadX).Gap(8).FillWidth().Children(func() {
					ui.TextInput(c.Key("api-newcol-name"), &d.name).
						Placeholder(locales.ApiNewColNamePlaceholder()).FillWidth().Height(controlHeight).
						OnSubmit(func() { a.submitNewAPICollection() })
				})
				dialogFooter(c, func() {
					ui.Button(c.Key("api-newcol-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() { d.open = false })
					ui.PrimaryButton(c.Key("api-newcol-save"), locales.SettingsSave()).Height(controlHeight).
						Disabled(strings.TrimSpace(d.name) == "").OnClick(func() { a.submitNewAPICollection() })
				})
			})
		})
	})
}

func (a *App) apiDeleteColDialogView(c *ui.Context) {
	d := &a.apiState.deleteColDlg
	if !d.open {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	dialogBase(c, &d.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 420)
		panel.Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				dialogHeaderColored(c, locales.ApiDeleteColTitle(), "", pal.DangerText, "api-delcol-close", func() { d.open = false })
				ui.Column(c).Padding(14, dialogPadX).Gap(8).FillWidth().Children(func() {
					ui.Text(c, locales.ApiDeleteColBody(d.name)).FontSize(12.5).TextColor(t.Text).Wrap()
				})
				dialogFooter(c, func() {
					ui.Button(c.Key("api-delcol-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() { d.open = false })
					btn := ui.ButtonBase(c.Key("api-delcol-confirm")).Height(controlHeight).Padding(0, 14).Radius(8).
						Center().Background(t.Danger).Label(locales.ApiDeleteColAction()).OnClick(func() {
						a.APICollections = store.DeleteAPICollection(a.APICollections, d.colID)
						if a.apiState.activeColID == d.colID {
							a.apiState.activeColID = ""
							a.apiState.activeSourceID = ""
							a.apiState.activeSourceName = ""
							a.apiState.activeRequests = nil
						}
						a.savePreferences()
						d.open = false
					})
					btn.Children(func() {
						ui.Text(c, locales.ApiDeleteColAction()).FontSize(12).FontWeight(600).TextColor(ui.Hex("#FFFFFF"))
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
}

func (a *App) openAPIExtractDialog(tab *apiOpenTab) {
	a.apiState.extractDlg = apiExtractDlgState{
		open:     true,
		tabID:    tab.id,
		jsonPath: "$.access_token",
		varName:  "token",
		asSecret: true,
	}
}

func (a *App) apiExtractDialogView(c *ui.Context) {
	d := &a.apiState.extractDlg
	if !d.open {
		return
	}
	t := c.Theme()
	pal := Colors(t)

	var respBody []byte
	for _, tb := range a.apiState.tabs {
		if tb.id == d.tabID && tb.lastResp != nil {
			respBody = tb.lastResp.Body
			break
		}
	}

	preview, perr := apiclient.ExtractJSONPath(respBody, d.jsonPath)
	d.preview = preview
	if perr != nil {
		d.err = perr.Error()
	} else {
		d.err = ""
	}

	dialogBase(c, &d.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 460)
		panel.Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				dialogHeader(c, locales.ApiExtractTitle(), "", "api-ext-close", func() { d.open = false })
				ui.Column(c).Padding(14, dialogPadX).Gap(10).FillWidth().Children(func() {
					ui.TextInput(c.Key("api-ext-path"), &d.jsonPath).
						Placeholder(locales.ApiExtractPath()).Font(FontMono).FillWidth().Height(controlHeight)
					ui.TextInput(c.Key("api-ext-var"), &d.varName).
						Placeholder(locales.ApiExtractVarName()).Font(FontMono).FillWidth().Height(controlHeight)
					ui.Checkbox(c.Key("api-ext-secret"), &d.asSecret, locales.ApiExtractSaveKeychain())
					if d.err != "" {
						ui.Text(c, d.err).FontSize(11.5).TextColor(pal.DangerText).Wrap()
					} else {
						ui.Box(c).Padding(8, 10).Radius(8).Background(pal.SuccessSoft).FillWidth().Children(func() {
							shown := d.preview
							if d.asSecret && len(shown) > 6 {
								shown = shown[:3] + "••••••" + shown[len(shown)-2:]
							}
							ui.Text(c, "{{"+d.varName+"}} = "+shown).Font(FontMono).FontSize(11.5).TextColor(pal.SuccessText).Wrap()
						})
					}
				})
				dialogFooter(c, func() {
					ui.Button(c.Key("api-ext-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() { d.open = false })
					ui.PrimaryButton(c.Key("api-ext-apply"), locales.ApiExtractApply()).Height(controlHeight).
						Disabled(d.err != "" || strings.TrimSpace(d.varName) == "").OnClick(func() {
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
	if varName == "" || d.err != "" {
		return
	}
	env := a.activeAPIEnv()
	if d.asSecret && a.SetAPISecret != nil {
		remember := a.hasKeychain()
		_ = a.SetAPISecret(env.ID, varName, d.preview, remember)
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
		a.apiState.sessionVars[env.ID][varName] = d.preview
	}
	d.open = false
}

func (a *App) apiProdConfirmDialogView(c *ui.Context) {
	d := &a.apiState.prodConfirm
	if !d.open {
		return
	}
	t := c.Theme()
	pal := Colors(t)

	dialogBase(c, &d.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 460)
		panel.Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				dialogHeaderColored(c, locales.ApiProdConfirmTitle(d.method), "", pal.DangerText, "api-prod-close", func() {
					d.open = false
				})
				ui.Column(c).Padding(14, dialogPadX).Gap(10).FillWidth().Children(func() {
					ui.Text(c, locales.ApiProdConfirmBody(d.method, d.url)).FontSize(12.5).TextColor(t.Text).Wrap()
				})
				dialogFooter(c, func() {
					ui.Button(c.Key("api-prod-unlock"), locales.ApiProdUnlockSession()).Height(controlHeight).OnClick(func() {
						a.apiState.prodUnlocked = true
						d.open = false
						if tab := a.findAPITab(d.tabID); tab != nil {
							a.executeAPITab(tab, a.activeAPIEnv())
						}
					})
					ui.Button(c.Key("api-prod-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() {
						d.open = false
					})
					btn := ui.ButtonBase(c.Key("api-prod-confirm")).Height(controlHeight).Padding(0, 14).Radius(8).
						Center().Background(t.Danger).Label(locales.ApiProdConfirmAction()).OnClick(func() {
						d.open = false
						if tab := a.findAPITab(d.tabID); tab != nil {
							a.executeAPITab(tab, a.activeAPIEnv())
						}
					})
					btn.Children(func() {
						ui.Text(c, locales.ApiProdConfirmAction()).FontSize(12).FontWeight(600).TextColor(ui.Hex("#FFFFFF"))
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
