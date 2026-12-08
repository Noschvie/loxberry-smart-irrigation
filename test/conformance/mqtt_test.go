// SPDX-License-Identifier: MIT

package conformance

import (
	"testing"
	"time"
)

func TestMQTTStatus(t *testing.T) {
	e := setup(t)
	e.Call(t, "GET /mqtt/status", nil).Expect(t, 200).Object(t).
		Kinds(t, "enabled", KBool, "connected", KBool, "broker", KString, "baseTopic", KString).
		Equal(t, "enabled", true).Equal(t, "connected", true).Equal(t, "baseTopic", "irrigation").
		Lacks(t, "password")
}

func TestMQTTConfig(t *testing.T) {
	e := setup(t)
	t.Cleanup(func() { e.restartMQTT(t) })
	o := e.Call(t, "POST /mqtt/config", map[string]any{"enabled": true, "baseTopic": "irrigation"}).
		Expect(t, 200).Object(t).Equal(t, "success", true)
	o.Obj(t, "config").Kinds(t, "enabled", KBool, "connected", KBool, "broker", KString, "baseTopic", KString).
		Equal(t, "baseTopic", "irrigation").Lacks(t, "password")
	Eventually(t, 15*time.Second, "MQTT reconnected", func() bool {
		v, _ := e.Call(t, "GET /mqtt/status", nil).Expect(t, 200).Object(t).Get("connected")
		return v == true
	})
}

func TestMQTTTest(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.Call(t, "POST /mqtt/test", map[string]any{"sensor": "ct", "value": 42}).Expect(t, 200).Object(t).
		Equal(t, "success", true).Equal(t, "topic", "irrigation/sensors/ct/moisture").Equal(t, "value", 42)
	Eventually(t, 5*time.Second, "test message on the broker", func() bool {
		return hasMessage(sim.Messages(t, "irrigation/sensors/"), "irrigation/sensors/ct/moisture", "42")
	})
	e.Call(t, "POST /mqtt/test", map[string]any{}).Expect(t, 400).Object(t).ErrorOnly(t)
}

func TestMQTTClearRetained(t *testing.T) {
	e := setup(t)
	e.Call(t, "POST /mqtt/clear-retained", nil).Expect(t, 200).Object(t).
		Equal(t, "success", true).Kind(t, "cleared", KInteger)
}

func TestMQTTMoistureSensor(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	id, _ := e.loxoneZone(t)
	sim.Publish(t, "irrigation/moisture/zone/"+jsonString(id), "37", false)
	Eventually(t, 5*time.Second, "moisture from MQTT", func() bool {
		v, _ := e.zone(t, id).Get("moisture")
		return jsonEqual(v, 37)
	})
	// A measured 0 % is a value, not "no data" (BE-05).
	sim.Publish(t, "irrigation/moisture/zone/"+jsonString(id), "0", false)
	Eventually(t, 5*time.Second, "moisture 0 from MQTT", func() bool {
		v, _ := e.zone(t, id).Get("moisture")
		return jsonEqual(v, 0)
	})
}

func TestTasmotaTest(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	device := unique("probe")
	e.Call(t, "POST /tasmota/test", map[string]any{"topic": device, "relay": 3}).Expect(t, 200).Object(t).
		Success(t).Equal(t, "topic", device).Equal(t, "current_state", "OFF")

	silent := unique("probe-silent")
	sim.SetTasmota(t, silent, ModeOffline)
	e.Call(t, "POST /tasmota/test", map[string]any{"topic": silent, "relay": 1}).Expect(t, 400).Object(t).Failure(t)
	e.Call(t, "POST /tasmota/test", map[string]any{}).Expect(t, 400).Object(t).Failure(t)
}

func TestTasmotaQueryAll(t *testing.T) {
	e := setup(t)
	e.Call(t, "POST /tasmota/query-all", nil).Expect(t, 200).Object(t).Success(t)
}

func TestTasmotaDevices(t *testing.T) {
	e := setup(t)
	r := e.Call(t, "GET /tasmota/devices", nil)
	if e.Deviates(t, "DOC-04", r) {
		r.Expect(t, 404)
		return
	}
	r.Expect(t, 200)
}
