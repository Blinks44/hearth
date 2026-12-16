package ui

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/locales"
)

// podEnv lists the variables the pod's containers get from their specs:
// a value written out, or where it comes from. A Secret's value is not
// read, and a value written out that looks like a secret shows hidden
// until its eye is clicked.
func (a *App) podEnv(p kube.Pod) {
	var any bool
	for _, ct := range p.Containers {
		any = any || len(ct.Env) > 0 || len(ct.EnvFrom) > 0
	}
	if !any {
		return
	}
	detailSection(locales.KubeEnvTitle())
	for _, ct := range p.Containers {
		if len(ct.Env) == 0 && len(ct.EnvFrom) == 0 {
			continue
		}
		if len(p.Containers) > 1 {
			ui.Text(ct.Name).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.Padding(2, 16, 4, 16))
		}
		ui.Column().Style(style.Margin(0, 16, 8, 16), style.Radius(8), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			for i, from := range ct.EnvFrom {
				a.envRow(p, ct.Name, "from/"+strconv.Itoa(i), kube.EnvVar{Name: from.Prefix + "*", From: "all " + from.Kind, Ref: from.Name})
			}
			for i, v := range ct.Env {
				a.envRow(p, ct.Name, "var/"+strconv.Itoa(i)+"/"+v.Name, v)
			}
		})
	}
}

func (a *App) envRow(p kube.Pod, container, id string, v kube.EnvVar) {
	s := &a.cluster
	key := p.UID + "/" + container + "/" + id
	ui.Row().Key("env-"+key).Style(style.Gap(10), style.Padding(6, 12), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		clippedTip(v.Name, FontMono, 12, 0).Style(style.Width(180), style.NoShrink(true))
		switch v.From {
		case "":
			isSecret := ai.PlainSecret(v.Name, v.Value)
			hidden := isSecret && !s.envShown[key]
			text := v.Value
			if hidden {
				text = "••••••••"
			}
			value := clippedTip(text, FontMono, 12, 0).Style(style.Grow(1), style.MinWidth(0))
			if v.Value == "" {
				value.Style(style.TextColor(pal.TextFaint))
			}
			if !hidden {
				value.Selectable()
			}
			if isSecret {
				icon, label := "eye", locales.KubeEnvShow(v.Name)
				if !hidden {
					icon, label = "eye-off", locales.KubeEnvHide(v.Name)
				}
				iconButton(icon, label).OnClick(func() {
					if s.envShown == nil {
						s.envShown = map[string]bool{}
					}
					s.envShown[key] = hidden
					a.NotifyKube()
				})
			}
		case "ConfigMap", "Secret", "all ConfigMap", "all Secret":
			kind, text := v.From, ""
			if all, ok := strings.CutPrefix(v.From, "all "); ok {
				kind, text = all, locales.KubeEnvFromAll(all, v.Ref)
			} else {
				text = locales.KubeEnvFromKey(kind, v.Ref, v.Key)
			}
			clippedTip(text, "", 12, 0).Style(style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
			link := linkTo(kube.Relationship{Kind: kind, Namespace: p.Namespace, Name: v.Ref})
			iconButton("arrow-right", locales.KubeOpenOwnerKind(kind, v.Ref)).OnClick(func() { a.openResourceLink(link) })
		case "Field":
			clippedTip(locales.KubeEnvFromField(v.Ref), "", 12, 0).Style(style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
		case "Resource":
			clippedTip(locales.KubeEnvFromResource(v.Ref), "", 12, 0).Style(style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
		}
	})
}
