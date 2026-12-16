package ui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) scanRedisKeys(reset bool) {
	s := &a.dbView
	if s.sessionID == 0 || a.ScanRedisKeys == nil {
		return
	}
	seq := s.seq
	cursor := s.redis.cursor
	if reset {
		cursor = 0
		s.redis.keys = nil
		s.redis.cursor = 0
		s.redis.hasMore = false
	}
	s.redis.loading = true
	s.redis.err = ""
	a.NotifyDB()
	pattern := cmp.Or(strings.TrimSpace(s.redis.pattern), "*")
	a.ScanRedisKeys(s.sessionID, pattern, cursor, 100, func(keys []dbview.RedisKey, next uint64, err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.redis.loading = false
		if err != nil {
			a.dbView.redis.err = err.Error()
			a.NotifyDB()
			return
		}
		if reset {
			a.dbView.redis.keys = keys
		} else {
			a.dbView.redis.keys = append(a.dbView.redis.keys, keys...)
		}
		a.dbView.redis.cursor = next
		a.dbView.redis.hasMore = next != 0
		a.NotifyDB()
	})
}

func (a *App) inspectRedisKey(key string) {
	s := &a.dbView
	if s.sessionID == 0 || a.InspectRedisKey == nil {
		return
	}
	seq := s.seq
	s.redis.selectedKey = key
	s.redis.inspectLoad = true
	s.redis.inspectErr = ""
	a.NotifyDB()
	a.InspectRedisKey(s.sessionID, key, func(val dbview.RedisValue, err error) {
		if a.dbView.seq != seq || a.dbView.redis.selectedKey != key {
			return
		}
		a.dbView.redis.inspectLoad = false
		if err != nil {
			a.dbView.redis.inspectErr = err.Error()
			a.NotifyDB()
			return
		}
		a.dbView.redis.inspectVal = &val
		a.dbView.redis.editStr = formatRedisMaybeJSON(val.StringVal)
		if val.TTL > 0 {
			a.dbView.redis.editTTL = strconv.Itoa(int(val.TTL.Seconds()))
		} else {
			a.dbView.redis.editTTL = ""
		}
		a.dbView.redis.hashEdits = map[string]string{}
		for _, kv := range val.HashVal {
			a.dbView.redis.hashEdits[kv.Field] = kv.Value
		}
		a.NotifyDB()
	})
}

func formatRedisMaybeJSON(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 1 && (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) {
		var v any
		if json.Unmarshal([]byte(trimmed), &v) == nil {
			if b, err := json.MarshalIndent(v, "", "  "); err == nil {
				return string(b)
			}
		}
	}
	return raw
}

func (a *App) dbRedisKeysView() {
	c := ui.Current()
	s := &a.dbView
	r := &s.redis

	patSig := boundSignal(func() string {
		a.readDB()
		return r.pattern
	}, func(v string) {
		r.pattern = v
	})

	type redisInspectKey struct {
		selectedKey string
		inspectErr  string
		inspectVal  *dbview.RedisValue
		readOnly    bool
	}

	ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Gap(14), style.Align(style.Stretch)).Children(func() {
		// Left card: SCAN pattern + type filter + paginated key list
		ui.Column().Style(
			style.Dynamic(func() style.Attr {
				if narrow() {
					return style.Width(260)
				}
				return style.Width(340)
			}),
			style.NoShrink(true), style.MinHeight(0), style.Radius(12), style.Overflow(style.Clip),
			style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider),
		).Children(func() {
			ui.Column().Style(style.NoShrink(true), style.Padding(12, 14), style.Gap(8), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.TextInput(patSig).Placeholder(locales.DbRedisPatternPlaceholder()).OnSubmit(func() {
						a.scanRedisKeys(true)
					}).Key("redis-pat").Style(style.Font(FontMono), style.Grow(1), style.MinWidth(0), style.Height(28))
					ui.PrimaryButton(locales.DbRedisScanBtn()).Key("redis-scan").Style(style.Height(28), style.NoShrink(true)).Disabled(func() bool {
						a.readDB()
						return r.loading
					}).OnClick(func() {
						a.scanRedisKeys(true)
					})
				})
				ui.Dynamic(func() {
					a.readDB()
					ui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
						for _, tp := range []string{"", "string", "hash", "list", "set", "zset"} {
							cur := tp
							label := locales.DbTablesAll()
							if cur != "" {
								label = cur
							}
							active := r.typeFilter == cur
							bg := pal.Muted
							fg := pal.MonoText
							weight := style.Weight(400)
							if active {
								bg = style.Palette.Text
								fg = style.Palette.Background
								weight = style.Weight(500)
							}
							b := ui.ButtonBase().Key("rt:"+cur).Style(style.Padding(2, 8), style.Radius(999), style.Background(bg)).Label(label).OnClick(func() {
								r.typeFilter = cur
								a.NotifyDB()
							})
							b.Children(func() {
								ui.Text(label).Style(style.FontSize(11), style.FontWeight(weight), style.TextColor(fg))
							})
						}
					})
				})
				ui.Text(locales.DbRedisNoteScan()).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
			})

			ui.Dynamic(func() {
				a.readDB()
				if r.err != "" {
					ui.Column().Style(style.NoShrink(true), style.Padding(8, 14)).Children(func() { warningRow(r.err) })
				}
			})

			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				ui.Dynamic(func() {
					a.readDB()
					ui.Column().Children(func() {
						shown := 0
						for _, k := range r.keys {
							if r.typeFilter != "" && k.Type != r.typeFilter {
								continue
							}
							shown++
							item := k
							selected := r.selectedKey == item.Key
							bgAttr := style.Hover(style.Background(pal.RowHover))
							if selected {
								bgAttr = style.Background(pal.AccentSoft)
							}
							btn := ui.ButtonBase().Key("rk:"+item.Key).Group().Style(
								style.Direction(style.Horizontal), style.Gap(8), style.Padding(8, 12, 8, 14), style.Align(style.Center),
								style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0), bgAttr,
							).Label(item.Key).OnClick(func() { a.inspectRedisKey(item.Key) })
							btn.Children(func() {
								pillBg, pillFg := pal.Muted, pal.MonoText
								if selected {
									pillBg, pillFg = style.Palette.Accent.Alpha(0.16), pal.AccentInk
								}
								ui.Row().Style(style.Padding(1, 5), style.Radius(4), style.Background(pillBg), style.NoShrink(true)).Children(func() {
									ui.Text(cmp.Or(item.Type, "key")).Style(style.Font(FontMono), style.FontSize(10), style.TextColor(pillFg), style.SingleLine(true))
								})
								keyColor := style.Palette.Text.Alpha(0.84)
								if selected {
									keyColor = style.Palette.Text
								}
								ui.Text(item.Key).Style(
									style.Font(FontMono), style.FontSize(12), style.FontWeight(500),
									style.TextColor(keyColor), style.GroupHover(style.TextColor(style.Palette.Text)),
									style.Grow(1), style.MinWidth(0), style.SingleLine(true),
								)
								if item.TTL > 0 {
									ui.Text(formatShortTTL(item.TTL)).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true), style.NoShrink(true))
								}
							})
						}
						if shown == 0 && !r.loading {
							ui.Text(locales.DbRedisNoKeys()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Padding(14, 14))
						}
						if r.hasMore {
							ui.Row().Style(style.Padding(8, 6), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
								ui.Button(locales.DbRedisLoadMore()).Key("redis-more").Style(style.Height(28)).Disabled(func() bool {
									a.readDB()
									return r.loading
								}).OnClick(func() {
									a.scanRedisKeys(false)
								})
							})
						}
					})
				})
			})

			// Footer with FlushDB action
			ui.Row().Style(style.NoShrink(true), style.Padding(8, 14), style.BorderColor(pal.Line), style.Justify(style.End), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Button(locales.DbRedisFlushDB()).Key("redis-flush").Style(style.Height(26)).Disabled(func() bool {
					a.readDB()
					return s.readOnly
				}).OnClick(func() {
					a.proposeRedisFlush()
				})
			})
		})

		// Right card: Key inspector
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.
			Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			ui.DynamicOn(func() redisInspectKey {
				a.readDB()
				return redisInspectKey{
					selectedKey: r.selectedKey,
					inspectErr:  r.inspectErr,
					inspectVal:  r.inspectVal,
					readOnly:    s.readOnly,
				}
			}, func(ik redisInspectKey) {
				if ik.selectedKey == "" {
					ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Padding(24)).Children(func() {
						ui.Icon(Icon("key-round")).Style(style.Width(26), style.Height(26), style.TextColor(pal.TextFaint))
						ui.Text(locales.DbRedisSelectKey()).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
					})
					return
				}
				if ik.inspectErr != "" {
					ui.Column().Style(style.Padding(16, 20)).Children(func() { warningRow(ik.inspectErr) })
					return
				}
				if ik.inspectVal == nil {
					ui.Column().Style(style.Padding(16, 20)).Children(func() { tableSkeleton(ik.selectedKey) })
					return
				}
				val := *ik.inspectVal

				ttlSig := boundSignal(func() string { a.readDB(); return r.editTTL }, func(v string) { r.editTTL = v })
				strSig := boundSignal(func() string { a.readDB(); return r.editStr }, func(v string) { r.editStr = v })
				newHashKeySig := boundSignal(func() string { a.readDB(); return r.newHashKey }, func(v string) { r.newHashKey = v })
				newHashValSig := boundSignal(func() string { a.readDB(); return r.newHashVal }, func(v string) { r.newHashVal = v })

				// Header
				ui.Row().Style(style.NoShrink(true), style.Padding(12, 20), style.Gap(10), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
					chip(style.Palette.Accent, pal.AccentSoft, pal.AccentInk, val.Type)
					ui.Text(val.Key).Style(style.Font(FontMono), style.FontSize(13.5), style.FontWeight(600), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					ttlText := locales.DbRedisTTLNoExpiry()
					if val.TTL > 0 {
						ttlText = "TTL " + formatShortTTL(val.TTL)
					}
					chip(pal.TextFaint, pal.Muted, pal.MonoText, ttlText)
					ui.Row().Style(style.Gap(iconActionGap), style.Align(style.Center), style.NoShrink(true)).Children(func() {
						kubeIconAction("copy", locales.DbCtxCopyValue()).OnClick(func() {
							c.WriteClipboard(val.Key)
							c.Toast(locales.DbCopiedToast())
						})
						if !ik.readOnly {
							kubeDangerIconAction("trash-2", locales.DbRedisDeleteKey()).OnClick(func() {
								a.deleteRedisKey(val.Key)
							})
						}
					})
				})

				// TTL bar
				if !ik.readOnly {
					ui.Row().Style(style.NoShrink(true), style.Padding(8, 20), style.Gap(8), style.Align(style.Center), style.Background(style.Palette.Background), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
						ui.TextInput(ttlSig).Placeholder(locales.DbRedisTTLSet()).Key("rk-ttl-in").Style(style.Font(FontMono), style.Width(140), style.Height(26))
						ui.Button(locales.DbFilterApply()).Key("rk-ttl-set").Style(style.Height(26)).Disabled(func() bool {
							a.readDB()
							return r.saving
						}).OnClick(func() {
							if secs, err := strconv.Atoi(strings.TrimSpace(r.editTTL)); err == nil && secs > 0 {
								a.updateRedisTTL(val.Key, time.Duration(secs)*time.Second)
							}
						})
						if val.TTL > 0 {
							ui.Button(locales.DbRedisPersist()).Key("rk-persist").Style(style.Height(26)).Disabled(func() bool {
								a.readDB()
								return r.saving
							}).OnClick(func() {
								a.updateRedisTTL(val.Key, -1)
							})
						}
					})
				}

				// Value editor / viewer by Redis type
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					ui.Column().Style(style.Padding(16, 20), style.Gap(12)).Children(func() {
						switch val.Type {
						case "string":
							langFile := ""
							if json.Valid([]byte(strings.TrimSpace(strSig.Peek()))) {
								langFile = "value.json"
							}
							codeEditorBox("rk-str", val.Key, langFile, "", strSig, 280, ik.readOnly, nil)
							if !ik.readOnly {
								ui.Row().Style(style.Justify(style.End)).Children(func() {
									ui.PrimaryButton(locales.DbRedisSaveValue()).Key("rk-save-str").Style(style.Height(30)).Disabled(func() bool {
										a.readDB()
										return r.saving
									}).OnClick(func() {
										a.saveRedisString(val.Key, r.editStr, val.TTL)
									})
								})
							}
						case "hash":
							for i, kv := range val.HashVal {
								field := kv.Field
								fieldSig := ui.NewSignal(r.hashEdits[field])
								ui.Row().Key("rh:"+strconv.Itoa(i)).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
									ui.Text(field).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(500), style.Width(160), style.NoShrink(true), style.SingleLine(true))
									ui.TextInput(fieldSig).OnChange(func() {
										if r.hashEdits == nil {
											r.hashEdits = map[string]string{}
										}
										r.hashEdits[field] = fieldSig.Peek()
									}).Key("v").Style(style.Font(FontMono), style.Grow(1), style.MinWidth(0), style.Height(28)).Disabled(ik.readOnly)
									if !ik.readOnly {
										ui.Button(locales.DbConnSaveOnly()).Key("sv").Style(style.Height(28)).OnClick(func() {
											a.saveRedisHashField(val.Key, field, r.hashEdits[field])
										})
										kubeDangerIconAction("trash-2", locales.DbRedisDeleteKey()).OnClick(func() {
											a.delRedisHashField(val.Key, field)
										})
									}
								})
							}
							if !ik.readOnly {
								ui.Row().Style(style.Gap(8), style.Padding(8, 0, 0, 0), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
									ui.TextInput(newHashKeySig).Placeholder("field").Key("rh-nk").Style(style.Font(FontMono), style.Width(160), style.Height(28))
									ui.TextInput(newHashValSig).Placeholder("value").Key("rh-nv").Style(style.Font(FontMono), style.Grow(1), style.MinWidth(0), style.Height(28))
									ui.Button(locales.DbRedisAddField()).Key("rh-add").Style(style.Height(28)).OnClick(func() {
										if strings.TrimSpace(r.newHashKey) != "" {
											a.saveRedisHashField(val.Key, strings.TrimSpace(r.newHashKey), r.newHashVal)
											r.newHashKey = ""
											r.newHashVal = ""
											a.NotifyDB()
										}
									})
								})
							}
						case "list":
							for i, item := range val.ListVal {
								ui.Row().Key("rl:"+strconv.Itoa(i)).Style(style.Gap(10), style.Padding(6, 10), style.Radius(6), style.Background(pal.Subtle)).Children(func() {
									ui.Text(strconv.Itoa(i)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.Width(36), style.NoShrink(true))
									ui.Text(item).Style(style.Font(FontMono), style.FontSize(12), style.Grow(1), style.MinWidth(0)).Selectable()
								})
							}
						case "set":
							for i, item := range val.SetVal {
								ui.Row().Key("rs:"+strconv.Itoa(i)).Style(style.Gap(10), style.Padding(6, 10), style.Radius(6), style.Background(pal.Subtle)).Children(func() {
									ui.Text(strconv.Itoa(i)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.Width(36), style.NoShrink(true))
									ui.Text(item).Style(style.Font(FontMono), style.FontSize(12), style.Grow(1), style.MinWidth(0)).Selectable()
								})
							}
						case "zset":
							for i, z := range val.ZSetVal {
								ui.Row().Key("rz:"+strconv.Itoa(i)).Style(style.Gap(10), style.Padding(6, 10), style.Radius(6), style.Background(pal.Subtle)).Children(func() {
									ui.Textf("%.4g", z.Score).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.AccentInk), style.Width(80), style.NoShrink(true))
									ui.Text(z.Member).Style(style.Font(FontMono), style.FontSize(12), style.Grow(1), style.MinWidth(0)).Selectable()
								})
							}
						default:
							ui.Text(cmp.Or(val.StringVal, val.RawJSON)).Style(style.Font(FontMono), style.FontSize(12)).Selectable()
						}
					})
				})
			})
		})
	})
}

func (a *App) dbRedisConsoleView() {
	s := &a.dbView
	r := &s.redis

	cmdSig := boundSignal(func() string {
		a.readDB()
		return r.consoleInput
	}, func(v string) {
		r.consoleInput = v
	})

	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider), style.Padding(14, 16), style.Gap(12)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			ui.TextInput(cmdSig).Placeholder(locales.DbRedisConsolePlaceholder()).OnSubmit(func() {
				a.runRedisConsoleCommand()
			}).Key("redis-cmd").Style(style.Font(FontMono), style.Grow(1), style.MinWidth(0), style.Height(controlHeight))
			ui.PrimaryButton(locales.DbRedisConsoleRun()).Key("redis-cmd-run").Style(style.Height(controlHeight)).Disabled(func() bool {
				a.readDB()
				return r.consoleBusy
			}).OnClick(func() {
				a.runRedisConsoleCommand()
			})
		})
		ui.ScrollView().Style(style.Grow(1)).Children(func() {
			ui.Dynamic(func() {
				a.readDB()
				ui.Column().Style(style.Gap(8)).Children(func() {
					for i, entry := range r.consoleLog {
						ui.Column().Key("rcmd:"+strconv.Itoa(i)).Style(style.Padding(10, 12), style.Gap(4), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
							ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
								ui.Text("> "+entry.cmd).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(600), style.Grow(1), style.MinWidth(0))
								ui.Text(locales.DbOverviewLatency(int(entry.dur.Milliseconds()))).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint))
							})
							if entry.err != "" {
								ui.Text(entry.err).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.Danger)).Selectable()
							} else {
								ui.Text(entry.out).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.MonoText)).Selectable()
							}
						})
					}
				})
			})
		})
	})
}

func (a *App) runRedisConsoleCommand() {
	s := &a.dbView
	r := &s.redis
	raw := strings.TrimSpace(r.consoleInput)
	if raw == "" || s.sessionID == 0 || a.RunRedisCommand == nil {
		return
	}
	args := splitSimpleArgs(raw)
	if len(args) == 0 {
		return
	}
	seq := s.seq
	r.consoleBusy = true
	r.consoleInput = ""
	a.NotifyDB()
	a.RunRedisCommand(s.sessionID, args, func(out string, dur time.Duration, err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.redis.consoleBusy = false
		entry := dbRedisLogEntry{cmd: raw, out: out, dur: dur}
		if err != nil {
			entry.err = err.Error()
		}
		a.dbView.redis.consoleLog = append([]dbRedisLogEntry{entry}, a.dbView.redis.consoleLog...)
		a.NotifyDB()
	})
}

func splitSimpleArgs(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func (a *App) saveRedisString(key, value string, ttl time.Duration) {
	s := &a.dbView
	if a.SetRedisString == nil || s.sessionID == 0 {
		return
	}
	seq := s.seq
	s.redis.saving = true
	a.NotifyDB()
	a.SetRedisString(s.sessionID, key, value, ttl, func(err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.redis.saving = false
		if err != nil {
			a.dbView.redis.inspectErr = err.Error()
			a.NotifyDB()
			return
		}
		a.inspectRedisKey(key)
	})
}

func (a *App) saveRedisHashField(key, field, value string) {
	s := &a.dbView
	if a.SetRedisHashField == nil || s.sessionID == 0 {
		return
	}
	seq := s.seq
	s.redis.saving = true
	a.NotifyDB()
	a.SetRedisHashField(s.sessionID, key, field, value, func(err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.redis.saving = false
		if err != nil {
			a.dbView.redis.inspectErr = err.Error()
			a.NotifyDB()
			return
		}
		a.inspectRedisKey(key)
	})
}

func (a *App) delRedisHashField(key, field string) {
	s := &a.dbView
	if a.DelRedisHashField == nil || s.sessionID == 0 {
		return
	}
	seq := s.seq
	s.redis.saving = true
	a.NotifyDB()
	a.DelRedisHashField(s.sessionID, key, field, func(err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.redis.saving = false
		if err != nil {
			a.dbView.redis.inspectErr = err.Error()
			a.NotifyDB()
			return
		}
		a.inspectRedisKey(key)
	})
}

func (a *App) updateRedisTTL(key string, ttl time.Duration) {
	s := &a.dbView
	if a.SetRedisTTL == nil || s.sessionID == 0 {
		return
	}
	seq := s.seq
	s.redis.saving = true
	a.NotifyDB()
	a.SetRedisTTL(s.sessionID, key, ttl, func(err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.redis.saving = false
		if err != nil {
			a.dbView.redis.inspectErr = err.Error()
			a.NotifyDB()
			return
		}
		a.inspectRedisKey(key)
	})
}

func (a *App) deleteRedisKey(key string) {
	s := &a.dbView
	if a.DelRedisKey == nil || s.sessionID == 0 {
		return
	}
	seq := s.seq
	s.redis.saving = true
	a.NotifyDB()
	a.DelRedisKey(s.sessionID, key, func(err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.redis.saving = false
		if err != nil {
			a.dbView.redis.inspectErr = err.Error()
			a.NotifyDB()
			return
		}
		a.dbView.redis.selectedKey = ""
		a.dbView.redis.inspectVal = nil
		a.scanRedisKeys(true)
	})
}

func (a *App) proposeRedisFlush() {
	s := &a.dbView
	if a.BuildRedisFlushPlan == nil {
		return
	}
	a.BuildRedisFlushPlan(s.sessionID, s.profile, func(plan ops.Plan, err error) {
		if err != nil {
			a.planErr = err.Error()
			a.Notify()
			return
		}
		a.Propose(plan)
	})
}

func formatShortTTL(d time.Duration) string {
	secs := int(d.Seconds())
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	if secs < 3600 {
		return fmt.Sprintf("%dm", secs/60)
	}
	return fmt.Sprintf("%dh", secs/3600)
}
