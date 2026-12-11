// Package sched runs the panel's long-lived background loops from one registry.
//
// Why this package exists (P0 hardening): cmd/ferry used to issue every loop as
// a bare `go x.Loop(ctx, ...)` back to back — 26 of them. That left two gaps
// that no single loop package could close, because they are properties of the
// launch site rather than of any one loop:
//
//   - every loop fired its first tick at process start at once, so the initial
//     sweeps (cost, retention, audit, notify, order, recon, ...) all raced for
//     the same single SQLite writer at the same instant; and
//   - a panic in any one loop took the whole control plane down with it, since
//     a goroutine panic is unrecoverable process-wide unless it is caught at
//     the launch site.
//
// The scheduler therefore owns exactly three cross-cutting concerns and leaves
// the loops themselves untouched: staggered starts (Spread), panic isolation
// with an exponential restart backoff, and a registry whose started/panicked/
// done state can be asserted in tests.
//
// A Job keeps the existing loop signature: Run blocks until ctx is cancelled,
// or returns early when the loop decides it is disabled (interval<=0, feature
// off). A normal return is final and is never restarted.
package sched

import (
	"context"
	"log"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

// Defaults applied when an Options field is left zero.
const (
	// DefaultSpread spaces consecutive job starts. 26 loops at 150ms spread
	// the cold start over ~4s: enough to separate the first ticks, small
	// enough to finish before any of the loops' own timers first fire.
	DefaultSpread = 150 * time.Millisecond
	// DefaultBackoff is the first restart delay after a panic; it doubles on
	// each consecutive panic up to DefaultMaxBackoff.
	DefaultBackoff = time.Second
	// DefaultMaxBackoff caps the restart delay so a permanently broken loop
	// still retries about twice a minute instead of spinning.
	DefaultMaxBackoff = 30 * time.Second
)

// Job is one long-lived background loop.
type Job struct {
	// Name identifies the job in logs and stats. Required and unique.
	Name string
	// Interval is the loop's own tick period. It does not schedule anything
	// here (Run owns its ticker); it is carried for logs and stats so a job
	// line reports the cadence the loop actually runs at.
	Interval time.Duration
	// Run blocks until ctx is cancelled. Returning normally means the loop is
	// finished for good (disabled, or it drained on shutdown) and it is not
	// restarted.
	Run func(ctx context.Context)
}

// Options tunes the scheduler. Zero values fall back to the Default* constants.
type Options struct {
	// Logf receives lifecycle and panic lines; defaults to log.Printf.
	Logf func(format string, args ...any)
	// Spread spaces consecutive job starts so the first ticks do not collide.
	Spread time.Duration
	// Backoff is the first restart delay after a panic.
	Backoff time.Duration
	// MaxBackoff caps the restart delay.
	MaxBackoff time.Duration
}

// Stats is a per-job snapshot taken by Scheduler.Stats.
type Stats struct {
	Name   string
	Starts int64 // times Run was entered, including restarts after a panic
	Panics int64 // times Run panicked (the job is restarted until ctx is done)
	Done   bool  // Run returned normally and will not be restarted
}

// counters holds one job's live state; atomics keep Stats race-free while the
// supervised goroutine is running.
type counters struct {
	starts atomic.Int64
	panics atomic.Int64
	done   atomic.Bool
}

// Scheduler is a registry of long-lived jobs. The zero value is not usable:
// construct it with New, register with Add, then start it once with Start.
type Scheduler struct {
	opts Options
	logf func(string, ...any)

	mu      sync.Mutex
	jobs    []Job
	order   []string
	state   map[string]*counters
	started bool

	wg sync.WaitGroup
}

// New returns an empty scheduler with defaults filled in.
func New(opts Options) *Scheduler {
	if opts.Logf == nil {
		opts.Logf = log.Printf
	}
	if opts.Spread <= 0 {
		opts.Spread = DefaultSpread
	}
	if opts.Backoff <= 0 {
		opts.Backoff = DefaultBackoff
	}
	if opts.MaxBackoff <= 0 {
		opts.MaxBackoff = DefaultMaxBackoff
	}
	if opts.MaxBackoff < opts.Backoff {
		opts.MaxBackoff = opts.Backoff
	}
	return &Scheduler{
		opts:  opts,
		logf:  opts.Logf,
		state: make(map[string]*counters),
	}
}

// Add registers a job. Registration order is preserved and becomes the start
// order (each job starts one Spread slot after the previous one). Add panics on
// a programming error — empty or duplicate name, nil Run, negative interval, or
// a call after Start — because the wiring in cmd/ferry is static and a bad
// registration should fail loudly at boot rather than silently drop a loop.
func (s *Scheduler) Add(j Job) {
	if j.Name == "" {
		panic("sched: job without a name")
	}
	if j.Run == nil {
		panic("sched: job " + j.Name + " has no Run")
	}
	if j.Interval < 0 {
		panic("sched: job " + j.Name + " has a negative interval")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		panic("sched: Add(" + j.Name + ") after Start")
	}
	if _, dup := s.state[j.Name]; dup {
		panic("sched: duplicate job " + j.Name)
	}
	s.state[j.Name] = &counters{}
	s.jobs = append(s.jobs, j)
	s.order = append(s.order, j.Name)
}

// Names returns the registered job names in registration order.
func (s *Scheduler) Names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.order...)
}

// Stats returns a snapshot in registration order.
func (s *Scheduler) Stats() []Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Stats, 0, len(s.order))
	for _, name := range s.order {
		c := s.state[name]
		out = append(out, Stats{
			Name:   name,
			Starts: c.starts.Load(),
			Panics: c.panics.Load(),
			Done:   c.done.Load(),
		})
	}
	return out
}

// Start launches every registered job and returns immediately. Each job begins
// one Spread slot after the previous one, so the cold start does not serialize
// 26 first ticks onto the single SQLite writer.
//
// If a job's Run panics, the panic is recovered, logged with its stack, and the
// job is restarted after Backoff (doubling up to MaxBackoff) for as long as ctx
// is alive, so one broken loop can no longer take the control plane down.
//
// Start is single-shot and panics if called twice.
func (s *Scheduler) Start(ctx context.Context) {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		panic("sched: Start called twice")
	}
	s.started = true
	jobs := append([]Job(nil), s.jobs...)
	state := make([]*counters, len(jobs))
	for i, j := range jobs {
		state[i] = s.state[j.Name]
	}
	s.mu.Unlock()

	for i, j := range jobs {
		delay := time.Duration(i) * s.opts.Spread
		s.wg.Add(1)
		go s.supervise(ctx, j, state[i], delay)
	}
}

// Wait blocks until every job has returned, which normally means ctx was
// cancelled first. Callers that want an orderly shutdown can Wait after
// cancelling; loops that block indefinitely keep Wait blocked, so it is not on
// the fatal path of the process.
func (s *Scheduler) Wait() { s.wg.Wait() }

// supervise owns one job for the lifetime of ctx: stagger, run, and on panic
// log + back off + retry. It returns when the job returns normally or when ctx
// is cancelled mid-slot/mid-backoff.
func (s *Scheduler) supervise(ctx context.Context, j Job, c *counters, delay time.Duration) {
	defer s.wg.Done()
	if delay > 0 {
		s.logf("sched: job %q starts in %s (interval %s)", j.Name, delay, j.Interval)
	}
	if !sleepCtx(ctx, delay) {
		return
	}
	backoff := s.opts.Backoff
	for {
		if ctx.Err() != nil {
			return
		}
		panicked := guardedRun(ctx, j, s.logf)
		c.starts.Add(1)
		if !panicked {
			c.done.Store(true)
			s.logf("sched: job %q returned (interval %s)", j.Name, j.Interval)
			return
		}
		c.panics.Add(1)
		s.logf("sched: job %q panicked, restarting in %s", j.Name, backoff)
		if !sleepCtx(ctx, backoff) {
			return
		}
		if backoff *= 2; backoff > s.opts.MaxBackoff {
			backoff = s.opts.MaxBackoff
		}
	}
}

// guardedRun enters j.Run with panic recovery and reports whether it panicked.
// The stack is logged because the loop's own log lines (if any) stopped at the
// panic point and the operator needs the site.
func guardedRun(ctx context.Context, j Job, logf func(string, ...any)) (panicked bool) {
	defer func() {
		if r := recover(); r != nil {
			panicked = true
			logf("sched: job %q panicked: %v\n%s", j.Name, r, debug.Stack())
		}
	}()
	j.Run(ctx)
	return false
}

// sleepCtx waits for d or for ctx cancellation, reporting false when cancelled
// so callers can unwind instead of starting a doomed run.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
