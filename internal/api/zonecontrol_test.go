// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/actuator/actuatortest"
)

func (e *env) createLoxoneZone(out string) int64 {
	e.t.Helper()
	o := expect(e.t, e.do("POST", "/api/zones", map[string]any{
		"name": "Zone " + out, "position": 900, "control_method": "loxone", "loxone_output": out,
	}), 200).object(e.t)
	if o["success"] != true || o["message"] != "Zone hinzugefügt" {
		e.t.Fatalf("create: %v", o)
	}
	return int64(o["id"].(float64))
}

func (e *env) zoneField(id int64, field string) any {
	e.t.Helper()
	return expect(e.t, e.do("GET", fmt.Sprintf("/api/zones/%d", id), nil), 200).object(e.t)[field]
}

func TestZoneStartStop(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	id := e.createLoxoneZone("VI_1")

	o := expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), map[string]any{"duration": 3}), 200).object(t)
	if o["success"] != true || o["message"] != fmt.Sprintf("Zone %d gestartet für 3 Minuten", id) {
		t.Fatalf("start: %v", o)
	}
	if _, ok := o["confirmed"]; ok {
		t.Errorf("confirmed for a device without feedback: %v", o)
	}
	if e.zoneField(id, "is_active") != 1.0 {
		t.Fatal("zone not active")
	}
	o = expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/stop", id), nil), 200).object(t)
	if o["success"] != true || o["message"] != fmt.Sprintf("Zone %d gestoppt", id) {
		t.Fatalf("stop: %v", o)
	}
	if e.zoneField(id, "is_active") != 0.0 {
		t.Fatal("zone still active")
	}
	if _, ok := e.zoneField(id, "last_watered").(string); !ok {
		t.Fatal("last_watered not set")
	}
}

func TestZoneStartDefaultsAndErrors(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	id := e.createLoxoneZone("VI_1")
	for _, body := range []any{map[string]any{}, map[string]any{"duration": "abc"}, map[string]any{"duration": -2}, nil} {
		o := expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), body), 200).object(t)
		if o["message"] != fmt.Sprintf("Zone %d gestartet für 10 Minuten", id) {
			t.Errorf("body %v: %v, want default duration", body, o)
		}
	}
	expect(t, e.do("POST", "/api/zones/abc/start", nil), 400)
	o := expect(t, e.do("POST", "/api/zones/999/start", nil), 400).object(t)
	if o["success"] != false || o["error"] != "Zone nicht gefunden" {
		t.Errorf("unknown zone: %v", o)
	}
	expect(t, e.do("POST", "/api/zones/999/stop", nil), 400)
	expect(t, e.do("POST", "/api/zones/abc/stop", nil), 400)

	e.do("POST", "/api/settings/winter-mode", map[string]any{"enabled": true})
	o = expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 423).object(t)
	if o["success"] != false || o["error"] != "Wintersperre aktiv" || o["message"] == nil {
		t.Errorf("winter lock: %v", o)
	}
}

func TestZoneStartFailure(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	id := e.createLoxoneZone("VI_1")
	act.Fail(actuatortest.Key{Zone: id, On: true}, errors.New("Loxone: HTTP 500"))
	o := expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 502).object(t)
	if o["success"] != false || o["error"] == nil {
		t.Fatalf("failed start: %v", o)
	}
	if e.zoneField(id, "is_active") != 0.0 {
		t.Fatal("zone active after failed start (BE-02)")
	}
	act.Fail(actuatortest.Key{Zone: id, On: true}, nil)
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 200)
	act.Fail(actuatortest.Key{Zone: id, On: false}, errors.New("Loxone: HTTP 500"))
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/stop", id), nil), 502)
}

func TestZoneStartMQTTNotConnected(t *testing.T) {
	mqtt := &fakeMQTT{}
	e := newEnvWith(t, actuator.Set{"mqtt": &actuator.GenericMQTT{Pub: mqtt}})
	o := expect(t, e.do("POST", "/api/zones", map[string]any{
		"name": "MQTT zone", "position": 900, "control_method": "mqtt",
		"mqtt_control_topic": "ct/valve", "mqtt_payload_format": "text",
	}), 200).object(t)
	id := int64(o["id"].(float64))
	o = expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), map[string]any{"duration": 1}), 502).object(t)
	if o["success"] != false || o["error"] == nil {
		t.Fatalf("failed start: %v", o)
	}
	if e.zoneField(id, "is_active") != 0.0 || e.zoneField(id, "valve_state") != "off" {
		t.Fatal("zone or valve state changed after an unsent MQTT command")
	}
	if len(mqtt.messages()) != 0 {
		t.Fatal("unexpected MQTT message")
	}
}

func TestZoneStartUnconfirmed(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	id := e.createLoxoneZone("VI_1")
	act.SetFeedback(actuatortest.Key{Zone: id, On: true}, actuator.Unconfirmed)
	o := expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 200).object(t)
	if o["success"] != true || o["confirmed"] != false {
		t.Fatalf("unconfirmed start: %v (E-03)", o)
	}
	act.SetFeedback(actuatortest.Key{Zone: id, On: false}, actuator.Confirmed)
	o = expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/stop", id), nil), 200).object(t)
	if o["confirmed"] != true {
		t.Fatalf("confirmed stop: %v", o)
	}
}

func TestStopAllRoutes(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	id := e.createLoxoneZone("VI_1")
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 200)
	o := expect(t, e.do("POST", "/api/operations/stop-all", nil), 200).object(t)
	if o["success"] != true || o["zones_stopped"] != 1.0 || o["sequences_stopped"] != 0.0 ||
		o["message"] != "1 Zonen und 0 Sequenzen gestoppt" {
		t.Fatalf("stop-all: %v", o)
	}
	o = expect(t, e.do("POST", "/api/operations/stop-all", nil), 200).object(t)
	if o["zones_stopped"] != 0.0 {
		t.Fatalf("second stop-all: %v", o)
	}

	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 200)
	o = expect(t, e.do("POST", "/api/zones/stopall", nil), 200).object(t)
	if o["success"] != true || o["message"] != "1 Zonen gestoppt" {
		t.Fatalf("stopall: %v", o)
	}

	// Partial failure: reported with 502 and the zone (BE-01).
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 200)
	act.Fail(actuatortest.Key{Zone: id, On: false}, errors.New("Loxone: HTTP 500"))
	o = expect(t, e.do("POST", "/api/operations/stop-all", nil), 502).object(t)
	failed, _ := o["failed_zones"].([]any)
	if o["success"] != false || o["error"] == nil || len(failed) != 1 || o["zones_stopped"] != 0.0 {
		t.Fatalf("partial stop-all: %v", o)
	}
	expect(t, e.do("POST", "/api/zones/stopall", nil), 502)
	act.Fail(actuatortest.Key{Zone: id, On: false}, nil)
	expect(t, e.do("POST", "/api/zones/stopall", nil), 200)
}

func TestZoneCreate(t *testing.T) {
	e := newEnvWith(t, actuatortest.New())
	bad := []map[string]any{
		{},
		{"name": "x"}, // E-05
		{"name": "x", "control_method": "loxone"},
		{"name": "x", "control_method": "tasmota"},
		{"name": "x", "control_method": "tasmota", "tasmota_topic": "a/b"},
		{"name": "x", "control_method": "tasmota", "tasmota_topic": "a", "tasmota_relay": 0},
		{"name": "x", "control_method": "mqtt"},
		{"name": "x", "control_method": "mqtt", "mqtt_control_topic": "a", "mqtt_payload_format": "xml"},
		{"name": "x", "control_method": "zigbee"},
		{"name": "", "control_method": "loxone", "loxone_output": "VI"},
		{"name": true, "control_method": "loxone", "loxone_output": "VI"},
		{"name": "x", "control_method": "loxone", "loxone_output": "VI", "default_duration": 0},
	}
	for _, body := range bad {
		o := expect(t, e.do("POST", "/api/zones", body), 400).object(t)
		if _, ok := o["error"].(string); !ok {
			t.Errorf("%v: %v", body, o)
		}
	}
	o := expect(t, e.do("POST", "/api/zones", map[string]any{
		"name": "Beet", "control_method": "tasmota", "tasmota_topic": "garden", "tasmota_relay": 3,
	}), 200).object(t)
	id := int64(o["id"].(float64))
	z := expect(t, e.do("GET", fmt.Sprintf("/api/zones/%d", id), nil), 200).object(t)
	if z["control_method"] != "tasmota" || z["tasmota_topic"] != "garden" || z["tasmota_relay"] != 3.0 ||
		z["position"] != "unbekannt" || z["is_active"] != 0.0 {
		t.Fatalf("zone %v", z)
	}
	o = expect(t, e.do("POST", "/api/zones", map[string]any{
		"name": "Hecke", "control_method": "mqtt", "mqtt_control_topic": "garden/hedge", "mqtt_payload_format": "json",
		"mqtt_retain": true, "position": 3, "default_duration": 15,
	}), 200).object(t)
	z = expect(t, e.do("GET", fmt.Sprintf("/api/zones/%v", o["id"]), nil), 200).object(t)
	if z["mqtt_payload_format"] != "json" || z["mqtt_retain"] != 1.0 || z["position"] != 3.0 || z["default_duration"] != 15.0 {
		t.Fatalf("zone %v", z)
	}
}

func TestZoneControlUpdateAndDelete(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	id := e.createLoxoneZone("VI_1")
	path := fmt.Sprintf("/api/zones/%d/control", id)
	o := expect(t, e.do("PUT", path, map[string]any{
		"control_method": "mqtt", "mqtt_control_topic": "ct/valve", "mqtt_payload_format": "binary",
	}), 200).object(t)
	if o["success"] != true || o["control_method"] != "mqtt" || o["message"] != "Steuerung aktualisiert" {
		t.Fatalf("update: %v", o)
	}
	if e.zoneField(id, "mqtt_control_topic") != "ct/valve" || e.zoneField(id, "loxone_output") != "VI_1" {
		t.Fatal("control not stored")
	}
	// Switching to Tasmota without a topic would leave a zone that cannot
	// be switched (BE-03).
	expect(t, e.do("PUT", path, map[string]any{"control_method": "tasmota"}), 400)
	expect(t, e.do("PUT", path, map[string]any{}), 400)
	expect(t, e.do("PUT", "/api/zones/999/control", map[string]any{"loxone_output": "x"}), 404)
	if e.zoneField(id, "control_method") != "mqtt" {
		t.Fatal("rejected update changed the zone")
	}

	// Deleting an open zone switches it off first.
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 200)
	expect(t, e.do("DELETE", fmt.Sprintf("/api/zones/%d", id), nil), 200)
	if calls := act.Calls(); calls[len(calls)-1] != (actuatortest.Call{Zone: id, On: false}) {
		t.Fatalf("commands %v: open zone not switched off before delete", calls)
	}
	expect(t, e.do("GET", fmt.Sprintf("/api/zones/%d", id), nil), 404)
	expect(t, e.do("DELETE", fmt.Sprintf("/api/zones/%d", id), nil), 404)
	expect(t, e.do("DELETE", "/api/zones/abc", nil), 404)
}

func TestZoneControlRoutesNeedController(t *testing.T) {
	e := newEnv(t)
	expect(t, e.do("POST", "/api/operations/stop-all", nil), 404)
}

// A start during a running global stop is rejected with 409 (BE-01).
func TestStartDuringStopAll(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	a, b := e.createLoxoneZone("VI_1"), e.createLoxoneZone("VI_2")
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", a), nil), 200)
	<-act.Entered()
	open := act.Gate(actuatortest.Key{Zone: a, On: false})
	done := make(chan resp, 1)
	go func() { done <- e.do("POST", "/api/operations/stop-all", nil) }()
	<-act.Entered() // OFF of A is in flight
	o := expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", b), nil), 409).object(t)
	if o["success"] != false || o["error"] != "Globalstopp läuft, Start nicht möglich" {
		t.Fatalf("start during stop-all: %v", o)
	}
	open()
	expect(t, <-done, 200)
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", b), nil), 200)
}

// valve_state tells what the run control knows about the valve (BE-02):
// is_active alone does not show an unconfirmed or failed command.
func TestZoneValveState(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	a, b := e.createLoxoneZone("VI_1"), e.createLoxoneZone("VI_2")
	state := func(id int64) any {
		t.Helper()
		got := e.zoneField(id, "valve_state")
		for _, z := range expect(t, e.do("GET", "/api/zones", nil), 200).array(t) {
			if m := z; m["id"] == float64(id) && m["valve_state"] != got {
				t.Fatalf("zone %d: list %v, detail %v", id, m["valve_state"], got)
			}
		}
		return got
	}
	if state(a) != "off" {
		t.Fatalf("new zone: %v", state(a))
	}
	act.SetFeedback(actuatortest.Key{Zone: a, On: true}, actuator.Unconfirmed)
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", a), nil), 200)
	if state(a) != "uncertain" || e.zoneField(a, "is_active") != 0.0 {
		t.Fatalf("unconfirmed start: valve_state %v, is_active %v", state(a), e.zoneField(a, "is_active"))
	}
	// The uncertain valve cannot be switched off: B is blocked (interlock).
	act.Fail(actuatortest.Key{Zone: a, On: false}, errors.New("Loxone: HTTP 500"))
	o := expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", b), nil), 502).object(t)
	if o["success"] != false || o["error"] == nil {
		t.Fatalf("interlock: %v", o)
	}
	if state(a) != "uncertain" || state(b) != "off" {
		t.Fatalf("after interlock failure: %v, %v", state(a), state(b))
	}
	act.Fail(actuatortest.Key{Zone: a, On: false}, nil)
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", b), nil), 200)
	if state(a) != "off" || state(b) != "on" {
		t.Fatalf("after interlock: %v, %v", state(a), state(b))
	}
}
