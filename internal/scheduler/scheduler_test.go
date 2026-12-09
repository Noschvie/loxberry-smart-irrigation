// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package scheduler

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Noschvie/loxberry-smart-irrigation/internal/clock"
)

func vienna(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func at(loc *time.Location, s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		panic(err)
	}
	return t
}

func TestDailyNext(t *testing.T) {
	loc := vienna(t)
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// 2026-03-29 and 2026-10-25 are the DST changes in Vienna (Sundays).
	tests := []struct {
		name string
		spec Daily
		from time.Time
		want string // RFC 3339
	}{
		{"later today", Daily{Hour: 6, Minute: 30, Location: loc}, at(loc, "2026-06-10 05:00"), "2026-06-10T06:30:00+02:00"},
		{"exactly due is not after", Daily{Hour: 6, Minute: 30, Location: loc}, at(loc, "2026-06-10 06:30"), "2026-06-11T06:30:00+02:00"},
		{"weekday filter", Daily{Hour: 4, Minute: 0, Weekdays: []time.Weekday{time.Monday}, Location: loc}, at(loc, "2026-06-10 05:00"), "2026-06-15T04:00:00+02:00"},
		{"sunday is 0", Daily{Hour: 4, Minute: 0, Weekdays: []time.Weekday{time.Sunday}, Location: loc}, at(loc, "2026-06-13 05:00"), "2026-06-14T04:00:00+02:00"},
		{"winter offset", Daily{Hour: 4, Minute: 0, Location: loc}, at(loc, "2026-12-08 05:00"), "2026-12-09T04:00:00+01:00"},
		{"across spring forward", Daily{Hour: 4, Minute: 0, Location: loc}, at(loc, "2026-03-28 05:00"), "2026-03-29T04:00:00+02:00"},
		{"time in the gap moves after it", Daily{Hour: 2, Minute: 30, Location: loc}, at(loc, "2026-03-29 00:00"), "2026-03-29T03:30:00+02:00"},
		{"day after the gap normal", Daily{Hour: 2, Minute: 30, Location: loc}, at(loc, "2026-03-29 04:00"), "2026-03-30T02:30:00+02:00"},
		{"repeated time first occurrence", Daily{Hour: 2, Minute: 30, Location: loc}, at(loc, "2026-10-25 00:00"), "2026-10-25T02:30:00+02:00"},
		{"repeated time only once", Daily{Hour: 2, Minute: 30, Location: loc}, time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC), "2026-10-26T02:30:00+01:00"},
		{"other zone", Daily{Hour: 4, Minute: 0, Location: ny}, time.Date(2026, 6, 10, 7, 0, 0, 0, time.UTC), "2026-06-10T04:00:00-04:00"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.spec.Next(tc.from)
			if got.Format(time.RFC3339) != tc.want {
				t.Errorf("Next(%s) = %s, want %s", tc.from.Format(time.RFC3339), got.Format(time.RFC3339), tc.want)
			}
		})
	}
}

func TestDailyRepeatedRunsOnce(t *testing.T) {
	loc := vienna(t)
	s := Daily{Hour: 2, Minute: 30, Location: loc}
	first := s.Next(at(loc, "2026-10-25 00:00"))
	second := s.Next(first)
	if second.Sub(first) < 23*time.Hour {
		t.Errorf("repeated 02:30 ran twice: %s then %s", first, second)
	}
}

func TestDailyNextAcrossTimezones(t *testing.T) {
	loc := vienna(t)
	tests := []struct {
		name, from, want, browserTime string
		hour                          int
	}{
		{"winter previous browser day", "2026-01-03T22:00:00Z", "2026-01-04T00:30:00+01:00", "2026-01-03 15:30 Sat", 0},
		{"summer previous browser day", "2026-07-04T21:00:00Z", "2026-07-05T00:30:00+02:00", "2026-07-04 15:30 Sat", 0},
		{"spring gap", "2026-03-29T00:00:00Z", "2026-03-29T03:30:00+02:00", "2026-03-28 18:30 Sat", 2},
		{"autumn first occurrence", "2026-10-24T22:00:00Z", "2026-10-25T02:30:00+02:00", "2026-10-24 17:30 Sat", 2},
	}
	browser, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			from, err := time.Parse(time.RFC3339, tc.from)
			if err != nil {
				t.Fatal(err)
			}
			for _, clockZone := range []string{"UTC", "Asia/Tokyo", "America/Los_Angeles"} {
				clockLoc, err := time.LoadLocation(clockZone)
				if err != nil {
					t.Fatal(err)
				}
				for _, weekdays := range [][]time.Weekday{nil, {time.Sunday}} {
					spec := Daily{Hour: tc.hour, Minute: 30, Weekdays: weekdays, Location: loc}
					got := spec.Next(from.In(clockLoc))
					if got.Format(time.RFC3339) != tc.want {
						t.Errorf("clock %s, weekdays %v: %s, want %s", clockZone, weekdays, got.Format(time.RFC3339), tc.want)
					}
					if display := got.In(browser).Format("2006-01-02 15:04 Mon"); display != tc.browserTime {
						t.Errorf("browser time %s, want %s", display, tc.browserTime)
					}
				}
			}
		})
	}
}

func TestEveryNext(t *testing.T) {
	loc := vienna(t)
	tests := []struct {
		name     string
		interval time.Duration
		from     time.Time
		want     string
	}{
		{"20 min", 20 * time.Minute, at(loc, "2026-06-10 10:05"), "2026-06-10T10:20:00+02:00"},
		{"20 min on the mark", 20 * time.Minute, at(loc, "2026-06-10 10:20"), "2026-06-10T10:40:00+02:00"},
		{"6 h", 6 * time.Hour, at(loc, "2026-06-10 10:05"), "2026-06-10T12:00:00+02:00"},
		{"6 h midnight", 6 * time.Hour, at(loc, "2026-06-10 19:00"), "2026-06-11T00:00:00+02:00"},
		{"6 h over spring forward", 6 * time.Hour, at(loc, "2026-03-29 01:00"), "2026-03-29T06:00:00+02:00"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Every{Interval: tc.interval, Location: loc}.Next(tc.from)
			if got.Format(time.RFC3339) != tc.want {
				t.Errorf("Next = %s, want %s", got.Format(time.RFC3339), tc.want)
			}
		})
	}
}

func TestParseTime(t *testing.T) {
	for _, ok := range []string{"00:00", "4:05", "23:59"} {
		if _, _, err := ParseTime(ok); err != nil {
			t.Errorf("ParseTime(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"", "24:00", "12:60", "12", "12:5", "ab:cd", "-1:00", "123:00"} {
		if _, _, err := ParseTime(bad); err == nil {
			t.Errorf("ParseTime(%q): no error", bad)
		}
	}
}

// advanceTo advances the fake clock in steps no longer than MaxSleep, so
// that the scheduler goroutines can follow: before every step it waits
// until each job of s waits on the clock.
func advanceTo(t *testing.T, s *Scheduler, c *clock.Fake, target time.Time) {
	t.Helper()
	for c.Now().Before(target) {
		waitPending(t, c, len(s.Names("")))
		c.Advance(min(target.Sub(c.Now()), MaxSleep))
	}
}

func waitPending(t *testing.T, c *clock.Fake, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for c.Pending() != n {
		if time.Now().After(deadline) {
			t.Fatalf("%d timers pending at %s, want %d", c.Pending(), c.Now(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

type recorder struct {
	mu   sync.Mutex
	dues []time.Time
	ch   chan time.Time
}

func newRecorder() *recorder { return &recorder{ch: make(chan time.Time, 16)} }

func (r *recorder) run(_ context.Context, due time.Time) {
	r.mu.Lock()
	r.dues = append(r.dues, due)
	r.mu.Unlock()
	r.ch <- due
}

func (r *recorder) wait(t *testing.T) time.Time {
	t.Helper()
	select {
	case d := <-r.ch:
		return d
	case <-time.After(5 * time.Second):
		t.Fatal("job did not run")
		return time.Time{}
	}
}

func TestSchedulerRunsAtDueTime(t *testing.T) {
	loc := vienna(t)
	c := clock.NewFake(at(loc, "2026-06-10 05:58"))
	s := New(c, nil)
	defer s.Close(context.Background())
	r := newRecorder()
	s.Set(Job{Name: "daily", Spec: Daily{Hour: 6, Minute: 0, Location: loc}, Run: r.run})

	advanceTo(t, s, c, at(loc, "2026-06-10 06:00"))
	if got := r.wait(t); !got.Equal(at(loc, "2026-06-10 06:00")) {
		t.Errorf("due %s", got)
	}
	// Next day again.
	advanceTo(t, s, c, at(loc, "2026-06-11 06:00"))
	if got := r.wait(t); !got.Equal(at(loc, "2026-06-11 06:00")) {
		t.Errorf("due %s", got)
	}
}

func TestSchedulerReplaceAndRemove(t *testing.T) {
	loc := vienna(t)
	c := clock.NewFake(at(loc, "2026-06-10 05:00"))
	s := New(c, nil)
	defer s.Close(context.Background())
	r := newRecorder()
	s.Set(Job{Name: "schedule_1", Spec: Daily{Hour: 6, Minute: 0, Location: loc}, Run: r.run})
	s.Set(Job{Name: "schedule_1", Spec: Daily{Hour: 5, Minute: 10, Location: loc}, Run: r.run})
	s.Set(Job{Name: "schedule_2", Spec: Daily{Hour: 5, Minute: 20, Location: loc}, Run: r.run})
	if got := s.Names("schedule_"); len(got) != 2 {
		t.Fatalf("Names = %v", got)
	}
	advanceTo(t, s, c, at(loc, "2026-06-10 05:10"))
	if got := r.wait(t); !got.Equal(at(loc, "2026-06-10 05:10")) {
		t.Errorf("replaced job due %s", got)
	}
	s.Remove("schedule_2")
	advanceTo(t, s, c, at(loc, "2026-06-10 06:30"))
	select {
	case d := <-r.ch:
		t.Errorf("removed or replaced job ran at %s", d)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestSchedulerSkipsLateRun(t *testing.T) {
	loc := vienna(t)
	c := clock.NewFake(at(loc, "2026-06-10 05:59"))
	s := New(c, nil)
	defer s.Close(context.Background())
	r := newRecorder()
	s.Set(Job{Name: "daily", Spec: Daily{Hour: 6, Minute: 0, Location: loc}, Run: r.run})
	waitPending(t, c, 1)
	// One jump far past the due time (suspended host).
	c.Advance(2 * time.Hour)
	select {
	case d := <-r.ch:
		t.Errorf("late run at %s was not skipped", d)
	case <-time.After(100 * time.Millisecond):
	}
	if n := s.Next()["daily"]; !n.Equal(at(loc, "2026-06-11 06:00")) {
		t.Errorf("next due %s", n)
	}
}

func TestSchedulerCloseCancelsRuns(t *testing.T) {
	loc := vienna(t)
	c := clock.NewFake(at(loc, "2026-06-10 05:59"))
	s := New(c, nil)
	started := make(chan struct{})
	ended := make(chan struct{})
	s.Set(Job{Name: "long", Spec: Daily{Hour: 6, Minute: 0, Location: loc}, Run: func(ctx context.Context, _ time.Time) {
		close(started)
		<-ctx.Done()
		close(ended)
	}})
	advanceTo(t, s, c, at(loc, "2026-06-10 06:00"))
	<-started
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	default:
		t.Error("Close returned before the run ended")
	}
}
