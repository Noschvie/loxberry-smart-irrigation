// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package config reads the operating parameters of the viewer (cmd/viewer)
// from environment variables IRRIGATION_*. It follows the configuration of
// the Phylax Syslog Viewer (viewer/internal/config) with two differences
// required by docs/WEB-GUI-SPEZIFIKATION.md, section 11.9: every variable
// carries the project prefix IRRIGATION_, and sign-in with Keycloak is
// mandatory, so the viewer does not start without an OIDC issuer.
//
// Load reports all problems at once, so a misconfigured container names
// every wrong variable in its first log line.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Environment variables of the viewer.
const (
	EnvListenAddr        = "IRRIGATION_VIEWER_LISTEN_ADDR"
	EnvBasePath          = "IRRIGATION_BASE_PATH"
	EnvBackendURL        = "IRRIGATION_BACKEND_URL"
	EnvBackendWSURL      = "IRRIGATION_BACKEND_WS_URL"
	EnvLogLevel          = "IRRIGATION_LOG_LEVEL"
	EnvShutdownTimeout   = "IRRIGATION_SHUTDOWN_TIMEOUT"
	EnvOIDCIssuerURL     = "IRRIGATION_OIDC_ISSUER_URL"
	EnvOIDCInternalURL   = "IRRIGATION_OIDC_INTERNAL_URL"
	EnvOIDCClientID      = "IRRIGATION_OIDC_CLIENT_ID"
	EnvOIDCClientSecret  = "IRRIGATION_OIDC_CLIENT_SECRET"
	EnvOIDCCallbackURL   = "IRRIGATION_OIDC_CALLBACK_URL"
	EnvOIDCCookieSecure  = "IRRIGATION_OIDC_COOKIE_SECURE"
	DefaultListenAddr    = ":8080"
	DefaultBackendURL    = "http://smart-irrigation:3000"
	DefaultBackendWSURL  = "ws://smart-irrigation:3001"
	DefaultOIDCClientID  = "smart-irrigation"
	DefaultShutdownLimit = 10 * time.Second
)

// Config is the validated configuration of the viewer.
type Config struct {
	// ListenAddr is the HTTP listen address inside the container.
	ListenAddr string
	// BasePath is the path prefix under which a reverse proxy publishes the
	// viewer, e.g. "/irrigation"; "" means the root. It starts with a slash
	// and never ends with one.
	BasePath string
	// BackendURL is the REST base URL of the Go backend as the container
	// reaches it, without trailing slash.
	BackendURL string
	// BackendWSURL is the WebSocket URL of the backend (its separate port).
	BackendWSURL string
	// LogLevel of the JSON log on stdout.
	LogLevel slog.Level
	// ShutdownTimeout limits the graceful shutdown.
	ShutdownTimeout time.Duration
	// OIDC is the Keycloak sign-in; always configured.
	OIDC OIDCConfig
}

// OIDCConfig configures the sign-in with Keycloak (authorization code flow
// with a confidential client); server-side sessions are managed by auth.
type OIDCConfig struct {
	// IssuerURL is the realm URL as the browser sees it.
	IssuerURL string
	// InternalURL optionally reaches the same realm from the container.
	InternalURL string
	// ClientID is the confidential client; its client roles
	// irrigation-users and irrigation-admins grant access.
	ClientID     string
	ClientSecret string
	// CallbackURL is the redirect URI registered in Keycloak; it ends with
	// BasePath + "/auth/callback".
	CallbackURL string
	// CookieSecure marks the session cookie Secure (HTTPS only).
	CookieSecure bool
}

// String hides the client secret, so the configuration can be logged.
func (c OIDCConfig) String() string {
	return fmt.Sprintf("issuer=%s client=%s callback=%s", c.IssuerURL, c.ClientID, c.CallbackURL)
}

// Load reads and validates the configuration; lookup is os.LookupEnv in
// production. The returned error lists every invalid variable.
func Load(lookup func(string) (string, bool)) (Config, error) {
	get := func(name, fallback string) string {
		if value, ok := lookup(name); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
		return fallback
	}
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	cfg := Config{
		ListenAddr:   get(EnvListenAddr, DefaultListenAddr),
		BackendURL:   strings.TrimRight(get(EnvBackendURL, DefaultBackendURL), "/"),
		BackendWSURL: get(EnvBackendWSURL, DefaultBackendWSURL),
	}

	basePath, err := NormalizeBasePath(get(EnvBasePath, ""))
	if err != nil {
		errs = append(errs, err)
	}
	cfg.BasePath = basePath

	if !validBackendURL(cfg.BackendURL) {
		fail("%s must be an http(s) base URL without credentials, path, query or fragment", EnvBackendURL)
	}
	if !validBackendWSURL(cfg.BackendWSURL) {
		fail("%s must be a ws(s) URL without credentials, query or fragment", EnvBackendWSURL)
	}

	level := get(EnvLogLevel, "info")
	if err := cfg.LogLevel.UnmarshalText([]byte(level)); err != nil {
		fail("%s must be debug, info, warn or error, got %q", EnvLogLevel, level)
	}

	timeout := get(EnvShutdownTimeout, DefaultShutdownLimit.String())
	if d, err := time.ParseDuration(timeout); err != nil || d < time.Second || d > 5*time.Minute {
		fail("%s must be a duration between 1s and 5m, got %q", EnvShutdownTimeout, timeout)
	} else {
		cfg.ShutdownTimeout = d
	}

	cfg.OIDC = loadOIDC(get, basePath, fail)

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return cfg, nil
}

func loadOIDC(get func(name, fallback string) string, basePath string, fail func(string, ...any)) OIDCConfig {
	cfg := OIDCConfig{
		IssuerURL:    strings.TrimRight(get(EnvOIDCIssuerURL, ""), "/"),
		InternalURL:  strings.TrimRight(get(EnvOIDCInternalURL, ""), "/"),
		ClientID:     get(EnvOIDCClientID, DefaultOIDCClientID),
		ClientSecret: get(EnvOIDCClientSecret, ""),
		CallbackURL:  get(EnvOIDCCallbackURL, ""),
		CookieSecure: true,
	}
	secure := get(EnvOIDCCookieSecure, "true")
	if parsed, err := strconv.ParseBool(secure); err != nil {
		fail("%s must be true or false, got %q", EnvOIDCCookieSecure, secure)
	} else {
		cfg.CookieSecure = parsed
	}

	// Unlike the syslog viewer there is no operation without sign-in
	// (specification 11.9): a missing issuer stops the start.
	if cfg.IssuerURL == "" {
		fail("%s is required: the viewer runs only with Keycloak sign-in", EnvOIDCIssuerURL)
	} else if !validOIDCURL(cfg.IssuerURL) {
		fail("%s must be an absolute http(s) realm URL without credentials, query or fragment", EnvOIDCIssuerURL)
	}
	if cfg.InternalURL != "" && !validOIDCURL(cfg.InternalURL) {
		fail("%s must be an absolute http(s) realm URL without credentials, query or fragment", EnvOIDCInternalURL)
	}
	if cfg.ClientSecret == "" {
		fail("%s is required (confidential client)", EnvOIDCClientSecret)
	}

	// The callback must reach the viewer below its base path; a mismatch
	// would only show up as a failed sign-in, so the viewer refuses to start
	// and names the expected end.
	suffix := basePath + "/auth/callback"
	callback, err := url.Parse(cfg.CallbackURL)
	switch {
	case cfg.CallbackURL == "":
		fail("%s is required and must end with %s", EnvOIDCCallbackURL, suffix)
	case err != nil || !validURL(cfg.CallbackURL, "http", "https") || callback.User != nil:
		fail("%s must be an absolute http(s) URL ending with %s, without credentials", EnvOIDCCallbackURL, suffix)
	case callback.RawQuery != "" || callback.Fragment != "" || !strings.HasSuffix(callback.Path, suffix):
		fail("%s must end with %s (%s=%q) and have no query or fragment",
			EnvOIDCCallbackURL, suffix, EnvBasePath, basePath)
	}
	return cfg
}

// validURL reports whether value is an absolute URL with one of the schemes
// and a host.
func validURL(value string, schemes ...string) bool {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" {
		return false
	}
	for _, scheme := range schemes {
		if u.Scheme == scheme {
			return true
		}
	}
	return false
}

func validBackendURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && validURL(value, "http", "https") && u.User == nil &&
		!u.ForceQuery && u.RawQuery == "" && u.Fragment == "" &&
		!strings.ContainsAny(value, "?#") && (u.Path == "" || u.Path == "/")
}

// validBackendWSURL accepts the backend's WebSocket URL; a path is allowed
// because the viewer dials it as given.
func validBackendWSURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && validURL(value, "ws", "wss") && u.User == nil &&
		!u.ForceQuery && u.RawQuery == "" && u.Fragment == "" && !strings.ContainsAny(value, "?#")
}

func validOIDCURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && validURL(value, "http", "https") && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

// NormalizeBasePath checks IRRIGATION_BASE_PATH and returns it with a
// leading slash and without a trailing slash; "" and "/" mean the root and
// return "". Only plain path segments are allowed (letters, digits, "-",
// "_", ".", "~"), so the value can be used in URLs, cookie paths and route
// patterns as is. Taken from the Phylax Syslog Viewer.
func NormalizeBasePath(value string) (string, error) {
	trimmed := strings.Trim(strings.TrimSpace(value), "/")
	if trimmed == "" {
		return "", nil
	}
	for segment := range strings.SplitSeq(trimmed, "/") {
		if segment == "" || segment == "." || segment == ".." || strings.TrimLeft(segment,
			"abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.~") != "" {
			return "", fmt.Errorf("%s must be a path like /irrigation (letters, digits, - _ . ~ and single slashes), got %q",
				EnvBasePath, value)
		}
	}
	return "/" + trimmed, nil
}

// FromEnvironment loads the configuration from the process environment.
func FromEnvironment() (Config, error) {
	return Load(os.LookupEnv)
}
