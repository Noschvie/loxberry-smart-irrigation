// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package scheduler

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Noschvie/loxberry-smart-irrigation/internal/clock"
)

// MaxSleep is the longest single wait for a due time: the scheduler looks
// at the wall clock at least once a minute, so a changed system time or a
// suspended host delays a job by at most this much.
const MaxSleep = time.Minute

// MaxLate: a due time noticed later than this (host suspended, clock set
// forward) is skipped, not run late.
const MaxLate = 5 * time.Minute

// Job is a named, recurring task.
type Job struct {
	Name string
	Spec Spec
	// Run is called at every due time on its own goroutine; runs of the
	// same job may overlap if one takes longer than the interval. A run
	// keeps going when its job is replaced or removed; ctx is cancelled
	// when the scheduler closes.
	Run func(ctx context.Context, due time.Time)
}

type entry struct {
	job    Job
	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	next   time.Time
}

// Scheduler runs jobs at their due times on a clock.
type Scheduler struct {
	clk clock.Clock
	log *slog.Logger

	mu     sync.Mutex
	jobs   map[string]*entry
	ctx    context.Context
	cancel context.CancelFunc
	runs   sync.WaitGroup
	closed bool
}

// New returns a scheduler without jobs; nil arguments take the real clock
// and no logging.
func New(clk clock.Clock, log *slog.Logger) *Scheduler {
	if clk == nil {
		clk = clock.Real{}
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Scheduler{clk: clk, log: log, jobs: map[string]*entry{}, ctx: ctx, cancel: cancel}
}

// Set adds a job or replaces the job of the same name. Runs already
// started by the old job are cancelled.
func (s *Scheduler) Set(j Job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if old := s.jobs[j.Name]; old != nil {
		old.cancel()
	}
	ctx, cancel := context.WithCancel(s.ctx)
	e := &entry{job: j, cancel: cancel, done: make(chan struct{})}
	s.jobs[j.Name] = e
	go s.loop(ctx, e)
}

// Remove removes the job name, if any.
func (s *Scheduler) Remove(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.jobs[name]; e != nil {
		e.cancel()
		delete(s.jobs, name)
	}
}

// Names returns the names of the jobs with prefix, sorted.
func (s *Scheduler) Names(prefix string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for n := range maps.Keys(s.jobs) {
		if strings.HasPrefix(n, prefix) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// Next returns the next due time of every job.
func (s *Scheduler) Next() map[string]time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]time.Time, len(s.jobs))
	for n, e := range s.jobs {
		e.mu.Lock()
		out[n] = e.next
		e.mu.Unlock()
	}
	return out
}

// Close stops every job, cancels running ones and waits for them until
// ctx is done.
func (s *Scheduler) Close(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	s.cancel()
	s.jobs = map[string]*entry{}
	s.mu.Unlock()
	done := make(chan struct{})
	go func() { s.runs.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Scheduler) loop(ctx context.Context, e *entry) {
	defer close(e.done)
	// last is the due time that ran last; a due time runs once even if
	// the wall clock is set back.
	var last time.Time
	for {
		from := s.clk.Now()
		if from.Before(last) {
			from = last
		}
		due := e.job.Spec.Next(from)
		if due.IsZero() {
			s.log.Error("job has no next due time", "job", e.job.Name)
			return
		}
		e.mu.Lock()
		e.next = due
		e.mu.Unlock()
		s.log.Debug("job scheduled", "job", e.job.Name, "due", due.Format(time.RFC3339))
		for {
			wait := due.Sub(s.clk.Now())
			if wait <= 0 {
				break
			}
			if clock.Sleep(ctx, s.clk, min(wait, MaxSleep)) != nil {
				return
			}
		}
		last = due
		if late := s.clk.Now().Sub(due); late > MaxLate {
			s.log.Warn("job missed", "job", e.job.Name, "due", due.Format(time.RFC3339), "late", late.String())
			continue
		}
		s.runs.Add(1)
		go func() {
			defer s.runs.Done()
			s.log.Info("job due", "job", e.job.Name, "due", due.Format(time.RFC3339))
			e.job.Run(s.ctx, due)
		}()
	}
}
