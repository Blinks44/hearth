// Package run starts external commands for detectors and operations: an
// argv without a shell, a timeout, a cap on the output kept, and no console
// window on Windows. Code that runs commands takes a Runner, so tests can
// pass a Fake.
package run

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

// Defaults for a Cmd that leaves them zero.
const (
	DefaultTimeout        = 5 * time.Second
	DefaultPackageTimeout = 60 * time.Second
	DefaultMaxOutput      = 1 << 20
)

var (
	configuredCmdTimeout atomic.Int64
	configuredPkgTimeout atomic.Int64
)

// SetTimeouts updates the default timeouts for fast commands and slower
// package-manager invocations. Zero or negative values restore the defaults.
func SetTimeouts(cmdTimeout, pkgTimeout time.Duration) {
	if cmdTimeout < 0 {
		cmdTimeout = 0
	}
	if pkgTimeout < 0 {
		pkgTimeout = 0
	}
	configuredCmdTimeout.Store(int64(cmdTimeout))
	configuredPkgTimeout.Store(int64(pkgTimeout))
}

// CommandTimeout returns the active default timeout for fast external commands.
func CommandTimeout() time.Duration {
	if v := time.Duration(configuredCmdTimeout.Load()); v > 0 {
		return v
	}
	return DefaultTimeout
}

// PackageTimeout returns the active timeout for slower package-manager commands
// such as brew info, brew outdated, and brew doctor.
func PackageTimeout() time.Duration {
	if v := time.Duration(configuredPkgTimeout.Load()); v > 0 {
		return v
	}
	return DefaultPackageTimeout
}

// Cmd describes one command to run.
type Cmd struct {
	// Args is the argv: Args[0] is the program, found as exec.Command
	// finds it, in Hearth's own PATH when it has no separator: pass a full
	// path for a program of the terminal's.
	Args []string
	// Env is the whole environment of the command, as KEY=value. Nil
	// inherits Hearth's own, which is not the terminal's: pass sysenv's.
	Env []string
	// Dir is the working directory; empty is Hearth's own.
	Dir string
	// Timeout ends the command after it; zero is DefaultTimeout.
	Timeout time.Duration
	// MaxOutput caps the bytes kept of stdout and of stderr each; zero is
	// DefaultMaxOutput. The rest is read and dropped.
	MaxOutput int
	// Stdin supplies input without putting it in argv or the journal.
	Stdin io.Reader
	// Output, when set, also gets stdout and stderr as the command writes
	// them, all of it, from two goroutines at once.
	Output io.Writer
	// Disclaim, on macOS, disclaims process responsibility for the spawned
	// command so persistent background VMs or daemons it starts (such as
	// Colima or Podman) are not attributed to Hearth in Activity Monitor.
	// Leave false for ordinary short-lived commands: disclaiming also stops
	// the child from inheriting Hearth's macOS folder (TCC) permissions.
	Disclaim bool
	// OnStart, when set, is called with the child process ID right after
	// cmd.Start succeeds in Lines/CombinedLines.
	OnStart func(pid int)
	// KillGroup, when set on Lines/CombinedLines, terminates the child's
	// entire process group (graceful SIGTERM then SIGKILL on Unix; process
	// tree on Windows) when ctx is cancelled.
	KillGroup bool
	// Interrupt, when set alongside KillGroup on Unix, sends SIGINT (matching
	// Ctrl+C) before escalating to SIGTERM and SIGKILL so dev wrappers such as
	// `make` and `docker compose up` run their graceful shutdown hooks.
	Interrupt bool
	// StopGrace, when positive alongside KillGroup in Lines/CombinedLines,
	// keeps reading output and waits up to StopGrace for graceful exit before
	// closing the pipe and escalating to SIGKILL.
	StopGrace time.Duration
}

// Result is what a command that ran left. A non-zero ExitCode is a result,
// not an error: callers decide what it means.
type Result struct {
	Stdout, Stderr []byte
	ExitCode       int
	// Truncated reports that stdout or stderr went past MaxOutput.
	Truncated bool
	Duration  time.Duration
}

// Runner runs commands. Run returns an error when the command could not
// start (errors.Is exec.ErrNotFound for a missing program), timed out
// (context.DeadlineExceeded) or was canceled (context.Canceled).
type Runner interface {
	Run(ctx context.Context, cmd Cmd) (Result, error)
}

// Exec runs commands on this machine.
type Exec struct{}

// Run implements Runner.
func (Exec) Run(ctx context.Context, c Cmd) (Result, error) {
	if len(c.Args) == 0 {
		return Result{}, errors.New("run: empty argv")
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = CommandTimeout()
	}
	limit := c.MaxOutput
	if limit <= 0 {
		limit = DefaultMaxOutput
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if c.Disclaim {
		if res, ok, err := runPlatform(ctx, c, limit); ok {
			return res, err
		}
	}

	cmd := exec.CommandContext(ctx, c.Args[0], c.Args[1:]...)
	cmd.Env = c.Env
	cmd.Dir = c.Dir
	cmd.Stdin = c.Stdin
	// A child that left grandchildren holding the pipes open must not keep
	// Run waiting past its end.
	cmd.WaitDelay = time.Second
	detach(cmd)
	if c.KillGroup {
		cmd.WaitDelay = 2 * time.Second
		setCancelGroup(cmd, c.Interrupt)
	}
	stdout := &capped{limit: limit}
	stderr := &capped{limit: limit}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if c.Output != nil {
		cmd.Stdout, cmd.Stderr = io.MultiWriter(stdout, c.Output), io.MultiWriter(stderr, c.Output)
	}

	start := time.Now()
	var err error
	if c.KillGroup {
		err = startAndWaitGroup(ctx, cmd)
	} else {
		err = cmd.Run()
	}
	res := Result{
		Stdout:    stdout.buf.Bytes(),
		Stderr:    stderr.buf.Bytes(),
		Truncated: stdout.dropped || stderr.dropped,
		Duration:  time.Since(start),
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		res.ExitCode = -1
		return res, fmt.Errorf("run %s: %w", c.Args[0], ctxErr)
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		res.ExitCode = exitErr.ExitCode()
		return res, nil
	}
	if err != nil {
		return res, fmt.Errorf("run %s: %w", c.Args[0], err)
	}
	return res, nil
}

// startAndWaitGroup starts cmd and escalates to killGroupHard if the process
// group is still un-reaped 1500ms after ctx cancellation, preventing orphan
// grandchildren without risking PID-reuse races after Wait returns.
func startAndWaitGroup(ctx context.Context, cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	var (
		reapMu    sync.Mutex
		reaped    bool
		hardTimer *time.Timer
	)
	stopWatch := context.AfterFunc(ctx, func() {
		if pid <= 0 {
			return
		}
		reapMu.Lock()
		if !reaped {
			hardTimer = time.AfterFunc(1500*time.Millisecond, func() {
				reapMu.Lock()
				stillAlive := !reaped
				reapMu.Unlock()
				if stillAlive {
					killGroupHard(pid)
				}
			})
		}
		reapMu.Unlock()
	})
	defer stopWatch()
	err := cmd.Wait()
	reapMu.Lock()
	reaped = true
	if hardTimer != nil {
		hardTimer.Stop()
	}
	reapMu.Unlock()
	return err
}

// Lines runs a command that keeps writing, as docker events does, and
// gives line every line of its stdout as it comes, on this goroutine. It
// returns when the command ends, with an error unless it exited with 0,
// or when ctx does. c.Output, when set, gets its stderr. c.Timeout does
// not apply; a line longer than c.MaxOutput stops the command with an
// error.
func Lines(ctx context.Context, c Cmd, line func(string)) error {
	return readLines(ctx, c, line, false)
}

// CombinedLines delivers stdout and stderr through the same pipe in write order.
func CombinedLines(ctx context.Context, c Cmd, line func(string)) error {
	return readLines(ctx, c, line, true)
}

func readLines(ctx context.Context, c Cmd, line func(string), combined bool) error {
	if len(c.Args) == 0 {
		return errors.New("run: empty argv")
	}
	limit := c.MaxOutput
	if limit <= 0 {
		limit = DefaultMaxOutput
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Args[0], c.Args[1:]...)
	cmd.Env = c.Env
	cmd.Dir = c.Dir
	cmd.WaitDelay = 2 * time.Second
	detach(cmd)
	if c.KillGroup {
		if c.StopGrace > 0 {
			cmd.WaitDelay = c.StopGrace + time.Second
		}
		setCancelGroup(cmd, c.Interrupt)
	}
	cmd.Stderr = c.Output
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("run %s: %w", c.Args[0], err)
	}
	if combined {
		cmd.Stderr = cmd.Stdout
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("run %s: %w", c.Args[0], err)
	}
	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
		if c.OnStart != nil {
			c.OnStart(pid)
		}
	}
	var (
		reapMu    sync.Mutex
		reaped    bool
		termTimer *time.Timer
		hardTimer *time.Timer
	)
	markReaped := func() {
		reapMu.Lock()
		reaped = true
		if termTimer != nil {
			termTimer.Stop()
		}
		if hardTimer != nil {
			hardTimer.Stop()
		}
		reapMu.Unlock()
	}
	// A child of the command may still hold the write end after
	// CommandContext stops the command. Without StopGrace, unblock the read
	// immediately and escalate to SIGKILL after 1500ms. With StopGrace (used by
	// managed dev scripts such as `make dev` / `docker compose up`), keep the
	// pipe open so shutdown logs stream cleanly without triggering SIGPIPE,
	// escalate SIGINT -> SIGTERM at half-grace, and SIGKILL only after StopGrace.
	stopRead := context.AfterFunc(ctx, func() {
		graceful := c.KillGroup && c.StopGrace > 0
		if !graceful {
			_ = stdout.Close()
		}
		if !c.KillGroup || pid <= 0 {
			return
		}
		hardDelay := 1500 * time.Millisecond
		if graceful {
			hardDelay = c.StopGrace
		}
		reapMu.Lock()
		if !reaped {
			if graceful && c.Interrupt && hardDelay > time.Second {
				termTimer = time.AfterFunc(hardDelay/2, func() {
					reapMu.Lock()
					stillAlive := !reaped
					reapMu.Unlock()
					if stillAlive {
						terminateGroupSoft(pid)
					}
				})
			}
			hardTimer = time.AfterFunc(hardDelay, func() {
				reapMu.Lock()
				stillAlive := !reaped
				reapMu.Unlock()
				if stillAlive {
					if graceful {
						_ = stdout.Close()
					}
					killGroupHard(pid)
				}
			})
		}
		reapMu.Unlock()
	})
	defer stopRead()
	sc := bufio.NewScanner(stdout)
	sc.Buffer(nil, limit)
	for sc.Scan() {
		line(sc.Text())
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		cancel()
		_ = cmd.Wait() // killed: the line is the error
		markReaped()
		return fmt.Errorf("run %s: %w", c.Args[0], err)
	}
	err = cmd.Wait()
	markReaped()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("run %s: %w", c.Args[0], ctxErr)
	}
	if err != nil {
		return fmt.Errorf("run %s: %w", c.Args[0], err)
	}
	return nil
}

// Command is c as an exec.Cmd for a caller that talks to the program
// over its pipes, as an MCP client does: no shell, no console window on
// Windows, and ended with ctx. c.Timeout, c.MaxOutput and c.Output do not
// apply.
func Command(ctx context.Context, c Cmd) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.Args[0], c.Args[1:]...)
	cmd.Env = c.Env
	cmd.Dir = c.Dir
	cmd.WaitDelay = time.Second
	detach(cmd)
	return cmd
}

// StartDetached launches a GUI application or background tool without tying
// its lifetime to a command timeout, reaping the process asynchronously.
func StartDetached(args, env []string) error {
	return startDetached(args, env)
}

// startDetached starts a GUI application or terminal without tying its
// lifetime to a command timeout, reaping the process asynchronously when it
// exits so it neither gets killed after a few seconds nor becomes a zombie.
func startDetached(args, env []string) error {
	if len(args) == 0 {
		return errors.New("run: empty argv")
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = env
	detachGUI(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("run %s: %w", args[0], err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// capped keeps the first limit bytes written to it and drops the rest.
type capped struct {
	buf     bytes.Buffer
	limit   int
	dropped bool
}

func (w *capped) Write(p []byte) (int, error) {
	if room := w.limit - w.buf.Len(); room < len(p) {
		w.dropped = true
		w.buf.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return w.buf.Write(p)
}
