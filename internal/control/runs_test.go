// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package control

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Noschvie/loxberry-smart-irrigation/internal/actuator/actuatortest"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/clock"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/store"
)

func storedRun(t *testing.T, e *tenv, id string) RunStatus {
	t.Helper()
	rs, err := e.db.RunRecords(context.Background(), e.clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if r.ID == id {
			var st RunStatus
			if err := json.Unmarshal(r.Snapshot, &st); err != nil {
				t.Fatal(err)
			}
			return st
		}
	}
	t.Fatalf("run %s not persisted", id)
	return RunStatus{}
}

func TestRunPartialFailurePersisted(t *testing.T) {
	e := newEnv(t, 2)
	a, b := e.zones[0], e.zones[1]
	e.act.Fail(actuatortest.Key{Zone: a, On: true}, errors.New("HTTP 500"))
	id, err := e.c.StartRun(seqSpec(KindSequence, 0,
		Step{ZoneID: a, Duration: time.Minute}, Step{ZoneID: b, Duration: time.Minute}))
	if err != nil {
		t.Fatal(err)
	}
	e.timers(1)
	st := storedRun(t, e, id)
	if st.State != RunRunning || st.Steps[0].State != StepFailed || st.Steps[1].State != StepRunning {
		t.Fatalf("progress %+v", st)
	}
	e.clk.Advance(time.Minute)
	if st := e.waitRun(id); st.State != RunPartiallyFailed {
		t.Fatalf("state %+v", st)
	}
	st = storedRun(t, e, id)
	if st.State != RunPartiallyFailed || st.FinishedAt.IsZero() || st.Steps[0].Error == "" || st.Steps[1].StopFeedback != "none" {
		t.Fatalf("stored result %+v", st)
	}
}

func TestPreparedRunLifecycle(t *testing.T) {
	e := newEnv(t, 1)
	trigger := Trigger{Type: "daily_check", Source: "automatic"}
	id, err := e.c.AcceptRun(RunSpec{Kind: KindDailyCheck, Start: trigger})
	if err != nil {
		t.Fatal(err)
	}
	st := storedRun(t, e, id)
	if st.State != RunAccepted || st.Trigger != trigger || !st.FinishedAt.IsZero() {
		t.Fatalf("accepted %+v", st)
	}
	if _, err := e.c.StopAll(context.Background(), manual); err != nil {
		t.Fatal(err)
	}
	e.c.FinishCheck(id, ErrAborted, "stop", json.RawMessage(`{"reason":"stop"}`))
	st = storedRun(t, e, id)
	if st.State != RunAborted || st.FinishedAt.IsZero() || len(st.Result) == 0 {
		t.Fatalf("aborted preparation %+v", st)
	}
	next, err := e.c.AcceptRun(RunSpec{Kind: KindDailyCheck, Start: trigger})
	if err != nil || next == id {
		t.Fatalf("next %s, error %v", next, err)
	}
	started, err := e.c.StartRun(RunSpec{RunID: next, Kind: KindDailyCheck, Start: trigger,
		Steps: []Step{{ZoneID: e.zones[0], Duration: time.Minute}}})
	if err != nil || started != next {
		t.Fatalf("start %s, error %v", started, err)
	}
	e.timers(1)
	e.clk.Advance(time.Minute)
	if st := e.waitRun(next); st.State != RunCompleted {
		t.Fatalf("finished %+v", st)
	}
	e.c.FinishCheck(next, nil, "done", json.RawMessage(`{"reason":"done"}`))
	if st := storedRun(t, e, next); st.Reason != "done" || len(st.Result) == 0 {
		t.Fatalf("report %+v", st)
	}
}

func TestShutdownAndRestartInterruptRuns(t *testing.T) {
	e := newEnv(t, 1)
	ctx := context.Background()
	r, err := e.c.StartZone(e.zones[0], time.Minute, manual)
	if err != nil {
		t.Fatal(err)
	}
	e.timers(1)
	id, err := e.c.AcceptRun(RunSpec{Kind: KindDailyCheck})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.c.Close(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{r.RunID, id} {
		if st := storedRun(t, e, id); st.State != RunInterrupted || st.FinishedAt.IsZero() {
			t.Fatalf("shutdown %+v", st)
		}
	}
	e.calls(c(e.zones[0], true), c(e.zones[0], false))
	// A persisted active snapshot simulates a process crash, without
	// leaving a live goroutine in this test.
	st := RunStatus{ID: "crash", Kind: KindSequence, State: RunRunning, StartedAt: e.clk.Now(),
		Steps: []StepStatus{{ZoneID: e.zones[0], State: StepRunning}, {ZoneID: e.zones[0], State: StepPending}}}
	b, _ := json.Marshal(st)
	if err := e.db.SaveRun(ctx, store.RunRecord{ID: st.ID, Snapshot: b}, e.clk.Now()); err != nil {
		t.Fatal(err)
	}
	restarted := New(Options{Store: e.db, Clock: e.clk, Actuators: e.act})
	if err := restarted.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	defer restarted.Close(ctx)
	got := storedRun(t, e, "crash")
	if got.State != RunInterrupted || got.Steps[0].State != StepInterrupted || got.Steps[1].State != StepInterrupted || got.Reason == "" {
		t.Fatalf("recovered %+v", got)
	}
	e.noMoreCalls(2)
}

func TestRunStartRequiresPersistence(t *testing.T) {
	e := newEnv(t, 1)
	if err := e.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.c.StartRun(seqSpec(KindSequence, 0, Step{ZoneID: e.zones[0], Duration: time.Minute})); err == nil {
		t.Fatal("start accepted without persistent run")
	}
	e.noMoreCalls(0)
}

func TestRecoverRunsFromReopenedSQLite(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "runs.db")
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	for _, state := range []RunState{RunAccepted, RunRunning, RunCompleted} {
		st := RunStatus{ID: string(state), Kind: KindDailyCheck, State: state, StartedAt: now,
			Trigger: Trigger{Type: "daily_check", Source: "automatic_zones"},
			Steps:   []StepStatus{{ZoneID: 1, State: StepPending}, {ZoneID: 2, State: StepSkipped, Error: "wet"}}}
		record := store.RunRecord{ID: st.ID}
		if state == RunCompleted {
			st.FinishedAt = now
			record.FinishedAt = &st.FinishedAt
			st.Steps[0].State = StepDone
		}
		record.Snapshot, err = json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SaveRun(ctx, record, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	act := actuatortest.New()
	ctl := New(Options{Store: db, Actuators: act, Clock: clock.NewFake(now.Add(time.Hour))})
	defer ctl.Close(ctx)
	if err := ctl.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	records, err := db.RunRecords(ctx, now.Add(time.Hour))
	if err != nil || len(records) != 3 {
		t.Fatalf("reopened records %v, %v", records, err)
	}
	for _, record := range records {
		var st RunStatus
		if err := json.Unmarshal(record.Snapshot, &st); err != nil {
			t.Fatal(err)
		}
		want := RunInterrupted
		if st.ID == string(RunCompleted) {
			want = RunCompleted
		}
		if st.State != want || st.FinishedAt.IsZero() || st.Trigger.Source != "automatic_zones" ||
			st.Steps[1].State != StepSkipped || st.Steps[1].Error != "wet" {
			t.Fatalf("recovered %+v", st)
		}
	}
	if len(act.Calls()) != 0 || len(ctl.Runs()) != 0 {
		t.Fatal("restart resumed a persisted run")
	}
}
