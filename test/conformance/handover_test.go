// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// Handover test (plan 5.9): switch and fallback between the Node and the Go
// backend on the same data directories. One backend after the other runs on
// a copy of the anonymised database; each phase compares what it reads with
// the state the previous backend left behind, then changes data itself:
//
//	node-before  Node on the copy of bestand.db: record the state
//	go           Go on the files Node left: same state, then changes
//	node-after   Node again (fallback): reads what Go wrote, changes again
//	go-again     Go again (second switch): reads what Node wrote
//
// IRRIGATION_TEST_HANDOVER names the phase, IRRIGATION_TEST_HANDOVER_DIR
// the directory that carries the state from phase to phase. The phases run
// against the same simulated devices; see env/compose.handover.yaml.

// Handover phases in their order.
var handoverPhases = []string{"node-before", "go", "node-after", "go-again"}

// handoverState is written at the end of a phase.
type handoverState struct {
	Phase    string                     `json:"phase"`
	Backend  string                     `json:"backend"`
	Snapshot map[string]json.RawMessage `json:"snapshot"`
	// ZoneID and Output: zone created by the go phase (Loxone output).
	ZoneID int64  `json:"zone_id,omitempty"`
	Output string `json:"output,omitempty"`
	// ZoneHistory: history rows of that zone; every phase adds some.
	ZoneHistory int `json:"zone_history"`
}

// Reads compared between the phases. Lists are matched by id.
var handoverReads = []string{
	"GET /zones",
	"GET /sequences",
	"GET /schedules",
	"GET /seasonal-factors",
	"GET /settings/daily-check",
	"GET /settings/winter-mode",
	"GET /settings/config",
	"GET /history?limit=1000",
}

// Fields only the Go backend returns (additive, GO-BACKEND.md). The Go
// backend must return every field the Node backend returns.
var goOnlyFields = map[string]bool{
	"moisture_status":     true,
	"moisture_updated_at": true,
	"valve_state":         true,
}

// Runtime state, not stored data: depends on how far the backend got
// since its start (GET /settings/config reports the MQTT connection).
var runtimeFields = map[string]bool{
	"connected": true,
}

func setupHandover(t *testing.T) (*Env, string, string) {
	t.Helper()
	e := setup(t)
	phase := os.Getenv("IRRIGATION_TEST_HANDOVER")
	if phase == "" {
		t.Skip("IRRIGATION_TEST_HANDOVER not set: handover test skipped")
	}
	if !slices.Contains(handoverPhases, phase) {
		t.Fatalf("IRRIGATION_TEST_HANDOVER=%q, want one of %v", phase, handoverPhases)
	}
	want := BackendNode
	if strings.HasPrefix(phase, "go") {
		want = BackendGo
	}
	if e.Backend != want {
		t.Fatalf("phase %s needs IRRIGATION_TEST_BACKEND=%s, have %s", phase, want, e.Backend)
	}
	dir := os.Getenv("IRRIGATION_TEST_HANDOVER_DIR")
	if dir == "" {
		t.Fatal("IRRIGATION_TEST_HANDOVER_DIR not set")
	}
	return e, phase, dir
}

func TestHandover(t *testing.T) {
	e, phase, dir := setupHandover(t)
	var prev *handoverState
	if i := slices.Index(handoverPhases, phase); i > 0 {
		prev = readHandoverState(t, dir, handoverPhases[i-1])
	}

	// 1. The backend reads what the previous one left behind.
	if prev == nil {
		e.checkBestandCounts(t)
	} else {
		cur := e.handoverSnapshot(t)
		for _, op := range handoverReads {
			compareHandover(t, op, prev.Backend, e.Backend, prev.Snapshot[op], cur[op])
		}
	}

	// 2. It changes data itself.
	st := &handoverState{Phase: phase, Backend: e.Backend}
	if prev != nil {
		st.ZoneID, st.Output = prev.ZoneID, prev.Output
	}
	switch phase {
	case "go":
		e.handoverChangesGo(t, st)
	case "node-after", "go-again":
		e.handoverChangesLater(t, st, phase)
	}
	if t.Failed() {
		return
	}

	// 3. State for the next phase.
	st.Snapshot = e.handoverSnapshot(t)
	if st.ZoneID != 0 {
		st.ZoneHistory = len(e.Call(t, "GET /history", nil,
			fmt.Sprintf("?limit=1000&zone_id=%d", st.ZoneID)).Expect(t, 200).Array(t))
		if prev != nil && st.ZoneHistory <= prev.ZoneHistory {
			t.Errorf("history of the handover zone: %d rows, %d before this phase", st.ZoneHistory, prev.ZoneHistory)
		}
	}
	writeHandoverState(t, dir, st)
}

// checkBestandCounts checks that the first phase starts on the dataset.
func (e *Env) checkBestandCounts(t *testing.T) {
	t.Helper()
	if n := len(e.Call(t, "GET /zones", nil).Expect(t, 200).Array(t)); n != bestandZones {
		t.Fatalf("%d zones, want %d: backend did not start on bestand.db", n, bestandZones)
	}
}

// handoverChangesGo changes data through the Go backend in the ways a
// fallback to Node has to cope with: a new zone with a moisture measurement
// (column moisture_updated_at, migration 2), a sequence, a schedule,
// history rows, seasonal factors, winter lock, MQTT settings in the
// configuration file and an edited zone of the dataset.
func (e *Env) handoverChangesGo(t *testing.T, st *handoverState) {
	t.Helper()
	sim := e.Sim(t)
	st.Output = "VI_handover"
	id := e.Call(t, "POST /zones", map[string]any{
		"name": "Handover", "position": 900,
		"control_method": MethodLoxone, "loxone_output": st.Output,
	}).Expect(t, 200).Object(t).Int(t, "id")
	st.ZoneID = id
	e.Call(t, "PUT /zones/{id}/control", map[string]any{
		"control_method": MethodLoxone, "loxone_output": st.Output,
	}, id).Expect(t, 200)

	// Edit a zone of the dataset.
	first := e.Call(t, "GET /zones", nil).Expect(t, 200).Array(t)[0]
	e.Call(t, "PUT /zones/{id}", map[string]any{
		"default_duration": 7, "moisture_threshold": 31, "moisture_optimal": 64,
	}, first.Int(t, "id")).Expect(t, 200)

	// Moisture from MQTT: Go stores the time of the measurement.
	sim.Publish(t, fmt.Sprintf("irrigation/moisture/zone/%d", id), "41", false)
	Eventually(t, 5*time.Second, "moisture from MQTT", func() bool {
		v, _ := e.zone(t, id).Get("moisture_updated_at")
		return v != nil
	})

	e.handoverRun(t, sim, st)

	seq := e.Call(t, "POST /sequences", map[string]any{
		"name": "Handover", "zones": []map[string]any{{"zone_id": id, "duration": 2}},
	}).Expect(t, 200).Object(t).Int(t, "id")
	e.Call(t, "POST /schedules", map[string]any{
		"name": "Handover", "sequence_id": seq, "days": "[0]", "time": "03:17", "enabled": 0,
	}).Expect(t, 200)

	e.Call(t, "PUT /seasonal-factors/{month}", map[string]any{"factor": 0.55}, 2).Expect(t, 200)
	e.Call(t, "POST /settings/winter-mode", map[string]bool{"enabled": true}).Expect(t, 200)
	e.Call(t, "POST /mqtt/config", map[string]any{"enabled": true, "baseTopic": "irrigation"}).Expect(t, 200)
}

// handoverChangesLater changes data after a switch: the zone created by Go
// is renamed and run once more, the winter lock toggled and a seasonal
// factor changed.
func (e *Env) handoverChangesLater(t *testing.T, st *handoverState, phase string) {
	t.Helper()
	if st.ZoneID == 0 {
		t.Fatal("no zone from the go phase")
	}
	sim := e.Sim(t)
	e.Call(t, "PUT /zones/{id}", map[string]any{"name": "Handover " + phase}, st.ZoneID).Expect(t, 200)
	e.handoverRun(t, sim, st)

	// A measurement through this backend. The Node backend updates only
	// moisture: moisture_updated_at keeps the time of the last measurement
	// the Go backend received (documented in docs/UMSTELLUNG.md). Node
	// returns the column unchanged, as it reads zones with SELECT *.
	before, _ := e.zone(t, st.ZoneID).Get("moisture_updated_at")
	value := map[string]int64{"node-after": 52, "go-again": 47}[phase]
	sim.Publish(t, fmt.Sprintf("irrigation/moisture/zone/%d", st.ZoneID), fmt.Sprint(value), false)
	Eventually(t, 5*time.Second, "moisture from MQTT", func() bool {
		v, _ := e.zone(t, st.ZoneID).Get("moisture")
		return jsonEqual(v, value)
	})
	after, _ := e.zone(t, st.ZoneID).Get("moisture_updated_at")
	switch phase {
	case "node-after":
		if !jsonEqual(after, before) {
			t.Errorf("Node backend changed moisture_updated_at from %v to %v", before, after)
		}
	case "go-again":
		if after == nil || jsonEqual(after, before) {
			t.Errorf("moisture_updated_at = %v after a new measurement, before %v", after, before)
		}
	}
	winter := phase == "go-again"
	e.Call(t, "POST /settings/winter-mode", map[string]bool{"enabled": winter}).Expect(t, 200)
	factor := 0.65
	if phase == "go-again" {
		factor = 0.75
	}
	e.Call(t, "PUT /seasonal-factors/{month}", map[string]any{"factor": factor}, 2).Expect(t, 200)
}

// handoverRun starts and stops the handover zone: the backend switches the
// simulated Loxone output and writes history.
func (e *Env) handoverRun(t *testing.T, sim *Sim, st *handoverState) {
	t.Helper()
	e.Call(t, "POST /settings/winter-mode", map[string]bool{"enabled": false}).Expect(t, 200)
	e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, st.ZoneID).Expect(t, 200)
	e.waitLoxone(t, sim, st.Output, "1")
	e.Call(t, "POST /zones/{id}/stop", nil, st.ZoneID).Expect(t, 200)
	e.waitLoxone(t, sim, st.Output, "0")
	// The stop is written to the history once the run has ended.
	time.Sleep(time.Second)
}

// handoverSnapshot reads every compared resource as raw JSON.
func (e *Env) handoverSnapshot(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	out := map[string]json.RawMessage{}
	for _, op := range handoverReads {
		path, query, _ := strings.Cut(op, "?")
		var args []any
		if query != "" {
			args = append(args, "?"+query)
		}
		r := e.Call(t, path, nil, args...).Expect(t, 200).JSONContent(t)
		out[op] = json.RawMessage(r.Body)
	}
	return out
}

// compareHandover compares the reads of two backends on the same data.
// Objects are compared field by field; lists of objects by id. The Go
// backend must return every field of the Node backend; fields only one
// backend knows (goOnlyFields) and runtime state (runtimeFields) are not
// compared.
func compareHandover(t *testing.T, op, prevBackend, curBackend string, prev, cur json.RawMessage) {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(prev, &a); err != nil {
		t.Fatalf("%s: previous snapshot: %v", op, err)
	}
	if err := json.Unmarshal(cur, &b); err != nil {
		t.Fatalf("%s: %v", op, err)
	}
	for _, d := range diffHandover(op, a, b, prevBackend == BackendNode && curBackend == BackendGo) {
		t.Errorf("%s (%s -> %s): %s", op, prevBackend, curBackend, d)
	}
}

// diffHandover returns the differences between a (previous backend) and b
// (current backend). needAll requires every field of a in b.
func diffHandover(where string, a, b any, needAll bool) []string {
	switch av := a.(type) {
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: object became %T", where, b)}
		}
		var out []string
		keys := make([]string, 0, len(av))
		for k := range av {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if goOnlyFields[k] || runtimeFields[k] {
				continue
			}
			bf, ok := bv[k]
			if !ok {
				if needAll {
					out = append(out, fmt.Sprintf("%s.%s missing", where, k))
				}
				continue
			}
			out = append(out, diffHandover(where+"."+k, av[k], bf, needAll)...)
		}
		return out
	case []any:
		bv, ok := b.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: array became %T", where, b)}
		}
		if ids, ok := byID(av); ok {
			bids, ok := byID(bv)
			if !ok {
				return []string{fmt.Sprintf("%s: entries without id", where)}
			}
			var out []string
			if len(av) != len(bv) {
				out = append(out, fmt.Sprintf("%s: %d entries, previously %d", where, len(bv), len(av)))
			}
			keys := make([]string, 0, len(ids))
			for k := range ids {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, id := range keys {
				bo, ok := bids[id]
				if !ok {
					out = append(out, fmt.Sprintf("%s[id=%s] missing", where, id))
					continue
				}
				out = append(out, diffHandover(fmt.Sprintf("%s[id=%s]", where, id), ids[id], bo, needAll)...)
			}
			return out
		}
		if len(av) != len(bv) {
			return []string{fmt.Sprintf("%s: %d entries, previously %d", where, len(bv), len(av))}
		}
		var out []string
		for i := range av {
			out = append(out, diffHandover(fmt.Sprintf("%s[%d]", where, i), av[i], bv[i], needAll)...)
		}
		return out
	default:
		if !jsonEqual(a, b) {
			return []string{fmt.Sprintf("%s = %s, previously %s", where, jsonString(b), jsonString(a))}
		}
		return nil
	}
}

// byID indexes a list of objects by their "id" (or "month") field.
func byID(list []any) (map[string]any, bool) {
	out := map[string]any{}
	for _, v := range list {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		id, ok := m["id"]
		if !ok {
			if id, ok = m["month"]; !ok {
				return nil, false
			}
		}
		out[jsonString(id)] = m
	}
	return out, true
}

func readHandoverState(t *testing.T, dir, phase string) *handoverState {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, phase+".json"))
	if err != nil {
		t.Fatalf("state of phase %s: %v (run the phases in order: %v)", phase, err, handoverPhases)
	}
	var st handoverState
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	return &st
}

func writeHandoverState(t *testing.T, dir string, st *handoverState) {
	t.Helper()
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, st.Phase+".json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}
