// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"encoding/json"
	"testing"
)

// checkSchedule checks the schedule model (GUI specification 7.3): days is
// a JSON-encoded array inside a string, enabled an integer 0/1 and
// sequence_zones a string or null.
func checkSchedule(t *testing.T, s Obj) {
	t.Helper()
	s.Kinds(t,
		"id", KInteger,
		"name", "string|null",
		"sequence_id", KInteger,
		"days", KString,
		"time", KString,
		"enabled", KInt01,
		"sequence_name", "string|null",
		"sequence_zones", "string|null",
		"total_duration", KInteger,
	)
	var days []int
	if d, ok := s.Get("days"); ok {
		if str, ok := d.(string); ok && json.Unmarshal([]byte(str), &days) != nil {
			t.Errorf("%s: days %q is not a JSON array in a string", s.op, str)
		}
	}
}

func TestSchedulesCRUD(t *testing.T) {
	e := setup(t)
	z, _ := e.loxoneZone(t)
	seqID := e.newSequence(t, step(z, 4), step(z, 2))

	// Body exactly as the existing GUI sends it (GUI specification 5.6).
	name := unique("schedule")
	r := e.Call(t, "POST /schedules", map[string]any{
		"name": name, "sequence_id": seqID, "days": "[1,3,5]", "time": "05:30", "enabled": 1,
	}).Expect(t, 200)
	id := r.Object(t).Success(t).Kind(t, "id", KInteger).Int(t, "id")
	t.Cleanup(func() { e.Call(t, "DELETE /schedules/{id}", nil, id) })

	list := e.Call(t, "GET /schedules", nil).Expect(t, 200).JSONContent(t).Array(t)
	s, ok := findByID(t, list, id)
	if !ok {
		t.Fatalf("schedule %d not in list", id)
	}
	checkSchedule(t, s)
	s.Equal(t, "days", "[1,3,5]").Equal(t, "time", "05:30").Equal(t, "enabled", 1).
		Equal(t, "sequence_id", seqID).Equal(t, "total_duration", 6)

	one := e.Call(t, "GET /schedules/{id}", nil, id).Expect(t, 200).Object(t)
	checkSchedule(t, one)
	one.Equal(t, "name", name)

	// Partial update with only enabled, as the toggle of the GUI does.
	e.Call(t, "PUT /schedules/{id}", map[string]any{"enabled": 0}, id).Expect(t, 200).Object(t).Success(t)
	e.Call(t, "GET /schedules/{id}", nil, id).Expect(t, 200).Object(t).Equal(t, "enabled", 0).Equal(t, "time", "05:30")

	e.Call(t, "PUT /schedules/{id}", map[string]any{
		"name": name, "sequence_id": seqID, "days": "[0,6]", "time": "21:15", "enabled": 1,
	}, id).Expect(t, 200).Object(t).Success(t)
	e.Call(t, "GET /schedules/{id}", nil, id).Expect(t, 200).Object(t).
		Equal(t, "days", "[0,6]").Equal(t, "time", "21:15").Equal(t, "enabled", 1)

	e.Call(t, "DELETE /schedules/{id}", nil, id).Expect(t, 200).Object(t).Success(t)
	e.Call(t, "GET /schedules/{id}", nil, id).Expect(t, 404).Object(t).ErrorOnly(t)
	e.Call(t, "DELETE /schedules/{id}", nil, id).Expect(t, 404).Object(t).ErrorOnly(t)
}

func TestScheduleInvalid(t *testing.T) {
	e := setup(t)
	e.Call(t, "POST /schedules", map[string]any{}).Expect(t, 400).Object(t).ErrorOnly(t)
	e.Call(t, "GET /schedules/{id}", nil, "abc").Expect(t, 400).Object(t).ErrorOnly(t)
	e.Call(t, "GET /schedules/{id}", nil, 999999).Expect(t, 404).Object(t).ErrorOnly(t)
	e.Call(t, "PUT /schedules/{id}", map[string]any{"enabled": 0}, 999999).Expect(t, 404).Object(t).ErrorOnly(t)
}

func TestScheduleRun(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	z, out := e.loxoneZone(t)
	e.fullSeason(t)
	seqID := e.newSequence(t, step(z, 2))
	id := e.Call(t, "POST /schedules", map[string]any{
		"name": unique("run"), "sequence_id": seqID, "days": "[1]", "time": "03:00", "enabled": 0,
	}).Expect(t, 200).Object(t).Int(t, "id")
	t.Cleanup(func() { e.Call(t, "DELETE /schedules/{id}", nil, id) })

	started := e.Call(t, "POST /schedules/{id}/run", nil, id).Expect(t, 200).Object(t).Equal(t, "success", true)
	if e.Backend == BackendGo {
		started.Kind(t, "run_id", KString)
		e.run(t, started.Str(t, "run_id")).Equal(t, "sequence_id", seqID).
			Equal(t, "trigger_source", "schedule_"+jsonString(id)+"_manual")
	}
	e.waitLoxone(t, sim, out, "1")

	e.Call(t, "POST /schedules/{id}/run", nil, 999999).Expect(t, 404).Object(t).Failure(t)
}

// TestScheduleValidation: enabled as boolean is stored as 1/0; invalid
// days, times and unknown sequences are rejected.
func TestScheduleValidation(t *testing.T) {
	e := setup(t)
	z, _ := e.loxoneZone(t)
	seqID := e.newSequence(t, step(z, 2))
	r := e.Call(t, "POST /schedules", map[string]any{"name": unique("bool"), "sequence_id": seqID, "days": "[2]", "time": "06:00", "enabled": true})
	if e.Deviates(t, "NODE-03-VALIDATION", r) {
		r.Expect(t, 500)
	} else {
		id := r.Expect(t, 200).Object(t).Int(t, "id")
		t.Cleanup(func() { e.Call(t, "DELETE /schedules/{id}", nil, id) })
		e.Call(t, "GET /schedules/{id}", nil, id).Expect(t, 200).Object(t).Equal(t, "enabled", 1)
	}
	for _, body := range []map[string]any{
		{"sequence_id": seqID, "days": "[7]", "time": "06:00", "enabled": 0},
		{"sequence_id": seqID, "days": "Montag", "time": "06:00", "enabled": 0},
		{"sequence_id": seqID, "days": "[1]", "time": "25:00", "enabled": 0},
		{"sequence_id": 999999, "days": "[1]", "time": "06:00", "enabled": 0},
	} {
		r := e.Call(t, "POST /schedules", body)
		if e.Deviates(t, "NODE-03-VALIDATION", r) {
			if r.Status == 200 {
				id := r.Object(t).Int(t, "id")
				e.Call(t, "DELETE /schedules/{id}", nil, id)
			}
			continue
		}
		r.Expect(t, 400).Object(t).ErrorOnly(t)
	}
}
