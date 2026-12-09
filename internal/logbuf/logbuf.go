// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package logbuf keeps the newest log lines in memory for GET /api/logs
// (plan 3.1, E-12). The backend logs JSON to stdout for the
// phylax-syslog-service; a second handler formats every record in the text
// format of the Node backend ("[2026-12-08 10:15:00.123] INFO  message") and
// keeps the last lines in a ring buffer.
package logbuf

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
)

// DefaultLines is the size of the ring buffer and the maximum of
// GET /api/logs?lines=.
const DefaultLines = 2000

// Ring is a fixed-size buffer of log lines, safe for concurrent use.
type Ring struct {
	mu    sync.Mutex
	lines []string
	next  int
	full  bool
}

// NewRing returns a buffer for n lines.
func NewRing(n int) *Ring {
	return &Ring{lines: make([]string, n)}
}

// Add appends a line and drops the oldest when full.
func (r *Ring) Add(line string) {
	r.mu.Lock()
	r.lines[r.next] = line
	r.next = (r.next + 1) % len(r.lines)
	if r.next == 0 {
		r.full = true
	}
	r.mu.Unlock()
}

// Last returns up to n of the newest lines, oldest first.
func (r *Ring) Last(n int) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var all []string
	if r.full {
		all = append(slices.Clone(r.lines[r.next:]), r.lines[:r.next]...)
	} else {
		all = slices.Clone(r.lines[:r.next])
	}
	if n < 0 {
		n = 0
	}
	if n < len(all) {
		all = all[len(all)-n:]
	}
	return all
}

// Handler passes every record to next and adds it to the ring buffer.
type Handler struct {
	next  slog.Handler
	ring  *Ring
	loc   *time.Location
	attrs string // preformatted attributes of WithAttrs
	group string // group prefix of WithGroup, "a.b."
}

// NewHandler returns a handler that writes to next and to ring; timestamps
// of the text lines are in loc.
func NewHandler(next slog.Handler, ring *Ring, loc *time.Location) *Handler {
	return &Handler{next: next, ring: ring, loc: loc}
}

// Enabled reports whether next handles the level.
func (h *Handler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.next.Enabled(ctx, l)
}

// Handle passes the record on and adds it to the ring buffer. Debug records
// go to stdout only: the lines of GET /api/logs carry the markers INFO, WARN
// and ERROR that the GUI classifies by, like those of the Node backend.
func (h *Handler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level < slog.LevelInfo {
		return h.next.Handle(ctx, r)
	}
	var b strings.Builder
	t := r.Time
	if t.IsZero() {
		t = time.Now()
	}
	fmt.Fprintf(&b, "[%s] %-5s %s", t.In(h.loc).Format("2006-01-02 15:04:05.000"), levelName(r.Level), r.Message)
	b.WriteString(h.attrs)
	r.Attrs(func(a slog.Attr) bool {
		writeAttr(&b, h.group, a)
		return true
	})
	// One record is one line, as the GUI shows it.
	h.ring.Add(strings.ReplaceAll(b.String(), "\n", " "))
	return h.next.Handle(ctx, r)
}

// WithAttrs returns a handler with the attributes added to every line.
func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := *h
	var b strings.Builder
	b.WriteString(h.attrs)
	for _, a := range attrs {
		writeAttr(&b, h.group, a)
	}
	c.attrs = b.String()
	c.next = h.next.WithAttrs(attrs)
	return &c
}

// WithGroup returns a handler that prefixes later attributes with name.
func (h *Handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	c := *h
	c.group = h.group + name + "."
	c.next = h.next.WithGroup(name)
	return &c
}

// levelName returns the markers the GUI classifies lines by: INFO, WARN,
// ERROR.
func levelName(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "ERROR"
	case l >= slog.LevelWarn:
		return "WARN"
	default:
		return "INFO"
	}
}

func writeAttr(b *strings.Builder, prefix string, a slog.Attr) {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return
	}
	if a.Value.Kind() == slog.KindGroup {
		p := prefix
		if a.Key != "" {
			p += a.Key + "."
		}
		for _, g := range a.Value.Group() {
			writeAttr(b, p, g)
		}
		return
	}
	v := a.Value.String()
	if v == "" || strings.ContainsAny(v, " \t\"=") {
		v = fmt.Sprintf("%q", v)
	}
	fmt.Fprintf(b, " %s%s=%s", prefix, a.Key, v)
}
