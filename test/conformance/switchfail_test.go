// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"testing"
	"time"
)

// API conformance tests of BE-02: failed valve commands are reported as
// failures, the interlock does not start a zone while another one may
// still be open, and the valve state shows what is known about the valve.
// Each test restores the simulator before stopping all zones (cleanups run
// in reverse order), so that no valve stays uncertain for the next test.

// valveState checks valve_state of a zone (Go backend only, BE-02).
func (e *Env) valveState(t *testing.T, id int64, want string) {
	t.Helper()
	if e.Backend == BackendNode {
		return
	}
	e.zone(t, id).Equal(t, "valve_state", want)
}

func TestZoneStopLoxoneFailure(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	id, out := e.loxoneZone(t)
	e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, id).Expect(t, 200).Object(t).Success(t)
	e.waitLoxone(t, sim, out, "1")
	e.valveState(t, id, "on")
	sim.SetLoxone(t, ModeError)

	r := e.Call(t, "POST /zones/{id}/stop", nil, id)
	if e.Deviates(t, "BE-02-STOP-FAIL", r) {
		r.Expect(t, 200).Object(t).Success(t)
		e.zone(t, id).Equal(t, "is_active", 0)
		return
	}
	r.Expect(t, 502).Object(t).Failure(t)
	// The stored state is kept; the valve state is unknown.
	e.zone(t, id).Equal(t, "is_active", 1)
	e.valveState(t, id, "uncertain")
}

func TestZoneInterlockFailure(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	a, outA := e.loxoneZone(t)
	b, _ := e.loxoneZone(t)
	e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, a).Expect(t, 200)
	e.waitLoxone(t, sim, outA, "1")
	sim.SetLoxone(t, ModeError)

	r := e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, b)
	if e.Deviates(t, "BE-02-INTERLOCK", r) {
		// Node clears the stored state of A although it could not be
		// switched off, and reports B as started.
		r.Expect(t, 200).Object(t).Success(t)
		e.zone(t, a).Equal(t, "is_active", 0)
		return
	}
	o := r.Expect(t, 502).Object(t).Failure(t)
	if msg := o.Str(t, "error"); len(msg) < len("Interlock") || msg[:len("Interlock")] != "Interlock" {
		t.Errorf("error %q, want the interlock failure", msg)
	}
	e.zone(t, a).Equal(t, "is_active", 1)
	e.zone(t, b).Equal(t, "is_active", 0)
	e.valveState(t, a, "uncertain")
	e.valveState(t, b, "off")
}

func TestZoneStartTasmotaStuck(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	device := unique("stuck")
	id := e.newZone(t, zoneSpec{Method: MethodTasmota, TasmotaTopic: device})
	sim.SetTasmota(t, device, ModeStuck)

	// The device answers, but keeps reporting OFF.
	if e.Deviates(t, "BE-02-TASMOTA-STUCK") {
		// Node counts any report, and also no report within 3 s, as
		// success, so it needs no feedback here. Its MQTT connection is
		// not restarted for the new device (NEW-01): after an additional
		// restart, the Tasmota feedback of TestZoneStartTasmota was lost
		// once in CI.
		e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, id).Expect(t, 200).Object(t).Success(t)
		return
	}
	r := e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, id)
	r.Expect(t, 502).Object(t).Failure(t)
	e.zone(t, id).Equal(t, "is_active", 0)
	// The precautionary OFF was confirmed by the device: the valve is off.
	e.valveState(t, id, "off")
}

func TestZoneStartMQTTNotConnected(t *testing.T) {
	e := setup(t)
	e.Sim(t).Reset(t)
	e.stopAllAtEnd(t)
	id := e.newZone(t, zoneSpec{Method: MethodMQTT, MQTTTopic: "ct/" + unique("valve")})
	if e.Deviates(t, "BE-02-MQTT-NOT-CONNECTED") {
		// Node publishes nothing without a connection, but reports success
		// and stores the zone as active. Its MQTT connection is left alone
		// here: disabling it is not reliably applied (BE-04).
		return
	}
	e.Call(t, "POST /mqtt/config", map[string]any{"enabled": false, "baseTopic": "irrigation"}).Expect(t, 200)
	t.Cleanup(func() { e.restartMQTT(t) })
	Eventually(t, 15*time.Second, "MQTT disconnected", func() bool {
		v, _ := e.Call(t, "GET /mqtt/status", nil).Expect(t, 200).Object(t).Get("connected")
		return v == false
	})

	r := e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, id)
	r.Expect(t, 502).Object(t).Failure(t)
	e.zone(t, id).Equal(t, "is_active", 0)
	// Nothing was sent: the valve keeps its state.
	e.valveState(t, id, "off")
}

func TestOperationsStopAllFailure(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	id, out := e.loxoneZone(t)
	e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, id).Expect(t, 200)
	e.waitLoxone(t, sim, out, "1")
	sim.SetLoxone(t, ModeError)

	r := e.Call(t, "POST /operations/stop-all", nil)
	if e.Deviates(t, "BE-02-STOP-ALL-FAIL", r) {
		r.Expect(t, 200).Object(t).Success(t)
		return
	}
	o := r.Expect(t, 502).Object(t).Failure(t).Kinds(t, "zones_stopped", KInteger, "sequences_stopped", KInteger)
	found := false
	for _, f := range o.ObjArr(t, "failed_zones") {
		f.Kind(t, "error", KString)
		found = found || f.Int(t, "zone_id") == id
	}
	if !found {
		t.Errorf("failed_zones %v, want zone %d", o.Raw()["failed_zones"], id)
	}
	e.valveState(t, id, "uncertain")
}

func TestWebSocketZoneError(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	a, outA := e.loxoneZone(t)
	b, _ := e.loxoneZone(t)
	ch := e.openWS(t)
	e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, a).Expect(t, 200)
	e.waitLoxone(t, sim, outA, "1")
	sim.SetLoxone(t, ModeError)

	r := e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, b)
	if e.Deviates(t, "BE-02-WS-ZONE-ERROR", r) {
		return
	}
	ev := waitEvent(t, ch, 5*time.Second, "zone_error (interlock)", func(ev wsEvent) bool {
		return ev.Type == "zone_error" && jsonEqual(ev.Data["zone_id"], b)
	})
	if ev.Data["phase"] != "interlock" || !jsonEqual(ev.Data["blocking_zone_id"], a) || ev.Data["error"] == "" ||
		ev.Data["run_id"] == nil || ev.Data["run_kind"] != "manual" || ev.Data["trigger_source"] != "web_ui" {
		t.Errorf("zone_error %v", ev.Data)
	}
}
