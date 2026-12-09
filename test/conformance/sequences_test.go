// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"slices"
	"testing"
	"time"
)

// newSequence creates a sequence over the given zones and removes it at the
// end of the test.
func (e *Env) newSequence(t *testing.T, steps ...map[string]any) int64 {
	t.Helper()
	r := e.Call(t, "POST /sequences", map[string]any{"name": unique("seq"), "zones": steps}).Expect(t, 200)
	id := r.Object(t).Success(t).Kind(t, "id", KInteger).Int(t, "id")
	t.Cleanup(func() { e.Call(t, "DELETE /sequences/{id}", nil, id) })
	return id
}

func step(zoneID int64, minutes int) map[string]any {
	return map[string]any{"zone_id": zoneID, "duration": minutes}
}

// findByID returns the object with the given id from a list.
func findByID(t *testing.T, list []Obj, id int64) (Obj, bool) {
	t.Helper()
	for _, o := range list {
		if v, _ := o.Get("id"); jsonEqual(v, id) {
			return o, true
		}
	}
	return Obj{}, false
}

func TestSequencesCRUD(t *testing.T) {
	e := setup(t)
	z1, _ := e.loxoneZone(t)
	z2, _ := e.loxoneZone(t)
	id := e.newSequence(t, step(z1, 3), step(z2, 1))

	list := e.Call(t, "GET /sequences", nil).Expect(t, 200).JSONContent(t).Array(t)
	s, ok := findByID(t, list, id)
	if !ok {
		t.Fatalf("sequence %d not in list", id)
	}
	s.Kinds(t, "id", KInteger, "name", KString, "zones", KArray, "created_at", KString)
	// zones is already decoded in the list (GUI specification 7.3), order kept.
	steps := s.ObjArr(t, "zones")
	if len(steps) != 2 {
		t.Fatalf("zones: %d steps, want 2", len(steps))
	}
	steps[0].Equal(t, "zone_id", z1).Equal(t, "duration", 3)
	steps[1].Equal(t, "zone_id", z2).Equal(t, "duration", 1)

	name := unique("seq-renamed")
	e.Call(t, "PUT /sequences/{id}", map[string]any{"name": name, "zones": []any{step(z2, 2)}}, id).
		Expect(t, 200).Object(t).Success(t)
	list = e.Call(t, "GET /sequences", nil).Expect(t, 200).Array(t)
	s, _ = findByID(t, list, id)
	s.Equal(t, "name", name)
	if steps := s.ObjArr(t, "zones"); len(steps) != 1 {
		t.Errorf("after update: %d steps, want 1", len(steps))
	}

	e.Call(t, "DELETE /sequences/{id}", nil, id).Expect(t, 200).Object(t).Success(t)
	e.Call(t, "DELETE /sequences/{id}", nil, id).Expect(t, 404).Object(t).ErrorOnly(t)
}

func TestSequenceCreateInvalid(t *testing.T) {
	e := setup(t)
	e.Call(t, "POST /sequences", map[string]any{"name": "no zones"}).Expect(t, 400).Object(t).ErrorOnly(t)
	e.Call(t, "POST /sequences", map[string]any{}).Expect(t, 400).Object(t).ErrorOnly(t)
	e.Call(t, "PUT /sequences/{id}", map[string]any{"name": "x"}, 999999).Expect(t, 400).Object(t).Failure(t)
}

func TestSequenceStart(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	z1, out1 := e.loxoneZone(t)
	z2, _ := e.loxoneZone(t)
	e.fullSeason(t)
	// 2 minutes: shorter steps are skipped (minimum duration, E-07).
	id := e.newSequence(t, step(z1, 2), step(z2, 2))

	e.Call(t, "POST /sequences/{id}/start", nil, id).Expect(t, 200).Object(t).Success(t).
		Equal(t, "zones", 2)
	e.waitLoxone(t, sim, out1, "1")
	// is_active follows the switch command.
	Eventually(t, 5*time.Second, "zone active", func() bool {
		v, _ := e.zone(t, z1).Get("is_active")
		return jsonEqual(v, 1)
	})

	o := e.Call(t, "POST /operations/stop-all", nil).Expect(t, 200).Object(t).Success(t)
	if n := o.Int(t, "zones_stopped") + o.Int(t, "sequences_stopped"); n < 1 {
		t.Errorf("stop-all during a sequence: zones_stopped + sequences_stopped = %d, want >= 1", n)
	}
	e.waitLoxone(t, sim, out1, "0")
	e.zone(t, z1).Equal(t, "is_active", 0)
}

func TestSequenceStartUnknown(t *testing.T) {
	e := setup(t)
	r := e.Call(t, "POST /sequences/{id}/start", nil, 999999).Expect(t, 404)
	r.Object(t).Kind(t, "error", KString)
}

// TestSequenceCreateInvalidSteps: steps need an existing zone and a whole
// number of minutes of at least 1.
func TestSequenceCreateInvalidSteps(t *testing.T) {
	e := setup(t)
	z, _ := e.loxoneZone(t)
	for _, steps := range [][]any{
		{step(999999, 2)},
		{step(z, 0)},
		{map[string]any{"zone_id": z, "duration": 1.5}},
	} {
		r := e.Call(t, "POST /sequences", map[string]any{"name": unique("invalid"), "zones": steps})
		if e.Deviates(t, "NODE-03-VALIDATION", r) {
			id := r.Expect(t, 200).Object(t).Int(t, "id")
			e.Call(t, "DELETE /sequences/{id}", nil, id)
			continue
		}
		r.Expect(t, 400).Object(t).ErrorOnly(t)
	}
}

// setSeason sets the factor of the current month for the test.
func (e *Env) setSeason(t *testing.T, factor float64) {
	t.Helper()
	e.fullSeason(t) // restores the previous factor at the end
	month := e.Call(t, "GET /seasonal-factors/current", nil).Expect(t, 200).Object(t).Int(t, "month")
	e.Call(t, "PUT /seasonal-factors/{month}", map[string]any{"factor": factor}, month).Expect(t, 200)
}

// TestSequenceSeasonZero (BE-06, E-07): with a factor of 0 % a sequence
// starts no zone.
func TestSequenceSeasonZero(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	z, out := e.loxoneZone(t)
	e.setSeason(t, 0)
	id := e.newSequence(t, step(z, 10))
	e.Call(t, "POST /sequences/{id}/start", nil, id).Expect(t, 200).Object(t).Success(t)
	time.Sleep(3 * time.Second)
	if v := loxoneValues(sim.LoxoneCalls(t), out); slices.Contains(v, "1") {
		t.Errorf("zone switched on with factor 0: %v", v)
	}
	e.zone(t, z).Equal(t, "is_active", 0)
}

// TestSequenceSeasonAdjust (E-07): duration = round(base x factor); steps
// below 2 minutes are skipped, the order of the steps is kept.
func TestSequenceSeasonAdjust(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	zShort, outShort := e.loxoneZone(t)
	zLong, outLong := e.loxoneZone(t)
	e.setSeason(t, 0.5)
	// 2 x 50 % = 1 minute: skipped; 3 x 50 % = 1.5: rounded to 2.
	id := e.newSequence(t, step(zShort, 2), step(zLong, 3))
	e.Call(t, "POST /sequences/{id}/start", nil, id).Expect(t, 200).Object(t).Success(t)
	e.waitLoxone(t, sim, outLong, "1")
	if v := loxoneValues(sim.LoxoneCalls(t), outShort); slices.Contains(v, "1") {
		t.Errorf("skipped step switched on: %v", v)
	}
	// The history entry follows the switch command.
	var minutes any
	Eventually(t, 5*time.Second, "history entry of the start", func() bool {
		for _, h := range e.Call(t, "GET /history", nil, "?zone_id="+jsonString(zLong)).Expect(t, 200).Array(t) {
			if h.Str(t, "action") == "start" {
				minutes, _ = h.Get("duration")
				return true
			}
		}
		return false
	})
	if !jsonEqual(minutes, 2) {
		t.Errorf("history duration %v, want 2 (3 min x 50 %%)", minutes)
	}
}
