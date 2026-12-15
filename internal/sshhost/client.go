package sshhost

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Blinks44/hearth/internal/termbuf"
)

const (
	defaultExecMaxBytes = 512 * 1024 // 512 KiB
	maxCommandLog       = 200
)

// Client wraps a single multiplexed *ssh.Client (plus any ProxyJump parent
// clients and optional ssh-agent socket) and records a transparent command log.
type Client struct {
	client      *ssh.Client
	jumps       []*Client
	agentConn   net.Conn
	remoteAddr  string
	fingerprint string
	proxyInfo   string

	mu        sync.Mutex
	closed    bool
	cmdLog    []CommandRecord
	secretStr []string // redacted if ever present in errors
}

// Dial opens a multiplexed SSH connection honoring ~/.ssh/config, strict
// known_hosts verification, ssh-agent, key files (+ passphrase), password /
// keyboard-interactive auth, ProxyJump, and ProxyCommand.
func Dial(ctx context.Context, opts ConnectOptions) (*Client, error) {
	return dialWithDepth(ctx, opts, 0)
}

func dialWithDepth(ctx context.Context, opts ConnectOptions, depth int) (*Client, error) {
	if depth > 4 {
		return nil, fmt.Errorf("SSH ProxyJump chain too deep (max 4 hops)")
	}
	resolved := ResolveConnectOptions(opts)
	if resolved.Host == "" {
		return nil, fmt.Errorf("SSH host is required")
	}

	var verifiedFP string
	hostKeyCB := resolved.HostKeyCallback
	if hostKeyCB == nil {
		hostKeyCB = StrictHostKeyCallback(resolved.KnownHostsPath, func(fp string) {
			verifiedFP = fp
		})
	} else {
		inner := hostKeyCB
		hostKeyCB = func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			if err := inner(hostname, remote, key); err != nil {
				return err
			}
			verifiedFP = ssh.FingerprintSHA256(key)
			return nil
		}
	}

	authMethods, agentConn, authErr := buildAuthMethods(resolved)
	if len(authMethods) == 0 {
		if agentConn != nil {
			_ = agentConn.Close()
		}
		if authErr != nil {
			return nil, authErr
		}
		return nil, fmt.Errorf("no SSH authentication method available (configure a key, ssh-agent, or password)")
	}

	sshCfg := &ssh.ClientConfig{
		User:            resolved.User,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCB,
		Timeout:         resolved.Timeout,
	}

	addr := net.JoinHostPort(resolved.Host, strconv.Itoa(resolved.Port))
	var (
		rawConn   net.Conn
		jumps     []*Client
		proxyInfo string
		err       error
	)

	switch {
	case resolved.ProxyJump != "" && !strings.EqualFold(resolved.ProxyJump, "none"):
		rawConn, jumps, err = dialViaProxyJump(ctx, resolved, addr, depth)
		proxyInfo = "ProxyJump: " + resolved.ProxyJump
	case resolved.ProxyCommand != "" && !strings.EqualFold(resolved.ProxyCommand, "none"):
		rawConn, err = dialProxyCommand(ctx, resolved.ProxyCommand, resolved.SSHAlias, resolved.Host, resolved.Port, resolved.User)
		proxyInfo = "ProxyCommand"
	default:
		dialer := net.Dialer{Timeout: resolved.Timeout}
		rawConn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		closeClients(jumps)
		if agentConn != nil {
			_ = agentConn.Close()
		}
		return nil, redactSecrets(fmt.Errorf("dial SSH %s: %w", addr, err), resolved.Password, resolved.Passphrase)
	}

	// Ensure handshake respects ctx cancellation.
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = rawConn.Close()
		case <-done:
		}
	}()

	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, sshCfg)
	close(done)
	if err != nil {
		_ = rawConn.Close()
		closeClients(jumps)
		if agentConn != nil {
			_ = agentConn.Close()
		}
		// Preserve typed host key errors unwrapped for UI handling.
		if _, ok := errors.AsType[*UnknownHostKeyError](err); ok {
			return nil, err
		}
		if _, ok := errors.AsType[*HostKeyMismatchError](err); ok {
			return nil, err
		}
		return nil, redactSecrets(fmt.Errorf("SSH handshake with %s: %w", addr, err), resolved.Password, resolved.Passphrase)
	}

	cl := &Client{
		client:      ssh.NewClient(c, chans, reqs),
		jumps:       jumps,
		agentConn:   agentConn,
		remoteAddr:  addr,
		fingerprint: verifiedFP,
		proxyInfo:   proxyInfo,
	}
	if resolved.Password != "" {
		cl.secretStr = append(cl.secretStr, resolved.Password)
	}
	if resolved.Passphrase != "" {
		cl.secretStr = append(cl.secretStr, resolved.Passphrase)
	}
	return cl, nil
}

func dialViaProxyJump(ctx context.Context, target ConnectOptions, targetAddr string, depth int) (net.Conn, []*Client, error) {
	hops := strings.Split(target.ProxyJump, ",")
	var chain []*Client
	for _, rawHop := range hops {
		hop := strings.TrimSpace(rawHop)
		if hop == "" {
			continue
		}
		user, host, port := parseJumpSpec(hop)
		if host == "" {
			continue
		}
		hopOpts := ConnectOptions{
			SSHAlias:        host,
			Host:            host,
			Port:            port,
			User:            user,
			KeyPath:         target.KeyPath,
			Passphrase:      target.Passphrase,
			ConfigPath:      target.ConfigPath,
			KnownHostsPath:  target.KnownHostsPath,
			HostKeyCallback: target.HostKeyCallback,
			DisableAgent:    target.DisableAgent,
			Timeout:         target.Timeout,
		}
		var hopClient *Client
		var err error
		if len(chain) == 0 {
			hopClient, err = dialWithDepth(ctx, hopOpts, depth+1)
		} else {
			prev := chain[len(chain)-1]
			hopClient, err = dialOverParent(ctx, prev, hopOpts)
		}
		if err != nil {
			closeClients(chain)
			return nil, nil, fmt.Errorf("jump host %s: %w", hop, err)
		}
		chain = append(chain, hopClient)
	}
	if len(chain) == 0 {
		dialer := net.Dialer{Timeout: target.Timeout}
		conn, err := dialer.DialContext(ctx, "tcp", targetAddr)
		return conn, nil, err
	}
	last := chain[len(chain)-1]
	conn, err := last.DialTCP(ctx, "tcp", targetAddr)
	if err != nil {
		closeClients(chain)
		return nil, nil, err
	}
	return conn, chain, nil
}

func dialOverParent(ctx context.Context, parent *Client, opts ConnectOptions) (*Client, error) {
	resolved := ResolveConnectOptions(opts)
	addr := net.JoinHostPort(resolved.Host, strconv.Itoa(resolved.Port))
	rawConn, err := parent.DialTCP(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	var verifiedFP string
	hostKeyCB := resolved.HostKeyCallback
	if hostKeyCB == nil {
		hostKeyCB = StrictHostKeyCallback(resolved.KnownHostsPath, func(fp string) {
			verifiedFP = fp
		})
	}
	authMethods, agentConn, authErr := buildAuthMethods(resolved)
	if len(authMethods) == 0 {
		_ = rawConn.Close()
		if agentConn != nil {
			_ = agentConn.Close()
		}
		if authErr != nil {
			return nil, authErr
		}
		return nil, fmt.Errorf("no auth method for jump host %s", addr)
	}
	cfg := &ssh.ClientConfig{
		User:            resolved.User,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCB,
		Timeout:         resolved.Timeout,
	}
	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, cfg)
	if err != nil {
		_ = rawConn.Close()
		if agentConn != nil {
			_ = agentConn.Close()
		}
		return nil, err
	}
	return &Client{
		client:      ssh.NewClient(c, chans, reqs),
		agentConn:   agentConn,
		remoteAddr:  addr,
		fingerprint: verifiedFP,
	}, nil
}

func buildAuthMethods(opts ConnectOptions) ([]ssh.AuthMethod, net.Conn, error) {
	var methods []ssh.AuthMethod
	var agentConn net.Conn

	// When password mode is explicitly selected and a password is provided, try
	// password + keyboard-interactive first so password-only hosts authenticate
	// cleanly even if ssh-agent has unrelated keys that would hit MaxAuthTries.
	addPasswordAuth := func() {
		if opts.Password == "" {
			return
		}
		pw := opts.Password
		methods = append(methods,
			ssh.Password(pw),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range questions {
					answers[i] = pw
				}
				return answers, nil
			}),
		)
	}

	if strings.EqualFold(opts.AuthMode, "password") && opts.Password != "" {
		addPasswordAuth()
	}

	if !opts.DisableAgent {
		if am, conn := sshAgentAuth(); am != nil {
			methods = append(methods, am)
			agentConn = conn
		}
	}

	var keyErr error
	var signers []ssh.Signer
	for _, kp := range candidateKeyPaths(opts.KeyPath) {
		signer, err := loadSigner(kp, opts.Passphrase)
		if err == nil && signer != nil {
			signers = append(signers, signer)
		} else if opts.KeyPath != "" && err != nil {
			keyErr = fmt.Errorf("load SSH key %s: %w", kp, err)
		}
	}
	if len(signers) > 0 {
		methods = append(methods, ssh.PublicKeys(signers...))
	}

	if !strings.EqualFold(opts.AuthMode, "password") && opts.Password != "" {
		addPasswordAuth()
	}

	return methods, agentConn, keyErr
}

func candidateKeyPaths(explicit string) []string {
	home, _ := os.UserHomeDir()
	if explicit != "" {
		return []string{expandHome(explicit, home)}
	}
	if home == "" {
		return nil
	}
	return []string{
		filepath.Join(home, ".ssh", "id_ed25519"),
		filepath.Join(home, ".ssh", "id_ecdsa"),
		filepath.Join(home, ".ssh", "id_rsa"),
	}
}

func loadSigner(path, passphrase string) (ssh.Signer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err == nil {
		return signer, nil
	}
	if passErr, ok := errors.AsType[*ssh.PassphraseMissingError](err); ok && passErr != nil && passphrase != "" {
		return ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase))
	}
	return nil, err
}

func closeClients(list []*Client) {
	for _, cl := range slices.Backward(list) {
		_ = cl.Close()
	}
}

func redactSecrets(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	changed := false
	for _, s := range secrets {
		if s != "" && strings.Contains(msg, s) {
			msg = strings.ReplaceAll(msg, s, "***")
			changed = true
		}
	}
	if !changed {
		return err
	}
	return errors.New(msg)
}

// RemoteAddr returns the resolved host:port of the connected server.
func (c *Client) RemoteAddr() string { return c.remoteAddr }

// Fingerprint returns the verified SHA-256 host key fingerprint.
func (c *Client) Fingerprint() string { return c.fingerprint }

// ProxyInfo returns a short description of ProxyJump/ProxyCommand when used.
func (c *Client) ProxyInfo() string { return c.proxyInfo }

// CommandLog returns a snapshot copy of commands executed during this session.
func (c *Client) CommandLog() []CommandRecord {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]CommandRecord, len(c.cmdLog))
	copy(out, c.cmdLog)
	return out
}

func (c *Client) recordCommand(rec CommandRecord) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cmdLog = append(c.cmdLog, rec)
	if len(c.cmdLog) > maxCommandLog {
		c.cmdLog = c.cmdLog[len(c.cmdLog)-maxCommandLog:]
	}
}

// Close closes the SSH connection, any jump-host chain, and the ssh-agent socket.
func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	cl := c.client
	jumps := c.jumps
	agentConn := c.agentConn
	c.mu.Unlock()

	var errs []error
	if cl != nil {
		errs = append(errs, cl.Close())
	}
	for _, j := range slices.Backward(jumps) {
		if j != nil {
			errs = append(errs, j.Close())
		}
	}
	if agentConn != nil {
		errs = append(errs, agentConn.Close())
	}
	return errors.Join(errs...)
}

// DialTCP opens a TCP stream from the remote server to addr.
func (c *Client) DialTCP(ctx context.Context, network, addr string) (net.Conn, error) {
	if c == nil || c.client == nil {
		return nil, fmt.Errorf("SSH client is closed")
	}
	return c.client.DialContext(ctx, network, addr)
}

// DialUnix opens an OpenSSH direct-streamlocal@openssh.com channel to a remote
// Unix domain socket (such as /var/run/docker.sock).
func (c *Client) DialUnix(ctx context.Context, socketPath string) (net.Conn, error) {
	if c == nil || c.client == nil {
		return nil, fmt.Errorf("SSH client is closed")
	}
	type streamLocalPayload struct {
		SocketPath string
		Reserved0  string
		Reserved1  uint32
	}
	payload := ssh.Marshal(streamLocalPayload{SocketPath: socketPath})
	type dialRes struct {
		ch   ssh.Channel
		reqs <-chan *ssh.Request
		err  error
	}
	resCh := make(chan dialRes, 1)
	go func() {
		ch, reqs, err := c.client.OpenChannel("direct-streamlocal@openssh.com", payload)
		resCh <- dialRes{ch: ch, reqs: reqs, err: err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-resCh:
		if r.err != nil {
			return nil, fmt.Errorf("open remote socket %s: %w", socketPath, r.err)
		}
		go ssh.DiscardRequests(r.reqs)
		return &sshChannelConn{Channel: r.ch, addr: pipeAddr("unix:" + socketPath)}, nil
	}
}

type sshChannelConn struct {
	ssh.Channel
	addr net.Addr
}

func (s *sshChannelConn) LocalAddr() net.Addr                { return pipeAddr("local") }
func (s *sshChannelConn) RemoteAddr() net.Addr               { return s.addr }
func (s *sshChannelConn) SetDeadline(t time.Time) error      { return nil }
func (s *sshChannelConn) SetReadDeadline(t time.Time) error  { return nil }
func (s *sshChannelConn) SetWriteDeadline(t time.Time) error { return nil }

// ExecResult holds bounded output from a single remote command execution.
type ExecResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// Exec runs cmd over a multiplexed SSH session with context cancellation,
// bounded output capture, and transparent session logging.
func (c *Client) Exec(ctx context.Context, cmd string, maxBytes int, readOnly bool) (ExecResult, error) {
	if c == nil || c.client == nil {
		return ExecResult{}, fmt.Errorf("SSH client is closed")
	}
	if maxBytes <= 0 {
		maxBytes = defaultExecMaxBytes
	}
	start := time.Now()
	sess, err := c.client.NewSession()
	if err != nil {
		c.recordCommand(CommandRecord{At: start, Command: cmd, Duration: time.Since(start), ExitCode: -1, Err: err.Error(), ReadOnly: readOnly})
		return ExecResult{}, fmt.Errorf("new SSH session: %w", err)
	}
	defer func() { _ = sess.Close() }()

	stdout := &limitedBuffer{max: maxBytes}
	stderr := &limitedBuffer{max: maxBytes / 2}
	sess.Stdout = stdout
	sess.Stderr = stderr

	done := make(chan error, 1)
	go func() {
		done <- sess.Run(cmd)
	}()

	var runErr error
	select {
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		_ = sess.Close()
		runErr = ctx.Err()
	case runErr = <-done:
	}

	res := ExecResult{
		Stdout: stdout.Bytes(),
		Stderr: stderr.Bytes(),
	}
	if runErr != nil {
		if exitErr, ok := errors.AsType[*ssh.ExitError](runErr); ok {
			res.ExitCode = exitErr.ExitStatus()
		} else {
			res.ExitCode = -1
		}
		c.recordCommand(CommandRecord{
			At:       start,
			Command:  cmd,
			Duration: time.Since(start),
			ExitCode: res.ExitCode,
			Err:      runErr.Error(),
			ReadOnly: readOnly,
		})
		return res, runErr
	}
	c.recordCommand(CommandRecord{
		At:       start,
		Command:  cmd,
		Duration: time.Since(start),
		ExitCode: 0,
		ReadOnly: readOnly,
	})
	return res, nil
}

// StreamCommand runs a streaming read-only command (such as journalctl -f) and
// invokes onLine for every line until ctx is cancelled or the command exits.
func (c *Client) StreamCommand(ctx context.Context, cmd string, onLine func(string)) error {
	if c == nil || c.client == nil {
		return fmt.Errorf("SSH client is closed")
	}
	start := time.Now()
	sess, err := c.client.NewSession()
	if err != nil {
		return fmt.Errorf("new SSH stream session: %w", err)
	}
	defer func() { _ = sess.Close() }()

	pr, pw := io.Pipe()
	sess.Stdout = pw
	sess.Stderr = pw

	if err := sess.Start(cmd); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		c.recordCommand(CommandRecord{At: start, Command: cmd, Duration: time.Since(start), ExitCode: -1, Err: err.Error(), ReadOnly: true})
		return fmt.Errorf("start stream command: %w", err)
	}
	c.recordCommand(CommandRecord{At: start, Command: cmd, Duration: time.Since(start), ExitCode: 0, ReadOnly: true})

	waitDone := make(chan error, 1)
	go func() {
		err := sess.Wait()
		_ = pw.Close()
		waitDone <- err
	}()
	go func() {
		<-ctx.Done()
		_ = sess.Signal(ssh.SIGTERM)
		_ = sess.Close()
		_ = pr.Close()
	}()

	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 0, 16*1024), 256*1024)
	for sc.Scan() {
		if ctx.Err() != nil {
			break
		}
		if onLine != nil {
			onLine(sc.Text())
		}
	}
	_ = pr.Close()
	err = <-waitDone
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// StartShell opens an interactive PTY shell over the multiplexed SSH client,
// returning a termbuf.ExecHandle compatible with Hearth's terminal drawer.
func (c *Client) StartShell(cols, rows uint16, onData func([]byte), onExit func(error)) (termbuf.ExecHandle, error) {
	if c == nil || c.client == nil {
		return nil, fmt.Errorf("SSH client is closed")
	}
	if cols == 0 {
		cols = 120
	}
	if rows == 0 {
		rows = 24
	}
	sess, err := c.client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("new SSH PTY session: %w", err)
	}
	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := sess.RequestPty("xterm-256color", int(rows), int(cols), modes); err != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("request PTY: %w", err)
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("SSH stdin pipe: %w", err)
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("SSH stdout pipe: %w", err)
	}
	stderr, err := sess.StderrPipe()
	if err != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("SSH stderr pipe: %w", err)
	}
	if err := sess.Shell(); err != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("start SSH shell: %w", err)
	}

	h := &sshExecHandle{sess: sess, stdin: stdin}
	var wg sync.WaitGroup
	pump := func(r io.Reader) {
		defer wg.Done()
		buf := make([]byte, 8192)
		for {
			n, rerr := r.Read(buf)
			if n > 0 && onData != nil {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				onData(chunk)
			}
			if rerr != nil {
				return
			}
		}
	}
	wg.Add(2)
	go pump(stdout)
	go pump(stderr)
	go func() {
		waitErr := sess.Wait()
		wg.Wait()
		_ = h.Close()
		if onExit != nil {
			onExit(waitErr)
		}
	}()
	return h, nil
}

type sshExecHandle struct {
	sess      *ssh.Session
	stdin     io.WriteCloser
	mu        sync.Mutex
	closed    bool
	closeOnce sync.Once
}

func (h *sshExecHandle) Write(p []byte) (int, error) {
	h.mu.Lock()
	closed := h.closed
	h.mu.Unlock()
	if closed {
		return 0, io.ErrClosedPipe
	}
	return h.stdin.Write(p)
}

func (h *sshExecHandle) Resize(cols, rows uint16) {
	if cols == 0 || rows == 0 {
		return
	}
	h.mu.Lock()
	closed := h.closed
	h.mu.Unlock()
	if closed {
		return
	}
	_ = h.sess.WindowChange(int(rows), int(cols))
}

func (h *sshExecHandle) Close() error {
	var err error
	h.closeOnce.Do(func() {
		h.mu.Lock()
		h.closed = true
		h.mu.Unlock()
		_ = h.stdin.Close()
		err = h.sess.Close()
	})
	return err
}

// ReadFile performs a bounded, read-only preview of remotePath. Files whose
// basename looks like .env have their values automatically masked.
func (c *Client) ReadFile(ctx context.Context, remotePath string, maxBytes int) (FilePreview, error) {
	remotePath = strings.TrimSpace(remotePath)
	if remotePath == "" {
		return FilePreview{}, fmt.Errorf("file path is required")
	}
	if maxBytes <= 0 {
		maxBytes = 128 * 1024
	}
	q := shellQuote(remotePath)
	cmd := fmt.Sprintf("head -c %d -- %s", maxBytes+1, q)
	res, err := c.Exec(ctx, cmd, maxBytes+1024, true)
	if err != nil {
		msg := strings.TrimSpace(string(res.Stderr))
		if msg != "" {
			return FilePreview{}, fmt.Errorf("%s", msg)
		}
		return FilePreview{}, err
	}
	raw := res.Stdout
	truncated := len(raw) > maxBytes
	if truncated {
		raw = raw[:maxBytes]
	}
	content := string(raw)
	masked := false
	if isEnvFilename(remotePath) {
		content = MaskEnvContent(content)
		masked = true
	}
	return FilePreview{
		Path:      remotePath,
		Content:   content,
		SizeBytes: int64(len(raw)),
		Truncated: truncated,
		MaskedEnv: masked,
	}, nil
}

// DownloadFile streams one remote file to localPath with a hard size limit.
func (c *Client) DownloadFile(ctx context.Context, remotePath, localPath string, maxBytes int64) (int64, error) {
	remotePath = strings.TrimSpace(remotePath)
	if remotePath == "" || strings.TrimSpace(localPath) == "" {
		return 0, fmt.Errorf("remote and local paths are required")
	}
	if maxBytes <= 0 {
		maxBytes = 32 * 1024 * 1024
	}
	sess, err := c.client.NewSession()
	if err != nil {
		return 0, fmt.Errorf("new SSH session: %w", err)
	}
	defer func() { _ = sess.Close() }()

	stdout, err := sess.StdoutPipe()
	if err != nil {
		return 0, err
	}
	var stderr limitedBuffer
	stderr.max = 16 * 1024
	sess.Stderr = &stderr

	cmd := "cat -- " + shellQuote(remotePath)
	start := time.Now()
	if err := sess.Start(cmd); err != nil {
		return 0, err
	}

	tmpPath := localPath + ".part"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		_ = sess.Close()
		return 0, err
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = sess.Close()
		case <-done:
		}
	}()

	written, copyErr := io.Copy(f, io.LimitReader(stdout, maxBytes+1))
	close(done)
	closeErr := f.Close()
	waitErr := sess.Wait()

	if copyErr != nil || closeErr != nil || waitErr != nil || written > maxBytes {
		_ = os.Remove(tmpPath)
		if written > maxBytes {
			return 0, fmt.Errorf("file exceeds %d MiB limit", maxBytes/(1024*1024))
		}
		if msg := strings.TrimSpace(string(stderr.Bytes())); msg != "" {
			return 0, fmt.Errorf("%s", msg)
		}
		return 0, errors.Join(copyErr, closeErr, waitErr)
	}
	if err := os.Rename(tmpPath, localPath); err != nil {
		_ = os.Remove(tmpPath)
		return 0, err
	}
	c.recordCommand(CommandRecord{At: start, Command: cmd, Duration: time.Since(start), ExitCode: 0, ReadOnly: true})
	return written, nil
}

// UploadFile streams a single local file to remotePath over SSH with a hard
// size limit. It records the transfer in the session command log as mutating.
func (c *Client) UploadFile(ctx context.Context, localPath, remotePath string, maxBytes int64) (int64, error) {
	localPath = strings.TrimSpace(localPath)
	remotePath = strings.TrimSpace(remotePath)
	if localPath == "" || remotePath == "" {
		return 0, fmt.Errorf("local and remote paths are required")
	}
	if strings.ContainsAny(remotePath, "\x00\r\n") {
		return 0, fmt.Errorf("remote path contains invalid control characters")
	}
	if maxBytes <= 0 {
		maxBytes = 32 * 1024 * 1024
	}
	info, err := os.Stat(localPath)
	if err != nil {
		return 0, fmt.Errorf("stat local file: %w", err)
	}
	if info.IsDir() {
		return 0, fmt.Errorf("cannot upload a directory; select a single file")
	}
	if info.Size() > maxBytes {
		return 0, fmt.Errorf("file exceeds %d MiB limit", maxBytes/(1024*1024))
	}
	f, err := os.Open(localPath)
	if err != nil {
		return 0, fmt.Errorf("open local file: %w", err)
	}
	defer func() { _ = f.Close() }()

	sess, err := c.client.NewSession()
	if err != nil {
		return 0, fmt.Errorf("new SSH session: %w", err)
	}
	defer func() { _ = sess.Close() }()

	stdin, err := sess.StdinPipe()
	if err != nil {
		return 0, err
	}
	var stderr limitedBuffer
	stderr.max = 16 * 1024
	sess.Stderr = &stderr

	cmd := "cat > " + shellQuote(remotePath)
	start := time.Now()
	if err := sess.Start(cmd); err != nil {
		return 0, err
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = sess.Close()
		case <-done:
		}
	}()

	written, copyErr := io.Copy(stdin, io.LimitReader(f, maxBytes))
	closeErr := stdin.Close()
	waitErr := sess.Wait()
	close(done)

	exitCode := 0
	if waitErr != nil {
		exitCode = 1
		if ee, ok := errors.AsType[*ssh.ExitError](waitErr); ok {
			exitCode = ee.ExitStatus()
		}
	}
	errMsg := strings.TrimSpace(string(stderr.Bytes()))
	c.recordCommand(CommandRecord{
		At:       start,
		Command:  cmd,
		Duration: time.Since(start),
		ExitCode: exitCode,
		Err:      errMsg,
		ReadOnly: false,
	})
	if copyErr != nil || closeErr != nil || waitErr != nil {
		if errMsg != "" {
			return 0, fmt.Errorf("%s", errMsg)
		}
		return 0, errors.Join(copyErr, closeErr, waitErr)
	}
	return written, nil
}

// MaskEnvContent replaces values in KEY=VALUE lines with masked bullets while
// keeping variable names and comments intact.
func MaskEnvContent(content string) string {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		keyPart := line[:eq+1]
		valPart := strings.TrimSpace(line[eq+1:])
		if valPart == "" {
			continue
		}
		lines[i] = keyPart + "••••••••"
	}
	return strings.Join(lines, "\n")
}

func isEnvFilename(p string) bool {
	base := strings.ToLower(filepath.Base(p))
	return base == ".env" || strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".env")
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

type limitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := b.max - b.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			_, _ = b.buf.Write(p[:rem])
		} else {
			_, _ = b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]byte, b.buf.Len())
	copy(out, b.buf.Bytes())
	return out
}
