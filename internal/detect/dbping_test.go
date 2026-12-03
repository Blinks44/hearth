package detect

import (
	"bufio"
	"context"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPingDatabaseProtocols(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		kind    string
		handler func(net.Conn)
		wantErr bool
	}{
		{
			name: "redis pong",
			kind: "Redis",
			handler: func(c net.Conn) {
				r := bufio.NewReader(c)
				for range 3 {
					_, _ = r.ReadString('\n')
				}
				_, _ = io.WriteString(c, "+PONG\r\n")
			},
		},
		{
			name: "redis noauth still reachable",
			kind: "Redis",
			handler: func(c net.Conn) {
				r := bufio.NewReader(c)
				for range 3 {
					_, _ = r.ReadString('\n')
				}
				_, _ = io.WriteString(c, "-NOAUTH Authentication required.\r\n")
			},
		},
		{
			name: "postgres ssl N",
			kind: "PostgreSQL",
			handler: func(c net.Conn) {
				var req [8]byte
				if _, err := io.ReadFull(c, req[:]); err == nil {
					_, _ = c.Write([]byte{'N'})
				}
			},
		},
		{
			name: "postgres bad byte",
			kind: "PostgreSQL",
			handler: func(c net.Conn) {
				var req [8]byte
				_, _ = io.ReadFull(c, req[:])
				_, _ = c.Write([]byte{'X'})
			},
			wantErr: true,
		},
		{
			name: "mysql handshake v10",
			kind: "MySQL",
			handler: func(c net.Conn) {
				_, _ = c.Write([]byte{0x10, 0x00, 0x00, 0x00, 0x0a, '8', '.', '4', 0x00})
			},
		},
		{
			name: "mongodb tcp connect",
			kind: "MongoDB",
			handler: func(c net.Conn) {
				time.Sleep(10 * time.Millisecond)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatalf("listen: %v", err)
			}
			defer func() { _ = ln.Close() }()

			go func() {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				defer func() { _ = conn.Close() }()
				tc.handler(conn)
			}()

			_, portStr, err := net.SplitHostPort(ln.Addr().String())
			if err != nil {
				t.Fatalf("split addr: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()

			lat, err := PingDatabase(ctx, tc.kind, "127.0.0.1", portStr)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil (latency=%v)", lat)
				}
				return
			}
			if err != nil {
				t.Fatalf("PingDatabase(%s): %v", tc.kind, err)
			}
			if lat < 0 {
				t.Fatalf("negative latency: %v", lat)
			}
		})
	}

	t.Run("unreachable port", func(t *testing.T) {
		t.Parallel()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		_, err = PingDatabase(ctx, "PostgreSQL", "127.0.0.1", strconv.Itoa(port))
		if err == nil || !strings.Contains(err.Error(), "connect") {
			t.Fatalf("expected connect error, got %v", err)
		}
	})
}
