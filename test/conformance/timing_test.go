// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// Tests that wait for the backend clock (schedules, daily check) and for
// real step durations (BE-01). Together they run about eight minutes, so
// they are opt-in: IRRIGATION_TEST_TIMING=1. CI runs them in a job of their
// own. They use stop-all and expect no other zones, so run them separately:
//
//	IRRIGATION_TEST_TIMING=1 go test -count=1 -v -run 'TestTiming' ./test/conformance/

// stepEnd is how long a sequence step of 2 minutes plus the pause between
// zones (5 s in Node) takes, with a margin for the backend.
const stepEnd = 2*time.Minute + 30*time.Second

func setupTiming(t *testing.T) *Env {
	t.Helper()
	e := setup(t)
	if os.Getenv("IRRIGATION_TEST_TIMING") != "1" {
		t.Skip("IRRIGATION_TEST_TIMING != 1: tests on the backend clock skipped")
	}
	return e
}

// sleepUntil waits until the backend time at plus extra.
func sleepUntil(t *testing.T, c *Clock, at time.Time, extra time.Duration) {
	t.Helper()
	if d := c.Until(at) + extra; d > 0 {
		t.Logf("waiting %s for backend time %s", d.Round(time.Second), at.Add(extra).Format("15:04:05"))
		time.Sleep(d)
	}
}

// switchedOn reports whether output received "1".
func switchedOn(t *testing.T, sim *Sim, output string) bool {
	return slices.Contains(loxoneValues(sim.LoxoneCalls(t), output), "1")
}

// waitOn waits up to timeout until output received "1".
func waitOn(t *testing.T, sim *Sim, output string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if switchedOn(t, sim, output) {
			return true
		}
		time.Sleep(500 * time.Millisecond)
	}
	return switchedOn(t, sim, output)
}

// TestTimingSchedule: a schedule starts its sequence at its time on the
// backend clock, is skipped under the winter lock, and still runs at its
// next time after a stop-all (BE-01: a stop does not disable later,
// independent runs).
func TestTimingSchedule(t *testing.T) {
	e := setupTiming(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	e.fullSeason(t)
	z, out := e.loxoneZone(t)
	seqID := e.newSequence(t, step(z, 2))
	c := e.Clock(t)

	// 1. Winter lock: the schedule is due but nothing is switched.
	e.winterMode(t, true)
	at := c.NextMinute(15 * time.Second)
	id := e.Call(t, "POST /schedules", map[string]any{
		"name": unique("timing"), "sequence_id": seqID, "days": "[0,1,2,3,4,5,6]",
		"time": HHMM(at), "enabled": 1,
	}).Expect(t, 200).Object(t).Success(t).Int(t, "id")
	t.Cleanup(func() { e.Call(t, "DELETE /schedules/{id}", nil, id) })
	sleepUntil(t, c, at, 20*time.Second)
	if switchedOn(t, sim, out) {
		t.Errorf("schedule at %s started the zone under the winter lock", HHMM(at))
	}

	// 2. Without winter lock the schedule starts the sequence.
	e.Call(t, "POST /settings/winter-mode", map[string]bool{"enabled": false}).Expect(t, 200)
	at = c.NextMinute(15 * time.Second)
	e.Call(t, "PUT /schedules/{id}", map[string]any{"time": HHMM(at)}, id).Expect(t, 200).Object(t).Success(t)
	sleepUntil(t, c, at, 0)
	if !waitOn(t, sim, out, 30*time.Second) {
		t.Fatalf("schedule at %s did not start the zone", HHMM(at))
	}
	e.zone(t, z).Equal(t, "is_active", 1)

	// 3. stop-all ends the run ...
	e.Call(t, "POST /operations/stop-all", nil).Expect(t, 200).Object(t).Success(t)
	e.waitLoxone(t, sim, out, "0")

	// ... and the schedule still fires at its next time.
	sim.Reset(t)
	at = c.NextMinute(15 * time.Second)
	e.Call(t, "PUT /schedules/{id}", map[string]any{"time": HHMM(at)}, id).Expect(t, 200).Object(t).Success(t)
	sleepUntil(t, c, at, 0)
	if !waitOn(t, sim, out, 30*time.Second) {
		t.Errorf("after stop-all the schedule at %s did not start the zone", HHMM(at))
	}
}

// TestTimingSequenceRestart (BE-01): a sequence started twice and then
// stopped with stop-all must not start its next zone.
func TestTimingSequenceRestart(t *testing.T) {
	e := setupTiming(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	e.fullSeason(t)
	zA, outA := e.loxoneZone(t)
	zB, outB := e.loxoneZone(t)
	id := e.newSequence(t, step(zA, 2), step(zB, 2))

	e.Call(t, "POST /sequences/{id}/start", nil, id).Expect(t, 200).Object(t).Success(t)
	start := time.Now()
	e.waitLoxone(t, sim, outA, "1")
	e.Call(t, "POST /sequences/{id}/start", nil, id).Expect(t, 200).Object(t).Success(t)
	e.waitLoxone(t, sim, outA, "1")

	e.Call(t, "POST /operations/stop-all", nil).Expect(t, 200).Object(t).Success(t)
	e.waitLoxone(t, sim, outA, "0")
	e.zone(t, zA).Equal(t, "is_active", 0)

	// Wait until the first step of both runs would have ended.
	startedB := waitOn(t, sim, outB, time.Until(start.Add(stepEnd)))
	if e.Deviates(t, "BE-01-SEQUENCE-RESTART") {
		if !startedB {
			t.Errorf("zone B was not started: the deviation BE-01-SEQUENCE-RESTART no longer holds")
		}
		return
	}
	if startedB {
		t.Errorf("zone B was started after stop-all")
	}
	e.zone(t, zB).Equal(t, "is_active", 0)
}

// TestTimingDailyCheckStop (BE-01): stop-all during the daily check in
// single-zone mode must end the check; the next zone is not started.
func TestTimingDailyCheckStop(t *testing.T) {
	e := setupTiming(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	e.fullSeason(t)
	zA, outA := e.loxoneZone(t)
	zB, outB := e.loxoneZone(t)
	for _, z := range []int64{zA, zB} {
		// 2 minutes: the shortest duration the seasonal rule keeps (E-07).
		e.Call(t, "PUT /zones/{id}", map[string]any{"default_duration": 2}, z).Expect(t, 200).Object(t).Success(t)
	}
	e.otherZonesWet(t, zA, zB)
	at := e.dailyCheckAtNextMinute(t)

	// The order of the zones is not specified: the first one switched on
	// is the running zone, the other one must not follow.
	first, next := "", ""
	deadline := time.Now().Add(30 * time.Second)
	for first == "" && time.Now().Before(deadline) {
		switch {
		case switchedOn(t, sim, outA):
			first, next = outA, outB
		case switchedOn(t, sim, outB):
			first, next = outB, outA
		default:
			time.Sleep(500 * time.Millisecond)
		}
	}
	if first == "" {
		t.Fatalf("daily check at %s started no zone", HHMM(at))
	}
	started := time.Now()

	e.Call(t, "POST /operations/stop-all", nil).Expect(t, 200).Object(t).Success(t)
	e.waitLoxone(t, sim, first, "0")

	// Node waits duration (2 min) plus 60 s before the next zone.
	startedNext := waitOn(t, sim, next, time.Until(started.Add(3*time.Minute+30*time.Second)))
	if e.Deviates(t, "BE-01-DAILY-CHECK") {
		if !startedNext {
			t.Errorf("the next zone was not started: the deviation BE-01-DAILY-CHECK no longer holds")
		}
		return
	}
	if startedNext {
		t.Errorf("the daily check started the next zone after stop-all")
	}
}

// otherZonesWet lets the daily check skip every enabled zone except keep:
// they report a moisture above their threshold (the twelve default zones
// of a new installation, zones of earlier tests).
func (e *Env) otherZonesWet(t *testing.T, keep ...int64) {
	t.Helper()
	sim := e.Sim(t)
	for _, z := range e.Call(t, "GET /zones", nil).Expect(t, 200).Array(t) {
		id := z.Int(t, "id")
		if slices.Contains(keep, id) {
			continue
		}
		sim.Publish(t, "irrigation/moisture/zone/"+jsonString(id), "100", false)
		Eventually(t, 5*time.Second, "moisture 100 of the other zones", func() bool {
			v, _ := e.zone(t, id).Get("moisture")
			return jsonEqual(v, 100)
		})
	}
}

// dailyCheckAtNextMinute enables the daily check in single-zone mode at
// the next minute of the backend clock, waits until then and returns the
// time. The settings are restored after the test.
func (e *Env) dailyCheckAtNextMinute(t *testing.T) time.Time {
	t.Helper()
	prev := e.Call(t, "GET /settings/daily-check", nil).Expect(t, 200).Object(t)
	t.Cleanup(func() { e.Call(t, "POST /settings/daily-check", prev.Raw()) })
	c := e.Clock(t)
	at := c.NextMinute(15 * time.Second)
	e.Call(t, "POST /settings/daily-check", map[string]any{
		"enabled": true, "time": HHMM(at), "mode": "zones", "sequence_id": nil,
	}).Expect(t, 200).Object(t).Success(t)
	sleepUntil(t, c, at, 0)
	return at
}

// TestTimingDailyCheckSeasonZero is the acceptance test of BE-06: with a
// seasonal factor of 0 % and otherwise allowed conditions the daily check
// in single-zone mode starts no zone and logs the reason.
func TestTimingDailyCheckSeasonZero(t *testing.T) {
	e := setupTiming(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	e.season(t, 0)
	z, out := e.loxoneZone(t)
	e.Call(t, "PUT /zones/{id}", map[string]any{"default_duration": 2}, z).Expect(t, 200).Object(t).Success(t)
	e.otherZonesWet(t, z)

	at := e.dailyCheckAtNextMinute(t)
	started := waitOn(t, sim, out, 40*time.Second)
	if e.Deviates(t, "BE-06-DAILY-CHECK-SEASON") {
		if !started {
			t.Errorf("zone was not started: the deviation BE-06-DAILY-CHECK-SEASON no longer holds")
		}
		return
	}
	if started {
		t.Fatalf("daily check at %s started a zone at a seasonal factor of 0 %%", HHMM(at))
	}
	e.zone(t, z).Equal(t, "is_active", 0)
	// The reason is logged.
	found := false
	for _, l := range e.Call(t, "GET /logs", nil, "?lines=500").Expect(t, 200).Object(t).Arr(t, "logs") {
		s, _ := l.(string)
		found = found || strings.Contains(s, "Saisonaler Faktor zu niedrig (0%)")
	}
	if !found {
		t.Errorf("no log line with the reason of the skipped zone")
	}
}
