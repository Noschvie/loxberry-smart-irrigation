// SPDX-License-Identifier: MIT

package conformance

import (
	"testing"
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

	// Node serves /sequences/{id}/start; openapi.yaml documents /run.
	r := e.Call(t, "POST /sequences/{id}/run", nil, 999999)
	if e.Deviates(t, "DOC-02", r) {
		r.Expect(t, 404)
	}

	e.Call(t, "POST /sequences/{id}/start", nil, id).Undocumented().Expect(t, 200).Object(t).Success(t).
		Equal(t, "zones", 2)
	e.waitLoxone(t, sim, out1, "1")
	e.zone(t, z1).Equal(t, "is_active", 1)

	o := e.Call(t, "POST /operations/stop-all", nil).Expect(t, 200).Object(t).Success(t)
	if n := o.Int(t, "zones_stopped") + o.Int(t, "sequences_stopped"); n < 1 {
		t.Errorf("stop-all during a sequence: zones_stopped + sequences_stopped = %d, want >= 1", n)
	}
	e.waitLoxone(t, sim, out1, "0")
	e.zone(t, z1).Equal(t, "is_active", 0)
}

func TestSequenceStartUnknown(t *testing.T) {
	e := setup(t)
	r := e.Call(t, "POST /sequences/{id}/start", nil, 999999).Undocumented().Expect(t, 404)
	r.Object(t).Kind(t, "error", KString)
}
