package run

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type funcRunner struct {
	fn func(context.Context, Cmd) (Result, error)
}

func (f funcRunner) Run(ctx context.Context, cmd Cmd) (Result, error) {
	return f.fn(ctx, cmd)
}

func TestIsExec(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		runner Runner
		want   bool
	}{
		{name: "nil", runner: nil, want: false},
		{name: "exec value", runner: Exec{}, want: true},
		{name: "exec pointer", runner: &Exec{}, want: true},
		{name: "dedup wrapping exec", runner: NewDedup(Exec{}), want: true},
		{name: "fake runner", runner: &Fake{}, want: false},
		{name: "dedup wrapping fake", runner: NewDedup(&Fake{}), want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := IsExec(tc.runner); got != tc.want {
				t.Errorf("IsExec(%T) = %v, want %v", tc.runner, got, tc.want)
			}
		})
	}
}

func TestDedupCoalescesConcurrentAndSubsequentCalls(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	gate := make(chan struct{})
	started := make(chan struct{}, 1)

	d := NewDedup(funcRunner{fn: func(_ context.Context, cmd Cmd) (Result, error) {
		n := calls.Add(1)
		if n == 1 {
			started <- struct{}{}
			<-gate
		}
		return Result{Stdout: []byte("ok:" + cmd.Args[0])}, nil
	}})

	cmd := Cmd{Args: []string{"brew", "services", "list", "--json"}, Env: []string{"PATH=/usr/bin"}}
	var wg sync.WaitGroup
	results := make([]Result, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Go(func() {
			results[i], errs[i] = d.Run(t.Context(), cmd)
		})
	}
	<-started
	close(gate)
	wg.Wait()

	for i := range 2 {
		if errs[i] != nil || string(results[i].Stdout) != "ok:brew" {
			t.Fatalf("caller %d: res=%+v err=%v", i, results[i], errs[i])
		}
	}
	// Third call after completion hits cached result.
	res, err := d.Run(t.Context(), cmd)
	if err != nil || string(res.Stdout) != "ok:brew" {
		t.Fatalf("third call: res=%+v err=%v", res, err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("underlying calls = %d, want 1", got)
	}

	// Distinct args run separately.
	res2, err := d.Run(t.Context(), Cmd{Args: []string{"brew", "--prefix"}, Env: []string{"PATH=/usr/bin"}})
	if err != nil || string(res2.Stdout) != "ok:brew" {
		t.Fatalf("distinct call: res=%+v err=%v", res2, err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("underlying calls after distinct cmd = %d, want 2", got)
	}
}

func TestDedupEvictsCanceledEntry(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	d := NewDedup(funcRunner{fn: func(ctx context.Context, _ Cmd) (Result, error) {
		if calls.Add(1) == 1 {
			<-ctx.Done()
			return Result{}, ctx.Err()
		}
		return Result{Stdout: []byte("recovered")}, nil
	}})

	cmd := Cmd{Args: []string{"slow"}}
	cancelCtx, cancel := context.WithCancel(t.Context())
	go func() {
		time.Sleep(10 * time.Millisecond)
		cancel()
	}()
	if _, err := d.Run(cancelCtx, cmd); err == nil {
		t.Fatal("first canceled call succeeded unexpectedly")
	}

	res, err := d.Run(t.Context(), cmd)
	if err != nil || string(res.Stdout) != "recovered" {
		t.Fatalf("retry after cancellation: res=%+v err=%v", res, err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("calls = %d, want 2", got)
	}
}
