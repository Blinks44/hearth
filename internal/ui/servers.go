package ui

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/sshhost"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) serversHubView(p page) {
	st := &a.servers
	isNarrow := narrowReader()

	filterSig := boundSignal(func() int {
		a.readServers()
		return st.filter
	}, func(next int) {
		st.filter = next
		a.NotifyServers()
	})
	searchSig := boundSignal(func() string {
		a.readServers()
		return st.search
	}, func(v string) {
		st.search = v
		a.NotifyServers()
	})

	searchWidth := style.Dynamic(func() style.Attr {
		if isNarrow() {
			return style.Of(style.Grow(1), style.MinWidth(150), style.MaxWidth(240))
		}
		return style.Width(240)
	})

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(p.title(), locales.ServersSubtitle(), headerExtras{
			after: func() {
				headerRefreshButton("servers-refresh", locales.PortsRefresh(), false, false, func() {
					if a.RefreshSSHConfig != nil {
						a.RefreshSSHConfig()
					}
				})
				ui.Button(locales.ServersQuickConnect()).Key("servers-quick-btn").
					Style(style.Height(controlHeight), style.NoShrink(true)).
					OnClick(func() { a.openQuickConnectDialog() })
				ui.PrimaryButton("+ "+locales.ServersAdd()).Key("servers-add-btn").
					Style(style.Height(controlHeight), style.NoShrink(true)).
					OnClick(func() { a.openServerDialog(nil) })
			},
			help: func() {
				helpSection(p.title(), "", true, func() {
					helpRow(locales.ServersSecurityTitle(), locales.ServersHelpText(), true)
				})
			},
		})

		a.canvasScroll("servers-hub-scroll", func() {
			ui.Column().Style(style.Gap(18), style.Padding(16, 28, 24, 28)).Children(func() {
				// Filter bar + search
				ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Wrap(true)).Children(func() {
					ui.Dynamic(func() {
						a.readServers()
						allCount := a.serversCatalogCount()
						favCount, prodCount, workCount, persCount := 0, 0, 0, 0
						for _, sp := range a.ServerProfiles {
							if sp.Favorite {
								favCount++
							}
							switch sp.NormalizedEnv() {
							case store.ServerEnvProd:
								prodCount++
							case store.ServerEnvWork:
								workCount++
							default:
								persCount++
							}
						}
						cfgCount := len(a.SSHConfigHosts)
						segments("servers-filter-seg", filterSig, []segment{
							{locales.ServersFilterAll(), strconv.Itoa(allCount)},
							{locales.ServersFilterFavorites(), positiveCount(favCount)},
							{locales.ServersFilterProd(), positiveCount(prodCount)},
							{locales.ServersFilterWork(), positiveCount(workCount)},
							{locales.ServersFilterPersonal(), positiveCount(persCount)},
							{locales.ServersFilterSSHConfig(), positiveCount(cfgCount)},
						})
					})
					ui.Spacer()
					ui.TextInput(searchSig).
						Placeholder(locales.ServersSearchPlaceholder()).
						Key("servers-search").
						Style(searchWidth, style.Height(controlHeight))
				})

				// Main content: two columns on standard width, single column on narrow (<1180)
				ui.Dynamic(func() {
					a.readServers()
					narrow := isNarrow()
					if st.copyNotice != "" {
						infoBanner(st.copyNotice, nil)
					}
					if narrow {
						ui.Column().Style(style.Gap(18)).Children(func() {
							a.serversCatalogColumn()
							a.serversSideColumn()
						})
					} else {
						ui.Row().Style(style.Gap(20), style.Align(style.Start)).Children(func() {
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(18)).Children(func() {
								a.serversCatalogColumn()
							})
							ui.Column().Style(style.Width(320), style.NoShrink(true), style.Gap(18)).Children(func() {
								a.serversSideColumn()
							})
						})
					}
				})
			})
		})
	})
}

func (a *App) serversCatalogColumn() {
	st := &a.servers
	q := strings.ToLower(strings.TrimSpace(st.search))

	matchesProfile := func(sp store.ServerProfile) bool {
		if q != "" {
			hay := strings.ToLower(sp.Name + " " + sp.SSHAlias + " " + sp.Host + " " + sp.User + " " + sp.Env + " " + sp.Notes + " " + filepath.Base(sp.ProjectDir))
			if !strings.Contains(hay, q) {
				return false
			}
		}
		switch st.filter {
		case 1:
			return sp.Favorite
		case 2:
			return sp.NormalizedEnv() == store.ServerEnvProd
		case 3:
			return sp.NormalizedEnv() == store.ServerEnvWork
		case 4:
			return sp.NormalizedEnv() == store.ServerEnvPersonal
		case 5:
			return sp.SSHAlias != ""
		default:
			return true
		}
	}

	var favs, prods, works, personals []store.ServerProfile
	for _, sp := range a.ServerProfiles {
		if !matchesProfile(sp) {
			continue
		}
		if st.filter == 1 {
			favs = append(favs, sp)
			continue
		}
		switch sp.NormalizedEnv() {
		case store.ServerEnvProd:
			prods = append(prods, sp)
		case store.ServerEnvWork:
			works = append(works, sp)
		default:
			personals = append(personals, sp)
		}
	}

	var configEntries []sshhost.ConfigEntry
	if st.filter == 0 || st.filter == 5 {
		for _, e := range a.SSHConfigHosts {
			if a.isSSHConfigSaved(e.Alias) {
				continue
			}
			if q != "" {
				hay := strings.ToLower(e.Alias + " " + e.HostName + " " + e.User + " " + e.ProxyJump)
				if !strings.Contains(hay, q) {
					continue
				}
			}
			configEntries = append(configEntries, e)
		}
	}

	totalVisible := len(favs) + len(prods) + len(works) + len(personals) + len(configEntries)
	if totalVisible == 0 {
		groupIsland("servers-empty", func() {
			ui.Column().Style(style.Padding(28, 24), style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Icon(Icon("server")).Style(style.Width(26), style.Height(26), style.TextColor(pal.TextFaint))
				ui.Text(locales.ServersEmptyTitle()).Style(style.FontSize(14), style.FontWeight(600))
				ui.Text(locales.ServersEmptyHint()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center), style.MaxWidth(440))
				ui.Row().Style(style.Gap(8), style.Margin(4, 0, 0, 0)).Children(func() {
					ui.Button(locales.ServersQuickConnect()).Style(style.Height(controlHeight)).OnClick(func() {
						a.openQuickConnectDialog()
					})
					ui.PrimaryButton("+ " + locales.ServersAdd()).Style(style.Height(controlHeight)).OnClick(func() {
						a.openServerDialog(nil)
					})
				})
			})
		})
		return
	}

	if len(favs) > 0 {
		a.serverProfileGroup("fav", locales.ServersFilterFavorites(), "", favs)
	}
	if len(prods) > 0 {
		a.serverProfileGroup("prod", locales.ServersEnvProd(), locales.ServersReadOnlyNote(), prods)
	}
	if len(works) > 0 {
		a.serverProfileGroup("work", locales.ServersEnvWork(), "", works)
	}
	if len(personals) > 0 {
		a.serverProfileGroup("personal", locales.ServersEnvPersonal(), "", personals)
	}
	if len(configEntries) > 0 {
		a.serverConfigEntriesGroup(configEntries)
	}
}

func (a *App) serverProfileGroup(key, title, note string, items []store.ServerProfile) {
	ui.Column().Key("srv-grp-" + key).Style(style.Gap(6)).Children(func() {
		groupSectionHeader(nil, title, func() {
			right := locales.ServersServerCount(len(items))
			if note != "" {
				right = note + " · " + right
			}
			col := pal.TextFaint
			if key == "prod" {
				col = pal.DangerText
			}
			ui.Text(right).Style(style.FontSize(11), style.TextColor(col), style.SingleLine(true))
		})
		groupIsland("srv-island-"+key, func() {
			a.serverTableHeader()
			for i, sp := range items {
				a.serverProfileRow(sp, i > 0)
			}
		})
	})
}

func (a *App) serverTableHeader() {
	ui.Row().Style(
		style.Padding(9, 16), style.Gap(12), style.Align(style.Center),
		style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line),
	).Children(func() {
		ui.Text(locales.ServersColServer()).Style(style.Grow(1), style.MinWidth(0), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
		ui.Text(locales.ServersColEnv()).Style(style.Width(86), style.NoShrink(true), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
		ui.Text(locales.ServersColAccess()).Style(style.Width(104), style.NoShrink(true), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
		ui.Text(locales.ServersColActions()).Style(style.Width(128), style.NoShrink(true), style.TextAlign(style.End), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
	})
}

func (a *App) serverProfileRow(sp store.ServerProfile, divider bool) {
	c := ui.Current()
	prof := sp
	rowStyle := style.Of(
		style.Direction(style.Horizontal), style.Padding(9, 16), style.MinHeight(50),
		style.Gap(12), style.Align(style.Center),
		style.Hover(style.Background(pal.RowHover)), colorFade,
	)
	if divider {
		rowStyle = style.Of(rowStyle, style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
	}
	subParts := []string{}
	if addr := prof.TargetAddress(); addr != "" {
		subParts = append(subParts, addr)
	}
	if prof.ProxyJump != "" {
		subParts = append(subParts, "via "+prof.ProxyJump)
	}
	if prof.ProjectDir != "" {
		subParts = append(subParts, filepath.Base(prof.ProjectDir))
	}
	sub := strings.Join(subParts, " · ")

	envLabel, envBg, envFg := serverEnvVisual(prof.NormalizedEnv(), prof.EffectiveReadOnly())
	accessLabel, _, _ := strings.Cut(locales.ServersDlgAuthKey(), " / ")
	if prof.NormalizedAuthMode() == store.ServerAuthPassword {
		accessLabel = locales.ServersDlgPassword()
	}
	tunCount := a.serverTunnelCount(prof.ID)
	hasSecret := a.HasServerSecret != nil && a.HasServerSecret(prof.ID)

	menu := func(m *ui.Menu) {
		m.Item(locales.ServersOpen()).Icon(menuIcon("arrow-up-right")).OnClick(func() {
			a.openServerLive(prof, "", "", false)
		})
		m.Item(locales.ServersEmbeddedTerminal()).Icon(menuIcon("terminal")).OnClick(func() {
			a.openServerLive(prof, "", "", true)
		})
		if a.OpenServerExternalTerm != nil {
			m.Item(locales.ServersExternalTerminal()).Icon(menuIcon("external-link")).OnClick(func() {
				a.OpenServerExternalTerm(prof, nil)
			})
		}
		m.Separator()
		m.Item(locales.ServersCopySshCmd()).Icon(menuIcon("copy")).OnClick(func() {
			c.WriteClipboard(formatServerSSHCommand(prof))
			c.Toast(locales.ServersSshCmdCopied())
		})
		if hasSecret && prof.NormalizedAuthMode() == store.ServerAuthPassword {
			m.Item(locales.ServersCopyPassword()).Icon(menuIcon("key-round")).OnClick(func() {
				a.copyServerPasswordToClipboard(prof.ID)
			})
		}
		m.Item(locales.ServersFavorite()).Icon(menuIcon("star")).OnClick(func() {
			a.toggleServerFavorite(prof)
		})
		m.Item(locales.ServersEdit()).Icon(menuIcon("sliders-horizontal")).OnClick(func() {
			copyP := prof
			a.openServerDialog(&copyP)
		})
		m.Separator()
		dangerItem(m.Item(locales.ServersDelete()).Icon(menuIcon("trash-2"))).OnClick(func() {
			if a.DeleteServerProfile != nil {
				a.DeleteServerProfile(prof.ID)
			}
		})
	}

	childClicked := false
	row := ui.ButtonBase().Key("srv-row:" + prof.ID).Group().
		Label(prof.DisplayName()).
		Style(rowStyle).
		OnClick(func() {
			if childClicked {
				childClicked = false
				return
			}
			a.openServerLive(prof, "", "", false)
		})
	contextMenu(row, menu)
	row.Children(func() {
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Box().Style(
				style.Width(30), style.Height(30), style.NoShrink(true),
				style.Radius(8), style.Background(pal.Subtle),
				style.BorderWidth(1), style.BorderColor(pal.Line),
				style.Align(style.Center), style.Justify(style.Center),
			).Children(func() {
				ui.Icon(Icon("server")).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.TextMuted))
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					clippedTip(prof.DisplayName(), "", 13, 600).Style(style.MinWidth(0))
					if tunCount > 0 {
						aiTag(locales.ServersTunnelCount(tunCount), pal.SuccessSoft, pal.SuccessText)
					}
				})
				if sub != "" {
					clipped(sub).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
				}
			})
		})

		ui.Row().Style(style.Width(86), style.NoShrink(true), style.Align(style.Center)).Children(func() {
			aiTag(envLabel, envBg, envFg)
		})

		ui.Column().Style(style.Width(104), style.NoShrink(true), style.Gap(1)).Children(func() {
			clipped(accessLabel).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
			if prof.SSHAlias != "" {
				clipped("~/.ssh/config").Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint))
			}
		})

		ui.Row().Style(style.Width(128), style.NoShrink(true), style.Gap(4), style.Align(style.Center), style.Justify(style.End)).Children(func() {
			favColor := style.Palette.TextMuted
			if prof.Favorite {
				favColor = pal.WarningText
			}
			favBtn := ui.ButtonBase().Key("srv-fav:"+prof.ID).
				Label(locales.ServersFavorite()).Tooltip(locales.ServersFavorite()).
				Style(
					style.Width(26), style.Height(26), style.Radius(6),
					style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
					style.Hover(style.Background(pal.Muted)), colorFade,
				).OnClick(func() {
				childClicked = true
				a.toggleServerFavorite(prof)
			})
			favBtn.Children(func() {
				ui.Icon(Icon("star")).Style(style.Width(14), style.Height(14), style.TextColor(favColor))
			})

			termBtn := ui.ButtonBase().Key("srv-term:"+prof.ID).
				Label(locales.ServersEmbeddedTerminal()).Tooltip(locales.ServersEmbeddedTerminal()).
				Style(
					style.Width(26), style.Height(26), style.Radius(6),
					style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
					style.Hover(style.Background(pal.Muted)), colorFade,
				).OnClick(func() {
				childClicked = true
				a.openServerLive(prof, "", "", true)
			})
			termBtn.Children(func() {
				ui.Icon(Icon("terminal")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
			})

			ui.Icon(Icon("chevron-right")).Style(
				style.Width(14), style.Height(14), style.NoShrink(true),
				style.TextColor(pal.TextFaint), style.GroupHover(style.TextColor(Accent)),
			)
			rowActionDivider()
			moreBtn := iconButton("ellipsis", locales.MoreActions())
			moreBtn.OnClick(func() {
				childClicked = true
			})
			rowMenu(moreBtn, menu)
		})
	})
}

func (a *App) serverConfigEntriesGroup(entries []sshhost.ConfigEntry) {
	ui.Column().Key("srv-grp-sshconfig").Style(style.Gap(6)).Children(func() {
		groupSectionHeader(nil, locales.ServersSSHConfigSection(), func() {
			ui.Text(locales.ServersSSHConfigHint()).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
		})
		groupIsland("srv-island-sshconfig", func() {
			for i, entry := range entries {
				e := entry
				prof := a.serverProfileFromConfigEntry(e)
				rowStyle := style.Of(
					style.Direction(style.Horizontal), style.Padding(9, 16), style.MinHeight(50),
					style.Gap(12), style.Align(style.Center),
					style.Hover(style.Background(pal.RowHover)), colorFade,
				)
				if i > 0 {
					rowStyle = style.Of(rowStyle, style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
				}
				sub := prof.TargetAddress()
				if e.ProxyJump != "" {
					sub += " · via " + e.ProxyJump
				}
				srcTag, srcShort := serverConfigSourceLabel(e.SourceFile, a.Home)
				if srcShort != "" {
					sub += " · " + locales.ServersConfigFrom(srcShort)
				}
				childClicked := false
				row := ui.ButtonBase().Key("srv-cfg:" + e.Alias).Group().
					Label(e.Alias).
					Style(rowStyle).
					OnClick(func() {
						if childClicked {
							childClicked = false
							return
						}
						a.openServerLive(prof, "", "", false)
					})
				row.Children(func() {
					ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() {
						ui.Box().Style(
							style.Width(30), style.Height(30), style.NoShrink(true),
							style.Radius(8), style.Background(pal.Subtle),
							style.BorderWidth(1), style.BorderColor(pal.Line),
							style.Align(style.Center), style.Justify(style.Center),
						).Children(func() {
							ui.Icon(Icon("terminal")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
						})
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								clippedTip(e.Alias, "", 13, 600).Style(style.MinWidth(0))
								if srcTag != "" {
									aiTag(srcTag, pal.Subtle, style.Palette.TextMuted)
								}
							})
							if sub != "" {
								clipped(sub).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
							}
						})
					})
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
						ui.Button(locales.ServersSaveProfile()).Key("srv-cfg-save:" + e.Alias).
							Style(style.Height(rowControlHeight)).
							OnClick(func() {
								childClicked = true
								draft := prof
								draft.ID = ""
								a.openServerDialog(&draft)
							})
						termBtn := ui.ButtonBase().Key("srv-cfg-term:"+e.Alias).
							Label(locales.ServersEmbeddedTerminal()).Tooltip(locales.ServersEmbeddedTerminal()).
							Style(
								style.Width(26), style.Height(26), style.Radius(6),
								style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
								style.Hover(style.Background(pal.Muted)), colorFade,
							).OnClick(func() {
							childClicked = true
							a.openServerLive(prof, "", "", true)
						})
						termBtn.Children(func() {
							ui.Icon(Icon("terminal")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
						})
						ui.Icon(Icon("chevron-right")).Style(
							style.Width(14), style.Height(14), style.NoShrink(true),
							style.TextColor(pal.TextFaint), style.GroupHover(style.TextColor(Accent)),
						)
					})
				})
			}
		})
	})
}

func serverConfigSourceLabel(sourceFile, home string) (badge, shortPath string) {
	if sourceFile == "" {
		return "", ""
	}
	clean := filepath.Clean(sourceFile)
	defaultCfg := ""
	if home != "" {
		defaultCfg = filepath.Clean(filepath.Join(home, ".ssh", "config"))
	}
	if defaultCfg != "" && clean == defaultCfg {
		return "", ""
	}
	lower := strings.ToLower(clean)
	switch {
	case strings.Contains(lower, ".orbstack"):
		badge = "OrbStack"
	case strings.Contains(lower, ".colima"):
		badge = "Colima"
	case strings.Contains(lower, ".lima"):
		badge = "Lima"
	case strings.Contains(lower, "vagrant"):
		badge = "Vagrant"
	}
	shortPath = clean
	if home != "" && strings.HasPrefix(clean, home) {
		shortPath = "~" + strings.TrimPrefix(clean, home)
	}
	return badge, shortPath
}

func (a *App) serversSideColumn() {
	// Card 1: Active SSH tunnels
	ui.Column().Style(style.Gap(6)).Children(func() {
		groupSectionHeader(nil, locales.ServersTunnelsTitle(), func() {
			if len(a.SSHTunnels) > 0 {
				ui.Text(locales.ServersTunnelCount(len(a.SSHTunnels))).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(pal.SuccessText), style.SingleLine(true))
			}
		})
		groupIsland("servers-tunnels-card", func() {
			if len(a.SSHTunnels) == 0 {
				ui.Box().Style(style.Padding(14, 16)).Children(func() {
					ui.Text(locales.ServersTunnelsEmpty()).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
				})
			} else {
				for i, tun := range a.SSHTunnels {
					t := tun
					rs := style.Of(style.Padding(10, 14), style.Gap(8), style.Align(style.Center))
					if i > 0 {
						rs = style.Of(rs, style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
					}
					dst := t.ServerName + ":" + strconv.Itoa(t.RemotePort)
					if t.RemoteSocket != "" {
						dst = t.ServerName + " · " + filepath.Base(t.RemoteSocket)
					}
					ui.Row().Key("srv-side-tun:" + t.ID).Style(rs).Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							clipped("localhost:"+strconv.Itoa(t.LocalPort)+" → "+dst).Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(600))
							if t.ServiceHint != "" {
								ui.Text(t.ServiceHint).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
							}
						})
						hoverDangerIconButton("square", locales.ProjectScriptsStop(), func() {
							if a.StopServerTunnel != nil {
								a.StopServerTunnel(t.ID)
							}
						}).Key("srv-tun-stop:" + t.ID)
					})
				}
			}
			ui.Box().Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line)).Children(func() {
				navListRow("servers-see-ports", locales.ServersTunnelsSeePorts(), "", "", func() {
					a.router.Push(portsPage)
				})
			})
		})
	})

	// Card 2: Security & SSH invariants
	ui.Column().Style(style.Gap(6)).Children(func() {
		groupSectionHeader(nil, locales.ServersSecurityTitle(), nil)
		groupIsland("servers-security-card", func() {
			secRows := [][2]string{
				{locales.ServersSecZeroBgTitle(), locales.ServersSecZeroBgDesc()},
				{locales.ServersSecKnownHostsTitle(), locales.ServersSecKnownHostsDesc()},
				{locales.ServersSecKeychainTitle(), locales.ServersSecKeychainDesc()},
				{locales.ServersSecProxyTitle(), locales.ServersSecProxyDesc()},
			}
			for i, r := range secRows {
				rs := style.Of(style.Padding(10, 14), style.Gap(2))
				if i > 0 {
					rs = style.Of(rs, style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
				}
				ui.Column().Style(rs).Children(func() {
					ui.Text(r[0]).Style(style.FontSize(12), style.FontWeight(600))
					ui.Text(r[1]).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
				})
			}
		})
	})
}
