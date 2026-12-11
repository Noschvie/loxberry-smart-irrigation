// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// bestandDB is the anonymised database of a real installation, written by
// the Node backend (test/conformance/README.md).
const bestandDB = "../../test/conformance/env/testdata/bestand.db"

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "irrigation.db")
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

// copyBestand copies the dataset so the file in the repository stays
// unchanged.
func copyBestand(t *testing.T) string {
	t.Helper()
	src, err := os.Open(bestandDB)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	path := filepath.Join(t.TempDir(), "irrigation.db")
	dst, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func count(t *testing.T, s *Store, table string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM ` + quoteIdent(table)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestOpenEmpty(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	if v, err := s.SchemaVersion(ctx); err != nil || v != len(migrations) {
		t.Fatalf("schema version %d (%v), want %d", v, err, len(migrations))
	}
	for _, table := range []string{"users", "zones", "config", "settings", "sequences", "schedules",
		"history", "weather_log", "winter_mode", "seasonal_factors"} {
		count(t, s, table) // fails if the table is missing
	}
	if n := count(t, s, "zones"); n != defaultZoneCount {
		t.Errorf("%d default zones, want %d", n, defaultZoneCount)
	}
	if n := count(t, s, "seasonal_factors"); n != 12 {
		t.Errorf("%d seasonal factors, want 12", n)
	}
	zone, ok, err := s.Zone(ctx, 1)
	if err != nil || !ok {
		t.Fatalf("zone 1: %v %v", ok, err)
	}
	// Values as the Node backend stores them: relay as integer, flags 0/1.
	for col, want := range map[string]any{
		"name": "Zone 1", "tasmota_topic": "Power1", "tasmota_relay": int64(1),
		"control_method": "tasmota", "enabled": int64(1), "is_active": int64(0), "moisture": int64(0),
	} {
		if v, _ := zone.Get(col); v != want {
			t.Errorf("zone 1 %s = %#v, want %#v", col, v, want)
		}
	}
	if v, _ := zone.Get("created_at"); !isString(v) {
		t.Errorf("created_at = %#v, want the stored string", v)
	}
	w, err := s.WinterMode(ctx)
	if err != nil || w.Enabled || w.ActivatedAt != nil {
		t.Errorf("winter mode %+v %v", w, err)
	}
	settings, err := s.Settings(ctx, "daily_check_%")
	if err != nil || len(settings) != 4 || settings["daily_check_time"].String != "04:00" || settings["daily_check_sequence_id"].Valid {
		t.Errorf("daily check settings %+v %v", settings, err)
	}
}

func isString(v any) bool { _, ok := v.(string); return ok }

// TestOpenTwice checks that migrations and default rows are idempotent.
func TestOpenTwice(t *testing.T) {
	s, path := openTemp(t)
	ctx := context.Background()
	if _, err := s.db.Exec(`DELETE FROM zones WHERE id > 2`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s2, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if n := count(t, s2, "zones"); n != 2 {
		t.Errorf("%d zones after reopen, want 2 (no new default zones)", n)
	}
	if n := count(t, s2, "seasonal_factors"); n != 12 {
		t.Errorf("%d seasonal factors after reopen", n)
	}
	if n := count(t, s2, "settings"); n != 4 {
		t.Errorf("%d settings after reopen", n)
	}
}

// TestOpenBestand opens the database of an existing installation: no row is
// added or lost, date columns stay strings, and the schema stays readable
// for the Node backend (same tables, user_version only).
func TestOpenBestand(t *testing.T) {
	path := copyBestand(t)
	ctx := context.Background()

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	before := map[string]int{}
	var version int
	raw.QueryRow(`PRAGMA user_version`).Scan(&version)
	for _, table := range []string{"zones", "sequences", "schedules", "history", "weather_log", "seasonal_factors", "settings"} {
		var n int
		if err := raw.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		before[table] = n
	}
	raw.Close()
	if version != 0 {
		t.Fatalf("dataset has user_version %d, want 0 (written by Node)", version)
	}

	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for table, n := range before {
		if got := count(t, s, table); got != n {
			t.Errorf("%s: %d rows after open, want %d", table, got, n)
		}
	}

	zones, err := s.Zones(ctx)
	if err != nil || len(zones) != before["zones"] {
		t.Fatalf("zones: %d %v", len(zones), err)
	}
	for _, z := range zones {
		if v, _ := z.Get("created_at"); !isString(v) {
			t.Errorf("zone created_at %#v", v)
		}
	}
	scheds, err := s.Schedules(ctx)
	if err != nil || len(scheds) != before["schedules"] {
		t.Fatalf("schedules: %d %v", len(scheds), err)
	}
	for _, sc := range scheds {
		if v, _ := sc.Get("sequence_zones"); v != nil {
			var steps []map[string]any
			if err := json.Unmarshal([]byte(v.(string)), &steps); err != nil {
				t.Errorf("sequence_zones %v: %v", v, err)
			}
		}
	}
	hist, err := s.History(ctx, 5000, "")
	if err != nil || len(hist) != 1000 {
		t.Fatalf("history: %d %v, want the cap 1000", len(hist), err)
	}
	for i := 1; i < len(hist); i++ {
		a, _ := hist[i-1].Get("created_at")
		b, _ := hist[i].Get("created_at")
		if a.(string) < b.(string) {
			t.Fatalf("history not newest first at %d", i)
		}
	}
	if v, err := s.SchemaVersion(ctx); err != nil || v != len(migrations) {
		t.Errorf("schema version %d %v", v, err)
	}
}

func TestOpenNewerSchema(t *testing.T) {
	s, path := openTemp(t)
	if _, err := s.db.Exec(`PRAGMA user_version = 99`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := Open(context.Background(), path); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("open of a newer schema: %v", err)
	}
}

func TestResetPreservesApplicationSettings(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	values := map[string]string{"app.initialized": "true", "app.weather.api_key": "secret"}
	if err := s.SaveAppConfig(ctx, values); err != nil {
		t.Fatal(err)
	}
	if err := s.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := s.AppConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got["app.initialized"] != "true" || got["app.weather.api_key"] != "secret" {
		t.Errorf("reset lost application settings: %v", got)
	}
}

func factors(t *testing.T, s *Store) [12]float64 {
	t.Helper()
	rows, err := s.SeasonalFactors(context.Background())
	if err != nil || len(rows) != 12 {
		t.Fatalf("factors: %d %v", len(rows), err)
	}
	var out [12]float64
	for i, r := range rows {
		v, _ := r.Get("factor")
		switch f := v.(type) {
		case float64:
			out[i] = f
		case int64:
			out[i] = float64(f)
		default:
			t.Fatalf("factor %#v", v)
		}
	}
	return out
}

func TestSeasonalFactorsBulk(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	want := [12]float64{0, 0, 0.2, 0.6, 0.8, 0.9, 1, 1, 0.8, 0.6, 0.3, 0}
	if err := s.SetSeasonalFactors(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got := factors(t, s); got != want {
		t.Errorf("factors %v, want %v", got, want)
	}
}

// TestSeasonalFactorsBulkAtomic: an invalid value changes no month, whether
// the validation or the database rejects it (BE-08).
func TestSeasonalFactorsBulkAtomic(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	before := factors(t, s)
	bad := [12]float64{0.4, 0.4, 9, 0.6, 0.8, 0.9, 1, 1, 0.8, 0.6, 0.3, 0}
	if err := s.SetSeasonalFactors(ctx, bad); err == nil {
		t.Fatal("invalid factor accepted")
	}
	if got := factors(t, s); got != before {
		t.Errorf("factors %v after rejected update, want %v", got, before)
	}

	// Without validation the CHECK constraint fails at March: the
	// transaction is rolled back, January and February keep their values.
	bad[2] = -1
	if err := s.setSeasonalFactorsUnchecked(ctx, bad); err == nil {
		t.Fatal("database accepted factor -1")
	}
	if got := factors(t, s); got != before {
		t.Errorf("factors %v after failed transaction, want %v", got, before)
	}

	// A missing month is an error as well.
	if _, err := s.db.Exec(`DELETE FROM seasonal_factors WHERE month = 12`); err != nil {
		t.Fatal(err)
	}
	ok := [12]float64{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}
	if err := s.SetSeasonalFactors(ctx, ok); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing month: %v, want ErrNotFound", err)
	}
	if f, _ := s.SeasonalFactor(ctx, 1); f == nil || *f != before[0] {
		t.Errorf("January %v after failed transaction, want %v", f, before[0])
	}
}

func TestSeasonalFactorSingle(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	if err := s.SetSeasonalFactor(ctx, 7, 0.5); err != nil {
		t.Fatal(err)
	}
	f, err := s.SeasonalFactor(ctx, 7)
	if err != nil || f == nil || *f != 0.5 {
		t.Errorf("July %v %v", f, err)
	}
	for _, c := range []struct {
		month  int
		factor float64
	}{{0, 0.5}, {13, 0.5}, {7, 1.5}, {7, -0.1}} {
		if err := s.SetSeasonalFactor(ctx, c.month, c.factor); err == nil {
			t.Errorf("month %d factor %v accepted", c.month, c.factor)
		}
	}
}

func TestWinterMode(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 9, 30, 0, 123e6, time.UTC)
	if err := s.SetWinterMode(ctx, true, now); err != nil {
		t.Fatal(err)
	}
	w, err := s.WinterMode(ctx)
	if err != nil || !w.Enabled || w.ActivatedAt == nil || *w.ActivatedAt != "2026-12-08T09:30:00.123Z" {
		t.Fatalf("winter mode %+v %v", w, err)
	}
	if err := s.SetWinterMode(ctx, false, now); err != nil {
		t.Fatal(err)
	}
	if w, _ := s.WinterMode(ctx); w.Enabled || w.ActivatedAt != nil {
		t.Errorf("winter mode %+v after switching off", w)
	}
}

func TestZoneNamesInTx(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	fail := errors.New("config file not written")
	err := s.InTx(ctx, func(tx *Tx) error {
		if err := tx.UpdateZoneNames(ctx, []ZoneName{{ID: 1.0, Name: "Rasen"}}); err != nil {
			return err
		}
		return fail
	})
	if !errors.Is(err, fail) {
		t.Fatalf("InTx: %v", err)
	}
	z, _, _ := s.Zone(ctx, 1)
	if v, _ := z.Get("name"); v != "Zone 1" {
		t.Errorf("name %v after rollback, want Zone 1", v)
	}
	err = s.InTx(ctx, func(tx *Tx) error {
		return tx.UpdateZoneNames(ctx, []ZoneName{{ID: 1.0, Name: "Rasen"}, {ID: 2.0, Name: ""}, {ID: nil, Name: "x"}})
	})
	if err != nil {
		t.Fatal(err)
	}
	z, _, _ = s.Zone(ctx, 1)
	if v, _ := z.Get("name"); v != "Rasen" {
		t.Errorf("name %v, want Rasen", v)
	}
	z, _, _ = s.Zone(ctx, 2)
	if v, _ := z.Get("name"); v != "Zone 2" {
		t.Errorf("zone 2 name %v, want unchanged", v)
	}
}

func TestRowJSON(t *testing.T) {
	r := Row{Cols: []string{"id", "name", "factor", "x"}, Vals: []any{int64(3), "a<b", 1.0, nil}}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // as the API writes responses
	if err := enc.Encode(r); err != nil {
		t.Fatal(err)
	}
	if b.String() != `{"id":3,"name":"a<b","factor":1,"x":null}`+"\n" {
		t.Errorf("JSON %s", b.String())
	}
}
