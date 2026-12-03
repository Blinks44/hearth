package ui

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type kvRow struct {
	id      int
	key     string
	value   string
	origKey string
	origVal string
	isNew   bool
	deleted bool
	touched bool
}

type kvEditorState struct {
	uid       string
	kind      string
	namespace string
	name      string
	editing   bool
	loading   bool
	loadErr   string
	stop      func()
	rows      []kvRow
	nextID    int
}

func (k *kvEditorState) reset() {
	if k.stop != nil {
		k.stop()
	}
	for i := range k.rows {
		k.rows[i].value = ""
		k.rows[i].origVal = ""
	}
	*k = kvEditorState{}
}

func (k *kvEditorState) matches(kind, uid string) bool {
	return k.editing && k.kind == kind && k.uid == uid
}

func (a *App) startConfigMapKVEdit(item kube.Resource) {
	st := &a.cluster.kv
	st.reset()
	st.uid = item.UID
	st.kind = "ConfigMap"
	st.namespace = item.Namespace
	st.name = item.Name
	st.editing = true
	if a.ReadConfigMapData == nil {
		for _, key := range item.Keys {
			st.nextID++
			st.rows = append(st.rows, kvRow{id: st.nextID, key: key, origKey: key})
		}
		return
	}
	st.loading = true
	in, _ := cliCopy(a.cliState(), "kubectl")
	t := kube.Target{Kubectl: in.Path, Context: a.router.Query("context")}
	uid := item.UID
	st.stop = a.ReadConfigMapData(t, item.Namespace, item.Name, func(data map[string]string, err error) {
		if st.uid != uid || !st.editing {
			return
		}
		st.loading = false
		st.stop = nil
		if err != nil {
			st.loadErr = locales.KubeKvReadFailed(err.Error())
			return
		}
		keys := slices.Sorted(maps.Keys(data))
		for _, key := range keys {
			st.nextID++
			st.rows = append(st.rows, kvRow{
				id:      st.nextID,
				key:     key,
				value:   data[key],
				origKey: key,
				origVal: data[key],
			})
		}
	})
}

func (a *App) startSecretKVEdit(secret kube.Secret) {
	st := &a.cluster.kv
	st.reset()
	st.uid = secret.UID
	st.kind = "Secret"
	st.namespace = secret.Namespace
	st.name = secret.Name
	st.editing = true
	for _, key := range secret.Keys {
		st.nextID++
		st.rows = append(st.rows, kvRow{
			id:      st.nextID,
			key:     key.Name,
			origKey: key.Name,
		})
	}
}

func (k *kvEditorState) addRow() {
	k.nextID++
	k.rows = append(k.rows, kvRow{id: k.nextID, isNew: true, touched: true})
}

func (k *kvEditorState) buildChanges() (ops.KubeKVChanges, int, string) {
	isSecret := k.kind == "Secret"
	changes := ops.KubeKVChanges{Set: map[string][]byte{}}
	seen := map[string]bool{}
	count := 0
	for _, r := range k.rows {
		if r.deleted {
			if !r.isNew && r.origKey != "" {
				changes.Delete = append(changes.Delete, r.origKey)
				count++
			}
			continue
		}
		key := strings.TrimSpace(r.key)
		if key == "" && r.isNew && r.value == "" {
			continue
		}
		if !ops.KubeKVKeyValid(key) {
			return ops.KubeKVChanges{}, 0, locales.KubeKvInvalidKey()
		}
		if seen[key] {
			return ops.KubeKVChanges{}, 0, locales.KubeKvDuplicateKey(key)
		}
		seen[key] = true

		if r.isNew {
			changes.Set[key] = []byte(r.value)
			count++
			continue
		}
		if isSecret {
			if r.touched && r.value != "" {
				changes.Set[key] = []byte(r.value)
				count++
			}
			continue
		}
		if key != r.origKey {
			changes.Delete = append(changes.Delete, r.origKey)
			changes.Set[key] = []byte(r.value)
			count++
		} else if r.value != r.origVal {
			changes.Set[key] = []byte(r.value)
			count++
		}
	}
	return changes, count, ""
}

func (a *App) renderKVEditor(c *ui.Context, immutable bool) {
	st := &a.cluster.kv
	t := c.Theme()
	pal := Colors(t)
	isSecret := st.kind == "Secret"

	ui.Column(c.Key("kv-editor-"+st.uid)).Gap(10).Padding(0, 16, 12, 16).Children(func() {
		if immutable {
			warningRow(c, locales.KubeKvImmutable())
			return
		}
		if st.loading {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c).Size(14, 14)
				ui.Text(c, locales.KubeKvLoading()).FontSize(12).TextColor(t.TextMuted)
			})
			return
		}
		if st.loadErr != "" {
			warningRow(c, st.loadErr)
			ui.Button(c.Key("kv-close-err"), locales.KubeKvDiscard()).Height(podActionHeight).OnClick(st.reset)
			return
		}

		if isSecret {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(8, 10).Radius(8).Background(pal.InfoSoft).Children(func() {
				ui.Icon(c, Icon("info")).Size(14, 14).Shrink(0).TextColor(pal.Info)
				ui.Text(c, locales.KubeKvSecretMasked()).FontSize(11.5).TextColor(pal.InfoText).MinWidth(0).Wrap()
			})
		}

		ui.Column(c).Gap(8).Children(func() {
			for i := range st.rows {
				r := &st.rows[i]
				if r.deleted {
					continue
				}
				rowKey := "kv-row-" + strconv.Itoa(r.id)
				ui.Row(c.Key(rowKey)).Gap(8).AlignItems(ui.Center).Children(func() {
					keyInput := ui.TextInput(c.Key(rowKey+"-k"), &r.key).
						Placeholder(locales.KubeKvNewKey()).Label(locales.KubeKvKey()).
						Height(podActionHeight).Width(150)
					if isSecret && !r.isNew {
						keyInput.Disabled(true)
					}
					valPlaceholder := locales.KubeKvNewValue()
					if isSecret && !r.isNew {
						valPlaceholder = locales.KubeKvSecretPlaceholder()
					}
					valInput := ui.TextInput(c.Key(rowKey+"-v"), &r.value).
						Placeholder(valPlaceholder).Label(locales.KubeKvValue()).
						Height(podActionHeight).Grow(1)
					if valInput.Changed() {
						r.touched = true
					}
					iconButton(c.Key(rowKey+"-del"), "trash-2", locales.KubeKvDelete()).
						Size(podActionHeight, podActionHeight).OnClick(func() {
						r.deleted = true
						r.value = ""
					})
				})
			}
		})

		changes, changeCount, validErr := st.buildChanges()
		if validErr != "" {
			ui.Text(c, validErr).FontSize(11.5).TextColor(pal.DangerText).Wrap()
		}

		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			kubeActionButton(c.Key("kv-add-row"), "plus", locales.KubeKvAdd(), podActionHeight).OnClick(st.addRow)
			ui.Box(c).Grow(1)
			if changeCount > 0 && validErr == "" {
				ui.Text(c, locales.KubeKvUnsaved(changeCount)).FontSize(11.5).TextColor(pal.WarningText).SingleLine()
			}
			ui.Button(c.Key("kv-discard"), locales.KubeKvDiscard()).Height(podActionHeight).OnClick(st.reset)
			ui.PrimaryButton(c.Key("kv-apply"), locales.KubeKvApply()).Height(podActionHeight).
				Disabled(changeCount == 0 || validErr != "" || a.BuildPlan == nil || a.op.running()).
				OnClick(func() {
					ref := a.resourceRef(st.kind, st.namespace, st.name, st.uid)
					ch := changes
					a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
						return ops.PlanKubeKVUpdate(context.Background(), run.Exec{}, env, ref, ch)
					}, a.proposeThen(func() {
						st.reset()
						a.cluster.refresh++
					}))
				})
		})
	})
}
