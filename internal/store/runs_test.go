// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func TestRunRetentionAcrossReopen(t *testing.T) {
	s, path := openTemp(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	put := func(id string, at *time.Time, clock time.Time) {
		t.Helper()
		if err := s.SaveRun(ctx, RunRecord{ID: id, FinishedAt: at, Snapshot: json.RawMessage(`{"state":"test"}`)}, clock); err != nil {
			t.Fatal(err)
		}
	}
	put("active", nil, now)
	for i := range MaxFinishedRuns + 3 {
		at := now.Add(time.Duration(i-MaxFinishedRuns-3) * time.Second)
		put(fmt.Sprintf("%04d", i), &at, now)
	}
	records, err := s.RunRecords(ctx, now)
	if err != nil || len(records) != MaxFinishedRuns+1 {
		t.Fatalf("records %d, error %v", len(records), err)
	}
	for _, r := range records {
		if r.ID == "0000" || r.ID == "0001" || r.ID == "0002" {
			t.Fatalf("oldest run retained: %s", r.ID)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	records, err = s.RunRecords(ctx, now)
	if err != nil || len(records) != MaxFinishedRuns+1 {
		t.Fatalf("count limit after reopen: %d records, %v", len(records), err)
	}
	records, err = s.RunRecords(ctx, now.Add(RunRetention))
	if err != nil || len(records) != 1 || records[0].ID != "active" {
		t.Fatalf("after 30 days: %+v, %v", records, err)
	}
	// The exact age boundary expires; one nanosecond younger survives.
	boundary := now
	young := now.Add(time.Nanosecond)
	put("boundary", &boundary, now)
	put("young", &young, now)
	records, err = s.RunRecords(ctx, now.Add(RunRetention))
	if err != nil || len(records) != 2 || records[1].ID != "young" {
		t.Fatalf("age boundary: %+v, %v", records, err)
	}
}
