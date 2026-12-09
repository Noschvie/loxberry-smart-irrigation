// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package actuatortest provides a fake actuator for tests of the run
// control: it records commands, tracks which valves are physically open
// and can fail, delay or leave commands unconfirmed per zone.
package actuatortest

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/Noschvie/loxberry-smart-irrigation/internal/actuator"
)

// Call is one command.
type Call struct {
	Zone int64
	On   bool
}

func (c Call) String() string {
	if c.On {
		return fmt.Sprintf("%d:ON", c.Zone)
	}
	return fmt.Sprintf("%d:OFF", c.Zone)
}

// Key selects the commands a behaviour applies to.
type Key struct {
	Zone int64
	On   bool
}

// Fake is a fake actuator. The zero value is not usable; use New.
type Fake struct {
	mu       sync.Mutex
	calls    []Call
	open     map[int64]bool // physical state of successful commands
	errs     map[Key]error
	feedback map[Key]actuator.Feedback
	gates    map[Key]chan struct{}
	entered  chan Call
	// MaxOpen is the highest number of valves open at the same time.
	MaxOpen int
	changed chan struct{}
}

// New returns a fake actuator.
func New() *Fake {
	return &Fake{
		open: map[int64]bool{}, errs: map[Key]error{}, feedback: map[Key]actuator.Feedback{},
		gates: map[Key]chan struct{}{}, entered: make(chan Call, 64), changed: make(chan struct{}),
	}
}

// Fail makes the commands of k fail with err (nil: succeed again).
func (f *Fake) Fail(k Key, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		delete(f.errs, k)
	} else {
		f.errs[k] = err
	}
}

// SetFeedback sets the feedback of successful commands of k.
func (f *Fake) SetFeedback(k Key, fb actuator.Feedback) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.feedback[k] = fb
}

// Gate blocks the commands of k until the returned function is called.
// Entered reports when a command reached the gate.
func (f *Fake) Gate(k Key) (open func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := make(chan struct{})
	f.gates[k] = c
	var once sync.Once
	return func() {
		once.Do(func() {
			f.mu.Lock()
			delete(f.gates, k)
			f.mu.Unlock()
			close(c)
		})
	}
}

// Entered receives every command when it starts.
func (f *Fake) Entered() <-chan Call { return f.entered }

// Switch records the command and applies the configured behaviour.
func (f *Fake) Switch(ctx context.Context, z actuator.Zone, on bool) (actuator.Result, error) {
	k := Key{z.ID, on}
	select {
	case f.entered <- Call{z.ID, on}:
	default:
	}
	f.mu.Lock()
	gate := f.gates[k]
	f.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return actuator.Result{}, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, Call{z.ID, on})
	close(f.changed)
	f.changed = make(chan struct{})
	if err := f.errs[k]; err != nil {
		return actuator.Result{}, err
	}
	if on {
		f.open[z.ID] = true
	} else {
		delete(f.open, z.ID)
	}
	f.MaxOpen = max(f.MaxOpen, len(f.open))
	return actuator.Result{Feedback: f.feedback[k]}, nil
}

// Calls returns the recorded commands.
func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Call(nil), f.calls...)
}

// Open returns the valves open after the successful commands.
func (f *Fake) Open() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []int64
	for id := range f.open {
		out = append(out, id)
	}
	return out
}

// MaxOpenValves returns the highest number of valves open at once.
func (f *Fake) MaxOpenValves() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.MaxOpen
}

// WaitCalls waits until at least n commands were recorded.
func (f *Fake) WaitCalls(n int, timeout time.Duration) ([]Call, error) {
	deadline := time.After(timeout)
	for {
		f.mu.Lock()
		calls, changed := append([]Call(nil), f.calls...), f.changed
		f.mu.Unlock()
		if len(calls) >= n {
			return calls, nil
		}
		select {
		case <-changed:
		case <-deadline:
			return calls, fmt.Errorf("%d commands after %s, want %d: %v", len(calls), timeout, n, calls)
		}
	}
}
