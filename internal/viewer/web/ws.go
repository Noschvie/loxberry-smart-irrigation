// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/Noschvie/smart-irrigation-service/internal/viewer/auth"
)

const (
	// wsDialTimeout bounds the connection to the backend WebSocket.
	wsDialTimeout = 10 * time.Second
	// wsWriteTimeout bounds one write or ping to the browser.
	wsWriteTimeout = 10 * time.Second
	// wsClientReadLimit is the largest message accepted from the browser.
	// The backend defines no client messages, so they are discarded.
	wsClientReadLimit = 4096
	// wsBackendReadLimit is the largest backend event that is relayed.
	wsBackendReadLimit = 64 << 10
)

// wsCheckInterval is how often an open connection checks its session again
// and pings the browser (O-25). Tests shorten it.
var wsCheckInterval = 15 * time.Second

// websocketProxy relays the backend's WebSocket events to the browser under
// the viewer's origin (11.8, plan step 4). The connection is only opened for
// a signed-in user with a GUI role and a same-origin Origin header, and it
// is closed when the session ends: at once on sign-out or when a session
// watcher reports the end, otherwise at the next periodic check (expiry,
// failed token refresh, lost role).
func (h *handler) websocketProxy(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !sameOrigin(r) {
		writeAPIError(w, r, http.StatusForbidden, "api.error.origin", h.Logger)
		return
	}
	if !h.wsIdentify(w, r) {
		return
	}
	if h.BackendWSURL == "" {
		writeAPIError(w, r, http.StatusServiceUnavailable, "api.error.backend", h.Logger)
		return
	}
	var done <-chan struct{}
	if watcher, ok := h.Auth.(auth.SessionWatcher); ok {
		done = watcher.SessionDone(r)
	}

	dialCtx, cancelDial := context.WithTimeout(r.Context(), wsDialTimeout)
	backend, _, err := websocket.Dial(dialCtx, h.BackendWSURL, nil)
	cancelDial()
	if err != nil {
		h.Logger.Error("backend WebSocket unavailable", "error", err)
		writeAPIError(w, r, http.StatusBadGateway, "api.error.backend", h.Logger)
		return
	}
	defer backend.CloseNow()
	backend.SetReadLimit(wsBackendReadLimit)

	client, err := websocket.Accept(w, r, nil)
	if err != nil {
		h.Logger.Warn("WebSocket upgrade failed", "error", err)
		_ = backend.Close(websocket.StatusNormalClosure, "")
		return
	}
	defer client.CloseNow()
	client.SetReadLimit(wsClientReadLimit)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Browser messages are not part of the contract (8.1); read them only
	// to process control frames and to notice a closed connection.
	clientGone := make(chan struct{})
	go func() {
		defer close(clientGone)
		for {
			if _, _, err := client.Read(ctx); err != nil {
				return
			}
		}
	}()

	backendGone := make(chan struct{})
	go func() {
		defer close(backendGone)
		for {
			typ, message, err := backend.Read(ctx)
			if err != nil {
				return
			}
			writeCtx, cancelWrite := context.WithTimeout(ctx, wsWriteTimeout)
			err = client.Write(writeCtx, typ, message)
			cancelWrite()
			if err != nil {
				return
			}
		}
	}()

	ticker := time.NewTicker(wsCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-clientGone:
			_ = backend.Close(websocket.StatusNormalClosure, "")
			return
		case <-backendGone:
			_ = client.Close(websocket.StatusTryAgainLater, "backend unavailable")
			return
		case <-done:
			closeEndedSession(client, backend)
			return
		case <-ticker.C:
			if id, err := h.Auth.Identify(r); err != nil || id == nil || !id.HasAccess() {
				closeEndedSession(client, backend)
				return
			}
			pingCtx, cancelPing := context.WithTimeout(ctx, wsWriteTimeout)
			err := client.Ping(pingCtx)
			cancelPing()
			if err != nil {
				_ = backend.Close(websocket.StatusNormalClosure, "")
				return
			}
		}
	}
}

// closeEndedSession closes both sides when the session has ended. 1008
// (policy violation) tells the browser to load a page, which leads to the
// sign-in, instead of reconnecting blindly.
func closeEndedSession(client, backend *websocket.Conn) {
	_ = client.Close(websocket.StatusPolicyViolation, "session ended")
	_ = backend.Close(websocket.StatusNormalClosure, "")
}

// wsIdentify checks sign-in and role for the WebSocket handshake and answers
// with a JSON error like the REST routes. It reports whether to continue.
func (h *handler) wsIdentify(w http.ResponseWriter, r *http.Request) bool {
	id, err := h.Auth.Identify(r)
	switch {
	case errors.Is(err, auth.ErrNotSignedIn):
		writeAPIError(w, r, http.StatusUnauthorized, "api.error.signedout", h.Logger)
	case errors.Is(err, auth.ErrSignInUnavailable):
		writeAPIError(w, r, http.StatusServiceUnavailable, "api.error.signin", h.Logger)
	case err != nil:
		h.Logger.Error("identifying user for WebSocket failed", "error", err)
		writeAPIError(w, r, http.StatusServiceUnavailable, "api.error.signin", h.Logger)
	case id == nil || !id.HasAccess():
		writeAPIError(w, r, http.StatusForbidden, "api.error.norole", h.Logger)
	default:
		return true
	}
	return false
}

// sameOrigin requires the Origin header that browsers send with every
// WebSocket handshake and compares its host with the request's host, which
// the reverse proxy passes through (11.9). Without the header the request
// is refused, so other sites cannot use the session cookie.
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}
