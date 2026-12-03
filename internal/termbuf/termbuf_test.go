package termbuf

import (
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTermBuffer(t *testing.T) {
	t.Parallel()
	t.Run("parses SGR colors, OSC titles, carriage return and backspace", func(t *testing.T) {
		t.Parallel()
		buf := New(100)
		defer buf.Close()
		buf.Write([]byte("\x1b]0;root@api:/app\x07\x1b[1;32mroot@api\x1b[0m:/app$ ls\r\n"))
		buf.Write([]byte("foo\b\bbar\r\n"))
		buf.Write([]byte("progress 10%\rprogress 100%\x1b[K\r\n"))
		buf.Write([]byte("\x1b[31mERR\x1b[0m ok"))

		lines := buf.Lines()
		if len(lines) != 4 {
			t.Fatalf("len(lines) = %d, want 4 (%q)", len(lines), buf.PlainText())
		}
		if lines[0].Plain() != "root@api:/app$ ls" {
			t.Errorf("line 0 = %q, want %q", lines[0].Plain(), "root@api:/app$ ls")
		}
		if len(lines[0].Spans) < 2 || lines[0].Spans[0].Color != ColorGreen || !lines[0].Spans[0].Bold {
			t.Errorf("line 0 spans = %+v, want bold green prefix", lines[0].Spans)
		}
		if lines[1].Plain() != "fbar" {
			t.Errorf("line 1 = %q, want %q", lines[1].Plain(), "fbar")
		}
		if lines[2].Plain() != "progress 100%" {
			t.Errorf("line 2 = %q, want %q", lines[2].Plain(), "progress 100%")
		}
		if lines[3].Plain() != "ERR ok" || lines[3].Spans[0].Color != ColorRed {
			t.Errorf("line 3 = %+v, want red ERR + default ok", lines[3].Spans)
		}
	})

	t.Run("caps scrollback and handles clear screen", func(t *testing.T) {
		t.Parallel()
		buf := New(3)
		defer buf.Close()
		buf.Write([]byte("l1\nl2\nl3\nl4\nl5\n"))
		lines := buf.Lines()
		if len(lines) != 3 || lines[0].Plain() != "l3" || lines[2].Plain() != "l5" {
			t.Fatalf("capped lines = %q, want l3..l5", buf.PlainText())
		}
		buf.Write([]byte("\x1b[2J\x1b[3J\x1b[Hfresh"))
		lines = buf.Lines()
		if len(lines) != 1 || lines[0].Plain() != "fresh" {
			t.Fatalf("after clear = %q, want fresh", buf.PlainText())
		}
		buf.Clear()
		if len(buf.Lines()) != 0 {
			t.Fatalf("after Clear() = %q, want empty", buf.PlainText())
		}
	})

	t.Run("supports 24-bit truecolor SGR", func(t *testing.T) {
		t.Parallel()
		buf := New(10)
		defer buf.Close()
		buf.Write([]byte("\x1b[38;2;255;128;64mhi\x1b[0m"))
		lines := buf.Lines()
		if len(lines) != 1 || len(lines[0].Spans) != 1 {
			t.Fatalf("lines = %+v, want 1 span", lines)
		}
		sp := lines[0].Spans[0]
		if !sp.HasRGB || sp.RGB != [3]uint8{255, 128, 64} || sp.Text != "hi" {
			t.Fatalf("span = %+v, want RGB(255,128,64) 'hi'", sp)
		}
	})

	t.Run("VT query sequences (DSR/CPR, DA1, OSC) never block Write", func(t *testing.T) {
		t.Parallel()
		buf := New(20)
		defer buf.Close()

		var mu sync.Mutex
		var replies strings.Builder
		gotReply := make(chan struct{}, 8)
		buf.SetReplyHandler(func(p []byte) {
			mu.Lock()
			replies.Write(p)
			mu.Unlock()
			select {
			case gotReply <- struct{}{}:
			default:
			}
		})

		done := make(chan struct{})
		go func() {
			defer close(done)
			// BusyBox ash / bash send CPR (\x1b[6n) right after printing the prompt.
			buf.Write([]byte("/ # \x1b[6n\x1b[c\x1b]10;?\x07"))
		}()

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("TermBuffer.Write deadlocked on VT query sequences")
		}

		select {
		case <-gotReply:
		case <-time.After(time.Second):
			t.Fatal("expected VT query reply from TermBuffer")
		}

		mu.Lock()
		got := replies.String()
		mu.Unlock()
		if !strings.Contains(got, "\x1b[1;5R") {
			t.Errorf("replies = %q, want CPR response \\x1b[1;5R", got)
		}
		if buf.PlainText() != "/ #" {
			t.Errorf("PlainText = %q, want %q", buf.PlainText(), "/ #")
		}
	})

	t.Run("tracks dimensions and cursor position", func(t *testing.T) {
		t.Parallel()
		buf := New(50)
		defer buf.Close()
		buf.Resize(90, 20)
		if cols, rows := buf.Size(); cols != 90 || rows != 20 {
			t.Fatalf("Size() = (%d, %d), want (90, 20)", cols, rows)
		}
		buf.Write([]byte("/ # "))
		col, line := buf.Cursor()
		if col != 4 || line != 0 {
			t.Fatalf("Cursor() after prompt = (%d, %d), want (4, 0)", col, line)
		}
		buf.Write([]byte("ls\r\n"))
		col, line = buf.Cursor()
		if col != 0 || line != 1 {
			t.Fatalf("Cursor() after newline = (%d, %d), want (0, 1)", col, line)
		}
		if lines := buf.Lines(); len(lines) != 1 || lines[0].Plain() != "/ # ls" {
			t.Fatalf("Lines() = %+v, want single non-empty row '/ # ls'", lines)
		}
	})
}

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
