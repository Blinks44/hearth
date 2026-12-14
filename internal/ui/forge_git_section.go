package ui

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

// gitForgeHostsSection renders the connected GitHub & GitLab hosts island at
// the top of the Git screen, plus one-click onboarding for any gh/glab hosts
// detected read-only during scan.
func (a *App) gitForgeHostsSection(c *ui.Context, g *inventory.GitState) {
	t := c.Theme()
	pal := Colors(t)
	detected := a.undetectedForgeCLIHosts(g)

	ui.Column(c).Gap(8).Children(func() {
		titledGroupIsland(c, "git-forge-hosts-island", nil, locales.ForgeSectionTitle(), func() {
			if len(a.ForgeHosts) > 0 {
				ui.Text(c, strconv.Itoa(len(a.ForgeHosts))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
			}
			ui.Button(c.Key("git-forge-add-host"), locales.ForgeAddHost()).Height(rowControlHeight).Shrink(0).OnClick(func() {
				a.openForgeHostDialog(nil)
			})
		}, func() {

			if len(a.ForgeHosts) == 0 && len(detected) == 0 {
				ui.Column(c).Padding(16, 16).Gap(6).Children(func() {
					ui.Text(c, locales.ForgeNoHostsTitle()).FontSize(13).FontWeight(600).TextColor(t.Text)
					ui.Text(c, locales.ForgeNoHostsHint()).FontSize(12).TextColor(t.TextMuted)
				})
				return
			}

			for i, h := range a.ForgeHosts {
				host := h
				row := ui.Row(c.Key("forge-host-row:"+host.ID)).FillWidth().Padding(10, 16).Gap(10).AlignItems(ui.Center)
				if i > 0 {
					row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
				}
				if row.Hovered() {
					row.Background(pal.RowHover)
				}
				row.Children(func() {
					openBtn := ui.ButtonBase(c.Key("forge-host-open:" + host.ID)).Row().Grow(1).MinWidth(0).Gap(10).
						AlignItems(ui.Center).Label(host.DisplayName()).
						OnClick(func() { a.openForgeHost(host.ID) })
					openBtn.Children(func() {
						badgeBg, badgeFg := pal.Subtle, t.Text
						if host.Kind == store.ForgeKindGitLab {
							badgeBg, badgeFg = pal.AccentSoft, pal.AccentInk
						}
						ui.Box(c).Size(32, 32).Shrink(0).Radius(8).Center().Background(badgeBg).
							BorderWidth(1).BorderColor(pal.Line).Children(func() {
							ui.Text(c, forgeProviderShort(host.Kind)).Font(FontMono).FontSize(11).FontWeight(700).TextColor(badgeFg).SingleLine()
						})
						ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								displayName := host.DisplayName()
								clipped(c, displayName).FontSize(13).FontWeight(600).TextColor(t.Text)
								meta := store.ForgeHostname(host.BaseURL)
								if strings.EqualFold(meta, displayName) {
									meta = ""
								}
								if host.Username != "" {
									if meta != "" {
										meta += " · "
									}
									meta += "@" + host.Username
								}
								if meta != "" {
									clipped(c, meta).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted)
								}
							})
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								authBg, authFg := pal.Muted, t.TextMuted
								if strings.TrimSpace(host.TLSCAPath) != "" {
									authBg, authFg = pal.InfoSoft, pal.InfoText
								}
								aiTag(c, forgeAuthBadgeLabel(host), authBg, authFg)
								aiTag(c, "● "+locales.ForgeConnected(), pal.SuccessSoft, pal.SuccessText)
							})
						})
					})

					ui.Row(c).Gap(4).Shrink(0).AlignItems(ui.Center).Children(func() {
						iconButton(c.Key("forge-host-edit:"+host.ID), "sliders-horizontal", locales.ForgeEditHost()).OnClick(func() {
							hCopy := host
							a.openForgeHostDialog(&hCopy)
						})
						hoverDangerIconButton(c.Key("forge-host-del:"+host.ID), "trash-2", locales.ForgeRemoveHost(), func() {
							a.openForgeConfirmDisconnect(host)
						})
						ui.Icon(c, Icon("chevron-right")).Size(14, 14).TextColor(pal.TextFaint).Shrink(0)
					})
				})
			}

			// Offer one-click connect for any gh/glab hosts discovered during scan.
			for i, det := range detected {
				d := det
				detRow := ui.Row(c.Key("forge-detected:"+d.CLI+":"+d.Host)).FillWidth().Padding(10, 16).Gap(10).AlignItems(ui.Center).
					Background(t.Background)
				if len(a.ForgeHosts) > 0 || i > 0 {
					detRow.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
				}
				detRow.Children(func() {
					ui.Icon(c, Icon("sparkles")).Size(14, 14).TextColor(pal.AccentInk).Shrink(0)
					user := d.User
					if user == "" {
						user = "account"
					}
					clipped(c, locales.ForgeDetectedCLIHint(d.CLI, d.Host, user)).Grow(1).MinWidth(0).FontSize(12.5).TextColor(t.Text)
					ui.Button(c.Key("forge-connect-det:"+d.CLI+":"+d.Host), locales.ForgeConnectDetected()).Height(rowControlHeight).Shrink(0).OnClick(func() {
						a.connectDetectedCLIHost(d)
					})
				})
			}
		})
		toolNote(c, locales.ForgeTokensNote())
	})
}

func (a *App) connectDetectedCLIHost(d detectedCLIHost) {
	id := d.Kind + "-" + sanitizeForgeID(d.Host)
	name := forgeProviderTitle(d.Kind)
	if d.Host != "github.com" && d.Host != "gitlab.com" {
		name = forgeProviderTitle(d.Kind) + " · " + d.Host
	}
	host := store.ForgeHost{
		ID:       id,
		Kind:     d.Kind,
		Name:     name,
		BaseURL:  d.BaseURL,
		Username: d.User,
		AuthMode: d.AuthMode,
	}
	a.ForgeHosts = store.UpsertForgeHost(a.ForgeHosts, host)
	a.savePreferences()
	a.openForgeHost(host.ID)
}

func sanitizeForgeID(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "host"
	}
	return out
}
