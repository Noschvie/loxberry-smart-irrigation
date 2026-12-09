// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import "net/http"

// Weather routes (plan 5.6), as src/routes/weather.js of the Node backend.

func (s *server) weatherUnavailable(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusServiceUnavailable, map[string]any{
		"error":      msg,
		"configured": s.Config.Get().Weather.Provider != "",
	})
}

func (s *server) weatherStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Weather.Status())
}

func (s *server) weatherTest(w http.ResponseWriter, r *http.Request) {
	body, status, err := readBody(r)
	if err != nil {
		failure(w, status, err.Error())
		return
	}
	cfg, _ := body["weather"].(map[string]any)
	if cfg == nil {
		cfg = map[string]any{}
	}
	d, err := s.Weather.Test(r.Context(), cfg)
	if err != nil {
		failure(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":            true,
		"provider":           d.Provider,
		"currentTemperature": d.Current.Temperature,
		"forecastRainMm":     d.Forecast.RainAmountForecastMm,
	})
}

func (s *server) weatherCurrent(w http.ResponseWriter, r *http.Request) {
	d := s.Weather.Fetch(r.Context())
	if d == nil {
		s.weatherUnavailable(w, "Wetterdaten nicht verfügbar")
		return
	}
	out := map[string]any{"current": d.Current, "location": d.Location, "timestamp": d.Timestamp, "provider": d.Provider}
	if d.History != nil {
		out["history"] = d.History
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) weatherForecast(w http.ResponseWriter, r *http.Request) {
	d := s.Weather.Fetch(r.Context())
	if d == nil {
		s.weatherUnavailable(w, "Wetterdaten nicht verfügbar")
		return
	}
	out := map[string]any{"forecast": d.Forecast, "location": d.Location, "timestamp": d.Timestamp, "provider": d.Provider}
	if d.DailyForecast != nil {
		out["dailyForecast"] = d.DailyForecast
	}
	if d.ForecastHourly != nil {
		out["forecastHourly"] = d.ForecastHourly
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) weatherForecastHourly(w http.ResponseWriter, r *http.Request) {
	d := s.Weather.Fetch(r.Context())
	if d == nil || d.ForecastHourly == nil {
		s.weatherUnavailable(w, "Stündliche Vorhersagedaten nicht verfügbar")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"forecastHourly": d.ForecastHourly, "current": d.Current,
		"location": d.Location, "timestamp": d.Timestamp, "provider": d.Provider})
}

func (s *server) weatherComplete(w http.ResponseWriter, r *http.Request) {
	d := s.Weather.Fetch(r.Context())
	if d == nil {
		s.weatherUnavailable(w, "Wetterdaten nicht verfügbar")
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// weatherRefresh fetches like every other route: within the cache time it
// answers from the cache, as in the Node backend.
func (s *server) weatherRefresh(w http.ResponseWriter, r *http.Request) {
	d := s.Weather.Fetch(r.Context())
	if d == nil {
		failure(w, http.StatusServiceUnavailable, "Wetterdaten konnten nicht abgerufen werden")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Wetterdaten aktualisiert", "data": d})
}

func (s *server) weatherClearCache(w http.ResponseWriter, r *http.Request) {
	s.Weather.ClearCache()
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Wetter-Cache geleert"})
}
