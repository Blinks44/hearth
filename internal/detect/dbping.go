package detect

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

const dbPingDefaultTimeout = 2 * time.Second

// PingDatabase performs a lightweight, strictly on-demand reachability check
// against a local database server on host:port and returns the observed round-trip
// latency. It never authenticates, sends credentials, or queries user data.
// Discovery must never call PingDatabase automatically.
func PingDatabase(ctx context.Context, kind, host, port string) (time.Duration, error) {
	port = strings.TrimSpace(port)
	if port == "" {
		return 0, errors.New("database port is empty")
	}
	host = strings.TrimSpace(host)
	if host == "" {
		host = "127.0.0.1"
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, dbPingDefaultTimeout)
		defer cancel()
	}

	addr := net.JoinHostPort(host, port)
	start := time.Now()
	dialer := net.Dialer{Timeout: dbPingDefaultTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return 0, fmt.Errorf("connect %s: %w", addr, err)
	}
	defer conn.Close() //nolint:errcheck // best-effort close of probe socket

	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(dbPingDefaultTimeout))
	}

	switch kind {
	case "Redis":
		if _, err := io.WriteString(conn, "*1\r\n$4\r\nPING\r\n"); err != nil {
			return 0, fmt.Errorf("redis ping write: %w", err)
		}
		line, err := bufio.NewReaderSize(conn, 256).ReadString('\n')
		if err != nil {
			return 0, fmt.Errorf("redis ping read: %w", err)
		}
		// +PONG means open Redis; -NOAUTH/-ERR means Redis responded and requires auth.
		if !strings.HasPrefix(line, "+PONG") && !strings.HasPrefix(line, "-NOAUTH") && !strings.HasPrefix(line, "-ERR") {
			return 0, fmt.Errorf("unexpected redis response: %q", strings.TrimSpace(line))
		}
	case "PostgreSQL":
		// Standard PostgreSQL SSLRequest message (length 8, code 80877103).
		// Server replies with a single byte: 'S' (SSL supported) or 'N' (no SSL).
		sslReq := []byte{0x00, 0x00, 0x00, 0x08, 0x04, 0xd2, 0x16, 0x2f}
		if _, err := conn.Write(sslReq); err != nil {
			return 0, fmt.Errorf("postgres ssl request write: %w", err)
		}
		var reply [1]byte
		if _, err := io.ReadFull(conn, reply[:]); err != nil {
			return 0, fmt.Errorf("postgres ssl request read: %w", err)
		}
		if reply[0] != 'S' && reply[0] != 'N' {
			return 0, fmt.Errorf("unexpected postgres response byte 0x%02x", reply[0])
		}
	case "MySQL", "MariaDB":
		// Server sends an Initial Handshake Packet immediately on connect:
		// 3-byte payload length, 1-byte sequence (0), 1-byte protocol version (0x0a) or error (0xff).
		var hdr [5]byte
		if _, err := io.ReadFull(conn, hdr[:]); err != nil {
			return 0, fmt.Errorf("mysql greeting read: %w", err)
		}
		if hdr[4] != 0x0a && hdr[4] != 0xff {
			return 0, fmt.Errorf("unexpected mysql protocol byte 0x%02x", hdr[4])
		}
	default:
		// MongoDB, SQL Server, and other engines: TCP connect proves port reachability
		// without issuing any authentication or wire queries.
	}

	return time.Since(start), nil
}
