// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/Noschvie/loxberry-smart-irrigation/internal/actuator"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/actuator/actuatortest"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/control"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/irrigation"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/mqtt"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/scheduler"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/store"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/weather"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/ws"
)

func testDB(t *testing.T) *store.Store {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "irrigation.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestAutomationsReload(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	vienna, _ := time.LoadLocation("Europe/Vienna")
	sched := scheduler.New(nil, nil)
	t.Cleanup(func() { _ = sched.Close(context.Background()) })
	a := &automations{sched: sched, db: db, loc: vienna, log: discard(),
		irr: &irrigation.Service{Store: db}, wx: weather.NewService(nil)}

	m, out := store.MethodLoxone, "VI_1"
	z, err := db.CreateZone(ctx, store.NewZone{Name: "A", Control: store.ZoneControl{Method: &m, LoxoneOutput: &out}})
	if err != nil {
		t.Fatal(err)
	}
	seq, err := db.CreateSequence(ctx, "S", []store.SequenceStep{{ZoneID: z, Duration: 5}})
	if err != nil {
		t.Fatal(err)
	}
	on, days, at := true, "[1,2]", "05:30"
	s1, err := db.CreateSchedule(ctx, store.ScheduleFields{SequenceID: &seq, Days: &days, Time: &at, Enabled: &on})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetSettings(ctx, [][2]any{{"daily_check_enabled", "1"}, {"daily_check_time", "04:15"}}); err != nil {
		t.Fatal(err)
	}
	a.start(ctx)
	names := sched.Names("")
	want := []string{"daily_check", "moisture", "schedule_1", "weather"}
	if s1 != 1 || !slices.Equal(names, want) {
		t.Fatalf("jobs %v, want %v", names, want)
	}
	var next map[string]time.Time
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		next = sched.Next()
		if !next["daily_check"].IsZero() && !next["schedule_1"].IsZero() {
			break
		}
	}
	if d := next["daily_check"].In(vienna); d.Hour() != 4 || d.Minute() != 15 {
		t.Errorf("daily check due %s", d)
	}
	if d := next["schedule_1"].In(vienna); d.Hour() != 5 || d.Minute() != 30 || (d.Weekday() != time.Monday && d.Weekday() != time.Tuesday) {
		t.Errorf("schedule due %s", d)
	}

	// Disabled schedule and daily check are removed on reload.
	off := false
	if err := db.UpdateSchedule(ctx, s1, store.ScheduleFields{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSettings(ctx, [][2]any{{"daily_check_enabled", "0"}}); err != nil {
		t.Fatal(err)
	}
	a.reload(ctx)
	if names := sched.Names(""); !slices.Equal(names, []string{"moisture", "weather"}) {
		t.Errorf("jobs after reload %v", names)
	}
	// An invalid daily check time is not scheduled.
	if err := db.SetSettings(ctx, [][2]any{{"daily_check_enabled", "1"}, {"daily_check_time", "25:00"}}); err != nil {
		t.Fatal(err)
	}
	a.reload(ctx)
	if names := sched.Names(""); slices.Contains(names, "daily_check") {
		t.Errorf("invalid time scheduled: %v", names)
	}
}

func TestInbound(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	act := actuatortest.New()
	ctl := control.New(control.Options{Store: db, Actuators: act})
	t.Cleanup(func() { _ = ctl.Close(context.Background()) })
	hub := ws.NewHub(nil)
	in := &inbound{db: db, ctl: ctl, feedback: actuator.NewFeedbackHub(), hub: hub,
		base: func() string { return "irrigation" }, now: time.Now, log: discard()}

	m, out := store.MethodLoxone, "VI_1"
	z, err := db.CreateZone(ctx, store.NewZone{Name: "A", Control: store.ZoneControl{Method: &m, LoxoneOutput: &out}})
	if err != nil {
		t.Fatal(err)
	}
	moisture := func() (int64, bool) {
		t.Helper()
		zs, err := db.EnabledZones(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range zs {
			if x.ID == z {
				return *x.Moisture, x.MoistureUpdatedAt != nil
			}
		}
		t.Fatal("zone missing")
		return 0, false
	}
	in.handle(ctx, mqtt.Message{Topic: "irrigation/moisture/zone/" + itoa(z), Payload: []byte("37.5")})
	if v, measured := moisture(); v != 38 || !measured {
		t.Errorf("moisture %d %v, want 38 measured", v, measured)
	}
	// Out of range: ignored, the measurement stays.
	in.handle(ctx, mqtt.Message{Topic: "irrigation/moisture/zone/" + itoa(z), Payload: []byte("150")})
	if v, _ := moisture(); v != 38 {
		t.Errorf("moisture after 150: %d", v)
	}

	in.handle(ctx, mqtt.Message{Topic: "irrigation/command/zone/" + itoa(z), Payload: []byte("START")})
	if _, err := act.WaitCalls(1, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	in.handle(ctx, mqtt.Message{Topic: "irrigation/command/zone/" + itoa(z), Payload: []byte("stop")})
	calls, err := act.WaitCalls(2, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if calls[0].String() != itoa(z)+":ON" || calls[1].String() != itoa(z)+":OFF" {
		t.Errorf("commands %v", calls)
	}
	runs := ctl.Runs()
	if len(runs) != 1 || runs[0].Steps[0].Duration != manualMinutes*time.Minute {
		t.Errorf("runs %+v", runs)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func discard() *slog.Logger { return slog.New(slog.DiscardHandler) }
