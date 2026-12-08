// SPDX-License-Identifier: MIT

package actuator

import (
	"context"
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
	u := &url.URL{Scheme: "http", Host: cfg.Host, Path: "/dev/sps/io/" + z.LoxoneOutput + "/" + value}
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
