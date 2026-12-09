// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package conformance holds the black-box API conformance suite of the
// irrigation backend (plan section 5.2). The tests run against a running
// instance by URL: first against the Node backend as the reference, later
// unchanged against the Go backend. Wanted differences are marked per test
// as expected deviations (deviations.go), never adapted silently.
//
// Environment:
//
//	IRRIGATION_TEST_URL            base URL of the backend, e.g. http://127.0.0.1:13000
//	IRRIGATION_TEST_WS_URL         WebSocket URL, e.g. ws://127.0.0.1:13001
//	IRRIGATION_TEST_DEVICESIM_URL  control API of the device simulator
//	IRRIGATION_TEST_BACKEND        node (default) or go: selects expected deviations
//	IRRIGATION_TEST_RECORD_DIR     optional: write every response for the OpenAPI check
//
// Without IRRIGATION_TEST_URL every test is skipped, so "go test ./..." stays
// a pure unit test run.
package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// Backends.
const (
	BackendNode = "node"
	BackendGo   = "go"
)

// Env is the test environment, read once from the environment variables.
type Env struct {
	BaseURL      string
	WSURL        string
	DeviceSimURL string
	Backend      string
	Dataset      string // IRRIGATION_TEST_DATASET: test data the backend started with
	RecordDir    string
	HTTP         *http.Client
}

var (
	envOnce sync.Once
	envVal  *Env
)

// loadEnv returns nil when IRRIGATION_TEST_URL is not set.
func loadEnv() *Env {
	envOnce.Do(func() {
		base := strings.TrimRight(os.Getenv("IRRIGATION_TEST_URL"), "/")
		if base == "" {
			return
		}
		backend := os.Getenv("IRRIGATION_TEST_BACKEND")
		if backend == "" {
			backend = BackendNode
		}
		envVal = &Env{
			BaseURL:      base,
			WSURL:        strings.TrimRight(os.Getenv("IRRIGATION_TEST_WS_URL"), "/"),
			DeviceSimURL: strings.TrimRight(os.Getenv("IRRIGATION_TEST_DEVICESIM_URL"), "/"),
			Backend:      backend,
			Dataset:      os.Getenv("IRRIGATION_TEST_DATASET"),
			RecordDir:    os.Getenv("IRRIGATION_TEST_RECORD_DIR"),
			// The Node backend sets no timeout for Loxone calls; 30 s bound
			// every request so a hanging backend fails the test instead of CI.
			HTTP: &http.Client{Timeout: 30 * time.Second},
		}
	})
	return envVal
}

// setup returns the environment or skips the test.
func setup(t *testing.T) *Env {
	t.Helper()
	e := loadEnv()
	if e == nil {
		t.Skip("IRRIGATION_TEST_URL not set: API conformance tests skipped")
	}
	return e
}

// Response is one answer of the backend.
type Response struct {
	Op     string // operation as in openapi.yaml, e.g. "GET /zones/{id}"
	URL    string
	Status int
	Header http.Header
	Body   []byte
	rec    *record
}

// record is one line of the record file read by test/openapi/check.py.
type record struct {
	Test         string          `json:"test"`
	Method       string          `json:"method"`
	Path         string          `json:"path"` // template, relative to /api
	URL          string          `json:"url"`
	Status       int             `json:"status"`
	ContentType  string          `json:"contentType"`
	Body         json.RawMessage `json:"body,omitempty"`
	BodyText     string          `json:"bodyText,omitempty"`
	Deviations   []string        `json:"deviations,omitempty"`
	Undocumented bool            `json:"undocumented,omitempty"`
}

var placeholder = regexp.MustCompile(`\{[^}]+\}`)

// Call sends a request. op is "METHOD /path/{param}" relative to /api, args
// fill the placeholders in order, body (if not nil) is sent as JSON; a
// string or []byte body is sent unchanged.
func (e *Env) Call(t *testing.T, op string, body any, args ...any) *Response {
	t.Helper()
	method, tmpl, ok := strings.Cut(op, " ")
	if !ok {
		t.Fatalf("invalid operation %q", op)
	}
	i := 0
	path := placeholder.ReplaceAllStringFunc(tmpl, func(string) string {
		if i >= len(args) {
			t.Fatalf("operation %q: missing argument %d", op, i+1)
		}
		s := fmt.Sprint(args[i])
		i++
		return s
	})
	// Query strings belong to the URL, not to the operation template.
	if i < len(args) {
		if q, ok := args[i].(string); ok && strings.HasPrefix(q, "?") {
			path += q
		}
	}

	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	case []byte:
		rd = bytes.NewReader(b)
	default:
		data, err := json.Marshal(b)
		if err != nil {
			t.Fatalf("%s: marshal body: %v", op, err)
		}
		rd = bytes.NewReader(data)
	}
	url := e.BaseURL + "/api" + path
	// Not t.Context(): it is cancelled before cleanups run, and cleanups
	// call the API to stop zones and delete test data.
	req, err := http.NewRequestWithContext(context.Background(), method, url, rd)
	if err != nil {
		t.Fatalf("%s: %v", op, err)
	}
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	start := time.Now()
	resp, err := e.HTTP.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s %s: read body: %v", method, path, err)
	}
	t.Logf("%s %s -> %d (%s)", method, path, resp.StatusCode, time.Since(start).Round(time.Millisecond))

	r := &Response{Op: op, URL: url, Status: resp.StatusCode, Header: resp.Header, Body: data}
	e.record(t, r, method, tmpl)
	return r
}

var (
	recMu    sync.Mutex
	recFiles = map[string]*os.File{}
)

func (e *Env) record(t *testing.T, r *Response, method, tmpl string) {
	if e.RecordDir == "" {
		return
	}
	rec := &record{
		Test: t.Name(), Method: method, Path: tmpl, URL: r.URL,
		Status: r.Status, ContentType: r.Header.Get("Content-Type"),
	}
	if json.Valid(r.Body) {
		rec.Body = r.Body
	} else {
		rec.BodyText = string(r.Body)
	}
	r.rec = rec
	// Written at the end of the test, after deviations are marked.
	t.Cleanup(func() {
		line, err := json.Marshal(rec)
		if err != nil {
			t.Errorf("record: %v", err)
			return
		}
		recMu.Lock()
		defer recMu.Unlock()
		name := filepath.Join(e.RecordDir, e.Backend+".jsonl")
		f := recFiles[name]
		if f == nil {
			if err := os.MkdirAll(e.RecordDir, 0o755); err != nil {
				t.Errorf("record: %v", err)
				return
			}
			f, err = os.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
			if err != nil {
				t.Errorf("record: %v", err)
				return
			}
			recFiles[name] = f
		}
		_, _ = f.Write(append(line, '\n'))
	})
}

// Undocumented marks an operation that the Node backend serves but
// openapi.yaml does not describe (yet); the OpenAPI check reports it apart.
func (r *Response) Undocumented() *Response {
	if r.rec != nil {
		r.rec.Undocumented = true
	}
	return r
}

// Expect fails the test unless the status matches one of want.
func (r *Response) Expect(t *testing.T, want ...int) *Response {
	t.Helper()
	for _, w := range want {
		if r.Status == w {
			return r
		}
	}
	t.Fatalf("%s: status %d, want %v; body: %s", r.Op, r.Status, want, truncate(r.Body))
	return r
}

// JSONContent fails unless the response declares JSON.
func (r *Response) JSONContent(t *testing.T) *Response {
	t.Helper()
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("%s: Content-Type %q, want application/json", r.Op, ct)
	}
	return r
}

// Object decodes the body as a JSON object.
func (r *Response) Object(t *testing.T) Obj {
	t.Helper()
	var v any
	r.decode(t, &v)
	o, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%s: body is %s, want object: %s", r.Op, kindOf(v), truncate(r.Body))
	}
	return Obj{op: r.Op, m: o}
}

// Array decodes the body as a bare JSON array of objects.
func (r *Response) Array(t *testing.T) []Obj {
	t.Helper()
	var v any
	r.decode(t, &v)
	a, ok := v.([]any)
	if !ok {
		t.Fatalf("%s: body is %s, want bare array: %s", r.Op, kindOf(v), truncate(r.Body))
	}
	out := make([]Obj, 0, len(a))
	for i, e := range a {
		o, ok := e.(map[string]any)
		if !ok {
			t.Fatalf("%s: element %d is %s, want object", r.Op, i, kindOf(e))
		}
		out = append(out, Obj{op: fmt.Sprintf("%s[%d]", r.Op, i), m: o})
	}
	return out
}

func (r *Response) decode(t *testing.T, v any) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(r.Body))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		t.Fatalf("%s: status %d, body is not JSON: %v: %s", r.Op, r.Status, err, truncate(r.Body))
	}
}

func truncate(b []byte) string {
	const max = 400
	if len(b) > max {
		return string(b[:max]) + "..."
	}
	return string(b)
}
