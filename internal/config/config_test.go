// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != ":3000" || cfg.WSPort != 3001 || cfg.DBPath != "/data/irrigation.db" ||
		cfg.ConfigFile != "/data/config.json" || cfg.Timezone.String() != "Europe/Vienna" ||
		cfg.LogLevel != slog.LevelInfo || cfg.ShutdownTimeout != 10*time.Second ||
		cfg.MaxRequestBytes != DefaultMaxRequestBytes || cfg.ExportDir != "/data/exports" || cfg.DatabaseReset {
		t.Errorf("defaults %+v", cfg)
	}
}

func TestLoadValues(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		EnvListenAddr:      "127.0.0.1:8000",
		EnvWSPort:          "8001",
		EnvDBPath:          "/tmp/x.db",
		EnvConfigFile:      "/tmp/c.json",
		EnvTimezone:        "UTC",
		EnvLogLevel:        "debug",
		EnvShutdownTimeout: "3s",
		EnvExportDir:       "/tmp/exports",
		EnvDatabaseReset:   "true",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != "127.0.0.1:8000" || cfg.WSPort != 8001 || cfg.DBPath != "/tmp/x.db" ||
		cfg.ConfigFile != "/tmp/c.json" || cfg.Timezone != time.UTC || cfg.LogLevel != slog.LevelDebug ||
		cfg.ShutdownTimeout != 3*time.Second || cfg.ExportDir != "/tmp/exports" || !cfg.DatabaseReset {
		t.Errorf("values %+v", cfg)
	}
}

func TestLoadErrors(t *testing.T) {
	_, err := Load(env(map[string]string{
		EnvListenAddr:      "3000",
		EnvWSPort:          "70000",
		EnvTimezone:        "Mars/Olympus",
		EnvLogLevel:        "loud",
		EnvShutdownTimeout: "-1s",
		EnvMaxRequestBytes: "10",
		EnvDatabaseReset:   "maybe",
	}))
	if err == nil {
		t.Fatal("invalid configuration accepted")
	}
	// Every error is reported at once.
	for _, name := range []string{EnvListenAddr, EnvWSPort, EnvTimezone, EnvLogLevel, EnvShutdownTimeout, EnvMaxRequestBytes, EnvDatabaseReset} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not name %s: %v", name, err)
		}
	}
}
