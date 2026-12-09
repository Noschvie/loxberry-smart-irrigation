// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// wsEvent is one broadcast of the backend (GUI specification 8.1).
type wsEvent struct {
	Type string         `json:"type"`
	Data map[string]any `json:"data"`
}

// openWS connects to the WebSocket server and returns a channel of events.
func (e *Env) openWS(t *testing.T) <-chan wsEvent {
	t.Helper()
	if e.WSURL == "" {
		t.Skip("IRRIGATION_TEST_WS_URL not set")
	}
	ctx, cancel := context.WithCancel(context.Background())
	dctx, dcancel := context.WithTimeout(ctx, 5*time.Second)
	defer dcancel()
	c, _, err := websocket.Dial(dctx, e.WSURL+"/", nil)
	if err != nil {
		cancel()
		t.Fatalf("WebSocket %s: %v", e.WSURL, err)
	}
	t.Cleanup(func() {
		cancel()
		_ = c.CloseNow()
	})
	ch := make(chan wsEvent, 64)
	go func() {
		defer close(ch)
		for {
			typ, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			if typ != websocket.MessageText {
				continue
			}
			var ev wsEvent
			if json.Unmarshal(data, &ev) == nil {
				select {
				case ch <- ev:
				default: // a slow test must not block the reader
				}
			}
		}
	}()
	return ch
}

// waitEvent returns the first event that matches, or fails after timeout.
func waitEvent(t *testing.T, ch <-chan wsEvent, timeout time.Duration, what string, match func(wsEvent) bool) wsEvent {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("WebSocket closed while waiting for %s", what)
			}
			if match(ev) {
				return ev
			}
		case <-deadline:
			t.Fatalf("no WebSocket event %s within %s", what, timeout)
		}
	}
}

func TestWebSocketZoneUpdate(t *testing.T) {
	e := setup(t)
	e.Sim(t).Reset(t)
	e.stopAllAtEnd(t)
	id, _ := e.loxoneZone(t)
	ch := e.openWS(t)

	e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, id).Expect(t, 200)
	ev := waitEvent(t, ch, 5*time.Second, "zone_update (start)", func(ev wsEvent) bool {
		return ev.Type == "zone_update" && jsonEqual(ev.Data["zone_id"], id) && ev.Data["is_active"] == true
	})
	if ev.Data["control_method"] != MethodLoxone {
		t.Errorf("zone_update: control_method %v, want loxone", ev.Data["control_method"])
	}

	e.Call(t, "POST /zones/{id}/stop", nil, id).Expect(t, 200)
	waitEvent(t, ch, 5*time.Second, "zone_update (stop)", func(ev wsEvent) bool {
		return ev.Type == "zone_update" && jsonEqual(ev.Data["zone_id"], id) && ev.Data["is_active"] == false
	})
}

func TestWebSocketMoistureUpdate(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	id, _ := e.loxoneZone(t)
	ch := e.openWS(t)

	sim.Publish(t, "irrigation/moisture/zone/"+jsonString(id), "44", false)
	ev := waitEvent(t, ch, 5*time.Second, "moisture_update", func(ev wsEvent) bool {
		return ev.Type == "moisture_update" && jsonEqual(ev.Data["zone_id"], id)
	})
	if !jsonEqual(ev.Data["moisture"], 44) {
		t.Errorf("moisture_update: moisture %v, want 44", ev.Data["moisture"])
	}
	for _, f := range []string{"zone_name", "timestamp"} {
		if _, ok := ev.Data[f].(string); !ok {
			t.Errorf("moisture_update: field %q is %v, want string", f, ev.Data[f])
		}
	}
}
