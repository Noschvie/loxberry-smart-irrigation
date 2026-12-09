// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestWriteWeatherLog(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	if err := s.WriteWeatherLog(ctx, 21.4, 55, 70, 12, "Teilweise bewölkt"); err != nil {
		t.Fatal(err)
	}
	var temp float64
	var hum, prob int64
	var desc, ts string
	if err := s.db.QueryRow(`SELECT temperature, humidity, rain_probability, description, timestamp FROM weather_log`).
		Scan(&temp, &hum, &prob, &desc, &ts); err != nil {
		t.Fatal(err)
	}
	if temp != 21.4 || hum != 55 || prob != 70 || desc != "Teilweise bewölkt" || ts == "" {
		t.Errorf("row %v %v %v %q %q", temp, hum, prob, desc, ts)
	}
}

func TestEnabledSchedules(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	z := loxoneZone(t, s, "A")
	seq, err := s.CreateSequence(ctx, "S", []SequenceStep{{ZoneID: z, Duration: 2}})
	if err != nil {
		t.Fatal(err)
	}
	on, off := true, false
	days, at := "[1,3]", "06:15"
	a, err := s.CreateSchedule(ctx, ScheduleFields{SequenceID: &seq, Days: &days, Time: &at, Enabled: &on})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSchedule(ctx, ScheduleFields{SequenceID: &seq, Days: &days, Time: &at, Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	got, err := s.EnabledSchedules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != (ScheduleTime{ID: a, Days: "[1,3]", Time: "06:15"}) {
		t.Errorf("EnabledSchedules = %+v", got)
	}
}

func TestSetMoistureByTasmota(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	m, topic := MethodTasmota, "beet"
	var ids []int64
	for i, name := range []string{"T1", "T2"} {
		relay := int64(i + 1)
		id, err := s.CreateZone(ctx, NewZone{Name: name, Control: ZoneControl{Method: &m, TasmotaTopic: &topic, TasmotaRelay: &relay}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	other := loxoneZone(t, s, "L")
	at := time.Date(2026, 6, 1, 6, 0, 0, 0, time.UTC)
	zs, err := s.SetMoistureByTasmota(ctx, "beet", 33, at)
	if err != nil {
		t.Fatal(err)
	}
	if len(zs) != 2 {
		t.Fatalf("zones %+v", zs)
	}
	all, err := s.EnabledZones(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range all {
		measured := z.MoistureUpdatedAt != nil
		want := slices.Contains(ids, z.ID)
		if measured != want || (measured && *z.Moisture != 33) {
			t.Errorf("zone %d (other %d): measured %v", z.ID, other, measured)
		}
	}
	if zs, err := s.SetMoistureByTasmota(ctx, "unknown", 33, at); err != nil || len(zs) != 0 {
		t.Errorf("unknown device: %v %v", zs, err)
	}
	if _, err := s.SetMoistureByTasmota(ctx, "beet", -1, at); !isValidationErr(err) {
		t.Errorf("-1: %v", err)
	}
}
