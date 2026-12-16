package ui

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

const (
	secretRevealTime    = 30 * time.Second
	secretClipboardTime = 60 * time.Second
)

type secretView struct {
	uid, scope string
	filter     int
	request    *secretRequest
	err        string
	revealed   *secretReveal
}

type secretReveal struct {
	key      string
	value    []byte
	binary   bool
	until    time.Time
	stop     func()
	tickStop func()
}

type secretRequest struct {
	key  string
	stop func()
}

func (s *secretView) cancel() {
	if r := s.request; r != nil {
		s.request = nil
		if r.stop != nil {
			r.stop()
		}
	}
}

func (s *secretView) hide() {
	if reveal := s.revealed; reveal != nil {
		s.revealed = nil
		if reveal.stop != nil {
			reveal.stop()
		}
		if reveal.tickStop != nil {
			reveal.tickStop()
		}
		clear(reveal.value)
		reveal.value = nil
	}
}

func (s *secretView) reset() {
	s.cancel()
	s.hide()
	s.uid, s.scope, s.err = "", "", ""
}

type secretClipboard struct {
	digest    [32]byte
	clipboard ui.Clipboard
	stop      func()
}

func (a *App) ClearSecretClipboard() {
	if b := a.secretClipboard; b != nil {
		a.secretClipboard = nil
		b.stop()
		if sha256.Sum256([]byte(b.clipboard.Text())) == b.digest {
			b.clipboard.SetText("")
		}
	}
}

func (a *App) syncSecrets() {
	s := &a.cluster
	v := &s.secret
	if v.uid == "" {
		if s.kv.editing && s.kv.kind == "Secret" {
			s.kv.reset()
		}
		return
	}
	if s.kind != kindSecrets || a.router.Path() != kubeClusterPage || s.target != v.scope || s.data == nil {
		v.reset()
		if s.kv.editing && s.kv.kind == "Secret" {
			s.kv.reset()
		}
		return
	}
	if s.kv.editing && s.kv.kind == "Secret" && s.kv.uid != v.uid {
		s.kv.reset()
	}
	i := slices.IndexFunc(s.data.Secrets, func(item kube.Secret) bool { return item.UID == v.uid && v.matches(item, s.query) })
	if i < 0 {
		v.reset()
		return
	}
	selected := s.data.Secrets[i]
	if r := v.request; r != nil && (s.err != nil || !secretHasKey(selected, r.key)) {
		v.cancel()
	}
	if reveal := v.revealed; reveal != nil {
		if s.err != nil || !secretHasKey(selected, reveal.key) {
			v.hide()
			return
		}
		a.tickSecret(v)
	}
}

func (a *App) tickSecret(v *secretView) {
	c := ui.Current()
	if reveal := v.revealed; reveal != nil {
		if reveal.until.IsZero() {
			reveal.until = c.Now().Add(secretRevealTime)
		}
		if reveal.tickStop != nil {
			reveal.tickStop()
			reveal.tickStop = nil
		}
		if remaining := reveal.until.Sub(c.Now()); remaining > 0 {
			reveal.tickStop = c.After(min(remaining, time.Second), func() {
				if v.revealed == reveal {
					if reveal.until.Sub(c.Now()) <= 0 {
						v.hide()
					}
					a.NotifyKube()
				}
			})
		} else {
			v.hide()
		}
	}
}

func secretHasKey(secret kube.Secret, name string) bool {
	return slices.ContainsFunc(secret.Keys, func(key kube.SecretKey) bool { return key.Name == name })
}

func (v *secretView) matches(secret kube.Secret, query string) bool {
	return secretFilters(secret)[v.filter] &&
		strings.Contains(strings.ToLower(secret.Namespace+"/"+secret.Name), strings.ToLower(strings.TrimSpace(query)))
}

func secretFilters(secret kube.Secret) [4]bool {
	return [4]bool{true, !secret.Helm, secret.Helm, secret.Type == "kubernetes.io/tls"}
}

func (a *App) loadSecret(c *ui.Context, secret kube.Secret, key string, copyValue bool) {
	s := &a.cluster
	v := &s.secret
	if a.ReadSecretValue == nil || a.SecretTimer == nil || s.err != nil {
		return
	}
	v.cancel()
	if !copyValue {
		v.hide()
	}
	v.err = ""
	ref := a.resourceRef("Secret", secret.Namespace, secret.Name, secret.UID)
	t := kube.Target{Kubectl: ref.Kubectl, Context: ref.Context}
	request := &secretRequest{key: key}
	v.request = request
	a.NotifyKube()
	request.stop = a.ReadSecretValue(t, secret, key, func(value []byte, err error) {
		if v.request != request {
			clear(value)
			return
		}
		v.cancel()
		if a.router.Path() != kubeClusterPage || a.router.Query("context") != t.Context || s.kind != kindSecrets {
			clear(value)
			a.NotifyKube()
			return
		}
		if err != nil {
			clear(value)
			v.err = locales.KubeSecretReadFailed(a.accessWords(err))
			a.NotifyKube()
			return
		}
		a.presentSecret(c, v, key, value, copyValue)
		a.NotifyKube()
	})
}

func (a *App) presentSecret(c *ui.Context, v *secretView, key string, value []byte, copyValue bool) {
	binary := !utf8.Valid(value) || bytes.ContainsFunc(value, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
	})
	if binary {
		encoded := make([]byte, base64.StdEncoding.EncodedLen(len(value)))
		base64.StdEncoding.Encode(encoded, value)
		clear(value)
		value = encoded
	}
	if copyValue {
		a.ClearSecretClipboard()
		cb := c.Clipboard()
		cb.SetText(string(value))
		clipboard := &secretClipboard{digest: sha256.Sum256(value), clipboard: cb}
		a.secretClipboard = clipboard
		clipboard.stop = a.SecretTimer(secretClipboardTime, func() {
			if a.secretClipboard == clipboard {
				a.ClearSecretClipboard()
			}
		})
		a.notice = locales.KubeSecretCopied()
		a.Notify()
		clear(value)
		return
	}
	reveal := &secretReveal{key: key, value: value, binary: binary, until: c.Now().Add(secretRevealTime)}
	v.revealed = reveal
	reveal.stop = a.SecretTimer(secretRevealTime, func() {
		if v.revealed == reveal {
			v.hide()
			a.NotifyKube()
		}
	})
}

func (a *App) secretsView(list []kube.Secret) {
	s := &a.cluster
	v := &s.secret
	currentSecrets := func() []kube.Secret {
		if s.data != nil && s.data.Secrets != nil {
			return s.data.Secrets
		}
		return list
	}
	compute := func(items []kube.Secret) (counts [4]int, shown []kube.Secret, selected kube.Secret, ids []string, bulkSelected []kubeBulkTarget) {
		for _, item := range items {
			for i, included := range secretFilters(item) {
				if included {
					counts[i]++
				}
			}
			if v.matches(item, s.query) {
				shown = append(shown, item)
				if item.UID == v.uid {
					selected = item
				}
			}
		}
		sort := s.sortOf(kindSecrets)
		sortRows(*sort, shown, map[string]func(x, y kube.Secret) int{
			"name": func(x, y kube.Secret) int { return cmp.Compare(x.Name, y.Name) },
			"type": func(x, y kube.Secret) int { return cmp.Compare(secretTypeLabel(x), secretTypeLabel(y)) },
			"age":  func(x, y kube.Secret) int { return y.Created.Compare(x.Created) },
		})
		for _, item := range shown {
			if item.Helm || item.UID == "" {
				continue
			}
			ids = append(ids, item.UID)
			if s.bulk.selected[item.UID] {
				bulkSelected = append(bulkSelected, kubeBulkTarget{ref: a.resourceRef("Secret", item.Namespace, item.Name, item.UID)})
			}
		}
		return
	}
	filterSig := boundSignal(func() int {
		a.readKube()
		return v.filter
	}, func(val int) {
		v.filter = val
		a.NotifyKube()
	})
	querySig := boundSignal(func() string {
		a.readKube()
		return s.query
	}, func(val string) {
		s.query = val
		a.NotifyKube()
	})
	kubeToolbar(func() {
		ui.DynamicOn(func() [4]int {
			a.readKube()
			counts, _, _, _, _ := compute(currentSecrets())
			return counts
		}, func(counts [4]int) {
			segments("secret-filter", filterSig, []segment{
				{locales.TabAll(), strconv.Itoa(counts[0])},
				{locales.KubeSecretOther(), strconv.Itoa(counts[1])},
				{"Helm", strconv.Itoa(counts[2])},
				{"TLS", strconv.Itoa(counts[3])},
			})
		})
	}, func() {
		kubeSearchField("cluster-query", querySig, &s.queryField, locales.KubeSecretSearch())
	})
	type paneKey struct {
		state int // 0=ok, 1=empty, 2=nomatch
		uid   string
	}
	ui.DynamicOn(func() paneKey {
		a.readKube()
		items := currentSecrets()
		_, shown, selected, _, _ := compute(items)
		if len(items) == 0 {
			return paneKey{state: 1}
		}
		if len(shown) == 0 {
			return paneKey{state: 2}
		}
		return paneKey{uid: selected.UID}
	}, func(pk paneKey) {
		switch pk.state {
		case 1:
			toolNote(locales.KubeSecretEmpty())
			return
		case 2:
			toolNote(locales.KubeSecretNoMatches())
			return
		}
		compact := pk.uid != ""
		columns := []style.Track{style.Fr(1.5), style.Fr(1), style.Fixed(66)}
		headers := []sortColumn{
			sortCol(locales.KubeClusterName(), "name"),
			sortCol(locales.KubeSecretTypeKeys(), "type"),
			sortColRight(locales.KubeClusterAge(), "age"),
		}
		if compact {
			columns = []style.Track{style.Fr(1.5), style.Fr(1)}
			headers = headers[:2]
		}
		tracks := append([]style.Track{style.Fixed(18)}, columns...)
		var detail func()
		if compact {
			detail = func() {
				items := currentSecrets()
				if idx := slices.IndexFunc(items, func(item kube.Secret) bool { return item.UID == pk.uid }); idx >= 0 {
					a.secretDetail(items[idx])
				}
			}
		}
		workloadPanes(func() {
			ui.Dynamic(func() {
				a.readKube()
				a.readSnap()
				_, _, _, ids, _ := compute(currentSecrets())
				_, hasKubectl := cliCopy(a.cliState(), "kubectl")
				sort := s.sortOf(kindSecrets)
				sortHead(tracks, func() {
					if hasKubectl && len(ids) > 0 {
						s.bulk.checkbox("secrets-select-all", locales.KubeBulkSelectAll(), ids)
					}
				}, sort, a.NotifyKube, headers...)
			})
		}, func() {
			ui.Dynamic(func() {
				a.readKube()
				a.readSnap()
				_, shown, selected, _, _ := compute(currentSecrets())
				_, hasKubectl := cliCopy(a.cliState(), "kubectl")
				showNamespace := len(a.clusterNamespaces(ui.Untrack(func() string { return a.router.Query("context") }))) != 1
				for _, item := range shown {
					line := workloadSelectionRow(pal.Line).Key("secret-row-" + item.UID)
					if selected.UID == item.UID {
						line.Style(style.Background(pal.ActiveRow), style.Hover(style.Background(pal.ActiveRow)))
					}
					line.Children(func() {
						var rowIDs []string
						if !item.Helm && item.UID != "" {
							rowIDs = []string{item.UID}
						}
						ui.Column().Style(style.Width(18), style.NoShrink(true), style.Align(style.Start), style.Justify(style.Center)).Children(func() {
							if hasKubectl && len(rowIDs) > 0 {
								s.bulk.checkbox("secret-select", locales.KubeBulkSelect(item.Name), rowIDs)
							}
						})
						row := resourceGrid(ui.ButtonBase().Key(item.UID), columns).Style(style.Padding(6, 0), style.MinHeight(kubeRowMinHeight), style.Grow(1), style.MinWidth(0)).Label(item.Name)
						ref := ops.KubeResource{Name: item.Name}
						if !item.Helm {
							ref = a.resourceRef("Secret", item.Namespace, item.Name, item.UID)
						}
						a.resourceContextMenu(row, ref, nil)
						row.OnClick(func() {
							wasSelected := v.uid == item.UID
							v.reset()
							s.revealWorkload = item.UID
							if !wasSelected {
								v.uid, v.scope = item.UID, s.target
							}
							a.NotifyKube()
						}).Children(func() {
							ui.Column().Style(style.MinWidth(0), style.Gap(1)).Children(func() {
								clippedTip(item.Name, "", 13, 500)
								if showNamespace {
									clipped(item.Namespace).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
								}
							})
							workloadStatus(secretTypeLabel(item)+" · "+strconv.Itoa(len(item.Keys)), pal.Muted, style.Palette.TextMuted)
							if !compact {
								ageCell(item.Created, style.Palette.TextMuted)
							}
						})
						s.revealWorkloadRow(row, item.UID)
					})
				}
			})
		}, pk.uid, detail)
	})
	ui.Dynamic(func() {
		a.readKube()
		a.readOps()
		_, _, _, _, bulkSelected := compute(currentSecrets())
		a.kubeBulkBar(bulkSelected)
	})
}

func secretTypeLabel(secret kube.Secret) string {
	switch secret.Type {
	case "kubernetes.io/tls":
		return "TLS"
	case "kubernetes.io/dockerconfigjson", "kubernetes.io/dockercfg":
		return "Docker"
	case "helm.sh/release.v1":
		return "Helm"
	default:
		return secret.Type
	}
}

func (a *App) secretDetail(selected kube.Secret) {
	s := &a.cluster
	v := &s.secret
	current := func() kube.Secret {
		if s.data != nil {
			if idx := slices.IndexFunc(s.data.Secrets, func(item kube.Secret) bool { return item.UID == selected.UID }); idx >= 0 {
				return s.data.Secrets[idx]
			}
		}
		return selected
	}
	detailFrame(0, false, func() {
		ui.Dynamic(func() {
			a.readKube()
			a.readOps()
			secret := current()
			ref := a.resourceRef("Secret", secret.Namespace, secret.Name, secret.UID)
			var actions func()
			if !secret.Helm && a.BuildPlan != nil && ref.UID != "" && ref.Kubectl != "" {
				busy := s.resources[ref] != nil && s.resources[ref].busy
				actions = func() {
					kubeDangerIconAction("trash-2", locales.KubeResourceDelete()).
						Disabled(busy || a.op.running()).OnClick(func() { a.planResourceChange(a.resourceForm(ref), true) })
				}
			}
			kubeDetailHeader(kubeDetailHeaderSpec{
				icon:  "key-round",
				title: secret.Name,
				badge: &kubeDetailBadge{
					label:   secretTypeLabel(secret),
					bg:      pal.Muted,
					fg:      style.Palette.TextMuted,
					tooltip: secret.Type,
				},
				subtitle: strings.Join([]string{"Secret", secret.Namespace, locales.KubeCreatedAgo(age(secret.Created))}, " · "),
				actions:  actions,
				onClose: func() {
					v.reset()
					a.NotifyKube()
				},
			})
		})
	}, func() {
		ui.Column().Style(style.Gap(14), style.Padding(0, 16, 6, 16)).Children(func() {
			ui.Dynamic(func() {
				a.readKube()
				a.readOps()
				secret := current()
				ui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
					ui.Text(locales.KubeSecretKeys()).Style(style.FontSize(13), style.FontWeight(600))
					ui.Text(strconv.Itoa(len(secret.Keys))).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
					ui.Box().Style(style.Grow(1))
					if !s.kv.matches("Secret", secret.UID) && !secret.Helm && a.BuildPlan != nil {
						kubeActionButton("sliders-horizontal", locales.KubeKvEdit(), podActionHeight).
							Key("secret-kv-edit").
							Disabled(a.op.running()).OnClick(func() { a.startSecretKVEdit(secret) })
					}
				})
			})
			ui.Show(func() bool {
				a.readKube()
				return s.kv.matches("Secret", selected.UID)
			}, func() {
				a.renderKVEditor(false)
			}, func() {
				ui.Dynamic(func() {
					a.readKube()
					secret := current()
					ui.Row().Style(style.Align(style.Center), style.Gap(9), style.Padding(10, 12), style.Radius(8), style.Background(pal.InfoSoft)).Children(func() {
						ui.Icon(Icon("info")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(pal.Info))
						ui.Text(locales.KubeSecretNotice()).Style(style.FontSize(11.5), style.TextColor(pal.InfoText), style.MinWidth(0))
					})
					if v.err != "" {
						ui.Text(v.err).Style(style.FontSize(11.5), style.TextColor(pal.WarningText))
					}
					if len(secret.Keys) == 0 {
						toolNote(locales.KubeSecretNoKeys())
						return
					}
					ui.Column().Style(style.Radius(9), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
						for i, key := range secret.Keys {
							a.secretKeyRow(secret, key, i < len(secret.Keys)-1)
						}
					})
					ui.Text(locales.KubeSecretClipboard()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
				})
			})
		})
	})
}

func (a *App) secretKeyRow(secret kube.Secret, key kube.SecretKey, divider bool) {
	c := ui.Current()
	s := &a.cluster
	v := &s.secret
	reveal := v.revealed
	revealed := reveal != nil && reveal.key == key.Name
	if revealed {
		if reveal.until.IsZero() {
			reveal.until = c.Now().Add(secretRevealTime)
		}
		remaining := reveal.until.Sub(c.Now())
		if remaining <= 0 {
			v.hide()
			revealed = false
		} else {
			cancelAutoHide := c.After(remaining, func() {
				if v.revealed == reveal {
					v.hide()
					a.NotifyKube()
				}
			})
			ui.OnCleanup(cancelAutoHide)
			if remaining > time.Second {
				cancelTick := c.After(time.Second, func() {
					if v.revealed == reveal {
						a.NotifyKube()
					}
				})
				ui.OnCleanup(cancelTick)
			}
		}
	}
	row := ui.Row().Key("secret-key-"+key.Name).Style(style.MinHeight(56), style.Gap(6), style.Align(style.Center), style.Padding(8, 10, 8, 14))
	if divider {
		row.Style(style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line))
	}
	if revealed {
		row.Style(style.Background(pal.WarningSoft.Alpha(0.35)))
	}
	row.Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
			clipped(key.Name).Style(style.Font(FontMono), style.FontSize(12))
			switch {
			case !revealed:
				ui.Text("••••••••").Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
			case len(reveal.value) == 0:
				ui.Text(locales.KubeSecretEmptyValue()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			default:
				if reveal.binary {
					ui.Text("Base64").Style(style.FontSize(10.5), style.TextColor(style.Palette.TextMuted))
				}
				secretValue(reveal)
			}
		})
		status, color := locales.KubeSecretBytes(strconv.Itoa(key.Bytes)), pal.TextFaint
		switch {
		case v.request != nil && v.request.key == key.Name:
			status = locales.KubeSecretReading()
		case revealed:
			seconds := int(math.Ceil(reveal.until.Sub(c.Now()).Seconds()))
			status, color = locales.KubeSecretHidesIn(strconv.Itoa(max(1, seconds))), pal.WarningText
		}
		ui.Text(status).Style(style.FontSize(10.5), style.TextColor(color), style.NoShrink(true), style.SingleLine(true))
		if revealed {
			iconButton("eye-off", locales.KubeSecretHide(key.Name)).OnClick(func() {
				v.hide()
				a.NotifyKube()
			})
		} else {
			iconButton("eye", locales.KubeSecretShow(key.Name)).Disabled(a.ReadSecretValue == nil || a.SecretTimer == nil || s.err != nil).
				OnClick(func() { a.loadSecret(c, secret, key.Name, false) })
		}
		iconButton("copy", locales.KubeSecretCopy(key.Name)).Disabled(a.ReadSecretValue == nil || a.SecretTimer == nil || s.err != nil).
			OnClick(func() { a.loadSecret(c, secret, key.Name, true) })
	})
}

// Draw one rune at a time so the toolkit's text cache and accessibility
// tree never receive the value. The copy button gives the complete value.
func secretValue(reveal *secretReveal) {
	lines := 1
	if len(reveal.value) > 20 || bytes.ContainsRune(reveal.value, '\n') {
		lines = 4
	}
	const lineHeight = 15
	ui.Box().Style(style.Height(float32(lines*lineHeight)), style.Overflow(style.Clip)).Draw(func(p *ui.Painter, r ui.Rect) {
		x, y := r.X, r.Y
		col := p.Theme().Text
		textAttr := style.Of(style.Font(FontMono), style.FontSize(12))
		ellipsis := p.ShapeText("…", textAttr, 0)
		more := ellipsis.Width
		value := reveal.value
		for len(value) > 0 {
			ch, size := utf8.DecodeRune(value)
			value = value[size:]
			if ch == '\r' {
				continue
			}
			if ch == '\t' {
				ch = '⇥'
			}
			l := p.ShapeText(string(ch), textAttr, 0)
			w := l.Width
			if ch == '\n' || x+w > r.X+r.W || (y+lineHeight*2 > r.Y+r.H && len(value) > 0 && x+w+more > r.X+r.W) {
				if y+lineHeight*2 > r.Y+r.H {
					p.Text(ellipsis, x, y, col)
					return
				}
				x, y = r.X, y+lineHeight
				if ch == '\n' {
					continue
				}
			}
			p.Text(l, x, y, col)
			x += w
		}
	})
}
