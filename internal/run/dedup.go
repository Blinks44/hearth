package run

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// IsExec reports whether r executes real OS processes (directly or through a
// wrapper such as Dedup). Tests using Fake return false so process-level
// caches never mask fake responses.
func IsExec(r Runner) bool {
	for r != nil {
		switch v := r.(type) {
		case Exec, *Exec:
			return true
		case interface{ Unwrap() Runner }:
			r = v.Unwrap()
		default:
			return false
		}
	}
	return false
}

type dedupEntry struct {
	done chan struct{}
	res  Result
	err  error
}

// Dedup coalesces identical read-only command invocations within a single scan
// pass (for example, `brew services list --json` queried by both Docker and
// Databases detectors).
type Dedup struct {
	base    Runner
	mu      sync.Mutex
	entries map[string]*dedupEntry
}

// NewDedup wraps base so identical read-only commands share one execution
// during the lifetime of the returned Runner.
func NewDedup(base Runner) Runner {
	if base == nil {
		return nil
	}
	return &Dedup{
		base:    base,
		entries: map[string]*dedupEntry{},
	}
}

// Unwrap returns the underlying Runner.
func (d *Dedup) Unwrap() Runner { return d.base }

// Run implements Runner.
func (d *Dedup) Run(ctx context.Context, c Cmd) (Result, error) {
	if c.Stdin != nil || c.Output != nil || c.Disclaim || c.OnStart != nil || len(c.Args) == 0 {
		return d.base.Run(ctx, c)
	}
	k := dedupKey(c)
	for {
		d.mu.Lock()
		if e, ok := d.entries[k]; ok {
			d.mu.Unlock()
			select {
			case <-e.done:
				if e.err != nil && ctx.Err() == nil {
					// If the first caller was canceled, retry independently.
					if errors.Is(e.err, context.Canceled) || errors.Is(e.err, context.DeadlineExceeded) {
						continue
					}
				}
				return cloneResult(e.res), e.err
			case <-ctx.Done():
				return Result{}, ctx.Err()
			}
		}
		e := &dedupEntry{done: make(chan struct{})}
		d.entries[k] = e
		d.mu.Unlock()

		res, err := d.base.Run(ctx, c)
		e.res, e.err = res, err
		if err != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			d.mu.Lock()
			if d.entries[k] == e {
				delete(d.entries, k)
			}
			d.mu.Unlock()
		}
		close(e.done)
		return cloneResult(res), err
	}
}

func cloneResult(r Result) Result {
	r.Stdout = slices.Clone(r.Stdout)
	r.Stderr = slices.Clone(r.Stderr)
	return r
}

func dedupKey(c Cmd) string {
	var b strings.Builder
	b.WriteString(c.Dir)
	b.WriteByte('\x01')
	for i, a := range c.Args {
		if i > 0 {
			b.WriteByte('\x00')
		}
		b.WriteString(a)
	}
	b.WriteByte('\x02')
	for i, kv := range c.Env {
		if i > 0 {
			b.WriteByte('\x00')
		}
		b.WriteString(kv)
	}
	b.WriteByte('\x03')
	b.WriteString(strconv.Itoa(c.MaxOutput))
	return b.String()
}
