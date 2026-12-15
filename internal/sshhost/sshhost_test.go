package sshhost

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

type testSSHServer struct {
	addr         string
	hostKey      ssh.PublicKey
	listener     net.Listener
	password     string
	pubKey       ssh.PublicKey
	mu           sync.Mutex
	lastUploaded []byte
}

func startTestSSHServer(t *testing.T, password string, allowKey ssh.PublicKey) *testSSHServer {
	t.Helper()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatalf("host signer: %v", err)
	}

	cfg := &ssh.ServerConfig{
		PasswordCallback: func(conn ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if password != "" && string(pass) == password {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("bad password")
		},
		KeyboardInteractiveCallback: func(conn ssh.ConnMetadata, client ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			if password == "" {
				return nil, fmt.Errorf("no password")
			}
			ans, err := client("test", "", []string{"Password:"}, []bool{false})
			if err == nil && len(ans) == 1 && ans[0] == password {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("bad kbint")
		},
		PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if allowKey != nil && bytes.Equal(key.Marshal(), allowKey.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("bad key")
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := &testSSHServer{
		addr:     ln.Addr().String(),
		hostKey:  hostSigner.PublicKey(),
		listener: ln,
		password: password,
		pubKey:   allowKey,
	}
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go srv.handleConn(conn, cfg)
		}
	}()
	return srv
}

func (s *testSSHServer) handleConn(raw net.Conn, cfg *ssh.ServerConfig) {
	defer func() { _ = raw.Close() }()
	_, chans, reqs, err := ssh.NewServerConn(raw, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for newCh := range chans {
		switch newCh.ChannelType() {
		case "session":
			ch, requests, err := newCh.Accept()
			if err != nil {
				continue
			}
			go s.handleSession(ch, requests)
		case "direct-tcpip":
			var payload struct {
				DestHost string
				DestPort uint32
				OrigHost string
				OrigPort uint32
			}
			if err := ssh.Unmarshal(newCh.ExtraData(), &payload); err != nil {
				_ = newCh.Reject(ssh.Prohibited, "bad payload")
				continue
			}
			target, err := net.DialTimeout("tcp", net.JoinHostPort(payload.DestHost, fmt.Sprintf("%d", payload.DestPort)), 5*time.Second)
			if err != nil {
				_ = newCh.Reject(ssh.ConnectionFailed, err.Error())
				continue
			}
			ch, reqs, err := newCh.Accept()
			if err != nil {
				_ = target.Close()
				continue
			}
			go ssh.DiscardRequests(reqs)
			go func() {
				defer func() { _ = ch.Close(); _ = target.Close() }()
				proxyBidirectional(context.Background(), ch, target)
			}()
		default:
			_ = newCh.Reject(ssh.UnknownChannelType, "unknown")
		}
	}
}

func (s *testSSHServer) handleSession(ch ssh.Channel, requests <-chan *ssh.Request) {
	defer func() { _ = ch.Close() }()
	for req := range requests {
		switch req.Type {
		case "pty-req", "window-change":
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
		case "shell":
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
			_, _ = io.WriteString(ch, "welcome-shell\r\n")
			buf := make([]byte, 256)
			for {
				n, err := ch.Read(buf)
				if n > 0 {
					_, _ = ch.Write(buf[:n])
					if bytes.Contains(buf[:n], []byte("exit")) {
						sendExitStatus(ch, 0)
						return
					}
				}
				if err != nil {
					return
				}
			}
		case "exec":
			var payload struct{ Cmd string }
			_ = ssh.Unmarshal(req.Payload, &payload)
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
			switch {
			case strings.Contains(payload.Cmd, "echo hello"):
				_, _ = io.WriteString(ch, "hello\n")
				sendExitStatus(ch, 0)
			case strings.Contains(payload.Cmd, "head -c") && strings.Contains(payload.Cmd, ".env"):
				_, _ = io.WriteString(ch, "# comment\nDB_PASS=supersecret123\nAPI_KEY=tok_xyz\n")
				sendExitStatus(ch, 0)
			case strings.HasPrefix(payload.Cmd, "cat > "):
				data, _ := io.ReadAll(ch)
				s.mu.Lock()
				s.lastUploaded = data
				s.mu.Unlock()
				sendExitStatus(ch, 0)
			case strings.Contains(payload.Cmd, "fail-cmd"):
				_, _ = io.WriteString(ch.Stderr(), "boom\n")
				sendExitStatus(ch, 2)
			default:
				_, _ = io.WriteString(ch, "ok:"+payload.Cmd+"\n")
				sendExitStatus(ch, 0)
			}
			return
		default:
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
		}
	}
}

func sendExitStatus(ch ssh.Channel, code uint32) {
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], code)
	_, _ = ch.SendRequest("exit-status", false, buf[:])
}

func hostPort(t *testing.T, addr string) (string, int) {
	t.Helper()
	h, pStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split %q: %v", addr, err)
	}
	var p int
	_, _ = fmt.Sscanf(pStr, "%d", &p)
	return h, p
}

func TestDialKnownHostsStrictAndTrust(t *testing.T) {
	srv := startTestSSHServer(t, "secret-pass", nil)
	h, p := hostPort(t, srv.addr)
	kh := filepath.Join(t.TempDir(), "known_hosts")

	// First dial must fail with *UnknownHostKeyError.
	_, err := Dial(context.Background(), ConnectOptions{
		Host:           h,
		Port:           p,
		User:           "alice",
		AuthMode:       "password",
		Password:       "secret-pass",
		KnownHostsPath: kh,
		DisableAgent:   true,
	})
	var unk *UnknownHostKeyError
	if !errors.As(err, &unk) {
		t.Fatalf("expected UnknownHostKeyError, got %T: %v", err, err)
	}
	if !strings.HasPrefix(unk.Fingerprint, "SHA256:") {
		t.Fatalf("expected SHA256 fingerprint, got %q", unk.Fingerprint)
	}
	if strings.Contains(err.Error(), "secret-pass") {
		t.Fatalf("password leaked into error: %v", err)
	}

	// Trust key, then second dial succeeds.
	if err := TrustHostKey(kh, unk.AuthorizedKey); err != nil {
		t.Fatalf("TrustHostKey: %v", err)
	}
	cl, err := Dial(context.Background(), ConnectOptions{
		Host:           h,
		Port:           p,
		User:           "alice",
		AuthMode:       "password",
		Password:       "secret-pass",
		KnownHostsPath: kh,
		DisableAgent:   true,
	})
	if err != nil {
		t.Fatalf("dial after trust: %v", err)
	}
	defer func() { _ = cl.Close() }()

	if cl.Fingerprint() != unk.Fingerprint {
		t.Fatalf("fingerprint mismatch: got %q, want %q", cl.Fingerprint(), unk.Fingerprint)
	}

	// Multiplexed Exec + command log.
	res, err := cl.Exec(context.Background(), "echo hello", 0, true)
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if strings.TrimSpace(string(res.Stdout)) != "hello" {
		t.Fatalf("unexpected stdout: %q", string(res.Stdout))
	}
	if len(cl.CommandLog()) != 1 || cl.CommandLog()[0].Command != "echo hello" {
		t.Fatalf("unexpected command log: %+v", cl.CommandLog())
	}

	// ReadFile masks .env values.
	preview, err := cl.ReadFile(context.Background(), "/srv/app/.env", 4096)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !preview.MaskedEnv || strings.Contains(preview.Content, "supersecret123") || !strings.Contains(preview.Content, "DB_PASS=") {
		t.Fatalf("expected masked .env content, got %+v", preview)
	}

	// UploadFile streams a local file over stdin and records a non-RO command.
	localUpload := filepath.Join(t.TempDir(), "upload.conf")
	if err := os.WriteFile(localUpload, []byte("server_name example.com;\n"), 0o600); err != nil {
		t.Fatalf("write local upload fixture: %v", err)
	}
	n, err := cl.UploadFile(context.Background(), localUpload, "/tmp/upload.conf", 1024*1024)
	if err != nil {
		t.Fatalf("UploadFile: %v", err)
	}
	srv.mu.Lock()
	gotUploaded := string(srv.lastUploaded)
	srv.mu.Unlock()
	if n != int64(len("server_name example.com;\n")) || gotUploaded != "server_name example.com;\n" {
		t.Fatalf("uploaded %d bytes (%q), want %q", n, gotUploaded, "server_name example.com;\n")
	}
	if logs := cl.CommandLog(); len(logs) == 0 || logs[len(logs)-1].ReadOnly {
		t.Fatalf("expected last upload command to be logged as non-RO, got %+v", logs)
	}
	if _, err := cl.UploadFile(context.Background(), t.TempDir(), "/tmp/dir", 1024); err == nil {
		t.Fatal("expected error uploading a directory")
	}

	// StartShell interactive PTY.
	gotData := make(chan string, 8)
	exited := make(chan error, 1)
	sh, err := cl.StartShell(80, 24, func(b []byte) { gotData <- string(b) }, func(err error) { exited <- err })
	if err != nil {
		t.Fatalf("StartShell: %v", err)
	}
	sh.Resize(100, 30)
	_, _ = sh.Write([]byte("exit\n"))
	select {
	case out := <-gotData:
		if !strings.Contains(out, "welcome-shell") {
			t.Fatalf("unexpected shell output: %q", out)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for shell output")
	}
	select {
	case err := <-exited:
		if err != nil {
			t.Fatalf("shell exit error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for shell exit")
	}
	_ = sh.Close()
}

func TestDialProxyJumpAndLocalForward(t *testing.T) {
	// Echo TCP backend behind target server.
	echoLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("echo listen: %v", err)
	}
	defer func() { _ = echoLn.Close() }()
	go func() {
		for {
			c, err := echoLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer func() { _ = conn.Close() }()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()
	echoHost, echoPort := hostPort(t, echoLn.Addr().String())

	// Bastion + target SSH servers using shared test key.
	_, clientPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("client key: %v", err)
	}
	clientSigner, err := ssh.NewSignerFromKey(clientPriv)
	if err != nil {
		t.Fatalf("client signer: %v", err)
	}
	// Write OpenSSH private key to temp file.
	privPEM, err := ssh.MarshalPrivateKey(clientPriv, "")
	if err != nil {
		t.Fatalf("marshal priv: %v", err)
	}
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(privPEM), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}

	bastion := startTestSSHServer(t, "", clientSigner.PublicKey())
	target := startTestSSHServer(t, "", clientSigner.PublicKey())
	th, tp := hostPort(t, target.addr)

	cl, err := Dial(context.Background(), ConnectOptions{
		Host:            th,
		Port:            tp,
		User:            "deploy",
		KeyPath:         keyPath,
		ProxyJump:       "deploy@" + bastion.addr,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // test-only override
		DisableAgent:    true,
	})
	if err != nil {
		t.Fatalf("dial via ProxyJump: %v", err)
	}
	defer func() { _ = cl.Close() }()

	mgr := NewTunnelManager(nil)
	defer mgr.CloseAll()

	info, err := mgr.StartForward("srv-1", "target", "work", cl, 0, echoHost, echoPort, "echo")
	if err != nil {
		t.Fatalf("StartForward: %v", err)
	}
	if !mgr.HasActiveForServer("srv-1") || len(mgr.List()) != 1 {
		t.Fatalf("expected active tunnel in manager")
	}

	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", info.LocalPort), 3*time.Second)
	if err != nil {
		t.Fatalf("dial forwarded port: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = io.WriteString(conn, "ping-hearth")
	buf := make([]byte, 11)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("read echoed bytes: %v", err)
	}
	if string(buf) != "ping-hearth" {
		t.Fatalf("unexpected echo: %q", string(buf))
	}

	mgr.Stop(info.ID)
	if mgr.HasActiveForServer("srv-1") {
		t.Fatalf("expected tunnel to be stopped")
	}
}

func TestListConfigEntriesWithInclude(t *testing.T) {
	dir := t.TempDir()
	confD := filepath.Join(dir, "config.d")
	if err := os.MkdirAll(confD, 0o700); err != nil {
		t.Fatal(err)
	}
	mainCfg := filepath.Join(dir, "config")
	incCfg := filepath.Join(confD, "work.conf")
	if err := os.WriteFile(mainCfg, []byte(`
Include config.d/*.conf

Host personal-vps
  HostName 65.109.14.88
  User root
  Port 2222

Host *
  ServerAliveInterval 60
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(incCfg, []byte(`
Host staging-api
  HostName 10.24.8.15
  User deploy
  ProxyJump bastion-corp
`), 0o600); err != nil {
		t.Fatal(err)
	}

	entries := ListConfigEntries(mainCfg)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d: %+v", len(entries), entries)
	}
	if entries[0].Alias != "personal-vps" || entries[0].Port != 2222 || entries[0].User != "root" {
		t.Fatalf("unexpected entry[0]: %+v", entries[0])
	}
	if entries[1].Alias != "staging-api" || entries[1].ProxyJump != "bastion-corp" {
		t.Fatalf("unexpected entry[1]: %+v", entries[1])
	}
}
