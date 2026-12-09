// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"net/http"
	"testing"
	"time"
	_ "time/tzdata" // the backend time zone must not depend on the runner
)

// BackendTimeZone is the zone in which the backend evaluates schedule and
// daily check times (TZ of the backend container).
const BackendTimeZone = "Europe/Vienna"

// Clock reads the time of the backend under test. Schedules and the daily
// check fire on the backend clock, at full minutes; the tests plan their
// times with it instead of with the clock of the test runner.
type Clock struct {
	e      *Env
	loc    *time.Location
	offset time.Duration // backend minus local time
}

// Clock measures the offset between the backend and the local clock from
// the Date header of GET /api/health (second resolution).
func (e *Env) Clock(t *testing.T) *Clock {
	t.Helper()
	loc, err := time.LoadLocation(BackendTimeZone)
	if err != nil {
		t.Fatalf("time zone %s: %v", BackendTimeZone, err)
	}
	before := time.Now()
	resp, err := e.HTTP.Get(e.BaseURL + "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health: %v", err)
	}
	resp.Body.Close()
	after := time.Now()
	date, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		t.Fatalf("GET /api/health: no Date header: %v", err)
	}
	// The header is truncated to the second: assume the middle of it.
	mid := before.Add(after.Sub(before) / 2)
	return &Clock{e: e, loc: loc, offset: date.Add(500 * time.Millisecond).Sub(mid)}
}

// Now returns the current backend time in the backend time zone.
func (c *Clock) Now() time.Time { return time.Now().Add(c.offset).In(c.loc) }

// NextMinute returns the next full backend minute that is at least lead
// ahead, e.g. for "time": "06:15" of a schedule.
func (c *Clock) NextMinute(lead time.Duration) time.Time {
	return c.Now().Add(lead).Truncate(time.Minute).Add(time.Minute)
}

// Until returns the local duration until the backend time at.
func (c *Clock) Until(at time.Time) time.Duration { return at.Sub(c.Now()) }

// HHMM formats a backend time as used by schedules and the daily check.
func HHMM(at time.Time) string { return at.Format("15:04") }

// Weekday returns the weekday of at as used in schedule days (0 = Sunday).
func Weekday(at time.Time) int { return int(at.Weekday()) }
