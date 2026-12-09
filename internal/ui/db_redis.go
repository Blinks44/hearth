package ui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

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
	pattern := cmp.Or(strings.TrimSpace(s.redis.pattern), "*")
	a.ScanRedisKeys(s.sessionID, pattern, cursor, 100, func(keys []dbview.RedisKey, next uint64, err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.redis.loading = false
		if err != nil {
			a.dbView.redis.err = err.Error()
			return
		}
		if reset {
			a.dbView.redis.keys = keys
		} else {
			a.dbView.redis.keys = append(a.dbView.redis.keys, keys...)
		}
		a.dbView.redis.cursor = next
		a.dbView.redis.hasMore = next != 0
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
	a.InspectRedisKey(s.sessionID, key, func(val dbview.RedisValue, err error) {
		if a.dbView.seq != seq || a.dbView.redis.selectedKey != key {
			return
		}
		a.dbView.redis.inspectLoad = false
		if err != nil {
			a.dbView.redis.inspectErr = err.Error()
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

func (a *App) dbRedisKeysView(c *ui.Context) {
	s := &a.dbView
	r := &s.redis
	t := c.Theme()
	pal := Colors(t)

	ui.Row(c).Grow(1).MinHeight(0).Gap(14).AlignItems(ui.Stretch).Children(func() {
		// Left card: SCAN pattern + type filter + paginated key list
		leftW := float32(340)
		if narrow(c) {
			leftW = 260
		}
		ui.Column(c).Width(leftW).Shrink(0).MinHeight(0).Radius(12).Clip().
			Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			ui.Column(c).Shrink(0).Padding(12, 14).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					inp := ui.TextInput(c.Key("redis-pat"), &r.pattern).Font(FontMono).Placeholder(locales.DbRedisPatternPlaceholder()).Grow(1).MinWidth(0).Height(28)
					if inp.Submitted() {
						a.scanRedisKeys(true)
					}
					ui.PrimaryButton(c.Key("redis-scan"), locales.DbRedisScanBtn()).Height(28).Shrink(0).Disabled(r.loading).OnClick(func() {
						a.scanRedisKeys(true)
					})
				})
				ui.Row(c).Gap(4).Wrap().Children(func() {
					for _, tp := range []string{"", "string", "hash", "list", "set", "zset"} {
						cur := tp
						label := locales.DbTablesAll()
						if cur != "" {
							label = cur
						}
						active := r.typeFilter == cur
						b := ui.ButtonBase(c.Key("rt:"+cur)).Padding(2, 8).Radius(999).Label(label).OnClick(func() {
							r.typeFilter = cur
						})
						if active {
							b.Background(t.Text)
							b.Children(func() { ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(t.Background) })
						} else {
							b.Background(pal.Muted)
							b.Children(func() { ui.Text(c, label).FontSize(11).TextColor(pal.MonoText) })
						}
					}
				})
				ui.Text(c, locales.DbRedisNoteScan()).FontSize(10.5).TextColor(pal.TextFaint).Wrap()
			})

			if r.err != "" {
				ui.Column(c).Shrink(0).Padding(8, 14).Children(func() { warningRow(c, r.err) })
			}

			ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).Children(func() {
					shown := 0
					for _, k := range r.keys {
						if r.typeFilter != "" && k.Type != r.typeFilter {
							continue
						}
						shown++
						item := k
						selected := r.selectedKey == item.Key
						btn := ui.ButtonBase(c.Key("rk:"+item.Key)).Row().Gap(8).Padding(8, 12, 8, 14).AlignItems(ui.Center).
							BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).
							Label(item.Key).OnClick(func() { a.inspectRedisKey(item.Key) })
						if selected {
							btn.Background(pal.AccentSoft)
						} else if btn.Hovered() {
							btn.Background(pal.RowHover)
						}
						btn.Children(func() {
							pillBg, pillFg := pal.Muted, pal.MonoText
							if selected {
								pillBg, pillFg = t.Accent.Alpha(0.16), pal.AccentInk
							}
							ui.Row(c).Padding(1, 5).Radius(4).Background(pillBg).Shrink(0).Children(func() {
								ui.Text(c, cmp.Or(item.Type, "key")).Font(FontMono).FontSize(10).TextColor(pillFg).SingleLine()
							})
							keyColor := t.Text.Alpha(0.84)
							if selected || btn.Hovered() {
								keyColor = t.Text
							}
							ui.Text(c, item.Key).Font(FontMono).FontSize(12).FontWeight(500).TextColor(keyColor).Grow(1).MinWidth(0).SingleLine()
							if item.TTL > 0 {
								ui.Text(c, formatShortTTL(item.TTL)).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine().Shrink(0)
							}
						})
					}
					if shown == 0 && !r.loading {
						ui.Text(c, locales.DbRedisNoKeys()).FontSize(12).TextColor(pal.TextFaint).Padding(14, 14)
					}
					if r.hasMore {
						ui.Row(c).Padding(8, 6).Center().Children(func() {
							ui.Button(c.Key("redis-more"), locales.DbRedisLoadMore()).Height(28).Disabled(r.loading).OnClick(func() {
								a.scanRedisKeys(false)
							})
						})
					}
				})
			})

			// Footer with FlushDB action
			ui.Row(c).Shrink(0).Padding(8, 14).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Justify(ui.End).Children(func() {
				ui.Button(c.Key("redis-flush"), locales.DbRedisFlushDB()).Height(26).Disabled(s.readOnly).OnClick(func() {
					a.proposeRedisFlush()
				})
			})
		})

		// Right card: Key inspector
		ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Radius(12).Clip().
			Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			if r.selectedKey == "" {
				ui.Column(c).Grow(1).Center().Gap(8).Padding(24).Children(func() {
					ui.Icon(c, Icon("key-round")).Size(26, 26).TextColor(pal.TextFaint)
					ui.Text(c, locales.DbRedisSelectKey()).FontSize(13).TextColor(t.TextMuted)
				})
				return
			}
			if r.inspectErr != "" {
				ui.Column(c).Padding(16, 20).Children(func() { warningRow(c, r.inspectErr) })
				return
			}
			if r.inspectVal == nil {
				ui.Column(c).Padding(16, 20).Children(func() { tableSkeleton(c, r.selectedKey) })
				return
			}
			val := *r.inspectVal

			// Header
			ui.Row(c).Shrink(0).Padding(12, 20).Gap(10).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				chip(c, t.Accent, pal.AccentSoft, pal.AccentInk, val.Type)
				ui.Text(c, val.Key).Font(FontMono).FontSize(13.5).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
				ttlText := locales.DbRedisTTLNoExpiry()
				if val.TTL > 0 {
					ttlText = "TTL " + formatShortTTL(val.TTL)
				}
				chip(c, pal.TextFaint, pal.Muted, pal.MonoText, ttlText)
				ui.Row(c).Gap(iconActionGap).AlignItems(ui.Center).Shrink(0).Children(func() {
					kubeIconAction(c.Key("rk-copy"), "copy", locales.DbCtxCopyValue()).OnClick(func() {
						c.WriteClipboard(val.Key)
						c.Toast(locales.DbCopiedToast())
					})
					if !s.readOnly {
						kubeDangerIconAction(c.Key("rk-del"), "trash-2", locales.DbRedisDeleteKey()).OnClick(func() {
							a.deleteRedisKey(val.Key)
						})
					}
				})
			})

			// TTL bar
			if !s.readOnly {
				ui.Row(c).Shrink(0).Padding(8, 20).Gap(8).AlignItems(ui.Center).Background(t.Background).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
					ui.TextInput(c.Key("rk-ttl-in"), &r.editTTL).Font(FontMono).Placeholder(locales.DbRedisTTLSet()).Width(140).Height(26)
					ui.Button(c.Key("rk-ttl-set"), locales.DbFilterApply()).Height(26).Disabled(r.saving).OnClick(func() {
						if secs, err := strconv.Atoi(strings.TrimSpace(r.editTTL)); err == nil && secs > 0 {
							a.updateRedisTTL(val.Key, time.Duration(secs)*time.Second)
						}
					})
					if val.TTL > 0 {
						ui.Button(c.Key("rk-persist"), locales.DbRedisPersist()).Height(26).Disabled(r.saving).OnClick(func() {
							a.updateRedisTTL(val.Key, -1)
						})
					}
				})
			}

			// Value editor / viewer by Redis type
			ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).Padding(16, 20).Gap(12).Children(func() {
					switch val.Type {
					case "string":
						ui.TextArea(c.Key("rk-str"), &r.editStr).Font(FontMono).Height(280).Disabled(s.readOnly)
						if !s.readOnly {
							ui.Row(c).Justify(ui.End).Children(func() {
								ui.PrimaryButton(c.Key("rk-save-str"), locales.DbRedisSaveValue()).Height(30).Disabled(r.saving).OnClick(func() {
									a.saveRedisString(val.Key, r.editStr, val.TTL)
								})
							})
						}
					case "hash":
						for i, kv := range val.HashVal {
							field := kv.Field
							ui.Row(c.Key("rh:" + strconv.Itoa(i))).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Text(c, field).Font(FontMono).FontSize(12).FontWeight(500).Width(160).Shrink(0).SingleLine()
								curVal := r.hashEdits[field]
								inp := ui.TextInput(c.Key("v"), &curVal).Font(FontMono).Grow(1).MinWidth(0).Height(28).Disabled(s.readOnly)
								if inp.Changed() {
									r.hashEdits[field] = curVal
								}
								if !s.readOnly {
									ui.Button(c.Key("sv"), locales.DbConnSaveOnly()).Height(28).OnClick(func() {
										a.saveRedisHashField(val.Key, field, r.hashEdits[field])
									})
									kubeDangerIconAction(c.Key("rm"), "trash-2", locales.DbRedisDeleteKey()).OnClick(func() {
										a.delRedisHashField(val.Key, field)
									})
								}
							})
						}
						if !s.readOnly {
							ui.Row(c).Gap(8).Padding(8, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
								ui.TextInput(c.Key("rh-nk"), &r.newHashKey).Font(FontMono).Placeholder("field").Width(160).Height(28)
								ui.TextInput(c.Key("rh-nv"), &r.newHashVal).Font(FontMono).Placeholder("value").Grow(1).MinWidth(0).Height(28)
								ui.Button(c.Key("rh-add"), locales.DbRedisAddField()).Height(28).OnClick(func() {
									if strings.TrimSpace(r.newHashKey) != "" {
										a.saveRedisHashField(val.Key, strings.TrimSpace(r.newHashKey), r.newHashVal)
										r.newHashKey = ""
										r.newHashVal = ""
									}
								})
							})
						}
					case "list":
						for i, item := range val.ListVal {
							ui.Row(c.Key("rl:"+strconv.Itoa(i))).Gap(10).Padding(6, 10).Radius(6).Background(pal.Subtle).Children(func() {
								ui.Text(c, strconv.Itoa(i)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Width(36).Shrink(0)
								ui.Text(c, item).Font(FontMono).FontSize(12).Grow(1).MinWidth(0).Wrap().Selectable()
							})
						}
					case "set":
						for i, item := range val.SetVal {
							ui.Row(c.Key("rs:"+strconv.Itoa(i))).Gap(10).Padding(6, 10).Radius(6).Background(pal.Subtle).Children(func() {
								ui.Text(c, strconv.Itoa(i)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Width(36).Shrink(0)
								ui.Text(c, item).Font(FontMono).FontSize(12).Grow(1).MinWidth(0).Wrap().Selectable()
							})
						}
					case "zset":
						for i, z := range val.ZSetVal {
							ui.Row(c.Key("rz:"+strconv.Itoa(i))).Gap(10).Padding(6, 10).Radius(6).Background(pal.Subtle).Children(func() {
								ui.Text(c, fmt.Sprintf("%.4g", z.Score)).Font(FontMono).FontSize(11.5).TextColor(pal.AccentInk).Width(80).Shrink(0)
								ui.Text(c, z.Member).Font(FontMono).FontSize(12).Grow(1).MinWidth(0).Wrap().Selectable()
							})
						}
					default:
						ui.Text(c, cmp.Or(val.StringVal, val.RawJSON)).Font(FontMono).FontSize(12).Wrap().Selectable()
					}
				})
			})
		})
	})
}

func (a *App) dbRedisConsoleView(c *ui.Context) {
	s := &a.dbView
	r := &s.redis
	t := c.Theme()
	pal := Colors(t)

	ui.Column(c).Grow(1).MinHeight(0).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Padding(14, 16).Gap(12).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			inp := ui.TextInput(c.Key("redis-cmd"), &r.consoleInput).Font(FontMono).Placeholder(locales.DbRedisConsolePlaceholder()).Grow(1).MinWidth(0).Height(32)
			if inp.Submitted() {
				a.runRedisConsoleCommand()
			}
			ui.PrimaryButton(c.Key("redis-cmd-run"), locales.DbRedisConsoleRun()).Height(32).Disabled(r.consoleBusy).OnClick(func() {
				a.runRedisConsoleCommand()
			})
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(8).Children(func() {
				for i, entry := range r.consoleLog {
					ui.Column(c.Key("rcmd:"+strconv.Itoa(i))).Padding(10, 12).Gap(4).Radius(8).
						Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "> "+entry.cmd).Font(FontMono).FontSize(12).FontWeight(600).Grow(1).MinWidth(0)
							ui.Text(c, locales.DbOverviewLatency(int(entry.dur.Milliseconds()))).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint)
						})
						if entry.err != "" {
							ui.Text(c, entry.err).Font(FontMono).FontSize(11.5).TextColor(t.Danger).Wrap().Selectable()
						} else {
							ui.Text(c, entry.out).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText).Wrap().Selectable()
						}
					})
				}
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
	a.SetRedisString(s.sessionID, key, value, ttl, func(err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.redis.saving = false
		if err != nil {
			a.dbView.redis.inspectErr = err.Error()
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
	a.SetRedisHashField(s.sessionID, key, field, value, func(err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.redis.saving = false
		if err != nil {
			a.dbView.redis.inspectErr = err.Error()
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
	a.DelRedisHashField(s.sessionID, key, field, func(err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.redis.saving = false
		if err != nil {
			a.dbView.redis.inspectErr = err.Error()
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
	a.SetRedisTTL(s.sessionID, key, ttl, func(err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.redis.saving = false
		if err != nil {
			a.dbView.redis.inspectErr = err.Error()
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
	a.DelRedisKey(s.sessionID, key, func(err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.redis.saving = false
		if err != nil {
			a.dbView.redis.inspectErr = err.Error()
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
