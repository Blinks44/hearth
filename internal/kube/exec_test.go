package kube

import (
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestExecURL(t *testing.T) {
	t.Parallel()
	base, err := url.Parse("https://api.example.com:6443/k8s")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name      string
		spec      ExecSpec
		wantPath  string
		wantCmd   []string
		wantCtr   string
		wantError bool
	}{
		{
			name:     "default shell",
			spec:     ExecSpec{Namespace: "prod", Pod: "api-1", Container: "app"},
			wantPath: "/k8s/api/v1/namespaces/prod/pods/api-1/exec",
			wantCmd:  []string{"sh"},
			wantCtr:  "app",
		},
		{
			name:     "custom shell bash",
			spec:     ExecSpec{Namespace: "default", Pod: "web-0", Container: "web", Shell: "bash"},
			wantPath: "/k8s/api/v1/namespaces/default/pods/web-0/exec",
			wantCmd:  []string{"bash"},
			wantCtr:  "web",
		},
		{
			name:     "explicit command overrides shell",
			spec:     ExecSpec{Namespace: "default", Pod: "web-0", Container: "web", Shell: "zsh", Command: []string{"/bin/sh", "-l"}},
			wantPath: "/k8s/api/v1/namespaces/default/pods/web-0/exec",
			wantCmd:  []string{"/bin/sh", "-l"},
			wantCtr:  "web",
		},
		{
			name:      "missing pod fails",
			spec:      ExecSpec{Namespace: "default"},
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ExecURL(base, tt.spec)
			if tt.wantError {
				if err == nil {
					t.Fatalf("ExecURL() expected error, got %v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ExecURL() error = %v", err)
			}
			if got.Path != tt.wantPath {
				t.Errorf("Path = %q, want %q", got.Path, tt.wantPath)
			}
			q := got.Query()
			if !slices.Equal(q["command"], tt.wantCmd) {
				t.Errorf("command = %v, want %v", q["command"], tt.wantCmd)
			}
			if q.Get("container") != tt.wantCtr {
				t.Errorf("container = %q, want %q", q.Get("container"), tt.wantCtr)
			}
			if q.Get("tty") != "true" || q.Get("stdin") != "true" || q.Get("stdout") != "true" {
				t.Errorf("unexpected stream flags: %v", q)
			}
		})
	}
}

func TestTermBuffer(t *testing.T) {
	t.Parallel()
	t.Run("parses SGR colors, OSC titles, carriage return and backspace", func(t *testing.T) {
		t.Parallel()
		buf := NewTermBuffer(100)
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
		if len(lines[0].Spans) < 2 || lines[0].Spans[0].Color != TermColorGreen || !lines[0].Spans[0].Bold {
			t.Errorf("line 0 spans = %+v, want bold green prefix", lines[0].Spans)
		}
		if lines[1].Plain() != "fbar" {
			t.Errorf("line 1 = %q, want %q", lines[1].Plain(), "fbar")
		}
		if lines[2].Plain() != "progress 100%" {
			t.Errorf("line 2 = %q, want %q", lines[2].Plain(), "progress 100%")
		}
		if lines[3].Plain() != "ERR ok" || lines[3].Spans[0].Color != TermColorRed {
			t.Errorf("line 3 = %+v, want red ERR + default ok", lines[3].Spans)
		}
	})

	t.Run("caps scrollback and handles clear screen", func(t *testing.T) {
		t.Parallel()
		buf := NewTermBuffer(3)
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
		buf := NewTermBuffer(10)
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
		buf := NewTermBuffer(20)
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
		buf := NewTermBuffer(50)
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
