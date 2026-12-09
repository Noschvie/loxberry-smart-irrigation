// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"regexp"
	"testing"
)

func TestHealth(t *testing.T) {
	e := setup(t)
	e.Call(t, "GET /health", nil).Expect(t, 200).JSONContent(t).Object(t).
		Kinds(t, "success", KBool, "status", KString, "mqtt_connected", KBool, "timestamp", KString).
		Equal(t, "status", "healthy")
}

func TestConfigWSPort(t *testing.T) {
	e := setup(t)
	e.Call(t, "GET /config/ws-port", nil).Expect(t, 200).Object(t).Kind(t, "wsPort", KInteger)
}

var logLine = regexp.MustCompile(`\b(INFO|WARN|ERROR)\b`)

func TestLogs(t *testing.T) {
	e := setup(t)
	o := e.Call(t, "GET /logs", nil, "?lines=5").Expect(t, 200).Object(t).
		Kinds(t, "success", KBool, "source", KString, "logs", KArray, "count", KInteger).
		Equal(t, "source", "file")
	logs := o.Arr(t, "logs")
	if n := o.Int(t, "count"); int(n) != len(logs) || n > 5 {
		t.Errorf("count %d, %d lines, want equal and <= 5", n, len(logs))
	}
	// The GUI classifies lines by the markers INFO, WARN and ERROR (3.1).
	for _, l := range logs {
		s, ok := l.(string)
		if !ok || !logLine.MatchString(s) {
			t.Errorf("log line %v has no INFO/WARN/ERROR marker", l)
		}
	}
	// lines is capped at 2000.
	if n := e.Call(t, "GET /logs", nil, "?lines=5000").Expect(t, 200).Object(t).Int(t, "count"); n > 2000 {
		t.Errorf("lines=5000: count %d, want <= 2000", n)
	}
}

func TestHistory(t *testing.T) {
	e := setup(t)
	for _, h := range e.Call(t, "GET /history", nil, "?limit=10").Expect(t, 200).JSONContent(t).Array(t) {
		h.Kinds(t,
			"id", KInteger,
			"zone_id", "integer|null",
			"zone_name", "string|null",
			"action", KString,
			"trigger_type", "string|null",
			"trigger_source", "string|null",
			"control_method", "string|null",
			"duration", "integer|null",
			"start_time", "string|null",
			"end_time", "string|null",
			"created_at", KString,
		)
	}
}

func TestBackupExport(t *testing.T) {
	e := setup(t)
	e.Call(t, "POST /backup/export", nil).Expect(t, 200).Object(t).
		Equal(t, "success", true).Kind(t, "saved_to", KString)
}

func TestBackupImportInvalid(t *testing.T) {
	e := setup(t)
	// Only the rejection: a real import would replace the test data.
	e.Call(t, "POST /backup/import", map[string]any{}).Expect(t, 400).Object(t).Failure(t)
}

func TestDatabaseReset(t *testing.T) {
	e := setup(t)
	// NODE_ENV=production as in operation: the route is not registered.
	e.Call(t, "POST /database/reset", nil).Expect(t, 404)
}

func TestDatabaseSchema(t *testing.T) {
	e := setup(t)
	o := e.Call(t, "GET /database/schema", nil).Expect(t, 200).Object(t).Equal(t, "success", true)
	names := map[string]bool{}
	for _, tbl := range o.ObjArr(t, "tables") {
		names[tbl.Str(t, "name")] = true
	}
	for _, want := range []string{"zones", "sequences", "schedules", "history", "seasonal_factors"} {
		if !names[want] {
			t.Errorf("schema: table %q missing", want)
		}
	}
}

func TestZonesControlStats(t *testing.T) {
	e := setup(t)
	e.loxoneZone(t)
	r := e.Call(t, "GET /zones/control-stats", nil)
	if e.Deviates(t, "NODE-02-CONTROL-STATS", r) {
		r.Expect(t, 400)
		return
	}
	o := r.Expect(t, 200).Object(t).Equal(t, "success", true).Kinds(t, "mqtt_required", KBool, "mqtt_connected", KBool)
	for _, st := range o.ObjArr(t, "stats") {
		st.Kinds(t, "control_method", KString, "count", KInteger, "enabled_count", KInteger)
	}
}

func TestUnknownRoute(t *testing.T) {
	e := setup(t)
	e.Call(t, "GET /does-not-exist", nil).Undocumented().Expect(t, 404)
}
