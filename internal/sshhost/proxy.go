package sshhost

import (
	"context"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/shlex"
)

// parseJumpSpec parses a single ProxyJump hop of the form [user@]host[:port].
func parseJumpSpec(hop string) (user, host string, port int) {
	hop = strings.TrimSpace(hop)
	if hop == "" {
		return "", "", 0
	}
	if at := strings.LastIndexByte(hop, '@'); at >= 0 {
		user = strings.TrimSpace(hop[:at])
		hop = strings.TrimSpace(hop[at+1:])
	}
	if strings.HasPrefix(hop, "[") {
		if h, p, err := net.SplitHostPort(hop); err == nil {
			host = h
			if n, err := strconv.Atoi(p); err == nil && n > 0 && n <= 65535 {
				port = n
			}
			return user, host, port
		}
		return user, strings.Trim(hop, "[]"), 0
	}
	if strings.Count(hop, ":") == 1 {
		if h, p, err := net.SplitHostPort(hop); err == nil {
			host = h
			if n, err := strconv.Atoi(p); err == nil && n > 0 && n <= 65535 {
				port = n
			}
			return user, host, port
		}
	}
	return user, hop, 0
}

// expandProxyCommand substitutes standard OpenSSH %h, %p, %r, %n, and %% tokens
// and splits the command into explicit argv via shlex (no shell invocation).
func expandProxyCommand(tpl, alias, host string, port int, user string) ([]string, error) {
	if port <= 0 {
		port = 22
	}
	if alias == "" {
		alias = host
	}
	var b strings.Builder
	b.Grow(len(tpl) + 32)
	for i := 0; i < len(tpl); i++ {
		if tpl[i] == '%' && i+1 < len(tpl) {
			i++
			switch tpl[i] {
			case '%':
				b.WriteByte('%')
			case 'h':
				b.WriteString(host)
			case 'n':
				b.WriteString(alias)
			case 'p':
				b.WriteString(strconv.Itoa(port))
			case 'r':
				b.WriteString(user)
			default:
				b.WriteByte('%')
				b.WriteByte(tpl[i])
			}
			continue
		}
		b.WriteByte(tpl[i])
	}
	argv, err := shlex.Split(strings.TrimSpace(b.String()))
	if err != nil {
		return nil, fmt.Errorf("parse ProxyCommand: %w", err)
	}
	if len(argv) == 0 {
		return nil, fmt.Errorf("empty ProxyCommand")
	}
	return argv, nil
}

// dialProxyCommand starts an explicit ProxyCommand subprocess and exposes its
// stdin/stdout pipes as a net.Conn suitable for ssh.NewClientConn.
func dialProxyCommand(ctx context.Context, tpl, alias, host string, port int, user string) (net.Conn, error) {
	argv, err := expandProxyCommand(tpl, alias, host, port, user)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("ProxyCommand stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("ProxyCommand stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("start ProxyCommand %q: %w", argv[0], err)
	}
	return &pipeConn{
		cmd:    cmd,
		stdin:  stdin,
		stdout: stdout,
		addr:   pipeAddr(argv[0] + " -> " + net.JoinHostPort(host, strconv.Itoa(port))),
	}, nil
}

type pipeAddr string

func (a pipeAddr) Network() string { return "pipe" }
func (a pipeAddr) String() string  { return string(a) }

type pipeConn struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	addr   pipeAddr

	closeOnce sync.Once
}

func (p *pipeConn) Read(b []byte) (int, error)  { return p.stdout.Read(b) }
func (p *pipeConn) Write(b []byte) (int, error) { return p.stdin.Write(b) }

func (p *pipeConn) Close() error {
	var err error
	p.closeOnce.Do(func() {
		_ = p.stdin.Close()
		_ = p.stdout.Close()
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
			_ = p.cmd.Wait()
		}
	})
	return err
}

func (p *pipeConn) LocalAddr() net.Addr                { return pipeAddr("local") }
func (p *pipeConn) RemoteAddr() net.Addr               { return p.addr }
func (p *pipeConn) SetDeadline(t time.Time) error      { return nil }
func (p *pipeConn) SetReadDeadline(t time.Time) error  { return nil }
func (p *pipeConn) SetWriteDeadline(t time.Time) error { return nil }
