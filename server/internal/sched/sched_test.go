package sched

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// newTestScheduler builds a scheduler whose log lines land in the test log, so
// a failing case shows the same lifecycle lines an operator would see.
func newTestScheduler(t *testing.T, opts Options) *Scheduler {
	t.Helper()
	opts.Logf = t.Logf
	return New(opts)
}

// waitFor polls cond until it holds or the deadline passes; timing assertions
// live in individual tests, this only keeps them from hanging the suite.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("condition not met within 2s")
}

func TestDefaults(t *testing.T) {
	s := New(Options{})
	if s.opts.Spread != DefaultSpread {
		t.Fatalf("Spread = %v, want %v", s.opts.Spread, DefaultSpread)
	}
	if s.opts.Backoff != DefaultBackoff || s.opts.MaxBackoff != DefaultMaxBackoff {
		t.Fatalf("backoff = %v/%v, want %v/%v", s.opts.Backoff, s.opts.MaxBackoff, DefaultBackoff, DefaultMaxBackoff)
	}
	if s.opts.Logf == nil {
		t.Fatal("Logf default not applied")
	}
	// MaxBackoff below Backoff would make the doubling loop regress the delay.
	if got := New(Options{Backoff: time.Minute, MaxBackoff: time.Second}).opts.MaxBackoff; got != time.Minute {
		t.Fatalf("MaxBackoff = %v, want it raised to Backoff", got)
	}
}

func TestAddValidatesJobs(t *testing.T) {
	cases := []struct {
		name string
		add  func(*Scheduler)
	}{
		{"empty name", func(s *Scheduler) { s.Add(Job{Run: func(context.Context) {}}) }},
		{"nil run", func(s *Scheduler) { s.Add(Job{Name: "x"}) }},
		{"negative interval", func(s *Scheduler) {
			s.Add(Job{Name: "x", Interval: -time.Second, Run: func(context.Context) {}})
		}},
		{"duplicate name", func(s *Scheduler) {
			s.Add(Job{Name: "x", Run: func(context.Context) {}})
			s.Add(Job{Name: "x", Run: func(context.Context) {}})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertPanics(t, func() { tc.add(newTestScheduler(t, Options{})) })
		})
	}
}

func TestAddAfterStartPanics(t *testing.T) {
	s := newTestScheduler(t, Options{Spread: time.Millisecond})
	s.Add(Job{Name: "a", Run: func(ctx context.Context) { <-ctx.Done() }})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Start(ctx)
	assertPanics(t, func() { s.Add(Job{Name: "late", Run: func(context.Context) {}}) })
}

func TestStartTwicePanics(t *testing.T) {
	s := newTestScheduler(t, Options{Spread: time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Start(ctx)
	assertPanics(t, func() { s.Start(ctx) })
}

func assertPanics(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	fn()
}

// TestStartRunsEveryJob is the basic contract: registration order is start
// order, and every job is entered.
func TestStartRunsEveryJob(t *testing.T) {
	s := newTestScheduler(t, Options{Spread: time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	seen := make([]string, 0, 3)
	for _, name := range []string{"a", "b", "c"} {
		name := name
		s.Add(Job{Name: name, Interval: time.Second, Run: func(ctx context.Context) {
			mu.Lock()
			seen = append(seen, name)
			mu.Unlock()
			<-ctx.Done()
		}})
	}
	if got := s.Names(); len(got) != 3 || got[0] != "a" || got[2] != "c" {
		t.Fatalf("Names() = %v", got)
	}
	s.Start(ctx)
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(seen) == 3
	})
	cancel()
	s.Wait()
}

// TestStartStaggersJobs pins the cold-start gap: with 26 real loops all firing
// their first tick at t=0, the single SQLite writer sees every sweep at once.
func TestStartStaggersJobs(t *testing.T) {
	const spread = 20 * time.Millisecond
	s := newTestScheduler(t, Options{Spread: spread})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	starts := make([]time.Time, 0, 3)
	for _, name := range []string{"a", "b", "c"} {
		s.Add(Job{Name: name, Interval: time.Second, Run: func(ctx context.Context) {
			mu.Lock()
			starts = append(starts, time.Now())
			mu.Unlock()
			<-ctx.Done()
		}})
	}
	s.Start(ctx)
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(starts) == 3
	})

	mu.Lock()
	defer mu.Unlock()
	if !starts[0].Before(starts[1]) || !starts[1].Before(starts[2]) {
		t.Fatalf("jobs did not start in registration order: %v", starts)
	}
	// Two slots must have elapsed between the first and the last start. The
	// bound is loose (1.5 slots) so a loaded CI box does not flake the check
	// while still catching a scheduler that starts everything at once.
	if gap := starts[2].Sub(starts[0]); gap < 2*spread*3/4 {
		t.Fatalf("stagger gap = %v, want >= %v", gap, 2*spread*3/4)
	}
	cancel()
	s.Wait()
}

// TestPanicIsRecoveredAndRestarted is the isolation contract: a panicking loop
// no longer kills the process, it is retried with backoff until it sticks.
func TestPanicIsRecoveredAndRestarted(t *testing.T) {
	s := newTestScheduler(t, Options{
		Spread: time.Millisecond, Backoff: 5 * time.Millisecond, MaxBackoff: 20 * time.Millisecond,
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var calls atomic.Int64
	recovered := make(chan struct{})
	s.Add(Job{Name: "boom", Interval: time.Second, Run: func(ctx context.Context) {
		if calls.Add(1) <= 2 {
			panic("boom")
		}
		close(recovered)
		<-ctx.Done()
	}})
	s.Start(ctx)

	select {
	case <-recovered:
	case <-time.After(2 * time.Second):
		t.Fatal("job was not restarted after panicking")
	}
	cancel()
	s.Wait()

	st := s.Stats()
	if len(st) != 1 {
		t.Fatalf("Stats() = %v", st)
	}
	if st[0].Panics != 2 {
		t.Fatalf("Panics = %d, want 2", st[0].Panics)
	}
	if st[0].Starts != 3 {
		t.Fatalf("Starts = %d, want 3 (two panics + one clean run)", st[0].Starts)
	}
	if !st[0].Done {
		t.Fatal("Done = false, want true after the clean run drained on cancel")
	}
}

// TestNormalReturnIsFinal: loops disable themselves (interval<=0, feature off)
// by returning, and that must not be mistaken for a crash-loop.
func TestNormalReturnIsFinal(t *testing.T) {
	s := newTestScheduler(t, Options{Spread: time.Millisecond})
	s.Add(Job{Name: "disabled", Run: func(context.Context) {}})
	s.Start(context.Background())
	s.Wait()

	st := s.Stats()[0]
	if st.Starts != 1 || st.Panics != 0 || !st.Done {
		t.Fatalf("Stats() = %+v, want one clean run and no restart", st)
	}
}

// TestCancelBeforeSlotSkipsJob: a shutdown during the stagger must not start
// jobs that have not had their slot yet.
func TestCancelBeforeSlotSkipsJob(t *testing.T) {
	s := newTestScheduler(t, Options{Spread: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var ran atomic.Bool
	s.Add(Job{Name: "later", Run: func(context.Context) { ran.Store(true) }})
	s.Start(ctx)
	s.Wait()

	if ran.Load() {
		t.Fatal("job ran although ctx was already cancelled")
	}
	if st := s.Stats()[0]; st.Starts != 0 {
		t.Fatalf("Starts = %d, want 0", st.Starts)
	}
}

// TestWaitReturnsAfterCancel: shutdown must not hang on jobs parked in ctx.Done.
func TestWaitReturnsAfterCancel(t *testing.T) {
	s := newTestScheduler(t, Options{Spread: time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())

	var mu sync.Mutex
	entered := 0
	for _, name := range []string{"a", "b"} {
		s.Add(Job{Name: name, Run: func(ctx context.Context) {
			mu.Lock()
			entered++
			mu.Unlock()
			<-ctx.Done()
		}})
	}
	s.Start(ctx)
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return entered == 2
	})
	cancel()

	done := make(chan struct{})
	go func() { s.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Wait did not return after cancel")
	}
}

func TestStatsSnapshotBeforeStart(t *testing.T) {
	s := newTestScheduler(t, Options{})
	s.Add(Job{Name: "a", Interval: 3 * time.Second, Run: func(context.Context) {}})
	if st := s.Stats(); len(st) != 1 || st[0].Name != "a" || st[0].Starts != 0 || st[0].Done {
		t.Fatalf("Stats() = %+v", st)
	}
	if got := s.Names(); len(got) != 1 || got[0] != "a" {
		t.Fatalf("Names() = %v", got)
	}
}
