// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"encoding/json"
	"fmt"
	"testing"
)

// DatasetBestand is the anonymised database of a real installation in
// env/testdata/bestand.db (see README). The backend starts with a copy of it
// when the compose overlay env/compose.go-bestand.yaml is used.
const DatasetBestand = "bestand"

// Facts about env/testdata/bestand.db. Names are not asserted: the tests
// check structure, counts and references only.
const (
	bestandZones     = 12
	bestandSequences = 4
	bestandSchedules = 4
	bestandHistory   = 6503
	// History rows of a zone that no longer exists (zone_id 15).
	bestandOrphanZone    = 15
	bestandOrphanHistory = 27
	bestandZone1History  = 836
	// GET /history returns at most this many rows.
	historyLimitMax = 1000
)

// setupBestand returns the environment or skips the test unless the backend
// was started with the anonymised database. Run these tests separately
// (-run TestBestand): the other tests expect an empty database.
func setupBestand(t *testing.T) *Env {
	t.Helper()
	e := setup(t)
	if e.Dataset != DatasetBestand {
		t.Skip("IRRIGATION_TEST_DATASET != bestand: tests on the anonymised database skipped")
	}
	return e
}

// TestBestandSchema checks that the backend keeps the tables of an existing
// installation: the Go backend has to open the same SQLite file (plan 5.1).
func TestBestandSchema(t *testing.T) {
	e := setupBestand(t)
	tables := e.Call(t, "GET /database/schema", nil).Expect(t, 200).Object(t).ObjArr(t, "tables")
	have := map[string]bool{}
	for _, tb := range tables {
		tb.Kinds(t, "name", KString, "columns", KArray)
		have[tb.Str(t, "name")] = true
	}
	for _, want := range []string{"zones", "sequences", "schedules", "history", "settings",
		"weather_log", "winter_mode", "seasonal_factors", "users", "config"} {
		if !have[want] {
			t.Errorf("table %s missing", want)
		}
	}
}

func TestBestandZones(t *testing.T) {
	e := setupBestand(t)
	zones := e.Call(t, "GET /zones", nil).Expect(t, 200).JSONContent(t).Array(t)
	if len(zones) != bestandZones {
		t.Fatalf("%d zones, want %d", len(zones), bestandZones)
	}
	for _, z := range zones {
		checkZone(t, z)
		id := z.Int(t, "id")
		// The single zone has the same content as the list entry.
		one := e.zone(t, id)
		checkZone(t, one)
		one.Equal(t, "name", z.Str(t, "name"))
	}
}

func TestBestandSequences(t *testing.T) {
	e := setupBestand(t)
	zoneIDs := e.bestandZoneIDs(t)
	seqs := e.Call(t, "GET /sequences", nil).Expect(t, 200).JSONContent(t).Array(t)
	if len(seqs) != bestandSequences {
		t.Fatalf("%d sequences, want %d", len(seqs), bestandSequences)
	}
	for _, s := range seqs {
		s.Kinds(t, "id", KInteger, "name", KString, "zones", KArray, "created_at", KString)
		steps := s.ObjArr(t, "zones")
		if len(steps) == 0 {
			t.Errorf("sequence %d has no steps", s.Int(t, "id"))
		}
		for _, st := range steps {
			st.Kinds(t, "zone_id", KInteger, "duration", KInteger)
			if !zoneIDs[st.Int(t, "zone_id")] {
				t.Errorf("sequence %d: step references unknown zone %d", s.Int(t, "id"), st.Int(t, "zone_id"))
			}
		}
	}
}

func TestBestandSchedules(t *testing.T) {
	e := setupBestand(t)
	seqIDs := map[int64]bool{}
	for _, s := range e.Call(t, "GET /sequences", nil).Expect(t, 200).Array(t) {
		seqIDs[s.Int(t, "id")] = true
	}
	scheds := e.Call(t, "GET /schedules", nil).Expect(t, 200).JSONContent(t).Array(t)
	if len(scheds) != bestandSchedules {
		t.Fatalf("%d schedules, want %d", len(scheds), bestandSchedules)
	}
	for _, s := range scheds {
		checkSchedule(t, s)
		if !seqIDs[s.Int(t, "sequence_id")] {
			t.Errorf("schedule %d references unknown sequence %d", s.Int(t, "id"), s.Int(t, "sequence_id"))
		}
		// All schedules of the dataset are disabled: no watering during the run.
		s.Equal(t, "enabled", 0)
		// sequence_zones repeats the steps of the sequence as JSON.
		if v, ok := s.Get("sequence_zones"); ok && v != nil {
			var steps []map[string]any
			if err := json.Unmarshal([]byte(v.(string)), &steps); err != nil || len(steps) == 0 {
				t.Errorf("schedule %d: sequence_zones is not a JSON array of steps", s.Int(t, "id"))
			}
		}
	}
}

func TestBestandHistory(t *testing.T) {
	e := setupBestand(t)
	// limit is capped: more rows exist than one call returns.
	all := e.Call(t, "GET /history", nil, "?limit=5000").Expect(t, 200).Array(t)
	if len(all) != historyLimitMax {
		t.Errorf("limit=5000: %d rows, want the cap %d (dataset has %d)", len(all), historyLimitMax, bestandHistory)
	}
	// Newest first by created_at (ids are not in that order in the dataset).
	for i := 1; i < len(all); i++ {
		if all[i-1].Str(t, "created_at") < all[i].Str(t, "created_at") {
			t.Fatalf("history not ordered newest first at row %d", i)
		}
	}
	if n := len(e.Call(t, "GET /history", nil, "?limit=10").Expect(t, 200).Array(t)); n != 10 {
		t.Errorf("limit=10: %d rows", n)
	}

	// Filter by zone, also for a zone that was deleted.
	for zone, want := range map[int64]int{1: bestandZone1History, bestandOrphanZone: bestandOrphanHistory} {
		rows := e.Call(t, "GET /history", nil, fmt.Sprintf("?limit=1000&zone_id=%d", zone)).Expect(t, 200).Array(t)
		if len(rows) != want {
			t.Errorf("zone_id=%d: %d rows, want %d", zone, len(rows), want)
		}
		for _, h := range rows {
			if h.Int(t, "zone_id") != zone {
				t.Fatalf("zone_id=%d: row with zone_id %d", zone, h.Int(t, "zone_id"))
			}
		}
	}
}

func TestBestandSettings(t *testing.T) {
	e := setupBestand(t)
	e.Call(t, "GET /settings/daily-check", nil).Expect(t, 200).Object(t).
		Kinds(t, "enabled", KBool, "time", KString, "mode", KString, "sequence_id", "integer|null").
		Equal(t, "enabled", false)
	e.Call(t, "GET /settings/winter-mode", nil).Expect(t, 200).Object(t).Equal(t, "enabled", false)
	if n := len(e.Call(t, "GET /seasonal-factors", nil).Expect(t, 200).Array(t)); n != 12 {
		t.Errorf("%d seasonal factors, want 12", n)
	}
}

// TestBestandBackupExport exports the whole database (several MB of history
// and weather log).
func TestBestandBackupExport(t *testing.T) {
	e := setupBestand(t)
	e.Call(t, "POST /backup/export", nil).Expect(t, 200).Object(t).Equal(t, "success", true)
}

func (e *Env) bestandZoneIDs(t *testing.T) map[int64]bool {
	t.Helper()
	ids := map[int64]bool{}
	for _, z := range e.Call(t, "GET /zones", nil).Expect(t, 200).Array(t) {
		ids[z.Int(t, "id")] = true
	}
	return ids
}
