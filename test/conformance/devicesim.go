// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"
)

// Sim is the client of the device simulator's control API
// (test/devicesim/control.go).
type Sim struct {
	base string
	http *http.Client
}

// Sim returns the simulator client or skips the test when
// IRRIGATION_TEST_DEVICESIM_URL is not set.
func (e *Env) Sim(t *testing.T) *Sim {
	t.Helper()
	if e.DeviceSimURL == "" {
		t.Skip("IRRIGATION_TEST_DEVICESIM_URL not set: test needs the device simulator")
	}
	return &Sim{base: e.DeviceSimURL, http: &http.Client{Timeout: 10 * time.Second}}
}

func (s *Sim) do(t *testing.T, method, path string, body any, out any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("devicesim %s: %v", path, err)
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, s.base+path, rd)
	if err != nil {
		t.Fatalf("devicesim %s: %v", path, err)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		t.Fatalf("devicesim %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		t.Fatalf("devicesim %s %s: %d %s", method, path, resp.StatusCode, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("devicesim %s: %v", path, err)
		}
	}
}

// Reset forgets calls, messages and modes; called at the start of a test.
func (s *Sim) Reset(t *testing.T) { t.Helper(); s.do(t, "POST", "/control/reset", nil, nil) }

// Modes of the simulated devices.
const (
	ModeOK      = "ok"
	ModeError   = "error"
	ModeDenied  = "denied"
	ModeTimeout = "timeout"
	ModeSilent  = "silent"
	ModeOffline = "offline"
	ModeStuck   = "stuck" // Tasmota: relay keeps its state and reports it
)

// SetLoxone sets the Loxone mode (ok, error, denied, timeout) and restores
// "ok" at the end of the test.
func (s *Sim) SetLoxone(t *testing.T, mode string) {
	t.Helper()
	s.do(t, "PUT", "/control/loxone", map[string]string{"mode": mode}, nil)
	t.Cleanup(func() { s.do(t, "PUT", "/control/loxone", map[string]string{"mode": ModeOK}, nil) })
}

// SetTasmota sets the mode of one Tasmota device (ok, silent, offline,
// stuck).
func (s *Sim) SetTasmota(t *testing.T, device, mode string) {
	t.Helper()
	s.do(t, "PUT", "/control/tasmota/"+url.PathEscape(device), map[string]string{"mode": mode}, nil)
	t.Cleanup(func() {
		s.do(t, "PUT", "/control/tasmota/"+url.PathEscape(device), map[string]string{"mode": ModeOK}, nil)
	})
}

// Weather steers the simulated weather services.
type Weather struct {
	Mode                     string  `json:"mode"`
	TemperatureC             float64 `json:"temperatureC"`
	PrecipitationMmPerHour   float64 `json:"precipitationMmPerHour"`
	PrecipitationProbability float64 `json:"precipitationProbability"`
	LocationName             string  `json:"locationName"`
}

// SetWeather replaces the weather settings until the next Reset.
func (s *Sim) SetWeather(t *testing.T, w Weather) {
	t.Helper()
	if w.Mode == "" {
		w.Mode = ModeOK
	}
	s.do(t, "PUT", "/control/weather", w, nil)
}

// LoxoneCall is one request received by the Loxone simulator.
type LoxoneCall struct {
	Path   string `json:"path"`
	Output string `json:"output"`
	Value  string `json:"value"`
	Auth   bool   `json:"auth"`
	Status int    `json:"status"`
}

// LoxoneCalls returns the Loxone requests since the last reset.
func (s *Sim) LoxoneCalls(t *testing.T) []LoxoneCall {
	t.Helper()
	var out []LoxoneCall
	s.do(t, "GET", "/control/loxone/calls", nil, &out)
	return out
}

// MQTTMessage is one message seen on the broker.
type MQTTMessage struct {
	Topic   string `json:"topic"`
	Payload string `json:"payload"`
	Retain  bool   `json:"retain"`
}

// Messages returns the MQTT messages since the last reset whose topic
// starts with prefix.
func (s *Sim) Messages(t *testing.T, prefix string) []MQTTMessage {
	t.Helper()
	var out []MQTTMessage
	s.do(t, "GET", "/control/mqtt/messages?prefix="+url.QueryEscape(prefix), nil, &out)
	return out
}

// Publish sends an MQTT message as a device or sensor would.
func (s *Sim) Publish(t *testing.T, topic, payload string, retain bool) {
	t.Helper()
	s.do(t, "POST", "/control/mqtt/publish", map[string]any{"topic": topic, "payload": payload, "retain": retain}, nil)
}

// Eventually polls cond until it returns true or the timeout expires.
func Eventually(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout after %s: %s", timeout, what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
