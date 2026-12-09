// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Noschvie/loxberry-smart-irrigation/internal/appconfig"
	"github.com/Noschvie/loxberry-smart-irrigation/internal/weather"
)

// weatherFake serves the recorded provider answers of package weather.
type weatherFake struct {
	svc  *weather.Service
	fail atomic.Bool
}

func newWeatherFake(t *testing.T, cfg *appconfig.Store, loc *time.Location) *weatherFake {
	t.Helper()
	wf := &weatherFake{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wf.fail.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		file := map[string]string{
			"/v1/forecast":       "open-meteo.json",
			"/data/2.5/weather":  "owm-weather.json",
			"/data/2.5/forecast": "owm-forecast.json",
		}[r.URL.Path]
		if file == "" {
			_, _ = w.Write([]byte(`{"address":{"city":"Wien"}}`))
			return
		}
		b, err := os.ReadFile("../weather/testdata/" + file)
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	wf.svc = weather.NewService(cfg.Get)
	wf.svc.OpenMeteoURL, wf.svc.OpenWeatherMapURL, wf.svc.NominatimURL = srv.URL, srv.URL, srv.URL
	wf.svc.Location = loc
	wf.svc.Now = func() time.Time { return time.Date(2026, 6, 10, 10, 0, 0, 0, time.UTC) }
	return wf
}

func TestWeatherRoutes(t *testing.T) {
	e := newEnv(t) // provider openweathermap
	o := expect(t, e.do("GET", "/api/weather/status", nil), 200).object(t)
	if o["status"] != "unavailable" || o["provider"] != "openweathermap" || o["lastSuccessfulUpdate"] != nil {
		t.Errorf("status before fetch %v", o)
	}
	o = expect(t, e.do("GET", "/api/weather/current", nil), 200).object(t)
	if o["current"].(map[string]any)["temperature"] != 3.5 || o["location"] != "Wien" || o["provider"] != "openweathermap" {
		t.Errorf("current %v", o)
	}
	if _, ok := o["history"]; ok {
		t.Errorf("OpenWeatherMap has no history: %v", o)
	}
	o = expect(t, e.do("GET", "/api/weather/forecast", nil), 200).object(t)
	if o["forecast"].(map[string]any)["rainProbability"] != 65.0 {
		t.Errorf("forecast %v", o)
	}
	// OpenWeatherMap has no hourly forecast.
	expect(t, e.do("GET", "/api/weather/forecast-hourly", nil), 503)
	o = expect(t, e.do("GET", "/api/weather/complete", nil), 200).object(t)
	if o["timestamp"] != "2026-06-10T10:00:00.000Z" {
		t.Errorf("complete %v", o)
	}
	o = expect(t, e.do("GET", "/api/weather/status", nil), 200).object(t)
	// 3.5 °C < 5 °C: blocked.
	if o["status"] != "healthy" || o["automaticIrrigation"] != "blocked" || o["weatherServiceAvailable"] != true {
		t.Errorf("status %v", o)
	}
	r, _ := o["restriction"].(map[string]any)
	if r["reason"] != "temperature" || r["temperatureCelsius"] != 3.5 || r["minimumTemperatureCelsius"] != 5.0 ||
		r["rainForecastMm"] != 1.85 || r["staleAfter"] != "2026-06-10T12:00:00.000Z" || r["outageGraceMinutes"] != 120.0 {
		t.Errorf("restriction %v", r)
	}
	// The winter mode stays separate: it does not change the weather status.
	expect(t, e.do("POST", "/api/settings/winter-mode", map[string]any{"enabled": true}), 200)
	w := expect(t, e.do("GET", "/api/weather/status", nil), 200).object(t)
	if w["automaticIrrigation"] != "blocked" || w["restriction"].(map[string]any)["reason"] != "temperature" {
		t.Errorf("status under winter mode %v", w)
	}
	expect(t, e.do("POST", "/api/settings/winter-mode", map[string]any{"enabled": false}), 200)
	o = expect(t, e.do("POST", "/api/weather/refresh", nil), 200).object(t)
	if o["success"] != true || o["data"].(map[string]any)["provider"] != "openweathermap" {
		t.Errorf("refresh %v", o)
	}

	// Provider down, cache cleared: 503 everywhere.
	e.weather.fail.Store(true)
	expect(t, e.do("POST", "/api/weather/clear-cache", nil), 200)
	o = expect(t, e.do("POST", "/api/weather/refresh", nil), 503).object(t)
	if o["success"] != false {
		t.Errorf("refresh while down %v", o)
	}
	o = expect(t, e.do("GET", "/api/weather/current", nil), 503).object(t)
	if o["configured"] != true || o["error"] != "Wetterdaten nicht verfügbar" {
		t.Errorf("current while down %v", o)
	}
	o = expect(t, e.do("GET", "/api/weather/status", nil), 200).object(t)
	if o["status"] != "unavailable" || o["lastError"] != "HTTP 502" {
		t.Errorf("status while down %v", o)
	}
	if r := o["restriction"].(map[string]any); r["reason"] != "no_data" || r["staleAfter"] != nil {
		t.Errorf("restriction while down %v", r)
	}
}

func TestWeatherTestRoute(t *testing.T) {
	e := newEnv(t)
	body := map[string]any{"weather": map[string]any{
		"provider":    "open-meteo",
		"location":    map[string]any{"latitude": 48.2, "longitude": 16.37},
		"rain":        map[string]any{"thresholdMm": 2, "forecastDays": 1},
		"temperature": map[string]any{"minimumCelsius": 5},
	}}
	o := expect(t, e.do("POST", "/api/weather/test", body), 200).object(t)
	if o["success"] != true || o["provider"] != "open-meteo" || o["currentTemperature"] != 21.4 || o["forecastRainMm"] != 2.0 {
		t.Errorf("test %v", o)
	}
	o = expect(t, e.do("POST", "/api/weather/test", map[string]any{}), 400).object(t)
	if o["success"] != false || o["error"] != "Ungültige Koordinaten" {
		t.Errorf("empty %v", o)
	}
	// The test does not change the cache.
	o = expect(t, e.do("GET", "/api/weather/status", nil), 200).object(t)
	if o["lastSuccessfulUpdate"] != nil {
		t.Errorf("status after test %v", o)
	}
}
