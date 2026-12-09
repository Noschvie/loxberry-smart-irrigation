// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Noschvie/loxberry-smart-irrigation/internal/actuator"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/appconfig"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/control"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/logbuf"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/store"
)

const testConfig = `{
  "initialized": true,
  "loxone": { "host": "lox:80", "username": "u", "password": "lox-secret" },
  "weather": { "provider": "openweathermap", "apiKey": "owm-key",
    "location": { "latitude": 48.2, "longitude": 16.37 },
    "rain": { "thresholdMm": 2, "forecastDays": 1 }, "temperature": { "minimumCelsius": 5 } },
  "mqtt": { "enabled": true, "broker": "mqtt://mosquitto:1883", "username": "mq", "password": "mqtt-secret", "baseTopic": "irrigation" }
}`

type fakeMQTT struct {
	mu        sync.Mutex
	winter    []bool
	connected bool
	applied   []appconfig.MQTT
	err       error
	published []published
	queried   chan []actuator.Zone
	// onPublish, if set, runs for every message (device simulation).
	onPublish func(p published)
}

type published struct {
	topic   string
	payload string
	retain  bool
}

func (f *fakeMQTT) BaseTopic() string { return "irrigation" }
func (f *fakeMQTT) Publish(_ context.Context, topic string, payload []byte, _ byte, retain bool) error {
	if !f.connected {
		return actuator.ErrNotConnected
	}
	p := published{topic, string(payload), retain}
	f.mu.Lock()
	f.published = append(f.published, p)
	f.mu.Unlock()
	if f.onPublish != nil {
		f.onPublish(p)
	}
	return nil
}
func (f *fakeMQTT) QueryTasmota(_ context.Context, zones []actuator.Zone) {
	if f.queried != nil {
		f.queried <- zones
	}
}
func (f *fakeMQTT) messages() []published {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]published(nil), f.published...)
}

func (f *fakeMQTT) Connected() bool { return f.connected }
func (f *fakeMQTT) WinterMode(_ context.Context, on bool) {
	f.winter = append(f.winter, on)
}
func (f *fakeMQTT) Apply(_ context.Context, c appconfig.MQTT) error {
	f.applied = append(f.applied, c)
	return f.err
}

type env struct {
	t       *testing.T
	h       http.Handler
	db      *store.Store
	dbPath  string
	cfg     *appconfig.Store
	cfgPath string
	ring    *logbuf.Ring
	mqtt    *fakeMQTT
	reloads *atomic.Int32
	weather *weatherFake
	opts    Options
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvWith(t, nil)
}

// newEnvWith serves the routes of the run control too if act is set.
func newEnvWith(t *testing.T, act actuator.Actuator) *env {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "irrigation.db")
	db, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	cfgDir := filepath.Join(dir, "config")
	os.Mkdir(cfgDir, 0o700)
	cfgPath := filepath.Join(cfgDir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(testConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := appconfig.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	ring := logbuf.NewRing(logbuf.DefaultLines)
	vienna, _ := time.LoadLocation("Europe/Vienna")
	logger := slog.New(logbuf.NewHandler(slog.NewJSONHandler(io.Discard, nil), ring, vienna))
	m := &fakeMQTT{}
	var ctl *control.Controller
	if act != nil {
		ctl = control.New(control.Options{Store: db, Actuators: act, Logger: logger})
		t.Cleanup(func() { _ = ctl.Close(context.Background()) })
	}
	reloads := &atomic.Int32{}
	wf := newWeatherFake(t, cfg, vienna)
	opts := Options{
		Logger: logger, Store: db, Config: cfg, Logs: ring, MQTT: m, WSPort: 3001, Location: vienna, Control: ctl,
		// 31 July 22:30 UTC is already August in Vienna.
		Now:                func() time.Time { return time.Date(2026, 7, 31, 22, 30, 0, 0, time.UTC) },
		OnSchedulesChanged: func() { reloads.Add(1) },
		Weather:            wf.svc,
		ExportDir:          filepath.Join(dir, "exports"),
		TasmotaFeedback:    actuator.NewFeedbackHub(),
		TasmotaTimeout:     200 * time.Millisecond,
	}
	h := NewHandler(opts)
	return &env{t: t, h: h, db: db, dbPath: dbPath, cfg: cfg, cfgPath: cfgPath, ring: ring, mqtt: m, reloads: reloads, weather: wf, opts: opts}
}

type resp struct {
	status int
	header http.Header
	body   []byte
}

func (e *env) do(method, path string, body any) resp {
	e.t.Helper()
	var r io.Reader
	if body != nil {
		if s, ok := body.(string); ok {
			r = strings.NewReader(s)
		} else {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
	}
	req := httptest.NewRequest(method, path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return resp{rec.Code, rec.Header(), rec.Body.Bytes()}
}

func (r resp) object(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.body, &m); err != nil {
		t.Fatalf("body %s: %v", r.body, err)
	}
	return m
}

func (r resp) array(t *testing.T) []map[string]any {
	t.Helper()
	var a []map[string]any
	if err := json.Unmarshal(r.body, &a); err != nil {
		t.Fatalf("body %s: %v", r.body, err)
	}
	return a
}

func expect(t *testing.T, r resp, status int) resp {
	t.Helper()
	if r.status != status {
		t.Fatalf("status %d, want %d: %s", r.status, status, r.body)
	}
	return r
}

func TestHealth(t *testing.T) {
	e := newEnv(t)
	r := expect(t, e.do("GET", "/api/health", nil), 200)
	if ct := r.header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type %q", ct)
	}
	o := r.object(t)
	if o["success"] != true || o["status"] != "healthy" || o["mqtt_connected"] != false ||
		o["timestamp"] != "2026-07-31T22:30:00.000Z" {
		t.Errorf("health %v", o)
	}
	expect(t, e.do("GET", "/api/does-not-exist", nil), 404)
	expect(t, e.do("POST", "/api/database/reset", nil), 404)
}

func TestLogs(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 150; i++ {
		e.ring.Add("[2026-12-08 10:00:00.000] INFO  line")
	}
	for q, want := range map[string]int{"": 100, "?lines=5": 5, "?lines=5000": 150, "?lines=abc": 150, "?lines=0": 0, "?lines=-3": 0} {
		o := expect(t, e.do("GET", "/api/logs"+q, nil), 200).object(t)
		if o["source"] != "file" || int(o["count"].(float64)) != want || len(o["logs"].([]any)) != want {
			t.Errorf("logs%s: count %v, want %d", q, o["count"], want)
		}
	}
	o := expect(t, e.do("GET", "/api/config/ws-port", nil), 200).object(t)
	if o["wsPort"] != 3001.0 {
		t.Errorf("ws-port %v", o)
	}
}

func TestZones(t *testing.T) {
	e := newEnv(t)
	zones := expect(t, e.do("GET", "/api/zones", nil), 200).array(t)
	if len(zones) != 12 {
		t.Fatalf("%d zones", len(zones))
	}
	z := zones[0]
	if z["id"] != 1.0 || z["enabled"] != 1.0 || z["is_active"] != 0.0 || z["last_watered"] != nil || z["control_method"] != "tasmota" {
		t.Errorf("zone %v", z)
	}
	if _, ok := z["created_at"].(string); !ok {
		t.Errorf("created_at %v", z["created_at"])
	}
	expect(t, e.do("GET", "/api/zones/3", nil), 200)
	expect(t, e.do("GET", "/api/zones/3abc", nil), 200) // parseInt semantics
	o := expect(t, e.do("GET", "/api/zones/999", nil), 404).object(t)
	if o["error"] != "Zone nicht gefunden" || o["success"] != nil {
		t.Errorf("404 body %v", o)
	}
	expect(t, e.do("GET", "/api/zones/abc", nil), 400)
}

func TestSequencesAndSchedules(t *testing.T) {
	e := newEnv(t)
	exec(t, e, `INSERT INTO sequences (id, name, zones) VALUES (1, 'S', '[{"zone_id":1,"duration":5},{"zone_id":2,"duration":7}]')`)
	exec(t, e, `INSERT INTO schedules (id, name, sequence_id, days, time, enabled) VALUES (1, 'P', 1, '[1,3]', '06:00', 0)`)
	exec(t, e, `INSERT INTO schedules (id, name, sequence_id, days, time, enabled) VALUES (2, 'Q', 99, '[2]', '05:00', 1)`)

	seqs := expect(t, e.do("GET", "/api/sequences", nil), 200).array(t)
	steps, ok := seqs[0]["zones"].([]any)
	if len(seqs) != 1 || !ok || len(steps) != 2 {
		t.Fatalf("sequences %v", seqs)
	}
	scheds := expect(t, e.do("GET", "/api/schedules", nil), 200).array(t)
	if len(scheds) != 2 || scheds[0]["time"] != "05:00" {
		t.Fatalf("schedules %v", scheds)
	}
	// Unknown sequence: null name and steps, duration 0.
	if scheds[0]["sequence_name"] != nil || scheds[0]["total_duration"] != 0.0 {
		t.Errorf("schedule without sequence %v", scheds[0])
	}
	if scheds[1]["sequence_name"] != "S" || scheds[1]["total_duration"] != 12.0 || scheds[1]["days"] != "[1,3]" {
		t.Errorf("schedule %v", scheds[1])
	}
	one := expect(t, e.do("GET", "/api/schedules/1", nil), 200).object(t)
	if one["total_duration"] != 12.0 {
		t.Errorf("schedule 1 %v", one)
	}
	expect(t, e.do("GET", "/api/schedules/77", nil), 404)
	expect(t, e.do("GET", "/api/schedules/x", nil), 400)
}

func exec(t *testing.T, e *env, q string) {
	t.Helper()
	// Test data through a second connection to the same file.
	raw, err := sql.Open("sqlite", e.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(q); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryAndSchema(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 3; i++ {
		exec(t, e, `INSERT INTO history (zone_id, zone_name, action, created_at) VALUES (1, 'Zone 1', 'start', '2026-12-0`+string(rune('1'+i))+` 10:00:00')`)
	}
	exec(t, e, `INSERT INTO history (zone_id, zone_name, action, created_at) VALUES (2, 'Zone 2', 'start', '2026-11-01 10:00:00')`)
	h := expect(t, e.do("GET", "/api/history?limit=2", nil), 200).array(t)
	if len(h) != 2 || h[0]["created_at"] != "2026-12-03 10:00:00" {
		t.Errorf("history %v", h)
	}
	if h := expect(t, e.do("GET", "/api/history?zone_id=2", nil), 200).array(t); len(h) != 1 {
		t.Errorf("zone 2 history %v", h)
	}
	if h := expect(t, e.do("GET", "/api/history?limit=0", nil), 200).array(t); len(h) != 4 {
		t.Errorf("limit=0 (default 100): %d rows", len(h))
	}

	o := expect(t, e.do("GET", "/api/database/schema", nil), 200).object(t)
	found := false
	for _, tb := range o["tables"].([]any) {
		m := tb.(map[string]any)
		if m["name"] == "zones" {
			found = true
			cols := m["columns"].([]any)
			id := cols[0].(map[string]any)
			if id["name"] != "id" || id["primary_key"] != true || id["type"] != "INTEGER" {
				t.Errorf("zones.id %v", id)
			}
		}
	}
	if !found || o["success"] != true {
		t.Errorf("schema %v", o)
	}
}

func TestSettingsConfigWithoutSecrets(t *testing.T) {
	e := newEnv(t)
	r := expect(t, e.do("GET", "/api/settings/config", nil), 200)
	for _, secret := range []string{"lox-secret", "owm-key", "mqtt-secret", "password", "apiKey\""} {
		if bytes.Contains(r.body, []byte(secret)) {
			t.Errorf("response contains %q: %s", secret, r.body)
		}
	}
	o := r.object(t)
	if o["weather"].(map[string]any)["apiKeyConfigured"] != true || o["mqtt"].(map[string]any)["connected"] != false {
		t.Errorf("config %v", o)
	}
}

func TestSettingsConfigSave(t *testing.T) {
	e := newEnv(t)
	body := map[string]any{
		"weather": map[string]any{"provider": "openweathermap", "location": map[string]any{"latitude": 1, "longitude": 2},
			"rain": map[string]any{"thresholdMm": 4}},
		"zones": []any{map[string]any{"id": 1, "name": "Rasen"}, map[string]any{"id": 2}},
	}
	o := expect(t, e.do("POST", "/api/settings/config", body), 200).object(t)
	if o["success"] != true {
		t.Fatalf("save %v", o)
	}
	c := e.cfg.Get()
	// Same provider without key: the stored key stays.
	if c.Weather.APIKey != "owm-key" || c.Weather.Rain.ThresholdMm != 4 || c.Weather.Location.Latitude != 1 {
		t.Errorf("weather %+v", c.Weather)
	}
	if z := expect(t, e.do("GET", "/api/zones/1", nil), 200).object(t); z["name"] != "Rasen" {
		t.Errorf("zone 1 %v", z)
	}
	// Persisted: a restart reads the same.
	again, _, err := appconfig.Load(e.cfgPath)
	if err != nil || again.Get().Weather.Rain.ThresholdMm != 4 {
		t.Errorf("after restart %+v %v", again.Get().Weather, err)
	}
}

// TestSettingsConfigWriteError: the file cannot be written; the API reports
// the error without secrets and the zone names are rolled back (BE-07).
func TestSettingsConfigWriteError(t *testing.T) {
	e := newEnv(t)
	if err := os.RemoveAll(filepath.Dir(e.cfgPath)); err != nil {
		t.Fatal(err)
	}
	r := expect(t, e.do("POST", "/api/settings/config", map[string]any{
		"loxone": map[string]any{"host": "new", "username": "u", "password": "new-secret"},
		"zones":  []any{map[string]any{"id": 1, "name": "Rasen"}},
	}), 500)
	o := r.object(t)
	if o["success"] != false || o["error"] != msgConfigNotSaved {
		t.Errorf("error body %v", o)
	}
	if bytes.Contains(r.body, []byte("secret")) || bytes.Contains(r.body, []byte(e.cfgPath)) {
		t.Errorf("error leaks details: %s", r.body)
	}
	if z := expect(t, e.do("GET", "/api/zones/1", nil), 200).object(t); z["name"] != "Zone 1" {
		t.Errorf("zone name %v changed although the configuration was not saved", z["name"])
	}
	if e.cfg.Get().Loxone.Host != "lox:80" {
		t.Error("configuration in memory changed")
	}
}

// TestMQTTConfigPersists: enabled and baseTopic are in the file after a
// restart; broker and credentials stay (BE-04).
func TestMQTTConfigPersists(t *testing.T) {
	e := newEnv(t)
	o := expect(t, e.do("POST", "/api/mqtt/config", map[string]any{"enabled": false, "baseTopic": "garden"}), 200).object(t)
	c := o["config"].(map[string]any)
	if o["success"] != true || c["enabled"] != false || c["baseTopic"] != "garden" || c["username"] != "[SET]" || c["broker"] != "mqtt://mosquitto:1883" {
		t.Errorf("response %v", o)
	}
	if len(e.mqtt.applied) != 1 || e.mqtt.applied[0].BaseTopic != "garden" {
		t.Errorf("MQTT not restarted with the new settings: %+v", e.mqtt.applied)
	}
	again, _, err := appconfig.Load(e.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	m := again.Get().MQTT
	if m.Enabled || m.BaseTopic != "garden" || m.Broker != "mqtt://mosquitto:1883" || m.Password != "mqtt-secret" || m.Username != "mq" {
		t.Errorf("after restart %+v", m)
	}
	s := expect(t, e.do("GET", "/api/mqtt/status", nil), 200).object(t)
	if s["enabled"] != false || s["baseTopic"] != "garden" || s["password"] != nil {
		t.Errorf("status %v", s)
	}
	// Only the given fields change.
	expect(t, e.do("POST", "/api/mqtt/config", map[string]any{"enabled": true}), 200)
	if m := e.cfg.Get().MQTT; !m.Enabled || m.BaseTopic != "garden" {
		t.Errorf("partial update %+v", m)
	}
}

func TestMQTTConfigErrors(t *testing.T) {
	e := newEnv(t)
	e.mqtt.err = errors.New("broker unreachable")
	o := expect(t, e.do("POST", "/api/mqtt/config", map[string]any{"baseTopic": "x"}), 500).object(t)
	if o["success"] != false || !strings.Contains(o["error"].(string), "gespeichert") {
		t.Errorf("restart error %v", o)
	}
	if e.cfg.Get().MQTT.BaseTopic != "x" {
		t.Error("saved settings lost after restart error")
	}

	e.mqtt.err = nil
	os.RemoveAll(filepath.Dir(e.cfgPath))
	r := expect(t, e.do("POST", "/api/mqtt/config", map[string]any{"baseTopic": "y"}), 500)
	if o := r.object(t); o["error"] != msgConfigNotSaved || bytes.Contains(r.body, []byte("secret")) {
		t.Errorf("write error %s", r.body)
	}
	if e.cfg.Get().MQTT.BaseTopic != "x" {
		t.Error("configuration in memory changed after write error")
	}
	if len(e.mqtt.applied) != 1 {
		t.Error("MQTT restarted although nothing was saved")
	}
}

func TestWinterModeAndDailyCheck(t *testing.T) {
	e := newEnv(t)
	o := expect(t, e.do("GET", "/api/settings/winter-mode", nil), 200).object(t)
	if o["enabled"] != false || o["activatedAt"] != nil {
		t.Errorf("winter mode %v", o)
	}
	o = expect(t, e.do("POST", "/api/settings/winter-mode", map[string]any{"enabled": true}), 200).object(t)
	wm := o["winterMode"].(map[string]any)
	if o["success"] != true || wm["enabled"] != true || wm["activatedAt"] != "2026-07-31T22:30:00.000Z" {
		t.Errorf("winter mode on %v", o)
	}
	if len(e.mqtt.winter) != 1 || !e.mqtt.winter[0] {
		t.Errorf("winter mode published %v", e.mqtt.winter)
	}
	expect(t, e.do("POST", "/api/settings/winter-mode", map[string]any{"enabled": "yes"}), 400)
	expect(t, e.do("POST", "/api/settings/winter-mode", map[string]any{}), 400)

	o = expect(t, e.do("GET", "/api/settings/daily-check", nil), 200).object(t)
	if o["enabled"] != false || o["time"] != "04:00" || o["mode"] != "zones" || o["sequence_id"] != nil {
		t.Errorf("daily check %v", o)
	}
	o = expect(t, e.do("POST", "/api/settings/daily-check", map[string]any{"enabled": true, "time": "05:15", "mode": "sequence", "sequence_id": 3}), 200).object(t)
	if o["success"] != true || o["config"].(map[string]any)["time"] != "05:15" {
		t.Errorf("save %v", o)
	}
	if e.reloads.Load() != 1 {
		t.Errorf("scheduler reloads %d after saving the daily check", e.reloads.Load())
	}
	o = expect(t, e.do("GET", "/api/settings/daily-check", nil), 200).object(t)
	if o["enabled"] != true || o["time"] != "05:15" || o["mode"] != "sequence" || o["sequence_id"] != 3.0 {
		t.Errorf("daily check after save %v", o)
	}

	o = expect(t, e.do("GET", "/api/settings/control-methods", nil), 200).object(t)
	if len(o["methods"].([]any)) != 3 || o["mqtt_enabled"] != true || o["mqtt_connected"] != false {
		t.Errorf("control methods %v", o)
	}
}

func TestSeasonalFactors(t *testing.T) {
	e := newEnv(t)
	if f := expect(t, e.do("GET", "/api/seasonal-factors", nil), 200).array(t); len(f) != 12 {
		t.Fatalf("%d factors", len(f))
	}
	o := expect(t, e.do("GET", "/api/seasonal-factors/current", nil), 200).object(t)
	if o["month"] != 8.0 || o["month_name"] != "August" || o["factor"] != 1.0 || o["percentage"] != 100.0 {
		t.Errorf("current (August in Vienna) %v", o)
	}
	o = expect(t, e.do("PUT", "/api/seasonal-factors/7", map[string]any{"factor": 0.555}), 200).object(t)
	if o["percentage"] != 56.0 || o["month"] != 7.0 {
		t.Errorf("put %v", o)
	}
	expect(t, e.do("PUT", "/api/seasonal-factors/13", map[string]any{"factor": 0.5}), 400)
	expect(t, e.do("PUT", "/api/seasonal-factors/7", map[string]any{"factor": "0.5"}), 400)
	expect(t, e.do("PUT", "/api/seasonal-factors/7", map[string]any{"factor": 1.5}), 400)

	good := []float64{0, 0, 0.2, 0.6, 0.8, 0.9, 1, 1, 0.8, 0.6, 0.3, 0}
	expect(t, e.do("POST", "/api/seasonal-factors/bulk", map[string]any{"factors": good}), 200)
	bad := []any{0.4, 0.4, 9, 0.6, 0.8, 0.9, 1, 1, 0.8, 0.6, 0.3, 0}
	o = expect(t, e.do("POST", "/api/seasonal-factors/bulk", map[string]any{"factors": bad}), 400).object(t)
	if o["error"] != "Ungültiger Faktor für Monat 3: 9 (0.0-1.0 erwartet)" {
		t.Errorf("bulk error %v", o)
	}
	f := expect(t, e.do("GET", "/api/seasonal-factors", nil), 200).array(t)
	for i := range good {
		if f[i]["factor"] != good[i] {
			t.Errorf("month %d = %v after rejected bulk update, want %v", i+1, f[i]["factor"], good[i])
		}
	}
	expect(t, e.do("POST", "/api/seasonal-factors/bulk", map[string]any{"factors": []float64{1}}), 400)
}

func TestBadBody(t *testing.T) {
	e := newEnv(t)
	o := expect(t, e.do("POST", "/api/mqtt/config", "{not json"), 400).object(t)
	if o["success"] != false {
		t.Errorf("bad JSON %v", o)
	}
}

func TestParseIntJS(t *testing.T) {
	for in, want := range map[string]int64{"12": 12, " 7x": 7, "-3": -3, "+4": 4} {
		if got, ok := parseIntJS(in); !ok || got != want {
			t.Errorf("parseIntJS(%q) = %d %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "abc", "-", "99999999999999999999"} {
		if _, ok := parseIntJS(in); ok {
			t.Errorf("parseIntJS(%q) ok", in)
		}
	}
	if roundJS(55.5) != 56 || roundJS(-0.5) != 0 || roundJS(2.4) != 2 {
		t.Error("roundJS")
	}
	if jsString(9.0) != "9" || jsString(0.5) != "0.5" || jsString(nil) != "null" || jsString("x") != "x" {
		t.Error("jsString")
	}
}
