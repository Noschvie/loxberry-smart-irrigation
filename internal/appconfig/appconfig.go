// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package appconfig holds application settings changed through the API.
// Weather settings are persisted in JSON; Loxone and MQTT values are runtime
// settings supplied by environment variables and are never serialized.
//
// The file is written atomically (temporary file and rename) and write
// errors reach the caller (BE-07). The settings in memory change only after
// the file has been written.
package appconfig

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
)

// Defaults of the Node backend (src/config/loader.js, constants.js).
const (
	DefaultProvider       = "open-meteo"
	DefaultLatitude       = 48.70
	DefaultLongitude      = 16.65
	DefaultRainMm         = 2
	DefaultForecastDays   = 1
	DefaultMinimumCelsius = 5
	DefaultBaseTopic      = "irrigation"
)

// Loxone is the access to the Loxone Miniserver.
type Loxone struct {
	Host     string `json:"host"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// SetRuntimeSettings installs device connection settings from the process
// environment without writing them to the application configuration file.
func (s *Store) SetRuntimeSettings(loxone Loxone, mqtt MQTT) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.Loxone = loxone
	s.cfg.MQTT = mqtt
}

// Location of the weather forecast.
type Location struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// Rain is the rain lock: watering pauses from ThresholdMm in the forecast.
type Rain struct {
	ThresholdMm  float64 `json:"thresholdMm"`
	ForecastDays float64 `json:"forecastDays"`
}

// Temperature is the frost lock.
type Temperature struct {
	MinimumCelsius float64 `json:"minimumCelsius"`
}

// Weather holds the weather provider settings.
type Weather struct {
	Provider    string      `json:"provider"`
	APIKey      string      `json:"apiKey"`
	Location    Location    `json:"location"`
	Rain        Rain        `json:"rain"`
	Temperature Temperature `json:"temperature"`
}

// MQTT holds the broker connection.
type MQTT struct {
	Enabled   bool   `json:"enabled"`
	Broker    string `json:"broker"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	BaseTopic string `json:"baseTopic"`
}

// Config is the content of the configuration file.
type Config struct {
	Initialized bool
	Loxone      Loxone
	Weather     Weather
	MQTT        MQTT
	// Extra keeps other top-level keys of the file (e.g. setup_complete)
	// unchanged.
	Extra map[string]json.RawMessage
}

// Default returns the configuration of a new installation.
func Default() Config {
	return Config{
		Weather: NormalizeWeather(nil),
		MQTT:    MQTT{BaseTopic: DefaultBaseTopic},
	}
}

// Clone returns a deep copy.
func (c Config) Clone() Config {
	c.Extra = maps.Clone(c.Extra)
	return c
}

// MarshalJSON writes the known keys first, then the other keys sorted.
func (c Config) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	write := func(k string, v any) error {
		if b.Len() > 1 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteByte(':')
		vb, err := json.Marshal(v)
		if err != nil {
			return err
		}
		b.Write(vb)
		return nil
	}
	for _, kv := range []struct {
		k string
		v any
	}{{"initialized", c.Initialized}, {"weather", c.Weather}} {
		if err := write(kv.k, kv.v); err != nil {
			return nil, err
		}
	}
	for _, k := range slices.Sorted(maps.Keys(c.Extra)) {
		if err := write(k, c.Extra[k]); err != nil {
			return nil, err
		}
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// Parse reads the file content. rewrite reports legacy values that require
// the caller to write the file back; deviceSettingsRemoved identifies
// discarded file-based Loxone or MQTT settings.
func Parse(data []byte) (cfg Config, rewrite, deviceSettingsRemoved bool, err error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Config{}, false, false, err
	}
	if raw == nil {
		return Config{}, false, false, errors.New("configuration is not a JSON object")
	}
	cfg = Default()
	cfg.Extra = map[string]json.RawMessage{}
	for k, v := range raw {
		var val any
		if err := json.Unmarshal(v, &val); err != nil {
			return Config{}, false, false, fmt.Errorf("%s: %w", k, err)
		}
		switch k {
		case "initialized":
			cfg.Initialized = Truthy(val)
		case "loxone":
			// Remove credentials from installations migrating from the old
			// file-based device configuration.
			rewrite = true
			deviceSettingsRemoved = true
		case "weather":
			m, _ := val.(map[string]any)
			cfg.Weather = NormalizeWeather(m)
			rewrite = rewrite || isLegacyWeather(m)
		case "mqtt":
			rewrite = true
			deviceSettingsRemoved = true
		default:
			cfg.Extra[k] = v
		}
	}
	return cfg, rewrite, deviceSettingsRemoved, nil
}

// isLegacyWeather is the check of the Node loader for the old weather
// format.
func isLegacyWeather(w map[string]any) bool {
	if w == nil {
		return false
	}
	for _, k := range []string{"lat", "lon", "rainThreshold", "rainAmountThreshold", "enabled"} {
		if _, ok := w[k]; ok {
			return true
		}
	}
	return !Truthy(w["location"])
}

// NormalizeWeather builds the weather settings from a decoded JSON object,
// with defaults and the conversion of the old keys (lat, lon,
// rainAmountThreshold), as normalizeWeatherConfig of the Node backend.
func NormalizeWeather(w map[string]any) Weather {
	out := Weather{
		Provider:    DefaultProvider,
		Location:    Location{DefaultLatitude, DefaultLongitude},
		Rain:        Rain{DefaultRainMm, DefaultForecastDays},
		Temperature: Temperature{DefaultMinimumCelsius},
	}
	if w == nil {
		return out
	}
	if p := str(w["provider"]); p != "" {
		out.Provider = p
	}
	out.APIKey = str(w["apiKey"])
	loc, _ := w["location"].(map[string]any)
	out.Location.Latitude = firstNumber(out.Location.Latitude, loc["latitude"], w["lat"])
	out.Location.Longitude = firstNumber(out.Location.Longitude, loc["longitude"], w["lon"])
	rain, _ := w["rain"].(map[string]any)
	out.Rain.ThresholdMm = firstNumber(out.Rain.ThresholdMm, rain["thresholdMm"], w["rainAmountThreshold"])
	out.Rain.ForecastDays = firstNumber(out.Rain.ForecastDays, rain["forecastDays"])
	temp, _ := w["temperature"].(map[string]any)
	out.Temperature.MinimumCelsius = firstNumber(out.Temperature.MinimumCelsius, temp["minimumCelsius"])
	return out
}

// firstNumber returns the first value that is a number (or a numeric
// string), else def.
func firstNumber(def float64, vals ...any) float64 {
	for _, v := range vals {
		switch x := v.(type) {
		case float64:
			return x
		case string:
			if f, err := strconv.ParseFloat(x, 64); err == nil {
				return f
			}
		}
	}
	return def
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// Truthy is JavaScript truthiness for decoded JSON values.
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	default:
		return true
	}
}

// Store holds the configuration and its file.
type Store struct {
	mu   sync.Mutex
	path string
	cfg  Config
	// writeFile writes the file; tests replace it to simulate errors.
	writeFile func(path string, data []byte) error
}

// LoadResult says what Load did besides reading.
type LoadResult struct {
	Created               bool // the file did not exist and was written with defaults
	Migrated              bool // a legacy format was rewritten
	DeviceSettingsRemoved bool // file-based Loxone/MQTT settings were discarded
}

// Load reads the file at path. A missing file is created with the
// defaults; a file in the old weather format is converted and written back.
// An unreadable or invalid file is an error: the backend does not start with
// settings it could not read.
func Load(path string) (*Store, LoadResult, error) {
	s := &Store{path: path, writeFile: writeAtomic}
	var res LoadResult
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		s.cfg = Default()
		res.Created = true
	case err != nil:
		return nil, res, fmt.Errorf("read configuration: %w", err)
	default:
		cfg, legacy, deviceSettingsRemoved, err := Parse(data)
		if err != nil {
			return nil, res, fmt.Errorf("configuration %s: %w", path, err)
		}
		s.cfg = cfg
		res.Migrated = legacy
		res.DeviceSettingsRemoved = deviceSettingsRemoved
	}
	if res.Created || res.Migrated {
		if err := s.write(s.cfg); err != nil {
			return nil, res, err
		}
	}
	return s, res, nil
}

// Path returns the file path.
func (s *Store) Path() string { return s.path }

// Get returns a copy of the configuration.
func (s *Store) Get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Clone()
}

// ErrWrite marks a failed write of the configuration file.
var ErrWrite = errors.New("configuration file not written")

// Update changes a copy of the configuration with fn and writes it. Only
// if the file has been written does the new configuration replace the old
// one; otherwise the error (ErrWrite) is returned and nothing changes.
func (s *Store) Update(fn func(*Config) error) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg.Clone()
	if err := fn(&next); err != nil {
		return s.cfg.Clone(), err
	}
	if err := s.write(next); err != nil {
		return s.cfg.Clone(), err
	}
	s.cfg = next
	return next.Clone(), nil
}

func (s *Store) write(cfg Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("%w: %v", ErrWrite, err)
	}
	if err := s.writeFile(s.path, data); err != nil {
		return fmt.Errorf("%w: %v", ErrWrite, err)
	}
	return nil
}

// writeAtomic writes data to a temporary file in the same directory and
// renames it over path, so a reader sees the old or the new file, never a
// partial one. The directory must be writable: mount the directory of the
// file into the container, not the file itself.
func writeAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	perm := os.FileMode(0o600) // the file holds passwords
	if fi, err := os.Stat(path); err == nil {
		perm = fi.Mode().Perm()
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			os.Remove(tmp)
		}
	}()
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Chmod(tmp, perm); err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		return err
	}
	// Persist the rename; not every file system supports syncing a
	// directory, so errors are ignored.
	if d, derr := os.Open(dir); derr == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}
