// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"strings"
	"sync"
	"time"
)

// Behaviour modes of a simulated device or service.
const (
	modeOK      = "ok"      // answer normally
	modeError   = "error"   // HTTP 500 (Loxone, weather)
	modeDenied  = "denied"  // HTTP 401 (Loxone)
	modeTimeout = "timeout" // no answer within the client's timeout
	modeSilent  = "silent"  // Tasmota: execute, but send no stat feedback
	modeOffline = "offline" // Tasmota: ignore the command completely
	modeStuck   = "stuck"   // Tasmota: keep the relay state and report it (valve stuck, BE-02)
)

// loxoneCall is one request the Loxone simulator received.
type loxoneCall struct {
	Time   time.Time `json:"time"`
	Path   string    `json:"path"`
	Output string    `json:"output,omitempty"`
	Value  string    `json:"value,omitempty"`
	Auth   bool      `json:"auth"`
	Status int       `json:"status"`
}

// mqttMessage is one message seen on the broker.
type mqttMessage struct {
	Time    time.Time `json:"time"`
	Topic   string    `json:"topic"`
	Payload string    `json:"payload"`
	Retain  bool      `json:"retain"`
}

// weatherCall is one request to a simulated weather service.
type weatherCall struct {
	Time   time.Time `json:"time"`
	Host   string    `json:"host"`
	Path   string    `json:"path"`
	Query  string    `json:"query"`
	Status int       `json:"status"`
}

// weatherSettings steer the generated forecast.
type weatherSettings struct {
	Mode            string  `json:"mode"`
	TemperatureC    float64 `json:"temperatureC"`
	PrecipitationMm float64 `json:"precipitationMmPerHour"`
	ProbabilityPct  float64 `json:"precipitationProbability"`
	LocationName    string  `json:"locationName"`
}

type state struct {
	mu          sync.Mutex
	loxoneMode  string
	loxoneCalls []loxoneCall
	// loxoneOutputs holds the last value per output, like the Miniserver.
	loxoneOutputs map[string]string
	tasmotaMode   map[string]string // per device topic; "" = modeOK
	tasmotaPower  map[string]string // "<device>/POWER<n>" -> ON|OFF
	messages      []mqttMessage
	weather       weatherSettings
	weatherCalls  []weatherCall
	mqttReady     bool
}

func newState() *state {
	s := &state{}
	s.reset()
	return s
}

func defaultWeather() weatherSettings {
	return weatherSettings{Mode: modeOK, TemperatureC: 18, LocationName: "Teststadt"}
}

// reset forgets everything except the MQTT connection.
func (s *state) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loxoneMode = modeOK
	s.loxoneCalls = nil
	s.loxoneOutputs = map[string]string{}
	s.tasmotaMode = map[string]string{}
	s.tasmotaPower = map[string]string{}
	s.messages = nil
	s.weather = defaultWeather()
	s.weatherCalls = nil
}

func (s *state) addMessage(m mqttMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Bounded, the backend publishes status messages periodically.
	if len(s.messages) >= 10000 {
		s.messages = s.messages[1000:]
	}
	s.messages = append(s.messages, m)
}

func (s *state) messagesWithPrefix(prefix string) []mqttMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []mqttMessage{}
	for _, m := range s.messages {
		if strings.HasPrefix(m.Topic, prefix) {
			out = append(out, m)
		}
	}
	return out
}
