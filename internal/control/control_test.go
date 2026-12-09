// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package control

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Noschvie/loxberry-smart-irrigation/internal/actuator"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/actuator/actuatortest"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/clock"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/store"
)

const wait = 5 * time.Second

type tenv struct {
	t     *testing.T
	db    *store.Store
	act   *actuatortest.Fake
	clk   *clock.Fake
	c     *Controller
	zones []int64
}

func newEnv(t *testing.T, nZones int) *tenv {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "irrigation.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	e := &tenv{t: t, db: db, act: actuatortest.New(), clk: clock.NewFake(time.Date(2026, 6, 1, 6, 0, 0, 0, time.UTC))}
	for i := range nZones {
		m, out := store.MethodLoxone, fmt.Sprintf("VI_%d", i)
		id, err := db.CreateZone(ctx, store.NewZone{Name: fmt.Sprintf("Zone %d", i),
			Control: store.ZoneControl{Method: &m, LoxoneOutput: &out}})
		if err != nil {
			t.Fatal(err)
		}
		e.zones = append(e.zones, id)
	}
	e.c = New(Options{Store: db, Actuators: e.act, Clock: e.clk})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		_ = e.c.Close(ctx)
	})
	return e
}

// calls waits for n commands and compares them with want.
func (e *tenv) calls(want ...string) {
	e.t.Helper()
	got, err := e.act.WaitCalls(len(want), wait)
	if err != nil {
		e.t.Fatal(err)
	}
	if len(got) != len(want) {
		e.t.Fatalf("commands %v, want %v", got, want)
	}
	for i := range want {
		if got[i].String() != want[i] {
			e.t.Fatalf("commands %v, want %v", got, want)
		}
	}
}

// noMoreCalls checks that no command follows the n recorded ones.
func (e *tenv) noMoreCalls(n int) {
	e.t.Helper()
	if got, err := e.act.WaitCalls(n+1, 50*time.Millisecond); err == nil {
		e.t.Fatalf("unexpected command after %d: %v", n, got)
	}
}

func (e *tenv) timers(n int) {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	if err := e.clk.WaitTimers(ctx, n); err != nil {
		e.t.Fatalf("waiting for %d timers (pending %d): %v", n, e.clk.Pending(), err)
	}
}

func (e *tenv) active(id int64) bool {
	e.t.Helper()
	z, _, err := e.db.ZoneTarget(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return z.Active
}

func (e *tenv) waitRun(id string) RunStatus {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	st, err := e.c.Wait(ctx, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return st
}

func c(id int64, on bool) string { return actuatortest.Call{Zone: id, On: on}.String() }

var manual = Trigger{Type: "manual", Source: "test"}

func TestStartZoneRunsForDuration(t *testing.T) {
	e := newEnv(t, 1)
	a := e.zones[0]
	res, err := e.c.StartZone(a, 10*time.Minute, manual)
	if err != nil {
		t.Fatal(err)
	}
	if res.Feedback != actuator.NoFeedback || res.RunID == "" {
		t.Fatalf("result %+v", res)
	}
	if !e.active(a) {
		t.Fatal("zone not stored as active")
	}
	e.timers(1)
	e.clk.Advance(9 * time.Minute)
	e.noMoreCalls(1)
	e.clk.Advance(time.Minute)
	e.calls(c(a, true), c(a, false))
	st := e.waitRun(res.RunID)
	if st.State != RunCompleted || st.Steps[0].State != StepDone {
		t.Fatalf("run %+v", st)
	}
	if e.active(a) {
		t.Fatal("zone still active")
	}
	hist, err := e.db.History(context.Background(), 10, fmt.Sprint(a))
	if err != nil {
		t.Fatal(err)
	}
	if len(hist) != 2 {
		t.Fatalf("history entries %d, want start and stop", len(hist))
	}
}

func TestInterlockSwitchesPreviousZoneOff(t *testing.T) {
	e := newEnv(t, 2)
	a, b := e.zones[0], e.zones[1]
	ra, err := e.c.StartZone(a, 10*time.Minute, manual)
	if err != nil {
		t.Fatal(err)
	}
	e.timers(1)
	if _, err := e.c.StartZone(b, 30*time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	e.calls(c(a, true), c(a, false), c(b, true))
	if st := e.waitRun(ra.RunID); st.Steps[0].State != StepInterrupted {
		t.Fatalf("run of A: %+v", st)
	}
	if e.active(a) || !e.active(b) {
		t.Fatal("stored state: want A inactive, B active")
	}
	if got := e.c.OpenZones(); !slices.Equal(got, []int64{b}) {
		t.Fatalf("open zones %v", got)
	}
}

func TestInterlockFailingOffPreventsStart(t *testing.T) {
	e := newEnv(t, 2)
	a, b := e.zones[0], e.zones[1]
	if _, err := e.c.StartZone(a, 10*time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	e.act.Fail(actuatortest.Key{Zone: a, On: false}, errors.New("HTTP 500"))
	_, err := e.c.StartZone(b, 10*time.Minute, manual)
	var serr *SwitchError
	if !errors.As(err, &serr) || !serr.Interlock || serr.ZoneID != a {
		t.Fatalf("error %v, want interlock error of zone A", err)
	}
	e.calls(c(a, true), c(a, false))
	e.noMoreCalls(2)
	if e.active(b) {
		t.Fatal("B stored as active")
	}
	if got := e.c.OpenZones(); !slices.Equal(got, []int64{a}) {
		t.Fatalf("open zones %v, want A (state unknown)", got)
	}
}

func TestInterlockUnconfirmedOffPreventsStart(t *testing.T) {
	e := newEnv(t, 2)
	a, b := e.zones[0], e.zones[1]
	if _, err := e.c.StartZone(a, 10*time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	e.act.SetFeedback(actuatortest.Key{Zone: a, On: false}, actuator.Unconfirmed)
	_, err := e.c.StartZone(b, 10*time.Minute, manual)
	if !errors.Is(err, ErrUnconfirmedOff) {
		t.Fatalf("error %v, want %v", err, ErrUnconfirmedOff)
	}
	e.noMoreCalls(2)
}

func TestFailedStartSwitchesOffAgain(t *testing.T) {
	e := newEnv(t, 1)
	a := e.zones[0]
	e.act.Fail(actuatortest.Key{Zone: a, On: true}, errors.New("timeout"))
	_, err := e.c.StartZone(a, 10*time.Minute, manual)
	var serr *SwitchError
	if !errors.As(err, &serr) || !serr.On {
		t.Fatalf("error %v, want switch error", err)
	}
	e.calls(c(a, true), c(a, false))
	if e.active(a) || len(e.c.OpenZones()) != 0 {
		t.Fatal("zone active after failed start")
	}
	if e.clk.Pending() != 0 {
		t.Fatal("timer left after failed start")
	}
}

func TestNotSentErrorKeepsState(t *testing.T) {
	e := newEnv(t, 2)
	a, b := e.zones[0], e.zones[1]
	// Stopping a zone without target fails without sending anything; it must
	// not block other zones.
	e.act.Fail(actuatortest.Key{Zone: a, On: false}, fmt.Errorf("Tasmota: %w", actuator.ErrNoTarget))
	if _, err := e.c.StopZone(context.Background(), a, manual); err == nil {
		t.Fatal("stop without target succeeded")
	}
	if len(e.c.OpenZones()) != 0 {
		t.Fatalf("open zones %v after a command that was not sent", e.c.OpenZones())
	}
	if _, err := e.c.StartZone(b, time.Minute, manual); err != nil {
		t.Fatal(err)
	}
}

func TestUnconfirmedStart(t *testing.T) {
	e := newEnv(t, 1)
	a := e.zones[0]
	e.act.SetFeedback(actuatortest.Key{Zone: a, On: true}, actuator.Unconfirmed)
	res, err := e.c.StartZone(a, 10*time.Minute, manual)
	if err != nil || res.Feedback != actuator.Unconfirmed {
		t.Fatalf("result %+v, %v; want unconfirmed success", res, err)
	}
	// No device report: the stored state is not claimed.
	if e.active(a) {
		t.Fatal("zone stored as active without confirmation")
	}
	if got := e.c.OpenZones(); !slices.Equal(got, []int64{a}) {
		t.Fatalf("open zones %v", got)
	}
}

func TestStopDuringStart(t *testing.T) {
	e := newEnv(t, 1)
	a := e.zones[0]
	open := e.act.Gate(actuatortest.Key{Zone: a, On: true})
	type result struct {
		res StartResult
		err error
	}
	started := make(chan result, 1)
	go func() {
		r, err := e.c.StartZone(a, 10*time.Minute, manual)
		started <- result{r, err}
	}()
	<-e.act.Entered() // ON is in flight
	stopped := make(chan StopAllResult, 1)
	go func() {
		r, _ := e.c.StopAll(context.Background(), manual)
		stopped <- r
	}()
	time.Sleep(20 * time.Millisecond) // StopAll cancels the run and waits
	open()
	r := <-started
	if !errors.Is(r.err, ErrAborted) {
		t.Fatalf("start: %v, want %v", r.err, ErrAborted)
	}
	<-stopped
	calls := e.act.Calls()
	if calls[len(calls)-1] != (actuatortest.Call{Zone: a, On: false}) {
		t.Fatalf("commands %v: last must switch A off", calls)
	}
	if len(e.act.Open()) != 0 || len(e.c.OpenZones()) != 0 || e.active(a) {
		t.Fatal("valve left open after stop during start")
	}
	if e.clk.Pending() != 0 {
		t.Fatal("timer left")
	}
}

func seqSpec(kind Kind, pause time.Duration, steps ...Step) RunSpec {
	return RunSpec{Kind: kind, SequenceID: 7, Steps: steps, Pause: pause,
		Start: Trigger{Type: "sequence", Source: "test"}, Stop: Trigger{Type: "sequence", Source: "test"}}
}

func TestSequenceStepsAndPause(t *testing.T) {
	e := newEnv(t, 2)
	a, b := e.zones[0], e.zones[1]
	id, err := e.c.StartRun(seqSpec(KindSequence, time.Minute,
		Step{ZoneID: a, Duration: 5 * time.Minute}, Step{ZoneID: b, Duration: 3 * time.Minute}))
	if err != nil {
		t.Fatal(err)
	}
	e.timers(1)
	e.calls(c(a, true))
	e.clk.Advance(5 * time.Minute)
	e.calls(c(a, true), c(a, false))
	e.timers(1) // pause
	e.clk.Advance(59 * time.Second)
	e.noMoreCalls(2)
	e.clk.Advance(time.Second)
	e.calls(c(a, true), c(a, false), c(b, true))
	e.timers(1)
	e.clk.Advance(3 * time.Minute)
	e.calls(c(a, true), c(a, false), c(b, true), c(b, false))
	st := e.waitRun(id)
	if st.State != RunCompleted || st.Steps[0].State != StepDone || st.Steps[1].State != StepDone {
		t.Fatalf("run %+v", st)
	}
}

// stopInPause stops a run of kind in the pause after its first step: no
// zone may start afterwards (BE-01).
func stopInPause(t *testing.T, kind Kind, pause time.Duration) {
	e := newEnv(t, 2)
	a, b := e.zones[0], e.zones[1]
	id, err := e.c.StartRun(seqSpec(kind, pause, Step{ZoneID: a, Duration: 5 * time.Minute}, Step{ZoneID: b, Duration: 5 * time.Minute}))
	if err != nil {
		t.Fatal(err)
	}
	e.timers(1)
	e.clk.Advance(5 * time.Minute)
	e.calls(c(a, true), c(a, false))
	e.timers(1)
	res, err := e.c.StopAll(context.Background(), manual)
	if err != nil {
		t.Fatal(err)
	}
	if res.RunsStopped != 1 || res.ZonesStopped != 0 {
		t.Fatalf("stop-all %+v, want 1 run and no zone", res)
	}
	if st := e.waitRun(id); st.State != RunAborted || st.Steps[1].State != StepAborted {
		t.Fatalf("run %+v", st)
	}
	e.clk.Advance(time.Hour)
	e.noMoreCalls(2)
}

func TestStopAllInSequencePause(t *testing.T)    { stopInPause(t, KindSequence, 5*time.Second) }
func TestStopAllInDailyCheckWait(t *testing.T)   { stopInPause(t, KindDailyCheck, time.Minute) }
func TestStopAllInMoistureRunPause(t *testing.T) { stopInPause(t, KindMoisture, 5*time.Second) }

func TestStopAllDuringSequenceStep(t *testing.T) {
	e := newEnv(t, 2)
	a, b := e.zones[0], e.zones[1]
	id, err := e.c.StartRun(seqSpec(KindSequence, 0, Step{ZoneID: a, Duration: 5 * time.Minute}, Step{ZoneID: b, Duration: 5 * time.Minute}))
	if err != nil {
		t.Fatal(err)
	}
	e.timers(1)
	res, err := e.c.StopAll(context.Background(), manual)
	if err != nil || res.ZonesStopped != 1 || res.RunsStopped != 1 {
		t.Fatalf("stop-all %+v, %v", res, err)
	}
	e.waitRun(id)
	e.clk.Advance(time.Hour)
	e.calls(c(a, true), c(a, false))
	e.noMoreCalls(2)
}

func TestRepeatedStartOfSequence(t *testing.T) {
	e := newEnv(t, 2)
	a, b := e.zones[0], e.zones[1]
	spec := seqSpec(KindSequence, 0, Step{ZoneID: a, Duration: 5 * time.Minute}, Step{ZoneID: b, Duration: 5 * time.Minute})
	id1, err := e.c.StartRun(spec)
	if err != nil {
		t.Fatal(err)
	}
	e.timers(1)
	id2, err := e.c.StartRun(spec)
	if err != nil {
		t.Fatal(err)
	}
	if id1 == id2 {
		t.Fatal("two starts of a sequence share a run id")
	}
	// The second run takes valve A over; the first one ends.
	e.calls(c(a, true), c(a, true))
	if st := e.waitRun(id1); st.State != RunAborted || st.Steps[0].State != StepInterrupted {
		t.Fatalf("first run %+v, want aborted with interrupted step", st)
	}
	e.timers(1)
	res, err := e.c.StopAll(context.Background(), manual)
	if err != nil || res.RunsStopped != 1 || res.ZonesStopped != 1 {
		t.Fatalf("stop-all %+v, %v; want the second run and zone A stopped", res, err)
	}
	e.waitRun(id2)
	n := len(e.act.Calls())
	e.clk.Advance(time.Hour)
	e.noMoreCalls(n)
	if len(e.act.Open()) != 0 {
		t.Fatalf("open valves %v", e.act.Open())
	}
}

func TestManualStartEndsSequenceRun(t *testing.T) {
	e := newEnv(t, 3)
	a, b, x := e.zones[0], e.zones[1], e.zones[2]
	id, err := e.c.StartRun(seqSpec(KindSequence, 0, Step{ZoneID: a, Duration: 5 * time.Minute}, Step{ZoneID: b, Duration: 5 * time.Minute}))
	if err != nil {
		t.Fatal(err)
	}
	e.timers(1)
	if _, err := e.c.StartZone(x, 10*time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	if st := e.waitRun(id); st.State != RunAborted {
		t.Fatalf("sequence run %+v, want aborted", st)
	}
	e.calls(c(a, true), c(a, false), c(x, true))
	e.timers(1)
	e.clk.Advance(10 * time.Minute)
	e.calls(c(a, true), c(a, false), c(x, true), c(x, false))
	e.noMoreCalls(4)
}

func TestOldTimerDoesNotStopLaterRun(t *testing.T) {
	e := newEnv(t, 2)
	a, b := e.zones[0], e.zones[1]
	if _, err := e.c.StartZone(a, 10*time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	e.timers(1)
	if _, err := e.c.StartZone(b, 30*time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	r3, err := e.c.StartZone(a, 30*time.Minute, manual)
	if err != nil {
		t.Fatal(err)
	}
	e.calls(c(a, true), c(a, false), c(b, true), c(b, false), c(a, true))
	// 10 minutes: the timer of the first run of A must not stop A.
	e.timers(1)
	e.clk.Advance(10 * time.Minute)
	e.noMoreCalls(5)
	e.clk.Advance(20 * time.Minute)
	e.calls(c(a, true), c(a, false), c(b, true), c(b, false), c(a, true), c(a, false))
	if st := e.waitRun(r3.RunID); st.State != RunCompleted {
		t.Fatalf("run %+v", st)
	}
}

func TestStopZoneAbortsOwningRun(t *testing.T) {
	e := newEnv(t, 2)
	a, b := e.zones[0], e.zones[1]
	id, err := e.c.StartRun(seqSpec(KindDailyCheck, time.Minute, Step{ZoneID: a, Duration: 5 * time.Minute}, Step{ZoneID: b, Duration: 5 * time.Minute}))
	if err != nil {
		t.Fatal(err)
	}
	e.timers(1)
	if _, err := e.c.StopZone(context.Background(), a, manual); err != nil {
		t.Fatal(err)
	}
	if st := e.waitRun(id); st.State != RunAborted {
		t.Fatalf("run %+v, want aborted (E-04)", st)
	}
	e.clk.Advance(time.Hour)
	e.calls(c(a, true), c(a, false))
	e.noMoreCalls(2)
}

func TestStopAllPartialFailure(t *testing.T) {
	e := newEnv(t, 3)
	ctx := context.Background()
	a, b := e.zones[0], e.zones[1]
	// Two zones stored as active (e.g. before a restart).
	for _, id := range []int64{a, b} {
		if err := e.db.SetZoneActive(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.c.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	e.act.Fail(actuatortest.Key{Zone: b, On: false}, errors.New("HTTP 500"))
	res, err := e.c.StopAll(ctx, manual)
	if err != nil {
		t.Fatal(err)
	}
	if res.ZonesStopped != 1 || len(res.Failed) != 1 || res.Failed[0].ZoneID != b {
		t.Fatalf("stop-all %+v, want A stopped and B failed", res)
	}
	// A repeated stop retries B; once it works, nothing is left.
	e.act.Fail(actuatortest.Key{Zone: b, On: false}, nil)
	res, err = e.c.StopAll(ctx, manual)
	if err != nil || res.ZonesStopped != 1 || len(res.Failed) != 0 {
		t.Fatalf("second stop-all %+v, %v", res, err)
	}
	res, err = e.c.StopAll(ctx, manual)
	if err != nil || res.ZonesStopped != 0 || res.RunsStopped != 0 {
		t.Fatalf("third stop-all %+v, %v; want nothing left", res, err)
	}
	// A later start works as usual.
	if _, err := e.c.StartZone(e.zones[2], time.Minute, manual); err != nil {
		t.Fatal(err)
	}
}

func TestWinterLock(t *testing.T) {
	e := newEnv(t, 2)
	ctx := context.Background()
	if err := e.db.SetWinterMode(ctx, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.c.StartZone(e.zones[0], time.Minute, manual); !errors.Is(err, ErrWinterLock) {
		t.Fatalf("start: %v, want %v", err, ErrWinterLock)
	}
	id, err := e.c.StartRun(seqSpec(KindSequence, 0, Step{ZoneID: e.zones[0], Duration: time.Minute}, Step{ZoneID: e.zones[1], Duration: time.Minute}))
	if err != nil {
		t.Fatal(err)
	}
	st := e.waitRun(id)
	if st.State != RunFailed || st.Steps[0].State != StepSkipped || st.Steps[1].State != StepSkipped {
		t.Fatalf("run %+v", st)
	}
	if len(e.act.Calls()) != 0 {
		t.Fatalf("commands under winter lock: %v", e.act.Calls())
	}
}

func TestUnknownZone(t *testing.T) {
	e := newEnv(t, 0)
	if _, err := e.c.StartZone(999, time.Minute, manual); !errors.Is(err, ErrZoneNotFound) {
		t.Fatalf("start: %v", err)
	}
	if _, err := e.c.StopZone(context.Background(), 999, manual); !errors.Is(err, ErrZoneNotFound) {
		t.Fatalf("stop: %v", err)
	}
	if _, err := e.c.StartRun(RunSpec{Kind: KindSequence}); !errors.Is(err, ErrInvalidRun) {
		t.Fatalf("empty run: %v", err)
	}
}

func TestDeviceFeedback(t *testing.T) {
	e := newEnv(t, 0)
	ctx := context.Background()
	m, topic, relay := store.MethodTasmota, "garden", int64(2)
	id, err := e.db.CreateZone(ctx, store.NewZone{Name: "T", Control: store.ZoneControl{Method: &m, TasmotaTopic: &topic, TasmotaRelay: &relay}})
	if err != nil {
		t.Fatal(err)
	}
	e.c.DeviceFeedback(ctx, actuator.Report{Device: "garden", Relay: 1, On: true})
	if e.active(id) {
		t.Fatal("report of another relay changed the zone")
	}
	e.c.DeviceFeedback(ctx, actuator.Report{Device: "garden", Relay: 2, On: true})
	if !e.active(id) || !slices.Equal(e.c.OpenZones(), []int64{id}) {
		t.Fatal("ON report: zone not active/open")
	}
	e.c.DeviceFeedback(ctx, actuator.Report{Device: "garden", Relay: 2, On: false})
	if e.active(id) || len(e.c.OpenZones()) != 0 {
		t.Fatal("OFF report: zone still active/open")
	}
}

func TestCloseSwitchesOff(t *testing.T) {
	e := newEnv(t, 1)
	a := e.zones[0]
	if _, err := e.c.StartZone(a, time.Hour, manual); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	if err := e.c.Close(ctx); err != nil {
		t.Fatal(err)
	}
	e.calls(c(a, true), c(a, false))
	if _, err := e.c.StartZone(a, time.Minute, manual); !errors.Is(err, ErrClosed) {
		t.Fatalf("start after close: %v", err)
	}
}

// TestConcurrency starts, stops and stops all from many goroutines; run with
// -race. At no time may two valves be open.
func TestConcurrency(t *testing.T) {
	e := newEnv(t, 4)
	ctx := context.Background()
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rng := rand.New(rand.NewPCG(uint64(g), 1))
			for range 40 {
				z := e.zones[rng.IntN(len(e.zones))]
				switch rng.IntN(5) {
				case 0, 1:
					_, _ = e.c.StartZone(z, time.Duration(1+rng.IntN(5))*time.Minute, manual)
				case 2:
					_, _ = e.c.StartRun(seqSpec(KindSequence, time.Second, Step{ZoneID: z, Duration: time.Minute}, Step{ZoneID: e.zones[0], Duration: time.Minute}))
				case 3:
					_, _ = e.c.StopZone(ctx, z, manual)
				case 4:
					_, _ = e.c.StopAll(ctx, manual)
				}
				e.clk.Advance(time.Duration(rng.IntN(90)) * time.Second)
			}
		}()
	}
	wg.Wait()
	if _, err := e.c.StopAll(ctx, manual); err != nil {
		t.Fatal(err)
	}
	if max := e.act.MaxOpenValves(); max > 1 {
		t.Fatalf("%d valves open at the same time", max)
	}
	if len(e.act.Open()) != 0 || len(e.c.OpenZones()) != 0 {
		t.Fatalf("open after stop-all: device %v, controller %v", e.act.Open(), e.c.OpenZones())
	}
	_ = e.c.Runs()
}

func TestForgetDeletedZone(t *testing.T) {
	e := newEnv(t, 2)
	a, b := e.zones[0], e.zones[1]
	if _, err := e.c.StartZone(a, 10*time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	e.act.SetFeedback(actuatortest.Key{Zone: a, On: false}, actuator.Unconfirmed)
	if _, err := e.c.StopZone(context.Background(), a, manual); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(e.c.OpenZones(), []int64{a}) {
		t.Fatalf("open zones %v, want A unconfirmed", e.c.OpenZones())
	}
	e.c.Forget(a)
	if _, err := e.c.StartZone(b, time.Minute, manual); err != nil {
		t.Fatalf("start after forgetting A: %v", err)
	}
}

// TestSkippedSteps: steps planned as skipped (seasonal adjustment) are not
// switched, get no pause and are reported with their reason.
func TestSkippedSteps(t *testing.T) {
	e := newEnv(t, 3)
	a, b, z := e.zones[0], e.zones[1], e.zones[2]
	id, err := e.c.StartRun(seqSpec(KindSequence, time.Minute,
		Step{ZoneID: z, Skip: "Dauer zu kurz"},
		Step{ZoneID: a, Duration: 2 * time.Minute},
		Step{ZoneID: z, Skip: "Dauer zu kurz"},
		Step{ZoneID: b, Duration: 2 * time.Minute}))
	if err != nil {
		t.Fatal(err)
	}
	// No pause before the first step that runs.
	e.timers(1)
	e.calls(c(a, true))
	e.clk.Advance(2 * time.Minute)
	e.calls(c(a, true), c(a, false))
	e.timers(1) // one pause between a and b, none for the skipped step
	e.clk.Advance(time.Minute)
	e.calls(c(a, true), c(a, false), c(b, true))
	e.timers(1)
	e.clk.Advance(2 * time.Minute)
	e.calls(c(a, true), c(a, false), c(b, true), c(b, false))
	st := e.waitRun(id)
	if st.State != RunCompleted {
		t.Fatalf("run %+v", st)
	}
	for _, i := range []int{0, 2} {
		if st.Steps[i].State != StepSkipped || st.Steps[i].Error != "Dauer zu kurz" {
			t.Errorf("step %d: %+v, want skipped with reason", i, st.Steps[i])
		}
	}
}

// TestAllStepsSkipped: a run whose steps are all planned as skipped
// switches nothing and is completed.
func TestAllStepsSkipped(t *testing.T) {
	e := newEnv(t, 1)
	id, err := e.c.StartRun(seqSpec(KindSequence, time.Minute, Step{ZoneID: e.zones[0], Skip: "Saisonaler Faktor zu niedrig (0%)"}))
	if err != nil {
		t.Fatal(err)
	}
	st := e.waitRun(id)
	if st.State != RunCompleted || st.Steps[0].State != StepSkipped {
		t.Fatalf("run %+v", st)
	}
	e.noMoreCalls(0)
	if _, err := e.c.StartRun(seqSpec(KindSequence, 0, Step{ZoneID: e.zones[0]})); !errors.Is(err, ErrInvalidRun) {
		t.Errorf("step without duration and reason: %v, want ErrInvalidRun", err)
	}
}

// A global stop also ends runs that were being prepared (weather check of
// an automation): a run prepared before the stop does not start, a run
// prepared after it starts normally, and a single stop does not count.
func TestStopAllDuringPreparation(t *testing.T) {
	e := newEnv(t, 1)
	a := e.zones[0]
	spec := seqSpec(KindDailyCheck, 0, Step{ZoneID: a, Duration: 5 * time.Minute})
	spec.Generation = e.c.StopGeneration()
	if _, err := e.c.StopAll(context.Background(), manual); err != nil {
		t.Fatal(err)
	}
	if _, err := e.c.StartRun(spec); !errors.Is(err, ErrAborted) {
		t.Fatalf("run prepared before stop-all: %v, want ErrAborted", err)
	}
	if runs := e.c.Runs(); len(runs) != 0 {
		t.Fatalf("runs %+v", runs)
	}
	e.noMoreCalls(0)

	// A repeated stop and a later, independently prepared run.
	if _, err := e.c.StopAll(context.Background(), manual); err != nil {
		t.Fatal(err)
	}
	spec.Generation = e.c.StopGeneration()
	if _, err := e.c.StopZone(context.Background(), a, manual); err != nil {
		t.Fatal(err)
	}
	id, err := e.c.StartRun(spec)
	if err != nil {
		t.Fatalf("run prepared after stop-all: %v", err)
	}
	e.timers(1)
	e.clk.Advance(5 * time.Minute)
	if st := e.waitRun(id); st.State != RunCompleted {
		t.Fatalf("run %+v", st)
	}
	e.calls(c(a, false), c(a, true), c(a, false))
}

// While a global stop runs (here: its OFF command hangs), every start is
// rejected with ErrStopInProgress; afterwards starts work again.
func TestStartsRejectedDuringStopAll(t *testing.T) {
	e := newEnv(t, 2)
	a, b := e.zones[0], e.zones[1]
	if _, err := e.c.StartZone(a, 10*time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	<-e.act.Entered() // ON of A
	open := e.act.Gate(actuatortest.Key{Zone: a, On: false})
	stopped := make(chan error, 1)
	go func() {
		_, err := e.c.StopAll(context.Background(), manual)
		stopped <- err
	}()
	<-e.act.Entered() // OFF of A is in flight
	if _, err := e.c.StartZone(b, time.Minute, manual); !errors.Is(err, ErrStopInProgress) {
		t.Errorf("manual start during stop-all: %v, want ErrStopInProgress", err)
	}
	if _, err := e.c.StartRun(seqSpec(KindSequence, 0, Step{ZoneID: b, Duration: time.Minute})); !errors.Is(err, ErrStopInProgress) {
		t.Errorf("sequence start during stop-all: %v, want ErrStopInProgress", err)
	}
	open()
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if _, err := e.c.StartZone(b, time.Minute, manual); err != nil {
		t.Fatalf("start after stop-all: %v", err)
	}
	e.calls(c(a, true), c(a, false), c(b, true))
}
