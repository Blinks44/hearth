package termbuf

import (
	"reflect"
	"testing"
)

func TestBufferRichStylesAndOSC8(t *testing.T) {
	b := New(100)
	defer b.Close()

	// Bold + italic + underline + red fg + yellow bg, reverse video, and OSC 8 link.
	b.Write([]byte("\x1b[1;3;4;31;43mERR\x1b[0m \x1b[7mREV\x1b[0m \x1b]8;;https://example.com/docs\x1b\\docs\x1b]8;;\x1b\\\r\n"))
	lines := b.Lines()
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %+v", len(lines), lines)
	}
	if got := lines[0].Plain(); got != "ERR REV docs" {
		t.Fatalf("plain = %q, want %q", got, "ERR REV docs")
	}

	var errSpan, revSpan, linkSpan *Span
	for i := range lines[0].Spans {
		sp := &lines[0].Spans[i]
		switch sp.Text {
		case "ERR":
			errSpan = sp
		case "REV":
			revSpan = sp
		case "docs":
			linkSpan = sp
		}
	}
	if errSpan == nil || !errSpan.Bold || !errSpan.Italic || !errSpan.Underline || errSpan.Color != ColorRed || errSpan.BgColor != ColorYellow {
		t.Fatalf("errSpan = %+v", errSpan)
	}
	if revSpan == nil || !revSpan.Reverse {
		t.Fatalf("revSpan = %+v", revSpan)
	}
	if linkSpan == nil || linkSpan.Link != "https://example.com/docs" {
		t.Fatalf("linkSpan = %+v", linkSpan)
	}
}

func TestBufferRejectsUnsafeOSC8(t *testing.T) {
	b := New(100)
	defer b.Close()

	b.Write([]byte("\x1b]8;;javascript:alert(1)\x1b\\bad\x1b]8;;\x1b\\ \x1b]8;;file:///etc/passwd\x1b\\local\x1b]8;;\x1b\\\r\n"))
	lines := b.Lines()
	if len(lines) != 1 {
		t.Fatalf("got %d lines", len(lines))
	}
	for _, sp := range lines[0].Spans {
		if sp.Link != "" {
			t.Fatalf("unexpected unsafe link preserved: %+v", sp)
		}
	}
}

func TestParseANSI(t *testing.T) {
	t.Run("plain fast path", func(t *testing.T) {
		plain, spans := ParseANSI("hello world")
		if plain != "hello world" || spans != nil {
			t.Fatalf("got (%q, %+v)", plain, spans)
		}
	})

	t.Run("reset only yields nil spans", func(t *testing.T) {
		plain, spans := ParseANSI("\x1b[0mhello\x1b[0m")
		if plain != "hello" || spans != nil {
			t.Fatalf("got (%q, %+v)", plain, spans)
		}
	})

	t.Run("colors and osc8 link", func(t *testing.T) {
		raw := "\x1b[32mREADY\x1b[0m at \x1b]8;;http://localhost:3000\x1b\\\x1b[4;36mlocalhost:3000\x1b[0m\x1b]8;;\x1b\\"
		plain, spans := ParseANSI(raw)
		if plain != "READY at localhost:3000" {
			t.Fatalf("plain = %q", plain)
		}
		want := []Span{
			{Text: "READY", Color: ColorGreen},
			{Text: " at "},
			{Text: "localhost:3000", Color: ColorCyan, Underline: true, Link: "http://localhost:3000"},
		}
		if !reflect.DeepEqual(spans, want) {
			t.Fatalf("spans = %+v, want %+v", spans, want)
		}
	})

	t.Run("trim prefix", func(t *testing.T) {
		_, spans := ParseANSI("\x1b[31mERROR\x1b[0m \x1b[33mslow\x1b[0m query")
		got := TrimSpansPrefix(spans, len("ERROR "))
		want := []Span{
			{Text: "slow", Color: ColorYellow},
			{Text: " query"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("trimmed = %+v, want %+v", got, want)
		}

		// When only unstyled text remains after trim, returns nil.
		_, spans2 := ParseANSI("\x1b[31mERROR\x1b[0m plain failure")
		if got2 := TrimSpansPrefix(spans2, len("ERROR ")); got2 != nil {
			t.Fatalf("expected nil spans when remaining text is unstyled, got %+v", got2)
		}
	})
}
