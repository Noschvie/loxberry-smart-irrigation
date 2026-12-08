// SPDX-License-Identifier: MIT

package conformance

import (
	"strings"
	"testing"
)

func TestSettingsConfig(t *testing.T) {
	e := setup(t)
	o := e.Call(t, "GET /settings/config", nil).Expect(t, 200).JSONContent(t).Object(t)
	// Secrets are removed (GUI specification 7.2).
	lox := o.Obj(t, "loxone")
	lox.Kind(t, "host", KString).Lacks(t, "password")
	w := o.Obj(t, "weather")
	w.Kinds(t, "provider", KString, "location", KObject, "rain", KObject, "temperature", KObject, "apiKeyConfigured", KBool).
		Lacks(t, "apiKey")
	o.Obj(t, "mqtt").Kinds(t, "enabled", KBool, "broker", KString, "baseTopic", KString).Lacks(t, "password")
}

func TestSettingsConfigSave(t *testing.T) {
	e := setup(t)
	id, _ := e.loxoneZone(t)
	name := unique("setup-name")
	// Body as the setup page sends it: weather settings and zone names.
	e.Call(t, "POST /settings/config", map[string]any{
		"weather": weatherConfig(),
		"zones":   []any{map[string]any{"id": id, "name": name}},
	}).Expect(t, 200).Object(t).Success(t)
	e.zone(t, id).Equal(t, "name", name)
	w := e.Call(t, "GET /settings/config", nil).Expect(t, 200).Object(t).Obj(t, "weather")
	w.Equal(t, "provider", "open-meteo")
	w.Obj(t, "rain").Equal(t, "thresholdMm", 2)
}

func TestSetupTestConnection(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.Call(t, "POST /setup/test-connection", nil).Expect(t, 200).Object(t).Equal(t, "success", true)
	calls := sim.LoxoneCalls(t)
	if len(calls) == 0 || calls[len(calls)-1].Path != "/dev/cfg/api" || !calls[len(calls)-1].Auth {
		t.Errorf("Loxone calls %+v, want /dev/cfg/api with Basic auth", calls)
	}

	sim.SetLoxone(t, ModeDenied)
	e.Call(t, "POST /setup/test-connection", nil).Expect(t, 200).Object(t).Failure(t)
}

func TestWinterMode(t *testing.T) {
	e := setup(t)
	e.Call(t, "GET /settings/winter-mode", nil).Expect(t, 200).Object(t).
		Kinds(t, "enabled", KBool, "activatedAt", "string|null").Equal(t, "enabled", false)

	e.winterMode(t, true)
	o := e.Call(t, "GET /settings/winter-mode", nil).Expect(t, 200).Object(t)
	o.Equal(t, "enabled", true).Kind(t, "activatedAt", KString)

	r := e.Call(t, "POST /settings/winter-mode", map[string]any{"enabled": false}).Expect(t, 200).Object(t).Success(t)
	r.Obj(t, "winterMode").Equal(t, "enabled", false).Equal(t, "activatedAt", nil)

	e.Call(t, "POST /settings/winter-mode", map[string]any{"enabled": "yes"}).Expect(t, 400).Object(t).Failure(t)
	e.Call(t, "POST /settings/winter-mode", map[string]any{}).Expect(t, 400).Object(t).Failure(t)
}

func TestDailyCheck(t *testing.T) {
	e := setup(t)
	prev := e.Call(t, "GET /settings/daily-check", nil).Expect(t, 200).Object(t).
		Kinds(t, "enabled", KBool, "time", KString, "mode", KString, "sequence_id", "integer|null")
	t.Cleanup(func() { e.Call(t, "POST /settings/daily-check", prev.Raw()) })

	body := map[string]any{"enabled": false, "time": "04:30", "mode": "zones", "sequence_id": nil}
	o := e.Call(t, "POST /settings/daily-check", body).Expect(t, 200).Object(t).Success(t)
	o.Obj(t, "config").Equal(t, "time", "04:30").Equal(t, "mode", "zones").Equal(t, "enabled", false)
	e.Call(t, "GET /settings/daily-check", nil).Expect(t, 200).Object(t).
		Equal(t, "time", "04:30").Equal(t, "enabled", false).Equal(t, "sequence_id", nil)
}

func TestSettingsControlMethods(t *testing.T) {
	e := setup(t)
	r := e.Call(t, "GET /settings/control-methods", nil)
	if e.Deviates(t, "NODE-01-CONTROL-METHODS", r) {
		r.Expect(t, 500)
		return
	}
	o := r.Expect(t, 200).Object(t).Kinds(t, "methods", KArray, "mqtt_connected", KBool, "mqtt_enabled", KBool)
	var values []string
	for _, m := range o.ObjArr(t, "methods") {
		values = append(values, m.Str(t, "value"))
		m.Kinds(t, "label", KString, "requires_mqtt", KBool)
	}
	if strings.Join(values, ",") != "loxone,tasmota,mqtt" {
		t.Errorf("methods %v, want loxone, tasmota, mqtt", values)
	}
}
