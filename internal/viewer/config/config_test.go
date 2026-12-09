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

func env(values map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		v, ok := values[name]
		return v, ok
	}
}

// minimal is the smallest valid configuration: the OIDC client.
func minimal() map[string]string {
	return map[string]string{
		EnvOIDCIssuerURL:    "https://keycloak.example.org/realms/home",
		EnvOIDCClientSecret: "secret",
		EnvOIDCCallbackURL:  "https://irrigation.example.org/auth/callback",
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(minimal()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != DefaultListenAddr || cfg.BasePath != "" ||
		cfg.BackendURL != DefaultBackendURL || cfg.BackendWSURL != DefaultBackendWSURL {
		t.Errorf("defaults: %+v", cfg)
	}
	if cfg.LogLevel != slog.LevelInfo || cfg.ShutdownTimeout != DefaultShutdownLimit {
		t.Errorf("log level %v, shutdown %v", cfg.LogLevel, cfg.ShutdownTimeout)
	}
	if !cfg.OIDC.CookieSecure || cfg.OIDC.ClientID != DefaultOIDCClientID {
		t.Errorf("oidc: %+v", cfg.OIDC)
	}
	if strings.Contains(cfg.OIDC.String(), "secret") {
		t.Errorf("String shows the client secret: %s", cfg.OIDC)
	}
}

func TestLoadAllValues(t *testing.T) {
	values := minimal()
	values[EnvListenAddr] = ":9000"
	values[EnvBasePath] = "irrigation/"
	values[EnvBackendURL] = "http://backend:3000/"
	values[EnvBackendWSURL] = "ws://backend:3001"
	values[EnvLogLevel] = "debug"
	values[EnvShutdownTimeout] = "30s"
	values[EnvOIDCInternalURL] = "http://keycloak:8080/realms/home/"
	values[EnvOIDCClientID] = "garden"
	values[EnvOIDCCallbackURL] = "https://home.example.org/irrigation/auth/callback"
	values[EnvOIDCCookieSecure] = "false"
	cfg, err := Load(env(values))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != ":9000" || cfg.BasePath != "/irrigation" || cfg.BackendURL != "http://backend:3000" ||
		cfg.LogLevel != slog.LevelDebug || cfg.ShutdownTimeout != 30*time.Second {
		t.Errorf("config: %+v", cfg)
	}
	if cfg.OIDC.InternalURL != "http://keycloak:8080/realms/home" || cfg.OIDC.ClientID != "garden" || cfg.OIDC.CookieSecure {
		t.Errorf("oidc: %+v", cfg.OIDC)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name    string
		change  map[string]string
		wantErr string
	}{
		{"no issuer", map[string]string{EnvOIDCIssuerURL: ""}, EnvOIDCIssuerURL + " is required"},
		{"issuer not http", map[string]string{EnvOIDCIssuerURL: "keycloak/realms/x"}, EnvOIDCIssuerURL + " must be"},
		{"issuer credentials", map[string]string{EnvOIDCIssuerURL: "https://user:secret@keycloak/realms/x"}, "without credentials"},
		{"internal url", map[string]string{EnvOIDCInternalURL: "ftp://x"}, EnvOIDCInternalURL},
		{"internal query", map[string]string{EnvOIDCInternalURL: "http://keycloak/realms/x?token=secret"}, EnvOIDCInternalURL},
		{"no secret", map[string]string{EnvOIDCClientSecret: " "}, EnvOIDCClientSecret + " is required"},
		{"no callback", map[string]string{EnvOIDCCallbackURL: ""}, "must end with /auth/callback"},
		{"callback wrong path", map[string]string{EnvOIDCCallbackURL: "https://x.example/callback"}, "must end with /auth/callback"},
		{"callback with query", map[string]string{EnvOIDCCallbackURL: "https://x.example/auth/callback?a=1"}, "no query"},
		{"callback credentials", map[string]string{EnvOIDCCallbackURL: "https://user:secret@x.example/auth/callback"}, EnvOIDCCallbackURL},
		{"callback without base path", map[string]string{EnvBasePath: "/irrigation"}, "must end with /irrigation/auth/callback"},
		{"base path", map[string]string{EnvBasePath: "/a/../b"}, EnvBasePath},
		{"backend url", map[string]string{EnvBackendURL: "backend:3000"}, EnvBackendURL},
		{"backend credentials", map[string]string{EnvBackendURL: "http://user:pass@backend:3000"}, EnvBackendURL},
		{"backend path", map[string]string{EnvBackendURL: "http://backend:3000/api"}, EnvBackendURL},
		{"backend query", map[string]string{EnvBackendURL: "http://backend:3000?token=secret"}, EnvBackendURL},
		{"backend ws url", map[string]string{EnvBackendWSURL: "http://backend:3001"}, EnvBackendWSURL},
		{"backend ws credentials", map[string]string{EnvBackendWSURL: "ws://user:pass@backend:3001"}, EnvBackendWSURL},
		{"backend ws query", map[string]string{EnvBackendWSURL: "ws://backend:3001/?token=secret"}, EnvBackendWSURL},
		{"log level", map[string]string{EnvLogLevel: "loud"}, EnvLogLevel},
		{"shutdown", map[string]string{EnvShutdownTimeout: "1h"}, EnvShutdownTimeout},
		{"cookie secure", map[string]string{EnvOIDCCookieSecure: "maybe"}, EnvOIDCCookieSecure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values := minimal()
			for k, v := range tt.change {
				values[k] = v
			}
			_, err := Load(env(values))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error %v, want %q", err, tt.wantErr)
			}
		})
	}
}

// An empty environment names every missing OIDC variable at once.
func TestLoadReportsAllErrors(t *testing.T) {
	_, err := Load(env(nil))
	if err == nil {
		t.Fatal("no error")
	}
	for _, name := range []string{EnvOIDCIssuerURL, EnvOIDCClientSecret, EnvOIDCCallbackURL} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not name %s: %v", name, err)
		}
	}
}

func TestNormalizeBasePath(t *testing.T) {
	for in, want := range map[string]string{"": "", "/": "", "irrigation": "/irrigation", "/a/b/": "/a/b", " /x~1 ": "/x~1"} {
		got, err := NormalizeBasePath(in)
		if err != nil || got != want {
			t.Errorf("NormalizeBasePath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"/a//b", "/..", "/a b", "/a?b", "/ä"} {
		if _, err := NormalizeBasePath(in); err == nil {
			t.Errorf("NormalizeBasePath(%q) accepted", in)
		}
	}
}
