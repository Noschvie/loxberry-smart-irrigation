// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

func loxoneZone(t *testing.T, s *Store, name string) int64 {
	t.Helper()
	id, err := s.CreateZone(context.Background(), NewZone{Name: name, Control: ZoneControl{Method: ptr(MethodLoxone), LoxoneOutput: ptr("VI_" + name)}})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func isValidationErr(err error) bool {
	var v *ValidationError
	return errors.As(err, &v)
}

func TestUpdateZoneSettings(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	id := loxoneZone(t, s, "A")

	// 0 is a valid threshold and optimum (BE-05).
	if err := s.UpdateZoneSettings(ctx, id, ZoneSettings{MoistureThreshold: ptr[int64](0), MoistureOptimal: ptr[int64](0)}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateZoneSettings(ctx, id, ZoneSettings{Name: ptr("B"), MoistureOptimal: ptr[int64](70),
		AutoWaterEnabled: ptr(true), DefaultDuration: ptr[int64](7)}); err != nil {
		t.Fatal(err)
	}
	row, _, _ := s.Zone(ctx, id)
	for col, want := range map[string]any{"name": "B", "moisture_threshold": int64(0), "moisture_optimal": int64(70),
		"auto_water_enabled": int64(1), "default_duration": int64(7)} {
		if v, _ := row.Get(col); v != want {
			t.Errorf("%s = %#v, want %#v", col, v, want)
		}
	}
	for name, zs := range map[string]ZoneSettings{
		"empty":            {},
		"blank name":       {Name: ptr(" ")},
		"duration 0":       {DefaultDuration: ptr[int64](0)},
		"threshold 101":    {MoistureThreshold: ptr[int64](101)},
		"optimum -1":       {MoistureOptimal: ptr[int64](-1)},
		"threshold > opt":  {MoistureThreshold: ptr[int64](80)},
		"both, th > opt":   {MoistureThreshold: ptr[int64](50), MoistureOptimal: ptr[int64](40)},
		"opt below stored": {MoistureThreshold: ptr[int64](30), MoistureOptimal: ptr[int64](20)},
	} {
		if err := s.UpdateZoneSettings(ctx, id, zs); !isValidationErr(err) {
			t.Errorf("%s: %v, want validation error", name, err)
		}
	}
	if err := s.UpdateZoneSettings(ctx, 999, ZoneSettings{Name: ptr("x")}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown zone: %v", err)
	}
}

func TestZoneMoisture(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	a := loxoneZone(t, s, "A")
	b := loxoneZone(t, s, "B")
	if _, err := s.db.Exec(`UPDATE zones SET enabled = 0 WHERE id NOT IN (?, ?)`, a, b); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE zones SET priority = 9 WHERE id = ?`, b); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 6, 1, 6, 0, 0, 0, time.FixedZone("CEST", 2*3600))
	if name, found, err := s.SetZoneMoisture(ctx, a, 0, at); err != nil || !found || name != "A" {
		t.Fatalf("SetZoneMoisture = %q %v %v", name, found, err)
	}
	if _, _, err := s.SetZoneMoisture(ctx, a, 101, at); !isValidationErr(err) {
		t.Errorf("101: %v", err)
	}
	if _, found, err := s.SetZoneMoisture(ctx, 99999, 50, at); err != nil || found {
		t.Errorf("unknown zone: %v %v", found, err)
	}
	zs, err := s.EnabledZones(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(zs) != 2 || zs[0].ID != b || zs[1].ID != a {
		t.Fatalf("zones %+v, want b (priority 9) before a", zs)
	}
	// New zone: moisture 0 as before, but no time of measurement.
	if zs[0].Moisture == nil || *zs[0].Moisture != 0 || zs[0].MoistureUpdatedAt != nil {
		t.Errorf("new zone %+v", zs[0])
	}
	if zs[1].Moisture == nil || *zs[1].Moisture != 0 || zs[1].MoistureUpdatedAt == nil || !zs[1].MoistureUpdatedAt.Equal(at) {
		t.Errorf("measured zone %+v", zs[1])
	}
	row, _, _ := s.Zone(ctx, a)
	if v, _ := row.Get("moisture_updated_at"); v != "2026-06-01T04:00:00Z" {
		t.Errorf("moisture_updated_at %#v", v)
	}
}

func TestSequenceCRUD(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	a, b := loxoneZone(t, s, "A"), loxoneZone(t, s, "B")
	id, err := s.CreateSequence(ctx, "S", []SequenceStep{{b, 3}, {a, 1}})
	if err != nil {
		t.Fatal(err)
	}
	seq, ok, err := s.Sequence(ctx, id)
	if err != nil || !ok || seq.Name != "S" || len(seq.Steps) != 2 || seq.Steps[0] != (SequenceStep{b, 3}) {
		t.Fatalf("sequence %+v %v %v", seq, ok, err)
	}
	rows, _ := s.Sequences(ctx)
	if v, _ := rows[0].Get("zones"); v != `[{"zone_id":`+itoa(b)+`,"duration":3},{"zone_id":`+itoa(a)+`,"duration":1}]` {
		t.Errorf("stored zones %v", v)
	}
	for name, steps := range map[string][]SequenceStep{
		"no steps":     nil,
		"duration 0":   {{a, 0}},
		"unknown zone": {{999, 1}},
		"zone 0":       {{0, 1}},
	} {
		if _, err := s.CreateSequence(ctx, "x", steps); !isValidationErr(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.CreateSequence(ctx, " ", []SequenceStep{{a, 1}}); !isValidationErr(err) {
		t.Errorf("blank name: %v", err)
	}
	if err := s.UpdateSequence(ctx, id, "T", []SequenceStep{{a, 5}}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateSequence(ctx, 999, "T", []SequenceStep{{a, 5}}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update unknown: %v", err)
	}
	// Deleting the sequence deletes its schedules (ON DELETE CASCADE).
	sch, err := s.CreateSchedule(ctx, ScheduleFields{SequenceID: &id, Days: ptr("[1]"), Time: ptr("05:00")})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSequence(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, _, found, _ := s.ScheduleSequence(ctx, sch); found {
		t.Error("schedule of a deleted sequence still there")
	}
	if err := s.DeleteSequence(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
	if _, ok, err := s.Sequence(ctx, id); ok || err != nil {
		t.Errorf("deleted sequence: %v %v", ok, err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestScheduleCRUD(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	a := loxoneZone(t, s, "A")
	seq, err := s.CreateSequence(ctx, "S", []SequenceStep{{a, 2}})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.CreateSchedule(ctx, ScheduleFields{Name: ptr("N"), SequenceID: &seq, Days: ptr("[1,3,5]"), Time: ptr("05:30")})
	if err != nil {
		t.Fatal(err)
	}
	row, _, _ := s.Schedule(ctx, id)
	for col, want := range map[string]any{"name": "N", "days": "[1,3,5]", "time": "05:30", "enabled": int64(1), "sequence_name": "S"} {
		if v, _ := row.Get(col); v != want {
			t.Errorf("%s = %#v, want %#v", col, v, want)
		}
	}
	if err := s.UpdateSchedule(ctx, id, ScheduleFields{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateSchedule(ctx, id, ScheduleFields{NameSet: true}); err != nil {
		t.Fatal(err)
	}
	row, _, _ = s.Schedule(ctx, id)
	if v, _ := row.Get("enabled"); v != int64(0) {
		t.Errorf("enabled %v", v)
	}
	if v, _ := row.Get("name"); v != nil {
		t.Errorf("name %v, want NULL", v)
	}
	if v, _ := row.Get("time"); v != "05:30" {
		t.Errorf("time %v changed by a partial update", v)
	}
	for name, f := range map[string]ScheduleFields{
		"missing time":     {SequenceID: &seq, Days: ptr("[1]")},
		"days not JSON":    {SequenceID: &seq, Days: ptr("Mo"), Time: ptr("05:00")},
		"days empty":       {SequenceID: &seq, Days: ptr("[]"), Time: ptr("05:00")},
		"day 7":            {SequenceID: &seq, Days: ptr("[7]"), Time: ptr("05:00")},
		"day twice":        {SequenceID: &seq, Days: ptr("[1,1]"), Time: ptr("05:00")},
		"time 24:00":       {SequenceID: &seq, Days: ptr("[1]"), Time: ptr("24:00")},
		"time 5:00":        {SequenceID: &seq, Days: ptr("[1]"), Time: ptr("5:00")},
		"unknown sequence": {SequenceID: ptr[int64](999), Days: ptr("[1]"), Time: ptr("05:00")},
	} {
		if _, err := s.CreateSchedule(ctx, f); !isValidationErr(err) {
			t.Errorf("%s: %v, want validation error", name, err)
		}
	}
	if err := s.UpdateSchedule(ctx, id, ScheduleFields{}); !isValidationErr(err) {
		t.Errorf("empty update: %v", err)
	}
	if err := s.UpdateSchedule(ctx, 999, ScheduleFields{Enabled: ptr(true)}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update unknown: %v", err)
	}
	if seqID, _, found, err := s.ScheduleSequence(ctx, id); err != nil || !found || seqID != seq {
		t.Errorf("schedule sequence %d %v %v", seqID, found, err)
	}
	if err := s.DeleteSchedule(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSchedule(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
}
