// SPDX-License-Identifier: MIT

package conformance

import (
	"testing"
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
	e.Call(t, "GET /weather/status", nil).Expect(t, 200).Object(t).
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
	e.Call(t, "GET /weather/status", nil).Expect(t, 200).Object(t).
		Equal(t, "status", "unavailable").Equal(t, "weatherServiceAvailable", false).
		Equal(t, "automaticIrrigationAllowed", false).Kind(t, "lastError", KString)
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
