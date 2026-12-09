// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package logbuf

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRing(t *testing.T) {
	r := NewRing(3)
	if got := r.Last(10); len(got) != 0 {
		t.Errorf("empty ring: %v", got)
	}
	for i := 1; i <= 5; i++ {
		r.Add(fmt.Sprint(i))
	}
	if got := strings.Join(r.Last(10), ","); got != "3,4,5" {
		t.Errorf("Last(10) = %s, want 3,4,5", got)
	}
	if got := strings.Join(r.Last(2), ","); got != "4,5" {
		t.Errorf("Last(2) = %s", got)
	}
	if got := r.Last(0); len(got) != 0 {
		t.Errorf("Last(0) = %v", got)
	}
}

func TestRingConcurrent(t *testing.T) {
	r := NewRing(DefaultLines)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				r.Add("x")
				r.Last(5)
			}
		}()
	}
	wg.Wait()
	if n := len(r.Last(5000)); n != DefaultLines {
		t.Errorf("%d lines, want %d", n, DefaultLines)
	}
}

var lineRE = regexp.MustCompile(`^\[\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{3}\] (INFO |WARN |ERROR) `)

func TestHandler(t *testing.T) {
	var out bytes.Buffer
	ring := NewRing(10)
	loc, _ := time.LoadLocation("Europe/Vienna")
	h := NewHandler(slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}), ring, loc)
	log := slog.New(h).With("component", "api").WithGroup("req")
	log.Info("zone started", "zone", 3, "note", "two words")
	log.Warn("slow")
	log.Error("failed", slog.Group("err", "msg", "x"))
	log.Debug("detail")

	// The debug record is not in the buffer.
	lines := ring.Last(10)
	if len(lines) != 3 {
		t.Fatalf("lines %q", lines)
	}
	for _, l := range lines {
		if !lineRE.MatchString(l) {
			t.Errorf("line %q has not the Node format", l)
		}
	}
	if !strings.HasSuffix(lines[0], `INFO  zone started component=api req.zone=3 req.note="two words"`) {
		t.Errorf("line %q", lines[0])
	}
	if !strings.Contains(lines[1], "] WARN  slow") || !strings.Contains(lines[2], "] ERROR failed") ||
		!strings.Contains(lines[2], "req.err.msg=x") {
		t.Errorf("lines %q", lines)
	}

	// The JSON output for stdout is unchanged.
	dec := json.NewDecoder(&out)
	n := 0
	for dec.More() {
		var rec map[string]any
		if err := dec.Decode(&rec); err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 4 {
		t.Errorf("%d JSON records, want 4", n)
	}
}

func TestHandlerLevel(t *testing.T) {
	ring := NewRing(10)
	h := NewHandler(slog.NewJSONHandler(&bytes.Buffer{}, nil), ring, time.UTC)
	log := slog.New(h)
	log.Debug("hidden")
	log.Info("shown\nsecond line")
	lines := ring.Last(10)
	if len(lines) != 1 || strings.Contains(lines[0], "\n") {
		t.Errorf("lines %q", lines)
	}
	if !h.Enabled(context.Background(), slog.LevelInfo) || h.Enabled(context.Background(), slog.LevelDebug) {
		t.Error("Enabled does not follow the inner handler")
	}
}
