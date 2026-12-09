// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package appconfig

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const nodeConfig = `{
  "initialized": true,
  "setup_complete": true,
  "loxone": { "host": "lox:80", "username": "u", "password": "secret" },
  "weather": {
    "provider": "open-meteo",
    "apiKey": "",
    "location": { "latitude": 48.2, "longitude": 16.37 },
    "rain": { "thresholdMm": 3, "forecastDays": 1 },
    "temperature": { "minimumCelsius": 4 }
  },
  "mqtt": {
    "enabled": true,
    "broker": "mqtt://mosquitto:1883",
    "username": "",
    "password": "pw",
    "baseTopic": "garden"
  }
}`

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestLoadNodeFile(t *testing.T) {
	path := writeTemp(t, nodeConfig)
	s, res, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created || res.Migrated {
		t.Errorf("result %+v, want plain load", res)
	}
	c := s.Get()
	if !c.Initialized || c.Loxone.Password != "secret" || c.Weather.Rain.ThresholdMm != 3 ||
		c.Weather.Temperature.MinimumCelsius != 4 || !c.MQTT.Enabled || c.MQTT.BaseTopic != "garden" ||
		string(c.Extra["setup_complete"]) != "true" {
		t.Errorf("config %+v", c)
	}
}

func TestLoadMissingCreatesDefaults(t *testing.T) {
	path := writeTemp(t, "")
	s, res, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Created {
		t.Error("file not reported as created")
	}
	c := s.Get()
	if c.Initialized || c.Weather.Provider != "open-meteo" || c.Weather.Location.Latitude != 48.70 ||
		c.MQTT.Broker != DefaultBroker || c.MQTT.BaseTopic != "irrigation" || c.MQTT.Enabled {
		t.Errorf("defaults %+v", c)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("new file mode %v, want 0600", fi.Mode().Perm())
	}
}

func TestLoadLegacyWeather(t *testing.T) {
	path := writeTemp(t, `{"weather":{"lat":47.1,"lon":15.4,"rainAmountThreshold":5,"enabled":true}}`)
	s, res, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Migrated {
		t.Error("legacy weather not reported")
	}
	w := s.Get().Weather
	if w.Location.Latitude != 47.1 || w.Location.Longitude != 15.4 || w.Rain.ThresholdMm != 5 || w.Rain.ForecastDays != 1 {
		t.Errorf("weather %+v", w)
	}
	// Written back in the new format.
	data, _ := os.ReadFile(path)
	var back struct {
		Weather map[string]any `json:"weather"`
	}
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if _, ok := back.Weather["lat"]; ok {
		t.Errorf("old key lat still in file: %s", data)
	}
	if _, ok := back.Weather["location"]; !ok {
		t.Errorf("location missing in file: %s", data)
	}
}

func TestLoadInvalid(t *testing.T) {
	for _, content := range []string{"{", "[]", "null"} {
		if _, _, err := Load(writeTemp(t, content)); err == nil {
			t.Errorf("content %q accepted", content)
		}
	}
}

// TestUpdatePersists: a saved change is there after a restart (BE-04, BE-07).
func TestUpdatePersists(t *testing.T) {
	path := writeTemp(t, nodeConfig)
	s, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(func(c *Config) error {
		c.MQTT.Enabled = false
		c.MQTT.BaseTopic = "irr2"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s2, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	c := s2.Get()
	if c.MQTT.Enabled || c.MQTT.BaseTopic != "irr2" {
		t.Errorf("after restart mqtt %+v, want enabled false, baseTopic irr2", c.MQTT)
	}
	// Broker, credentials and unknown keys are unchanged.
	if c.MQTT.Broker != "mqtt://mosquitto:1883" || c.MQTT.Password != "pw" || c.Loxone.Password != "secret" ||
		string(c.Extra["setup_complete"]) != "true" {
		t.Errorf("after restart %+v", c)
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v, want the mode of the old file 0640", fi.Mode().Perm())
	}
	// No temporary files are left.
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("directory holds %d entries, want only config.json", len(entries))
	}
}

// TestUpdateWriteError: a failed write reaches the caller and changes
// nothing, neither in memory nor on disk (BE-07).
func TestUpdateWriteError(t *testing.T) {
	path := writeTemp(t, nodeConfig)
	s, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	s.writeFile = func(string, []byte) error { return errors.New("no space left on device") }
	_, err = s.Update(func(c *Config) error {
		c.MQTT.BaseTopic = "lost"
		return nil
	})
	if !errors.Is(err, ErrWrite) {
		t.Fatalf("Update: %v, want ErrWrite", err)
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "pw") {
		t.Errorf("error contains a secret: %v", err)
	}
	if s.Get().MQTT.BaseTopic != "garden" {
		t.Error("configuration in memory changed although the file was not written")
	}
	data, _ := os.ReadFile(path)
	if string(data) != nodeConfig {
		t.Error("file changed")
	}
}

// TestUpdateReadOnlyDir uses the real write path: the directory is not
// writable, so the temporary file cannot be created.
func TestUpdateReadOnlyDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	path := writeTemp(t, nodeConfig)
	s, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	if _, err := s.Update(func(c *Config) error { c.Initialized = false; return nil }); !errors.Is(err, ErrWrite) {
		t.Fatalf("Update: %v, want ErrWrite", err)
	}
	if !s.Get().Initialized {
		t.Error("configuration in memory changed")
	}
}

func TestUpdateFnError(t *testing.T) {
	s, _, err := Load(writeTemp(t, nodeConfig))
	if err != nil {
		t.Fatal(err)
	}
	fail := errors.New("stop")
	if _, err := s.Update(func(c *Config) error { c.Loxone.Host = "x"; return fail }); !errors.Is(err, fail) {
		t.Fatalf("Update: %v", err)
	}
	if s.Get().Loxone.Host != "lox:80" {
		t.Error("configuration changed after fn error")
	}
}

func TestNormalizeWeather(t *testing.T) {
	w := NormalizeWeather(map[string]any{
		"provider": "openweathermap",
		"apiKey":   "k",
		"location": map[string]any{"latitude": 1.5},
		"rain":     map[string]any{"thresholdMm": nil},
	})
	if w.Provider != "openweathermap" || w.APIKey != "k" || w.Location.Latitude != 1.5 ||
		w.Location.Longitude != DefaultLongitude || w.Rain.ThresholdMm != DefaultRainMm ||
		w.Temperature.MinimumCelsius != DefaultMinimumCelsius {
		t.Errorf("weather %+v", w)
	}
	if w := NormalizeWeather(map[string]any{"provider": ""}); w.Provider != DefaultProvider {
		t.Errorf("empty provider: %q", w.Provider)
	}
}

func TestMarshalOrder(t *testing.T) {
	c := Default()
	c.Extra = map[string]json.RawMessage{"b": json.RawMessage(`1`), "a": json.RawMessage(`"x"`)}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.HasPrefix(s, `{"initialized":false,"loxone":`) || strings.Index(s, `"a":"x"`) > strings.Index(s, `"b":1`) {
		t.Errorf("JSON %s", s)
	}
}
