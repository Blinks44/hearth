package ui

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

// gitForgeHostsSection renders the connected GitHub & GitLab hosts island at
// the top of the Git screen, plus one-click onboarding for any gh/glab hosts
// detected read-only during scan.
func (a *App) gitForgeHostsSection(g *inventory.GitState) {
	ui.Column().Style(style.Gap(8)).Children(func() {
		titledGroupIsland("git-forge-hosts-island", nil, locales.ForgeSectionTitle(), func() {
			ui.Show(func() bool {
				a.readForge()
				return len(a.ForgeHosts) > 0
			}, func() {
				ui.Text(func() string {
					a.readForge()
					return strconv.Itoa(len(a.ForgeHosts))
				}).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
			ui.Button(locales.ForgeAddHost()).Key("git-forge-add-host").Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() {
				a.openForgeHostDialog(nil)
			})
		}, func() {
			ui.Dynamic(func() {
				a.readForge()
				a.readSnap()
				detected := a.undetectedForgeCLIHosts(g)
				if len(a.ForgeHosts) == 0 && len(detected) == 0 {
					ui.Column().Style(style.Padding(16, 16), style.Gap(6)).Children(func() {
						ui.Text(locales.ForgeNoHostsTitle()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.Text))
						ui.Text(locales.ForgeNoHostsHint()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					})
					return
				}

				for i, h := range a.ForgeHosts {
					host := h
					row := ui.Row().Key("forge-host-row:"+host.ID).Style(style.Width(style.Fill), style.Padding(10, 16), style.Gap(10), style.Align(style.Center), style.Hover(style.Background(pal.RowHover)), colorFade)
					if i > 0 {
						row.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
					}
					row.Children(func() {
						openBtn := ui.ButtonBase().Key("forge-host-open:"+host.ID).Style(style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Label(host.DisplayName()).
							OnClick(func() { a.openForgeHost(host.ID) })
						openBtn.Children(func() {
							badgeBg, badgeFg := pal.Subtle, style.Palette.Text
							if host.Kind == store.ForgeKindGitLab {
								badgeBg, badgeFg = pal.AccentSoft, pal.AccentInk
							}
							ui.Box().Style(style.Width(32), style.Height(32), style.NoShrink(true), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Background(badgeBg), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
								ui.Text(forgeProviderShort(host.Kind)).Style(style.Font(FontMono), style.FontSize(11), style.FontWeight(700), style.TextColor(badgeFg), style.SingleLine(true))
							})
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
								ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
									displayName := host.DisplayName()
									clipped(displayName).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.Text))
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
										clipped(meta).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
									}
								})
								ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
									authBg, authFg := pal.Muted, style.Palette.TextMuted
									if strings.TrimSpace(host.TLSCAPath) != "" {
										authBg, authFg = pal.InfoSoft, pal.InfoText
									}
									aiTag(forgeAuthBadgeLabel(host), authBg, authFg)
									aiTag("● "+locales.ForgeConnected(), pal.SuccessSoft, pal.SuccessText)
								})
							})
						})

						ui.Row().Style(style.Gap(4), style.NoShrink(true), style.Align(style.Center)).Children(func() {
							iconButton("sliders-horizontal", locales.ForgeEditHost()).OnClick(func() {
								hCopy := host
								a.openForgeHostDialog(&hCopy)
							})
							hoverDangerIconButton("trash-2", locales.ForgeRemoveHost(), func() {
								a.openForgeConfirmDisconnect(host)
							})
							ui.Icon(Icon("chevron-right")).Style(style.Width(14), style.Height(14), style.TextColor(pal.TextFaint), style.NoShrink(true))
						})
					})
				}

				// Offer one-click connect for any gh/glab hosts discovered during scan.
				for i, det := range detected {
					d := det
					detRow := ui.Row().Key("forge-detected:"+d.CLI+":"+d.Host).Style(style.Width(style.Fill), style.Padding(10, 16), style.Gap(10), style.Align(style.Center), style.Background(style.Palette.Background))
					if len(a.ForgeHosts) > 0 || i > 0 {
						detRow.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
					}
					detRow.Children(func() {
						ui.Icon(Icon("sparkles")).Style(style.Width(14), style.Height(14), style.TextColor(pal.AccentInk), style.NoShrink(true))
						user := d.User
						if user == "" {
							user = "account"
						}
						clipped(locales.ForgeDetectedCLIHint(d.CLI, d.Host, user)).Style(style.Grow(1), style.MinWidth(0), style.FontSize(12.5), style.TextColor(style.Palette.Text))
						ui.Button(locales.ForgeConnectDetected()).Key("forge-connect-det:"+d.CLI+":"+d.Host).Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() {
							a.connectDetectedCLIHost(d)
						})
					})
				}
			})
		})
		toolNote(locales.ForgeTokensNote())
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
	a.NotifyForge()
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
