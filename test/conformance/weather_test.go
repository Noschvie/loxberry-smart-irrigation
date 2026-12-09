// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// weatherConfig is a complete weather configuration like the setup page
// sends it.
func weatherConfig() map[string]any {
	return map[string]any{
		"provider":    "open-meteo",
		"location":    map[string]any{"latitude": 48.2, "longitude": 16.37},
		"rain":        map[string]any{"thresholdMm": 2, "forecastDays": 1},
		"temperature": map[string]any{"minimumCelsius": 5},
	}
}

// freshWeather resets the simulated weather and refreshes the backend's
// cached data, so every weather test starts from known values.
func (e *Env) freshWeather(t *testing.T, w Weather) {
	t.Helper()
	sim := e.Sim(t)
	sim.Reset(t)
	sim.SetWeather(t, w)
	// refresh alone may answer from the cache.
	e.Call(t, "POST /weather/clear-cache", nil).Expect(t, 200)
	e.Call(t, "POST /weather/refresh", nil).Expect(t, 200)
}

func checkCurrent(t *testing.T, c Obj) {
	t.Helper()
	c.Kinds(t,
		"temperature", KNumber,
		"humidity", KNumber,
		"windSpeed", KNumber,
		"description", KString,
		"icon", KString,
		"code", KInteger,
		"condition", KString,
		"emoji", KString,
	)
}

func checkForecast(t *testing.T, f Obj) {
	t.Helper()
	f.Kinds(t,
		"rainProbability", KNumber,
		"willRain", KBool,
		"rainAmountNext24h", KNumber,
		"rainAmountForecastMm", KNumber,
		"daily", KArray,
	)
}

func checkDailyForecast(t *testing.T, days []Obj) {
	t.Helper()
	if len(days) == 0 {
		t.Errorf("dailyForecast is empty")
	}
	for _, d := range days {
		d.Kinds(t, "date", KString, "tempMin", KNumber, "tempMax", KNumber, "precipitation", KNumber,
			"windSpeedMax", KNumber, "weatherCode", KInteger, "emoji", KString)
	}
}

func checkHourly(t *testing.T, h Obj) {
	t.Helper()
	n := -1
	for _, f := range []string{"time", "temperature", "humidity", "windSpeed", "precipitation", "precipitationProbability", "weatherCode"} {
		a := h.Arr(t, f)
		if n >= 0 && len(a) != n {
			t.Errorf("%s: forecastHourly.%s has %d entries, want %d (parallel arrays)", h.op, f, len(a), n)
		}
		n = len(a)
	}
	if n == 0 {
		t.Errorf("%s: forecastHourly is empty", h.op)
	}
}

func TestWeatherStatus(t *testing.T) {
	e := setup(t)
	e.freshWeather(t, Weather{TemperatureC: 18})
	r := e.Call(t, "GET /weather/status", nil).Expect(t, 200)
	o := r.Object(t).
		Kinds(t,
			"status", KString,
			"provider", KString,
			"lastSuccessfulUpdate", "string|null",
			"failureDurationMinutes", KNumber,
			"automaticIrrigation", KString,
			"weatherServiceAvailable", KBool,
			"automaticIrrigationAllowed", KBool,
			"lastError", "string|null",
		).
		Equal(t, "status", "healthy").Equal(t, "provider", "open-meteo").Equal(t, "weatherServiceAvailable", true)
	if e.Deviates(t, "BE-12-WEATHER-REASON", r) {
		o.Lacks(t, "restriction")
		return
	}
	rs := o.Obj(t, "restriction").Kinds(t,
		"reason", KString,
		"rainForecastMm", KNumber,
		"temperatureCelsius", KNumber,
		"rainThresholdMm", "number|null",
		"forecastDays", "number|null",
		"minimumTemperatureCelsius", "number|null",
		"staleAfter", KString,
		"outageGraceMinutes", KInteger,
	).Equal(t, "temperatureCelsius", 18).Equal(t, "outageGraceMinutes", 120)
	// reason refines automaticIrrigation, it never contradicts it.
	want := map[string][]string{"allowed": {"none"}, "blocked": {"rain", "temperature"}}[o.Str(t, "automaticIrrigation")]
	if reason := rs.Str(t, "reason"); want != nil && !slices.Contains(want, reason) {
		t.Errorf("reason %q contradicts automaticIrrigation %q", reason, o.Str(t, "automaticIrrigation"))
	}
	last, err1 := time.Parse(time.RFC3339, o.Str(t, "lastSuccessfulUpdate"))
	stale, err2 := time.Parse(time.RFC3339, rs.Str(t, "staleAfter"))
	if err1 != nil || err2 != nil || stale.Sub(last) != 2*time.Hour {
		t.Errorf("staleAfter %v must be lastSuccessfulUpdate %v + 2 h (%v, %v)", stale, last, err1, err2)
	}
}

func TestWeatherCurrent(t *testing.T) {
	e := setup(t)
	// The location name is cached for hours (reverse geocoding), so only
	// its type is checked.
	e.freshWeather(t, Weather{TemperatureC: 21.5})
	o := e.Call(t, "GET /weather/current", nil).Expect(t, 200).Object(t).
		Kinds(t, "location", KString, "timestamp", KString, "provider", KString, "history", "object|missing")
	checkCurrent(t, o.Obj(t, "current"))
	o.Obj(t, "current").Equal(t, "temperature", 21.5)
	if _, ok := o.Get("history"); ok {
		o.Obj(t, "history").Kinds(t, "rainLast24h", KNumber, "rainLast48h", KNumber)
	}
}

func TestWeatherForecast(t *testing.T) {
	e := setup(t)
	e.freshWeather(t, Weather{TemperatureC: 15, PrecipitationMmPerHour: 0.5, PrecipitationProbability: 80})
	o := e.Call(t, "GET /weather/forecast", nil).Expect(t, 200).Object(t)
	f := o.Obj(t, "forecast")
	checkForecast(t, f)
	// 0.5 mm per hour for 24 h exceeds the threshold of 2 mm.
	f.Equal(t, "willRain", true).Equal(t, "rainProbability", 80)
	if _, ok := o.Get("dailyForecast"); ok {
		checkDailyForecast(t, o.ObjArr(t, "dailyForecast"))
	}
}

func TestWeatherForecastHourly(t *testing.T) {
	e := setup(t)
	e.freshWeather(t, Weather{TemperatureC: 12})
	o := e.Call(t, "GET /weather/forecast-hourly", nil).Expect(t, 200).Object(t)
	checkHourly(t, o.Obj(t, "forecastHourly"))
}

func TestWeatherComplete(t *testing.T) {
	e := setup(t)
	e.freshWeather(t, Weather{TemperatureC: 9})
	o := e.Call(t, "GET /weather/complete", nil).Expect(t, 200).Object(t)
	checkCurrent(t, o.Obj(t, "current"))
	checkForecast(t, o.Obj(t, "forecast"))
	o.Kinds(t, "location", KString, "timestamp", KString, "provider", KString)
}

func TestWeatherRefreshAndCache(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	o := e.Call(t, "POST /weather/refresh", nil).Expect(t, 200).Object(t).Success(t)
	checkCurrent(t, o.Obj(t, "data").Obj(t, "current"))
	e.Call(t, "POST /weather/clear-cache", nil).Expect(t, 200).Object(t).Success(t)
}

func TestWeatherUnavailable(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	t.Cleanup(func() {
		sim.Reset(t)
		e.Call(t, "POST /weather/refresh", nil)
	})
	sim.SetWeather(t, Weather{Mode: ModeError})
	e.Call(t, "POST /weather/clear-cache", nil).Expect(t, 200)

	e.Call(t, "POST /weather/refresh", nil).Expect(t, 503).Object(t).Failure(t)
	e.Call(t, "GET /weather/current", nil).Expect(t, 503).Object(t).Kind(t, "error", KString)
	e.Call(t, "GET /weather/forecast", nil).Expect(t, 503).Object(t).Kind(t, "error", KString)
	e.Call(t, "GET /weather/forecast-hourly", nil).Expect(t, 503).Object(t).Kind(t, "error", KString)
	e.Call(t, "GET /weather/complete", nil).Expect(t, 503).Object(t).Kind(t, "error", KString)
	r := e.Call(t, "GET /weather/status", nil).Expect(t, 200)
	o := r.Object(t).
		Equal(t, "status", "unavailable").Equal(t, "weatherServiceAvailable", false).
		Equal(t, "automaticIrrigationAllowed", false).Kind(t, "lastError", KString)
	if !e.Deviates(t, "BE-12-WEATHER-REASON", r) {
		o.Obj(t, "restriction").Equal(t, "reason", "no_data").Kind(t, "staleAfter", KNull).
			Kind(t, "rainForecastMm", KNull).Kind(t, "temperatureCelsius", KNull)
	}
}

func TestWeatherTest(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	sim.SetWeather(t, Weather{TemperatureC: 23})
	e.Call(t, "POST /weather/test", map[string]any{"weather": weatherConfig()}).Expect(t, 200).Object(t).
		Equal(t, "success", true).Equal(t, "provider", "open-meteo").
		Equal(t, "currentTemperature", 23).Kind(t, "forecastRainMm", KNumber)

	e.Call(t, "POST /weather/test", map[string]any{}).Expect(t, 400).Object(t).Failure(t)
	cfg := weatherConfig()
	delete(cfg, "rain")
	e.Call(t, "POST /weather/test", map[string]any{"weather": cfg}).Expect(t, 400).Object(t).Failure(t)
}

// checkDailyPeriods checks forecast.dailyPeriods (BE-09): one contiguous
// 24-hour window per entry of forecast.daily, each with the given
// probability and at least minHours hours of data.
func checkDailyPeriods(t *testing.T, f Obj, prob float64, minHours int64) {
	t.Helper()
	daily := f.Arr(t, "daily")
	periods := f.ObjArr(t, "dailyPeriods")
	if len(periods) != len(daily) {
		t.Fatalf("%d dailyPeriods for %d daily values", len(periods), len(daily))
	}
	var prevEnd time.Time
	for i, p := range periods {
		p.Kinds(t, "start", KString, "end", KString, "kind", KString, "hours", KInteger,
			"available", KBool, "rainProbability", "number|null").
			Equal(t, "kind", "rolling_24h").Equal(t, "available", true).Equal(t, "rainProbability", prob)
		start, err1 := time.Parse(time.RFC3339, p.Str(t, "start"))
		end, err2 := time.Parse(time.RFC3339, p.Str(t, "end"))
		if err1 != nil || err2 != nil || end.Sub(start) != 24*time.Hour {
			t.Errorf("dailyPeriods[%d]: %s .. %s is not a 24-hour window", i, p.Str(t, "start"), p.Str(t, "end"))
		}
		if i > 0 && !start.Equal(prevEnd) {
			t.Errorf("dailyPeriods[%d] starts %s, previous ends %s", i, start, prevEnd)
		}
		prevEnd = end
		if h := p.Int(t, "hours"); h < minHours || h > 24 {
			t.Errorf("dailyPeriods[%d].hours = %d, want %d..24", i, h, minHours)
		}
	}
}

func TestWeatherDailyPeriods(t *testing.T) {
	e := setup(t)
	e.freshWeather(t, Weather{TemperatureC: 15, PrecipitationProbability: 30})
	o := e.Call(t, "GET /weather/complete", nil).Expect(t, 200)
	if e.Deviates(t, "BE-09-DAILY-PERIODS", o) {
		f := o.Object(t).Obj(t, "forecast").Lacks(t, "dailyPeriods")
		if n := len(f.Arr(t, "daily")); n != 4 {
			t.Errorf("Open-Meteo daily has %d values, want 4", n)
		}
		return
	}
	obj := o.Object(t)
	checkDailyPeriods(t, obj.Obj(t, "forecast"), 30, 24)
	days := obj.ObjArr(t, "dailyForecast")
	if len(days) != 4 {
		t.Errorf("dailyForecast has %d days, want 4 (forecastDays 1)", len(days))
	}
	for _, d := range days {
		d.Kind(t, "precipitationProbabilityMax", KNumber, KNull).Equal(t, "precipitationProbabilityMax", 30)
	}
}

func TestWeatherDailyPeriodsOpenWeatherMap(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	sim.SetWeather(t, Weather{TemperatureC: 15, PrecipitationProbability: 40})
	owm := weatherConfig()
	owm["provider"] = "openweathermap"
	owm["apiKey"] = "conformance-key"
	e.Call(t, "POST /settings/config", map[string]any{"weather": owm}).Expect(t, 200).Object(t).Success(t)
	t.Cleanup(func() {
		e.Call(t, "POST /settings/config", map[string]any{"weather": weatherConfig()}).Expect(t, 200)
		sim.Reset(t)
		e.Call(t, "POST /weather/clear-cache", nil).Expect(t, 200)
		e.Call(t, "POST /weather/refresh", nil).Expect(t, 200)
	})
	e.Call(t, "POST /weather/clear-cache", nil).Expect(t, 200)
	e.Call(t, "POST /weather/refresh", nil).Expect(t, 200)

	r := e.Call(t, "GET /weather/forecast", nil).Expect(t, 200)
	o := r.Object(t).Equal(t, "provider", "openweathermap")
	f := o.Obj(t, "forecast")
	// Legacy array: maximum of the configured day, then the placeholders.
	f.Equal(t, "rainProbability", 40)
	daily := f.Arr(t, "daily")
	if fmt.Sprint(daily) != "[40 0 0]" {
		t.Errorf("daily %v, want [40 0 0]", daily)
	}
	if e.Deviates(t, "BE-09-DAILY-PERIODS", r) {
		f.Lacks(t, "dailyPeriods")
		return
	}
	// One entry every three hours: 21 hours if a window starts exactly on
	// an entry, else 24.
	checkDailyPeriods(t, f, 40, 21)
}
