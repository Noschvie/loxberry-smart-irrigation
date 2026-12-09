// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Noschvie/loxberry-smart-irrigation/internal/actuator/actuatortest"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/clock"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/control"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/store"
)

func TestRunsAPIRepeatedStartsAndReconnect(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	clk := clock.NewFake(e.opts.Now())
	ctl := control.New(control.Options{Store: e.db, Clock: clk, Actuators: act})
	t.Cleanup(func() { _ = ctl.Close(context.Background()) })
	e.opts.Control, e.opts.Now = ctl, clk.Now
	e.h = NewHandler(e.opts)
	id, err := e.db.CreateSequence(ctx, "repeat", []store.SequenceStep{{ZoneID: 1, Duration: 2}})
	if err != nil {
		t.Fatal(err)
	}
	start := func() string {
		t.Helper()
		o := expect(t, e.do("POST", fmt.Sprintf("/api/sequences/%d/start", id), nil), 200).object(t)
		if o["success"] != true || o["zones"] != 1.0 || o["message"] != `Sequenz "repeat" gestartet` {
			t.Fatalf("legacy response changed: %v", o)
		}
		runID, ok := o["run_id"].(string)
		if !ok || runID == "" {
			t.Fatalf("missing run_id: %v", o)
		}
		return runID
	}
	get := func(id string) runView {
		t.Helper()
		r := expect(t, e.do("GET", "/api/runs/"+id, nil), 200)
		var body struct {
			Success bool    `json:"success"`
			Run     runView `json:"run"`
		}
		if err := json.Unmarshal(r.body, &body); err != nil || !body.Success {
			t.Fatalf("response %s, error %v", r.body, err)
		}
		return body.Run
	}
	first := start()
	if err := clk.WaitTimers(ctx, 1); err != nil {
		t.Fatal(err)
	}
	second := start()
	if first == second {
		t.Fatal("two starts share an ID")
	}
	if _, err := ctl.Wait(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := clk.WaitTimers(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if r := get(first); r.State != control.RunAborted || r.FinishedAt == nil || r.Reason == "" {
		t.Fatalf("first run %+v", r)
	}
	r := get(second)
	if r.State != control.RunRunning || r.SequenceID != id || r.CurrentZoneID == nil || *r.CurrentZoneID != 1 ||
		r.CurrentStep == nil || *r.CurrentStep != 0 || r.TriggerSource != "manual_start" || r.DeviceConfirmed ||
		r.FinishedAt != nil || len(r.Steps) != 1 || r.Steps[0].DurationSeconds != 120 {
		t.Fatalf("running %+v", r)
	}
	// A fresh HTTP handler without the controller still gets the same
	// complete reconnect snapshot from SQLite.
	opts := e.opts
	opts.Control = nil
	e.h = NewHandler(opts)
	if r := get(second); r.State != control.RunRunning {
		t.Fatalf("reconnect %+v", r)
	}
	clk.Advance(2 * time.Minute)
	if _, err := ctl.Wait(ctx, second); err != nil {
		t.Fatal(err)
	}
	r = get(second)
	if r.State != control.RunCompleted || r.DeviceConfirmed || r.Steps[0].DeviceConfirmed ||
		r.Steps[0].StartFeedback != "none" || r.Steps[0].StopFeedback != "none" ||
		r.FinishedAt == nil || r.CurrentZoneID != nil || r.CurrentStep != nil {
		t.Fatalf("completion without device acknowledgement %+v", r)
	}
	if o := expect(t, e.do("GET", "/api/runs/"+second, nil), 200).object(t)["run"].(map[string]any); o["result"] != nil {
		t.Fatalf("sequence contains a daily-check report: %v", o)
	} else if _, present := o["result"]; present {
		t.Fatal("absent daily-check report must be omitted, not null")
	}
	list := expect(t, e.do("GET", "/api/runs", nil), 200).object(t)
	if list["success"] != true || len(list["runs"].([]any)) != 2 {
		t.Fatalf("list %v", list)
	}
	expect(t, e.do("GET", "/api/runs/unknown", nil), 404)
}

func TestRunDeviceConfirmation(t *testing.T) {
	for _, tc := range []struct {
		start, stop string
		state       control.StepState
		want        bool
	}{
		{"confirmed", "confirmed", control.StepDone, true},
		{"none", "none", control.StepDone, false},
		{"unconfirmed", "confirmed", control.StepDone, false},
		{"confirmed", "unconfirmed", control.StepFailed, false},
		{"confirmed", "", control.StepRunning, false},
	} {
		t.Run(tc.start+"-"+tc.stop+"-"+string(tc.state), func(t *testing.T) {
			v := viewRun(control.RunStatus{State: control.RunCompleted,
				Steps: []control.StepStatus{{State: tc.state, Feedback: tc.start, StopFeedback: tc.stop}}})
			if v.DeviceConfirmed != tc.want || v.Steps[0].DeviceConfirmed != tc.want {
				t.Fatalf("confirmation %+v", v)
			}
		})
	}
	if v := viewRun(control.RunStatus{State: control.RunCompleted}); v.DeviceConfirmed || v.Steps == nil {
		t.Fatalf("no watering is not confirmed watering: %+v", v)
	}
}

func TestRunsAPIErrorsAndRetention(t *testing.T) {
	e := newEnv(t)
	now := e.opts.Now()
	ctx := context.Background()
	st := control.RunStatus{ID: "old", State: control.RunCompleted, StartedAt: now.Add(-store.RunRetention),
		FinishedAt: now.Add(-store.RunRetention)}
	b, _ := json.Marshal(st)
	if err := e.db.SaveRun(ctx, store.RunRecord{ID: st.ID, FinishedAt: &st.FinishedAt, Snapshot: b}, st.FinishedAt); err != nil {
		t.Fatal(err)
	}
	expect(t, e.do("GET", "/api/runs/old", nil), 404)
	list := expect(t, e.do("GET", "/api/runs", nil), 200).object(t)
	if len(list["runs"].([]any)) != 0 {
		t.Fatalf("expired runs %v", list)
	}
	if err := e.db.Close(); err != nil {
		t.Fatal(err)
	}
	o := expect(t, e.do("GET", "/api/runs", nil), 500).object(t)
	if o["success"] != false || o["error"] == nil {
		t.Fatalf("database error hidden: %v", o)
	}
}
