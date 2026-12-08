// SPDX-License-Identifier: MIT

package weather

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Noschvie/loxberry-smart-irrigation/internal/appconfig"
)

// now of the recorded answers in testdata: 2026-06-10 12:00 in Vienna.
var testNow = time.Date(2026, 6, 10, 10, 0, 0, 0, time.UTC)

type fakeProviders struct {
	mu       sync.Mutex
	fail     bool
	requests []string
}

func (f *fakeProviders) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		fail := f.fail
		f.requests = append(f.requests, r.URL.Path+"?"+r.URL.RawQuery)
		f.mu.Unlock()
		if fail {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		var file string
		switch r.URL.Path {
		case "/v1/forecast":
			file = "open-meteo.json"
		case "/data/2.5/weather":
			file = "owm-weather.json"
		case "/data/2.5/forecast":
			file = "owm-forecast.json"
		case "/reverse":
			if r.Header.Get("User-Agent") != "LoxBerry-Irrigation" {
				t.Errorf("geocoding User-Agent %q", r.Header.Get("User-Agent"))
			}
			_, _ = w.Write([]byte(`{"address":{"town":"Testdorf","country":"Österreich"}}`))
			return
		default:
			http.NotFound(w, r)
			return
		}
		b, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(b)
	})
}

type memLog struct {
	mu   sync.Mutex
	rows int
}

func (m *memLog) WriteWeatherLog(context.Context, float64, float64, float64, float64, string) error {
	m.mu.Lock()
	m.rows++
	m.mu.Unlock()
	return nil
}

func newTestService(t *testing.T, cfg appconfig.Config) (*Service, *fakeProviders, *time.Time, *memLog) {
	t.Helper()
	fp := &fakeProviders{}
	srv := httptest.NewServer(fp.handler(t))
	t.Cleanup(srv.Close)
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	now := testNow
	log := &memLog{}
	s := NewService(func() appconfig.Config { return cfg })
	s.OpenMeteoURL, s.OpenWeatherMapURL, s.NominatimURL = srv.URL, srv.URL, srv.URL
	s.Now = func() time.Time { return now }
	s.Location = loc
	s.Log = log
	return s, fp, &now, log
}

func config(provider string) appconfig.Config {
	c := appconfig.Default()
	c.Initialized = true
	c.Weather.Provider = provider
	c.Weather.APIKey = "secret-key"
	c.Weather.Location = appconfig.Location{Latitude: 48.2, Longitude: 16.38}
	return c
}

func TestOpenMeteoParse(t *testing.T) {
	s, fp, _, log := newTestService(t, config(OpenMeteo))
	d := s.Fetch(context.Background())
	if d == nil {
		t.Fatalf("no data: %+v", s.Status())
	}
	if !strings.Contains(fp.requests[0], "forecast_days=4") || !strings.Contains(fp.requests[0], "past_days=2") {
		t.Errorf("request %s", fp.requests[0])
	}
	c := d.Current
	if c.Temperature != 21.4 || c.Humidity != 55 || c.WindSpeed != 12 || c.Code != 2 ||
		c.Description != "Teilweise bewölkt" || c.Condition != "partly_cloudy" || c.Emoji != "⛅" {
		t.Errorf("current %+v", c)
	}
	f := d.Forecast
	if f.RainAmountForecastMm != 2 || f.RainAmountNext24h != 2 || f.RainProbability != 70 || !f.WillRain {
		t.Errorf("forecast %+v", f)
	}
	if want := []float64{70, 40, 5, 5}; !equal(f.Daily, want) {
		t.Errorf("daily %v, want %v", f.Daily, want)
	}
	if d.History.RainLast24h != 2.4 || d.History.RainLast48h != 7.2 {
		t.Errorf("history %+v", d.History)
	}
	h := d.ForecastHourly
	if len(h.Time) != 24 || h.Time[0] != "2026-06-10T12:00" || len(h.Precipitation) != 24 {
		t.Errorf("hourly from %v (%d)", h.Time[:1], len(h.Time))
	}
	days := *d.DailyForecast
	if len(days) != 4 || days[0].Date != "2026-06-10" || days[0].TempMax != 23 || days[0].Emoji != "🌧️" {
		t.Errorf("daily forecast %+v", days)
	}
	if d.Location != "Testdorf" || d.Provider != OpenMeteo || d.Timestamp != "2026-06-10T10:00:00.000Z" {
		t.Errorf("location %q provider %q timestamp %q", d.Location, d.Provider, d.Timestamp)
	}
	if log.rows != 1 {
		t.Errorf("weather_log rows %d", log.rows)
	}
	// JSON shape as the Node backend.
	b, _ := json.Marshal(d)
	for _, k := range []string{`"forecastHourly":{"time":[`, `"dailyForecast":[{"date":"2026-06-10"`, `"history":{"rainLast24h":2.4`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("JSON lacks %s", k)
		}
	}
}

func TestOpenMeteoForecastDays(t *testing.T) {
	cfg := config(OpenMeteo)
	cfg.Weather.Rain.ForecastDays = 2
	s, fp, _, _ := newTestService(t, cfg)
	d := s.Fetch(context.Background())
	if d == nil {
		t.Fatal("no data")
	}
	if !strings.Contains(fp.requests[0], "forecast_days=4") {
		t.Errorf("request %s", fp.requests[0])
	}
	// Two days from now: the rain of today and tomorrow 03:00 (2.0 mm),
	// nothing more in the recorded answer.
	if d.Forecast.RainAmountForecastMm != 2 {
		t.Errorf("rain over two days %v", d.Forecast.RainAmountForecastMm)
	}
}

func TestOpenWeatherMapParse(t *testing.T) {
	s, fp, _, _ := newTestService(t, config(OpenWeatherMap))
	d := s.Fetch(context.Background())
	if d == nil {
		t.Fatalf("no data: %+v", s.Status())
	}
	if !strings.Contains(fp.requests[1], "cnt=8") || !strings.Contains(fp.requests[1], "appid=secret-key") {
		t.Errorf("forecast request %s", fp.requests[1])
	}
	c := d.Current
	if c.Temperature != 3.5 || c.Humidity != 87 || c.WindSpeed != 9 || c.Code != 500 ||
		c.Description != "leichter Regen" || c.Icon != "🌧️" || c.Condition != "rain" {
		t.Errorf("current %+v", c)
	}
	f := d.Forecast
	if f.RainProbability != 65 || !f.WillRain || f.RainAmountNext24h != 1.9 || f.RainAmountForecastMm != 1.85 {
		t.Errorf("forecast %+v", f)
	}
	if d.History != nil || d.ForecastHourly != nil || d.DailyForecast != nil || d.Location != "Wien" {
		t.Errorf("OpenWeatherMap extras %+v", d)
	}
	b, _ := json.Marshal(d)
	if strings.Contains(string(b), "history") || strings.Contains(string(b), "dailyForecast") {
		t.Errorf("JSON %s", b)
	}
}

func TestOpenWeatherMapWithoutKey(t *testing.T) {
	cfg := config(OpenWeatherMap)
	cfg.Weather.APIKey = ""
	s, _, _, _ := newTestService(t, cfg)
	if d := s.Fetch(context.Background()); d != nil {
		t.Fatal("data without API key")
	}
	if st := s.Status(); st.LastError == nil || *st.LastError != "OpenWeatherMap API Key fehlt" {
		t.Errorf("status %+v", st)
	}
}

func equal(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestEvaluateBoundaries(t *testing.T) {
	w := appconfig.Default().Weather // 2 mm, 1 day, 5 °C
	data := func(rain, temp float64) *Data {
		return &Data{Current: Current{Temperature: temp}, Forecast: Forecast{RainAmountForecastMm: rain}}
	}
	tests := []struct {
		name   string
		w      func(appconfig.Weather) appconfig.Weather
		d      *Data
		reason string
	}{
		{"dry and warm", nil, data(1.99, 20), ""},
		{"rain equal threshold blocks", nil, data(2, 20), "rain"},
		{"rain above threshold", nil, data(5, 20), "rain"},
		{"temperature equal minimum allowed", nil, data(0, 5), ""},
		{"temperature below minimum", nil, data(0, 4.9), "temperature"},
		{"rain checked before frost", nil, data(3, 0), "rain"},
		{"threshold 0 blocks always", func(w appconfig.Weather) appconfig.Weather { w.Rain.ThresholdMm = 0; return w }, data(0, 20), "rain"},
		{"days not whole", func(w appconfig.Weather) appconfig.Weather { w.Rain.ForecastDays = 1.5; return w }, data(0, 20), "invalid"},
		{"days above 5", func(w appconfig.Weather) appconfig.Weather { w.Rain.ForecastDays = 6; return w }, data(0, 20), "invalid"},
		{"negative threshold", func(w appconfig.Weather) appconfig.Weather { w.Rain.ThresholdMm = -1; return w }, data(0, 20), "invalid"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cw := w
			if tc.w != nil {
				cw = tc.w(w)
			}
			r := Evaluate(cw, tc.d)
			if r.Reason != tc.reason || r.Allowed != (tc.reason == "") {
				t.Errorf("Evaluate = %+v, want reason %q", r, tc.reason)
			}
		})
	}
}

func TestCacheOutageAndStatus(t *testing.T) {
	s, fp, now, _ := newTestService(t, config(OpenMeteo))
	ctx := context.Background()
	if st := s.Status(); st.Status != "unavailable" || st.WeatherServiceAvailable {
		t.Errorf("before first fetch: %+v", st)
	}
	if s.Fetch(ctx) == nil {
		t.Fatal("no data")
	}
	n := len(fp.requests)
	s.Fetch(ctx)
	if len(fp.requests) != n {
		t.Errorf("second fetch within %s not from cache", CacheTTL)
	}
	st := s.Status()
	// 2.0 mm in the forecast >= threshold 2 mm: blocked.
	if st.Status != "healthy" || !st.WeatherServiceAvailable || st.AutomaticIrrigation != "blocked" || st.AutomaticIrrigationAllowed {
		t.Errorf("healthy: %+v", st)
	}

	// Provider fails: cached data are returned, status degraded.
	fp.mu.Lock()
	fp.fail = true
	fp.mu.Unlock()
	*now = now.Add(30 * time.Minute)
	if s.Fetch(ctx) == nil {
		t.Error("cached data not returned on failure")
	}
	st = s.Status()
	if st.Status != "degraded" || !st.WeatherServiceAvailable || st.LastError == nil || st.FailureDurationMinutes != 30 {
		t.Errorf("degraded: %+v", st)
	}
	// Two hours after the last success: suspended.
	*now = testNow.Add(OutageGrace)
	s.Fetch(ctx)
	st = s.Status()
	if st.Status != "suspended" || st.WeatherServiceAvailable || st.AutomaticIrrigation != "suspended" {
		t.Errorf("suspended: %+v", st)
	}
	if skip, _ := s.Check(ctx); !skip {
		t.Error("Check allows watering without current weather data")
	}

	s.ClearCache()
	if st := s.Status(); st.Status != "unavailable" || st.LastSuccessfulUpdate != nil {
		t.Errorf("after clear: %+v", st)
	}
}

func TestCheck(t *testing.T) {
	// OpenWeatherMap answer: 1.85 mm < 2 mm, but 3.5 °C < 5 °C.
	s, _, _, _ := newTestService(t, config(OpenWeatherMap))
	skip, detail := s.Check(context.Background())
	if !skip || !strings.Contains(detail, "Temperatur 3.5") {
		t.Errorf("Check = %v %q", skip, detail)
	}

	cfg := config(OpenWeatherMap)
	cfg.Weather.Temperature.MinimumCelsius = 3
	s, _, _, _ = newTestService(t, cfg)
	if skip, detail := s.Check(context.Background()); skip {
		t.Errorf("Check skips: %s", detail)
	}

	cfg.Initialized = false
	s, _, _, _ = newTestService(t, cfg)
	if skip, _ := s.Check(context.Background()); !skip {
		t.Error("Check allows watering before the setup")
	}
	if st := s.Status(); st.Status != "unavailable" {
		t.Errorf("status before setup %+v", st)
	}
}

func TestTest(t *testing.T) {
	s, fp, _, log := newTestService(t, config(OpenWeatherMap))
	ctx := context.Background()
	valid := func() map[string]any {
		return map[string]any{
			"provider":    "openweathermap",
			"location":    map[string]any{"latitude": 48.2, "longitude": "16.38"},
			"rain":        map[string]any{"thresholdMm": 2.0, "forecastDays": 1.0},
			"temperature": map[string]any{"minimumCelsius": 5.0},
		}
	}
	d, err := s.Test(ctx, valid())
	if err != nil || d.Current.Temperature != 3.5 {
		t.Fatalf("Test = %+v, %v", d, err)
	}
	if !strings.Contains(fp.requests[0], "appid=secret-key") {
		t.Errorf("saved API key not used: %s", fp.requests[0])
	}
	if log.rows != 0 || s.Status().LastSuccessfulUpdate != nil {
		t.Error("Test changed the cache or wrote weather_log")
	}
	for name, mod := range map[string]func(map[string]any){
		"empty":          func(m map[string]any) { clear(m) },
		"no rain":        func(m map[string]any) { delete(m, "rain") },
		"latitude 91":    func(m map[string]any) { m["location"] = map[string]any{"latitude": 91.0, "longitude": 0.0} },
		"days 0":         func(m map[string]any) { m["rain"] = map[string]any{"thresholdMm": 2.0, "forecastDays": 0.0} },
		"bad provider":   func(m map[string]any) { m["provider"] = "nope" },
		"no temperature": func(m map[string]any) { delete(m, "temperature") },
	} {
		w := valid()
		mod(w)
		if _, err := s.Test(ctx, w); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
