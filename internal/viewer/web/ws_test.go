// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Noschvie/smart-irrigation-service/internal/viewer/auth"
)

const zoneEvent = `{"type":"zone_update","data":{"zone_id":1,"is_active":true}}`

// wsBackend imitates the backend WebSocket: it sends one event to every
// client and keeps the connection open until the client or the test ends.
type wsBackend struct {
	*httptest.Server
	connections atomic.Int32
	closed      chan struct{}
}

func newWSBackend(t *testing.T) *wsBackend {
	t.Helper()
	b := &wsBackend{closed: make(chan struct{}, 8)}
	b.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.connections.Add(1)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("backend accept: %v", err)
			return
		}
		defer conn.CloseNow()
		if err := conn.Write(r.Context(), websocket.MessageText, []byte(zoneEvent)); err != nil {
			return
		}
		for {
			if _, _, err := conn.Read(r.Context()); err != nil {
				b.closed <- struct{}{}
				return
			}
		}
	}))
	t.Cleanup(b.Close)
	return b
}

func (b *wsBackend) wsURL() string { return "ws" + strings.TrimPrefix(b.URL, "http") }

// session is an authenticator whose identity can change and whose end can
// be signalled, like OIDCManager.
type session struct {
	mu   sync.Mutex
	id   *auth.Identity
	err  error
	done chan struct{}
}

func (s *session) Identify(*http.Request) (*auth.Identity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.id, s.err
}

func (s *session) SessionDone(*http.Request) <-chan struct{} { return s.done }

func (s *session) end() {
	s.mu.Lock()
	s.id, s.err = nil, auth.ErrNotSignedIn
	s.mu.Unlock()
}

func dialViewer(t *testing.T, viewer *httptest.Server, path string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	header := http.Header{"Origin": []string{viewer.URL}}
	conn, response, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(viewer.URL, "http")+path,
		&websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		status := 0
		if response != nil {
			status = response.StatusCode
		}
		t.Fatalf("dial viewer: %v (status %d)", err, status)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

func readEvent(t *testing.T, conn *websocket.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, message, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read event: %v", err)
	}
	return string(message)
}

func expectClose(t *testing.T, conn *websocket.Conn, want websocket.StatusCode) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := conn.Read(ctx)
	if status := websocket.CloseStatus(err); status != want {
		t.Fatalf("close status %d (%v), want %d", status, err, want)
	}
}

func TestWebSocketRelaysBackendEvents(t *testing.T) {
	for _, base := range basePaths {
		t.Run("base "+base, func(t *testing.T) {
			backend := newWSBackend(t)
			viewer := httptest.NewServer(NewHandler(Dependencies{
				Auth: fixed{user}, BasePath: base, BackendWSURL: backend.wsURL(),
			}))
			defer viewer.Close()

			conn := dialViewer(t, viewer, base+"/ws")
			if event := readEvent(t, conn); event != zoneEvent {
				t.Fatalf("event %q, want %q", event, zoneEvent)
			}
			// Browser messages are discarded, not relayed or fatal.
			if err := conn.Write(context.Background(), websocket.MessageText, []byte(`{"type":"x"}`)); err != nil {
				t.Fatal(err)
			}
			if err := conn.Close(websocket.StatusNormalClosure, ""); err != nil {
				t.Fatal(err)
			}
			select {
			case <-backend.closed:
			case <-time.After(5 * time.Second):
				t.Fatal("backend connection stayed open after the browser left")
			}
		})
	}
}

func TestWebSocketHandshakeIsProtected(t *testing.T) {
	backend := newWSBackend(t)
	tests := []struct {
		name   string
		auth   auth.Authenticator
		origin string
		want   int
	}{
		{"anonymous", anonymous{}, "http://example.com", http.StatusUnauthorized},
		{"sign-in unavailable", auth.Pending{}, "http://example.com", http.StatusServiceUnavailable},
		{"no role", fixed{norol}, "http://example.com", http.StatusForbidden},
		{"missing origin", fixed{admin}, "", http.StatusForbidden},
		{"foreign origin", fixed{admin}, "https://evil.example", http.StatusForbidden},
		{"origin with other port", fixed{admin}, "http://example.com:8080", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewHandler(Dependencies{Auth: tt.auth, SignIn: signInStub{}, BackendWSURL: backend.wsURL()})
			request := httptest.NewRequest(http.MethodGet, "http://example.com/ws", nil)
			request.Header.Set("Connection", "Upgrade")
			request.Header.Set("Upgrade", "websocket")
			request.Header.Set("Sec-WebSocket-Version", "13")
			request.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
			if tt.origin != "" {
				request.Header.Set("Origin", tt.origin)
			}
			response := httptest.NewRecorder()
			h.ServeHTTP(response, request)
			if response.Code != tt.want {
				t.Fatalf("status %d, want %d: %s", response.Code, tt.want, response.Body.String())
			}
			if response.Header().Get("Location") != "" {
				t.Fatal("WebSocket handshake must not redirect to the sign-in")
			}
		})
	}
	if n := backend.connections.Load(); n != 0 {
		t.Fatalf("backend received %d connections from rejected handshakes", n)
	}
}

func TestWebSocketBackendUnavailable(t *testing.T) {
	backend := newWSBackend(t)
	url := backend.wsURL()
	backend.Close()
	h := NewHandler(Dependencies{Auth: fixed{user}, BackendWSURL: url})
	request := httptest.NewRequest(http.MethodGet, "http://example.com/ws", nil)
	request.Header.Set("Origin", "http://example.com")
	request.Header.Set("Accept-Language", "en")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	if response.Code != http.StatusBadGateway ||
		!strings.Contains(response.Body.String(), "backend is not reachable") {
		t.Fatalf("unavailable backend: %d %s", response.Code, response.Body.String())
	}
}

func TestWebSocketClosesWhenSessionEnds(t *testing.T) {
	backend := newWSBackend(t)
	s := &session{id: user, done: make(chan struct{})}
	viewer := httptest.NewServer(NewHandler(Dependencies{Auth: s, BackendWSURL: backend.wsURL()}))
	defer viewer.Close()

	conn := dialViewer(t, viewer, "/ws")
	readEvent(t, conn)
	s.end()
	close(s.done)
	expectClose(t, conn, websocket.StatusPolicyViolation)
	select {
	case <-backend.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("backend connection stayed open after the session ended")
	}
}

func TestWebSocketRechecksSession(t *testing.T) {
	previous := wsCheckInterval
	wsCheckInterval = 20 * time.Millisecond
	t.Cleanup(func() { wsCheckInterval = previous })

	for name, change := range map[string]func(*session){
		"expired":   (*session).end,
		"role lost": func(s *session) { s.mu.Lock(); s.id = norol; s.mu.Unlock() },
		"error": func(s *session) {
			s.mu.Lock()
			s.id, s.err = nil, errors.New("keycloak down")
			s.mu.Unlock()
		},
	} {
		t.Run(name, func(t *testing.T) {
			backend := newWSBackend(t)
			// No session watcher: only the periodic check notices the end.
			s := &session{id: admin}
			viewer := httptest.NewServer(NewHandler(Dependencies{
				Auth: struct{ auth.Authenticator }{s}, BackendWSURL: backend.wsURL(),
			}))
			defer viewer.Close()

			conn := dialViewer(t, viewer, "/ws")
			readEvent(t, conn)
			time.Sleep(3 * wsCheckInterval)
			change(s)
			expectClose(t, conn, websocket.StatusPolicyViolation)
		})
	}
}

func TestWebSocketClosesWhenBackendLeaves(t *testing.T) {
	var backendConn atomic.Pointer[websocket.Conn]
	ready := make(chan struct{})
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		backendConn.Store(conn)
		close(ready)
		_, _, _ = conn.Read(r.Context())
	}))
	defer backend.Close()
	viewer := httptest.NewServer(NewHandler(Dependencies{
		Auth: fixed{user}, BackendWSURL: "ws" + strings.TrimPrefix(backend.URL, "http"),
	}))
	defer viewer.Close()

	conn := dialViewer(t, viewer, "/ws")
	<-ready
	_ = backendConn.Load().Close(websocket.StatusGoingAway, "restart")
	expectClose(t, conn, websocket.StatusTryAgainLater)
}
