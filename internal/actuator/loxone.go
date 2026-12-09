// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package actuator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Noschvie/loxberry-smart-irrigation/internal/appconfig"
)

// LoxoneTimeout limits a request to the Miniserver.
const LoxoneTimeout = 5 * time.Second

// Loxone switches virtual inputs of a Loxone Miniserver:
// GET http://<host>/dev/sps/io/<output>/<1|0> with Basic auth. The
// Miniserver acknowledges the command but reports no valve state, so a
// success has NoFeedback.
type Loxone struct {
	// Config returns the current Loxone settings.
	Config  func() appconfig.Loxone
	Client  *http.Client // nil: http.DefaultClient
	Timeout time.Duration
}

var loxoneCode = regexp.MustCompile(`\bCode="(\d+)"`)

// Switch sends the command and fails on a transport error, a timeout, an
// HTTP status other than 2xx or a Code other than 200 in the answer.
func (l *Loxone) Switch(ctx context.Context, z Zone, on bool) (Result, error) {
	cfg := l.Config()
	if cfg.Host == "" || cfg.Username == "" {
		return Result{}, fmt.Errorf("Loxone: %w", ErrNotConfigured)
	}
	if strings.TrimSpace(z.LoxoneOutput) == "" {
		return Result{}, fmt.Errorf("Loxone: %w", ErrNoTarget)
	}
	value := "0"
	if on {
		value = "1"
	}
	u, err := loxoneURL(cfg.Host, "/dev/sps/io/"+z.LoxoneOutput+"/"+value)
	if err != nil {
		return Result{}, fmt.Errorf("Loxone: %w", err)
	}
	timeout := l.Timeout
	if timeout <= 0 {
		timeout = LoxoneTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Result{}, fmt.Errorf("Loxone: %w", err)
	}
	req.SetBasicAuth(cfg.Username, cfg.Password)
	client := l.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return Result{}, fmt.Errorf("Loxone: keine Antwort innerhalb von %s", timeout)
		}
		return Result{}, fmt.Errorf("Loxone: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return Result{}, fmt.Errorf("Loxone: HTTP %d", resp.StatusCode)
	}
	if m := loxoneCode.FindSubmatch(body); m != nil && string(m[1]) != "200" {
		return Result{}, fmt.Errorf("Loxone: Code %s", m[1])
	}
	return Result{Feedback: NoFeedback}, nil
}

// loxoneURL builds the URL of path on the Miniserver. host is host[:port]
// or, as the setup check of the Node backend accepts it, a URL with
// http:// or https://.
func loxoneURL(host, path string) (*url.URL, error) {
	host = strings.TrimSpace(host)
	if strings.HasPrefix(host, "http://") || strings.HasPrefix(host, "https://") {
		u, err := url.Parse(host)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("ungültiger Host %q", host)
		}
		return &url.URL{Scheme: u.Scheme, Host: u.Host, Path: strings.TrimSuffix(u.Path, "/") + path}, nil
	}
	return &url.URL{Scheme: "http", Host: host, Path: path}, nil
}

// Check tests the access to the Miniserver like the setup of the Node
// backend: GET /dev/cfg/api with Basic auth must answer 200. Host,
// username and password must be set. The error text is shown to the user.
func (l *Loxone) Check(ctx context.Context) error {
	cfg := l.Config()
	if cfg.Host == "" || cfg.Username == "" || cfg.Password == "" {
		return ErrNotConfigured
	}
	u, err := loxoneURL(cfg.Host, "/dev/cfg/api")
	if err != nil {
		return err
	}
	timeout := l.Timeout
	if timeout <= 0 {
		timeout = LoxoneTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(cfg.Username, cfg.Password)
	client := l.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return errors.New("Zeitüberschreitung (Miniserver nicht erreichbar)")
		}
		return errors.New("Verbindung fehlgeschlagen (Miniserver nicht erreichbar)")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized:
		return errors.New("Ungültige Zugangsdaten (Benutzername/Passwort falsch)")
	case http.StatusForbidden:
		return errors.New("Zugriff verweigert (Berechtigungen prüfen)")
	default:
		return fmt.Errorf("Miniserver antwortete mit Status %d", resp.StatusCode)
	}
}
