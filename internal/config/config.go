// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package config reads the operating parameters of the backend from
// environment variables with the prefix IRRIGATION_ (plan E-11). The
// application settings that the API changes (Loxone, weather, MQTT) are not
// here: they stay in the configuration file, see package appconfig.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"
)

// Environment variables read by Load.
const (
	EnvListenAddr        = "IRRIGATION_LISTEN_ADDR"
	EnvWSPort            = "IRRIGATION_WS_PORT"
	EnvDBPath            = "IRRIGATION_DB_PATH"
	EnvConfigFile        = "IRRIGATION_CONFIG_FILE"
	EnvTimezone          = "IRRIGATION_TIMEZONE"
	EnvLogLevel          = "IRRIGATION_LOG_LEVEL"
	EnvShutdownTimeout   = "IRRIGATION_SHUTDOWN_TIMEOUT"
	EnvReadHeaderTimeout = "IRRIGATION_HTTP_READ_HEADER_TIMEOUT"
	EnvIdleTimeout       = "IRRIGATION_HTTP_IDLE_TIMEOUT"
	EnvMaxRequestBytes   = "IRRIGATION_MAX_REQUEST_BYTES"
	EnvExportDir         = "IRRIGATION_EXPORT_DIR"
	EnvDatabaseReset     = "IRRIGATION_DATABASE_RESET"
)

// Defaults match the container layout: one writable volume at /data.
const (
	DefaultListenAddr      = ":3000"
	DefaultWSPort          = 3001
	DefaultDBPath          = "/data/irrigation.db"
	DefaultConfigFile      = "/data/config.json"
	DefaultTimezone        = "Europe/Vienna"
	DefaultMaxRequestBytes = 10 << 20
	DefaultExportDir       = "/data/exports"
)

// Config holds the operating parameters.
type Config struct {
	// ListenAddr is the address of the HTTP server (REST API).
	ListenAddr string
	// WSPort is the port of the WebSocket server, reported by
	// GET /api/config/ws-port.
	WSPort int
	// DBPath is the SQLite database file.
	DBPath string
	// ConfigFile is the JSON file of the application settings.
	ConfigFile string
	// Timezone is the one time zone of schedules, the daily check, the
	// current month and the log lines (E-08).
	Timezone *time.Location
	// LogLevel is the minimum level of log records.
	LogLevel slog.Level
	// ShutdownTimeout is how long open requests may run after SIGTERM.
	ShutdownTimeout time.Duration
	// ReadHeaderTimeout and IdleTimeout of the HTTP server.
	ReadHeaderTimeout time.Duration
	IdleTimeout       time.Duration
	// MaxRequestBytes limits request bodies.
	MaxRequestBytes int64
	// ExportDir receives the files of POST /api/backup/export.
	ExportDir string
	// DatabaseReset enables POST /api/database/reset (off: 404, as the
	// Node backend in production).
	DatabaseReset bool
}

// Load reads and validates the configuration. All errors are reported
// together.
func Load(getenv func(string) string) (*Config, error) {
	var errs []error
	get := func(name, def string) string {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			return v
		}
		return def
	}
	duration := func(name string, def time.Duration) time.Duration {
		v := get(name, "")
		if v == "" {
			return def
		}
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("%s: %q is not a positive duration", name, v))
			return def
		}
		return d
	}

	cfg := &Config{
		ListenAddr:        get(EnvListenAddr, DefaultListenAddr),
		DBPath:            get(EnvDBPath, DefaultDBPath),
		ConfigFile:        get(EnvConfigFile, DefaultConfigFile),
		ExportDir:         get(EnvExportDir, DefaultExportDir),
		ShutdownTimeout:   duration(EnvShutdownTimeout, 10*time.Second),
		ReadHeaderTimeout: duration(EnvReadHeaderTimeout, 10*time.Second),
		IdleTimeout:       duration(EnvIdleTimeout, 120*time.Second),
	}

	if _, port, err := net.SplitHostPort(cfg.ListenAddr); err != nil || port == "" {
		errs = append(errs, fmt.Errorf("%s: %q is not host:port", EnvListenAddr, cfg.ListenAddr))
	}

	cfg.WSPort = DefaultWSPort
	if v := get(EnvWSPort, ""); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p < 1 || p > 65535 {
			errs = append(errs, fmt.Errorf("%s: %q is not a port", EnvWSPort, v))
		} else {
			cfg.WSPort = p
		}
	}

	tz := get(EnvTimezone, DefaultTimezone)
	loc, err := time.LoadLocation(tz)
	if err != nil {
		errs = append(errs, fmt.Errorf("%s: unknown time zone %q", EnvTimezone, tz))
		loc = time.UTC
	}
	cfg.Timezone = loc

	if v := get(EnvLogLevel, "info"); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			errs = append(errs, fmt.Errorf("%s: %q is not debug, info, warn or error", EnvLogLevel, v))
		}
	}

	cfg.MaxRequestBytes = DefaultMaxRequestBytes
	if v := get(EnvMaxRequestBytes, ""); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1<<20 {
			errs = append(errs, fmt.Errorf("%s: %q is not a number of at least 1048576", EnvMaxRequestBytes, v))
		} else {
			cfg.MaxRequestBytes = n
		}
	}

	if v := get(EnvDatabaseReset, ""); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %q is not true or false", EnvDatabaseReset, v))
		}
		cfg.DatabaseReset = b
	}

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return cfg, nil
}
