package ui

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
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
	keySig  *ui.Signal[string]
	valSig  *ui.Signal[string]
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
	rowsSig   *ui.Signal[uint64]
	dirtySig  *ui.Signal[uint64]
}

func (k *kvEditorState) bumpRows() {
	if k.rowsSig != nil {
		k.rowsSig.Update(func(v uint64) uint64 { return v + 1 })
	}
	k.bumpDirty()
}

func (k *kvEditorState) bumpDirty() {
	if k.dirtySig != nil {
		k.dirtySig.Update(func(v uint64) uint64 { return v + 1 })
	}
}

func (k *kvEditorState) reset() {
	if k.stop != nil {
		k.stop()
	}
	for i := range k.rows {
		k.rows[i].value = ""
		k.rows[i].origVal = ""
		if k.rows[i].valSig != nil {
			k.rows[i].valSig.Set("")
		}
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
		a.NotifyKube()
		return
	}
	st.loading = true
	a.NotifyKube()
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
			a.NotifyKube()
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
		st.bumpRows()
		a.NotifyKube()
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
	a.NotifyKube()
}

func (k *kvEditorState) addRow() {
	k.nextID++
	k.rows = append(k.rows, kvRow{id: k.nextID, isNew: true, touched: true})
	k.bumpRows()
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

func (a *App) renderKVEditor(immutable bool) {
	st := &a.cluster.kv
	isSecret := st.kind == "Secret"
	rowsSig := initSig(&st.rowsSig, uint64(0))
	dirtySig := initSig(&st.dirtySig, uint64(0))

	discard := func() {
		st.reset()
		a.NotifyKube()
	}

	ui.Column().Key("kv-editor-"+st.uid).Style(s.Gap(10), s.Padding(0, 16, 12, 16)).Children(func() {
		if immutable {
			warningRow(locales.KubeKvImmutable())
			return
		}
		if st.loading {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Spinner().Style(s.Width(14), s.Height(14))
				ui.Text(locales.KubeKvLoading()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			return
		}
		if st.loadErr != "" {
			warningRow(st.loadErr)
			ui.Button(locales.KubeKvDiscard()).Key("kv-close-err").Style(s.Height(podActionHeight)).OnClick(discard)
			return
		}

		if isSecret {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Padding(8, 10), s.Radius(8), s.Background(pal.InfoSoft)).Children(func() {
				ui.Icon(Icon("info")).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(pal.Info))
				ui.Text(locales.KubeKvSecretMasked()).Style(s.FontSize(11.5), s.TextColor(pal.InfoText), s.MinWidth(0))
			})
		}

		ui.Column().Style(s.Gap(8)).Children(func() {
			ui.For(func() []int {
				rowsSig.Get()
				var indices []int
				for i := range st.rows {
					if !st.rows[i].deleted {
						indices = append(indices, i)
					}
				}
				return indices
			}, func(i int) int { return st.rows[i].id }, func(i int) {
				r := &st.rows[i]
				rowKey := "kv-row-" + strconv.Itoa(r.id)
				keySig := initSig(&r.keySig, r.key)
				valSig := initSig(&r.valSig, r.value)
				ui.Row().Key(rowKey).Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					keyInput := ui.TextInput(keySig).
						Placeholder(locales.KubeKvNewKey()).
						OnChange(func() {
							r.key = keySig.Peek()
							st.bumpDirty()
						}).
						Key(rowKey+"-k").
						Label(locales.KubeKvKey()).
						Style(s.Height(podActionHeight), s.Width(150))
					if isSecret && !r.isNew {
						keyInput.Disabled(true)
					}
					valPlaceholder := locales.KubeKvNewValue()
					if isSecret && !r.isNew {
						valPlaceholder = locales.KubeKvSecretPlaceholder()
					}
					ui.TextInput(valSig).
						Placeholder(valPlaceholder).
						OnChange(func() {
							r.value = valSig.Peek()
							r.touched = true
							st.bumpDirty()
						}).
						Key(rowKey+"-v").
						Label(locales.KubeKvValue()).
						Style(s.Height(podActionHeight), s.Grow(1))
					iconButton("trash-2", locales.KubeKvDelete()).
						Style(s.Width(podActionHeight), s.Height(podActionHeight)).OnClick(func() {
						r.deleted = true
						r.value = ""
						valSig.Set("")
						st.bumpRows()
					})
				})
			})
		})

		ui.Dynamic(func() {
			dirtySig.Get()
			a.readOps()
			changes, changeCount, validErr := st.buildChanges()
			if validErr != "" {
				ui.Text(validErr).Style(s.FontSize(11.5), s.TextColor(pal.DangerText))
			}

			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				kubeActionButton("plus", locales.KubeKvAdd(), podActionHeight).Key("kv-add").OnClick(st.addRow)
				ui.Box().Style(s.Grow(1))
				if changeCount > 0 && validErr == "" {
					ui.Text(locales.KubeKvUnsaved(changeCount)).Style(s.FontSize(11.5), s.TextColor(pal.WarningText), s.SingleLine(true))
				}
				ui.Button(locales.KubeKvDiscard()).Key("kv-discard").Style(s.Height(podActionHeight)).OnClick(discard)
				ui.PrimaryButton(locales.KubeKvApply()).Key("kv-apply").Style(s.Height(podActionHeight)).
					Disabled(changeCount == 0 || validErr != "" || a.BuildPlan == nil || a.op.running()).
					OnClick(func() {
						ref := a.resourceRef(st.kind, st.namespace, st.name, st.uid)
						ch := changes
						a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
							return ops.PlanKubeKVUpdate(context.Background(), run.Exec{}, env, ref, ch)
						}, a.proposeThen(func() {
							st.reset()
							a.cluster.refresh++
							a.NotifyKube()
						}))
					})
			})
		})
	})
}
