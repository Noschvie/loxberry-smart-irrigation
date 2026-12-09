// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
)

// controlHandler is the API the tests use to steer the simulator and to read
// what it received:
//
//	GET  /control/ready                     200 once MQTT is subscribed
//	POST /control/reset                     forget calls, messages and modes
//	GET  /control/ca.crt                    CA of the weather certificates
//	PUT  /control/loxone                    {"mode": "ok|error|denied|timeout"}
//	GET  /control/loxone/calls              received Loxone requests
//	GET  /control/loxone/outputs            last value per output
//	PUT  /control/tasmota/{device}          {"mode": "ok|silent|offline|stuck"}
//	GET  /control/tasmota/power             relay state per "<device>/POWER<n>"
//	PUT  /control/weather                   weather settings (see weatherSettings)
//	GET  /control/weather/calls             received weather requests
//	GET  /control/mqtt/messages?prefix=...  recorded MQTT messages
//	POST /control/mqtt/publish              {"topic","payload","retain"}
func controlHandler(st *state, mq *mqttSim, certs *certificates) http.Handler {
	mux := http.NewServeMux()
	writeJSON := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	readJSON := func(w http.ResponseWriter, r *http.Request, v any) bool {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return false
		}
		return true
	}
	validMode := func(w http.ResponseWriter, mode string, allowed ...string) bool {
		if !slices.Contains(allowed, mode) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid mode", "allowed": allowed})
			return false
		}
		return true
	}

	mux.HandleFunc("GET /control/ready", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		ready := st.mqttReady
		st.mu.Unlock()
		if !ready {
			writeJSON(w, http.StatusServiceUnavailable, map[string]bool{"ready": false})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ready": true})
	})
	mux.HandleFunc("POST /control/reset", func(w http.ResponseWriter, r *http.Request) {
		st.reset()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /control/ca.crt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-pem-file")
		_, _ = w.Write(certs.caPEM)
	})

	mux.HandleFunc("PUT /control/loxone", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode string `json:"mode"`
		}
		if !readJSON(w, r, &req) || !validMode(w, req.Mode, modeOK, modeError, modeDenied, modeTimeout) {
			return
		}
		st.mu.Lock()
		st.loxoneMode = req.Mode
		st.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /control/loxone/calls", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		calls := append([]loxoneCall{}, st.loxoneCalls...)
		st.mu.Unlock()
		writeJSON(w, http.StatusOK, calls)
	})
	mux.HandleFunc("GET /control/loxone/outputs", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		out := maps.Clone(st.loxoneOutputs)
		st.mu.Unlock()
		writeJSON(w, http.StatusOK, out)
	})

	mux.HandleFunc("PUT /control/tasmota/{device}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode string `json:"mode"`
		}
		if !readJSON(w, r, &req) || !validMode(w, req.Mode, modeOK, modeSilent, modeOffline, modeStuck) {
			return
		}
		st.mu.Lock()
		st.tasmotaMode[r.PathValue("device")] = req.Mode
		st.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /control/tasmota/power", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		out := maps.Clone(st.tasmotaPower)
		st.mu.Unlock()
		writeJSON(w, http.StatusOK, out)
	})

	mux.HandleFunc("PUT /control/weather", func(w http.ResponseWriter, r *http.Request) {
		ws := defaultWeather()
		if !readJSON(w, r, &ws) || !validMode(w, ws.Mode, modeOK, modeError, modeDenied, modeTimeout) {
			return
		}
		st.mu.Lock()
		st.weather = ws
		st.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /control/weather/calls", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		calls := append([]weatherCall{}, st.weatherCalls...)
		st.mu.Unlock()
		writeJSON(w, http.StatusOK, calls)
	})

	mux.HandleFunc("GET /control/mqtt/messages", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, st.messagesWithPrefix(r.URL.Query().Get("prefix")))
	})
	mux.HandleFunc("POST /control/mqtt/publish", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Topic   string `json:"topic"`
			Payload string `json:"payload"`
			Retain  bool   `json:"retain"`
		}
		if !readJSON(w, r, &req) {
			return
		}
		if req.Topic == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "topic required"})
			return
		}
		if err := mq.publish(r.Context(), req.Topic, req.Payload, req.Retain); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}
