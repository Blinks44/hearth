package containerlog

import (
	"reflect"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/termbuf"
)

func TestParseLineANSI(t *testing.T) {
	at := time.Date(2026, 11, 19, 12, 41, 7, 112000000, time.UTC)

	t.Run("colored ERROR prefix is detected and stripped cleanly", func(t *testing.T) {
		got := ParseLine("2026-11-19T12:41:07.112Z \x1b[31mERROR\x1b[0m database offline", LevelNone)
		want := LogLine{
			At:    at,
			Text:  "database offline",
			Level: LevelError,
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("colored WARN with styled message preserves message spans", func(t *testing.T) {
		got := ParseLine("2026-11-19T12:41:07.112Z \x1b[33mWARN\x1b[0m listening on \x1b[36mhttp://localhost:3000\x1b[0m", LevelNone)
		want := LogLine{
			At:    at,
			Text:  "listening on http://localhost:3000",
			Level: LevelWarn,
			Spans: []termbuf.Span{
				{Text: "listening on "},
				{Text: "http://localhost:3000", Color: termbuf.ColorCyan},
			},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("colored bracketed warn preserves spans and detects warn", func(t *testing.T) {
		got := ParseLine("\x1b[1;33m[warn]\x1b[0m retrying", LevelNone)
		if got.Level != LevelWarn || got.Text != "[warn] retrying" || len(got.Spans) != 2 {
			t.Fatalf("got %+v", got)
		}
		if got.Spans[0].Color != termbuf.ColorYellow || !got.Spans[0].Bold {
			t.Fatalf("first span = %+v", got.Spans[0])
		}
	})

	t.Run("colored JSON log stays valid JSON in Text", func(t *testing.T) {
		got := ParseLine("\x1b[31m{\"level\":\"error\",\"msg\":\"boom\"}\x1b[0m", LevelNone)
		if got.Level != LevelError || got.Text != `{"level":"error","msg":"boom"}` {
			t.Fatalf("got %+v", got)
		}
	})
}
