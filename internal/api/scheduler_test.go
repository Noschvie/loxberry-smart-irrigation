// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestSchedulerTimezones(t *testing.T) {
	location := func(name string) *time.Location {
		t.Helper()
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		return loc
	}
	vienna := location("Europe/Vienna")
	newYork := location("America/New_York")
	tests := []struct {
		name          string
		weekly, daily *time.Location
		wantWeekly    any
		wantDaily     any
	}{
		{"same zone", vienna, vienna, "Europe/Vienna", "Europe/Vienna"},
		{"separate zones", vienna, newYork, "Europe/Vienna", "America/New_York"},
		{"explicit UTC", time.UTC, time.UTC, "UTC", "UTC"},
		{"unknown", nil, nil, nil, nil},
		{"daily unknown", vienna, nil, "Europe/Vienna", nil},
		{"weekly unknown", nil, newYork, nil, "America/New_York"},
		{"unresolved local", time.FixedZone("Local", 3600), vienna, nil, "Europe/Vienna"},
		{"offset is not an identifier", time.FixedZone("", 3600), time.FixedZone("CET-only", 3600), nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, date := range []string{"2026-01-04T00:00:00Z", "2026-07-05T00:00:00Z"} {
				now, err := time.Parse(time.RFC3339, date)
				if err != nil {
					t.Fatal(err)
				}
				h := NewHandler(Options{
					Logger:             slog.New(slog.DiscardHandler),
					Location:           location("Asia/Tokyo"),
					ScheduleLocation:   tc.weekly,
					DailyCheckLocation: tc.daily,
					Now:                func() time.Time { return now },
				})
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/scheduler/timezones", nil))
				if w.Code != http.StatusOK {
					t.Fatalf("status %d: %s", w.Code, w.Body)
				}
				var got map[string]any
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				// Only zone metadata, never a next run or confirmation.
				want := map[string]any{"success": true, "weekly_schedules": tc.wantWeekly, "daily_check": tc.wantDaily}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("at %s: %v, want %v", date, got, want)
				}
			}
		})
	}
}
