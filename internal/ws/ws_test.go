// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package ws

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func dial(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http")+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func waitClients(t *testing.T, h *Hub, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for h.Clients() != n {
		if time.Now().After(deadline) {
			t.Fatalf("%d clients, want %d", h.Clients(), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func read(t *testing.T, c *websocket.Conn) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	typ, b, err := c.Read(ctx)
	if err != nil || typ != websocket.MessageText {
		t.Fatalf("read: %v %v", typ, err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestBroadcast(t *testing.T) {
	h := NewHub(nil)
	srv := httptest.NewServer(h)
	defer srv.Close()
	a, b := dial(t, srv.URL), dial(t, srv.URL)
	waitClients(t, h, 2)

	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	h.Broadcast(MoistureUpdate(1, "Beet", 42, at))
	for _, c := range []*websocket.Conn{a, b} {
		m := read(t, c)
		d, _ := m["data"].(map[string]any)
		if m["type"] != "moisture_update" || d["zone_id"] != 1.0 || d["moisture"] != 42.0 ||
			d["zone_name"] != "Beet" || d["timestamp"] != "2026-12-07T12:00:00.000Z" {
			t.Errorf("message %v", m)
		}
	}
	h.Broadcast(MQTTStatus(true))
	if m := read(t, a); m["type"] != "mqtt_status" || m["connected"] != true {
		t.Errorf("mqtt_status %v", m)
	}

	_ = a.Close(websocket.StatusNormalClosure, "")
	waitClients(t, h, 1)
	h.Close()
	if h.Clients() != 0 {
		t.Error("clients after Close")
	}
}

func TestSlowClientDropped(t *testing.T) {
	old := writeTimeout
	writeTimeout = 200 * time.Millisecond
	defer func() { writeTimeout = old }()
	h := NewHub(nil)
	srv := httptest.NewServer(h)
	defer srv.Close()
	dial(t, srv.URL) // never reads
	waitClients(t, h, 1)
	big := strings.Repeat("x", 1<<16)
	for range queue * 64 {
		h.Broadcast(map[string]string{"pad": big})
		if h.Clients() == 0 {
			break
		}
	}
	waitClients(t, h, 0)
	h.Close()
}
