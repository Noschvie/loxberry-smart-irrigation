// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Add(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func (c *testClock) Set(now time.Time) {
	c.mu.Lock()
	c.now = now
	c.mu.Unlock()
}

type keycloakMock struct {
	issuer      string
	clientID    string
	key         *rsa.PrivateKey
	mu          sync.Mutex
	nonce       string
	challenge   string
	refreshes   int
	refreshFail bool
}

func newKeycloakMock(t *testing.T, clientID string) (*httptest.Server, *keycloakMock) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	mock := &keycloakMock{clientID: clientID, key: key}
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	mock.issuer = server.URL + "/realms/test"

	discoveryHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]string{
			"issuer":                 mock.issuer,
			"authorization_endpoint": server.URL + "/authorize",
			"token_endpoint":         mock.issuer + "/token",
			"jwks_uri":               mock.issuer + "/keys",
			"end_session_endpoint":   server.URL + "/logout",
		})
	})
	mux.Handle("GET /realms/test/.well-known/openid-configuration", discoveryHandler)
	mux.Handle("GET /internal/realms/test/.well-known/openid-configuration", discoveryHandler)
	keysHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "use": "sig", "kid": "test-key", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	mux.Handle("GET /realms/test/keys", keysHandler)
	mux.Handle("GET /internal/realms/test/keys", keysHandler)
	tokenHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		mock.mu.Lock()
		defer mock.mu.Unlock()
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			challenge := base64.RawURLEncoding.EncodeToString(sha256Bytes(r.Form.Get("code_verifier")))
			if r.Form.Get("code") != "test-code" || challenge != mock.challenge {
				http.Error(w, "invalid authorization code or PKCE", http.StatusBadRequest)
				return
			}
			writeJSON(w, map[string]any{
				"access_token": "access-1", "token_type": "Bearer", "expires_in": 60,
				"refresh_token": "refresh-1",
				"id_token":      mock.signIDToken(mock.nonce, RoleUser),
			})
		case "refresh_token":
			mock.refreshes++
			if mock.refreshFail || r.Form.Get("refresh_token") != "refresh-1" {
				http.Error(w, "refresh denied", http.StatusUnauthorized)
				return
			}
			writeJSON(w, map[string]any{
				"access_token": "access-2", "token_type": "Bearer", "expires_in": 60,
				"refresh_token": "refresh-2",
				"id_token":      mock.signIDToken("", RoleAdmin),
			})
		default:
			http.Error(w, "unexpected grant", http.StatusBadRequest)
		}
	})
	mux.Handle("POST /realms/test/token", tokenHandler)
	mux.Handle("POST /internal/realms/test/token", tokenHandler)
	return server, mock
}

func (m *keycloakMock) signIDToken(nonce string, role Role) string {
	claims := map[string]any{
		"iss": m.issuer, "sub": "user-1", "aud": m.clientID,
		"iat": time.Now().Unix(), "exp": time.Now().Add(20 * time.Minute).Unix(),
		"name": "Anna Gruber", "preferred_username": "anna",
		"resource_access": map[string]any{m.clientID: map[string]any{"roles": []string{string(role), "unrelated-role"}}},
	}
	if nonce != "" {
		claims["nonce"] = nonce
	}
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "test-key", "typ": "JWT"})
	payload, _ := json.Marshal(claims)
	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(unsigned))
	signature, _ := rsa.SignPKCS1v15(rand.Reader, m.key, crypto.SHA256, digest[:])
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func sha256Bytes(value string) []byte {
	sum := sha256.Sum256([]byte(value))
	return sum[:]
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func beginLogin(t *testing.T, manager *OIDCManager, returnTo string) (state, nonce, challenge string, stateCookie *http.Cookie) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/auth/login?return="+url.QueryEscape(returnTo), nil)
	w := httptest.NewRecorder()
	manager.Login(w, r)
	if w.Code != http.StatusFound {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}
	location, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	state = location.Query().Get("state")
	nonce = location.Query().Get("nonce")
	challenge = location.Query().Get("code_challenge")
	if state == "" || nonce == "" || challenge == "" || location.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("incomplete authorization request: %s", location)
	}
	for _, cookie := range w.Result().Cookies() {
		if strings.HasPrefix(cookie.Name, stateCookieName+"_") {
			stateCookie = cookie
		}
	}
	if stateCookie == nil || !stateCookie.HttpOnly || stateCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("state cookie not secured: %+v", stateCookie)
	}
	return state, nonce, challenge, stateCookie
}

func finishLogin(t *testing.T, manager *OIDCManager, state string, stateCookie *http.Cookie) *http.Cookie {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/auth/callback?state="+url.QueryEscape(state)+"&code=test-code", nil)
	r.AddCookie(stateCookie)
	w := httptest.NewRecorder()
	manager.Callback(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/irrigation/" {
		t.Fatalf("callback: %d %s %s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == sessionCookieName {
			if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode ||
				cookie.Path != "/irrigation/" || cookie.MaxAge != int(sessionLifetime.Seconds()) {
				t.Fatalf("session cookie not secured: %+v", cookie)
			}
			return cookie
		}
	}
	t.Fatal("callback did not issue session cookie")
	return nil
}

func TestOIDCLoginRefreshLogoutAndAbsoluteExpiry(t *testing.T) {
	server, keycloak := newKeycloakMock(t, "smart-irrigation")
	defer server.Close()
	clock := &testClock{now: time.Now()}
	manager, err := NewOIDCManager(context.Background(), OIDCConfig{
		IssuerURL: server.URL + "/realms/test", ClientID: keycloak.clientID,
		InternalURL:  server.URL + "/internal/realms/test",
		ClientSecret: "test-secret", CallbackURL: server.URL + "/irrigation/auth/callback",
		BasePath: "/irrigation", CookieSecure: true,
	}, WithOIDCClock(clock.Now))
	if err != nil {
		t.Fatal(err)
	}
	if origin := manager.FormActionOrigin(); origin != server.URL {
		t.Fatalf("CSP origin: %q, want %q", origin, server.URL)
	}

	state, nonce, challenge, stateCookie := beginLogin(t, manager, "/")
	keycloak.mu.Lock()
	keycloak.nonce, keycloak.challenge = nonce, challenge
	keycloak.mu.Unlock()
	sessionCookie := finishLogin(t, manager, state, stateCookie)

	request := httptest.NewRequest(http.MethodGet, "/irrigation/", nil)
	request.AddCookie(sessionCookie)
	identity, err := manager.Identify(request)
	if err != nil || identity.Role() != RoleUser || identity.Username != "anna" || identity.CSRFToken == "" {
		t.Fatalf("initial identity: %+v, %v", identity, err)
	}

	logoutRequest := httptest.NewRequest(http.MethodPost, "/irrigation/auth/logout", strings.NewReader("csrf_token=wrong"))
	logoutRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	logoutRequest.AddCookie(sessionCookie)
	logoutResponse := httptest.NewRecorder()
	manager.Logout(logoutResponse, logoutRequest)
	if logoutResponse.Code != http.StatusForbidden {
		t.Fatalf("logout without CSRF: %d", logoutResponse.Code)
	}

	clock.Set(manager.sessions[sessionCookie.Value].token.Expiry.Add(time.Second))
	request = httptest.NewRequest(http.MethodGet, "/irrigation/", nil)
	request.AddCookie(sessionCookie)
	identity, err = manager.Identify(request)
	if err != nil || identity.Role() != RoleAdmin {
		stored := manager.sessions[sessionCookie.Value]
		keycloak.mu.Lock()
		refreshes := keycloak.refreshes
		keycloak.mu.Unlock()
		t.Fatalf("identity after refresh: %+v, %v (refreshes=%d token=%q expiry=%s now=%s refresh=%q)", identity, err, refreshes, stored.token.AccessToken, stored.token.Expiry, clock.Now(), stored.token.RefreshToken)
	}
	keycloak.mu.Lock()
	refreshes := keycloak.refreshes
	keycloak.mu.Unlock()
	if refreshes != 1 {
		t.Fatalf("refresh endpoint called %d times, want 1", refreshes)
	}

	done := manager.SessionDone(request)
	if done == nil || closed(done) {
		t.Fatal("SessionDone of an active session must be open")
	}
	if manager.SessionDone(httptest.NewRequest(http.MethodGet, "/", nil)) != nil {
		t.Fatal("SessionDone without a session must be nil")
	}
	logoutRequest = httptest.NewRequest(http.MethodPost, "/irrigation/auth/logout", strings.NewReader("csrf_token="+url.QueryEscape(identity.CSRFToken)))
	logoutRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	logoutRequest.AddCookie(sessionCookie)
	logoutResponse = httptest.NewRecorder()
	manager.Logout(logoutResponse, logoutRequest)
	if logoutResponse.Code != http.StatusSeeOther {
		t.Fatalf("logout: %d %s", logoutResponse.Code, logoutResponse.Body.String())
	}
	logoutLocation, err := url.Parse(logoutResponse.Header().Get("Location"))
	if err != nil || logoutLocation.Path != "/logout" || logoutLocation.Query().Get("id_token_hint") == "" ||
		logoutLocation.Query().Get("client_id") != keycloak.clientID ||
		logoutLocation.Query().Get("post_logout_redirect_uri") != server.URL+"/irrigation/" {
		t.Fatalf("RP-initiated logout URL: %s (%v)", logoutResponse.Header().Get("Location"), err)
	}
	if len(logoutResponse.Result().Cookies()) == 0 || logoutResponse.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatal("logout did not clear the session cookie")
	}
	request = httptest.NewRequest(http.MethodGet, "/irrigation/", nil)
	request.AddCookie(sessionCookie)
	if _, err := manager.Identify(request); !errors.Is(err, ErrNotSignedIn) {
		t.Fatalf("local session survived logout: %v", err)
	}
	if !closed(done) {
		t.Fatal("logout did not signal the end of the session")
	}

	state, nonce, challenge, stateCookie = beginLogin(t, manager, "/")
	keycloak.mu.Lock()
	keycloak.nonce, keycloak.challenge = nonce, challenge
	keycloak.mu.Unlock()
	sessionCookie = finishLogin(t, manager, state, stateCookie)
	clock.Set(manager.sessions[sessionCookie.Value].expiresAt)
	request = httptest.NewRequest(http.MethodGet, "/irrigation/", nil)
	request.AddCookie(sessionCookie)
	done = manager.SessionDone(request)
	if _, err := manager.Identify(request); !errors.Is(err, ErrNotSignedIn) {
		t.Fatalf("session lasted beyond 48 hours: %v", err)
	}
	if !closed(done) {
		t.Fatal("expiry did not signal the end of the session")
	}
}

func TestOIDCCallbackRejectsMismatchedState(t *testing.T) {
	server, _ := newKeycloakMock(t, "smart-irrigation")
	defer server.Close()
	manager, err := NewOIDCManager(context.Background(), OIDCConfig{
		IssuerURL: server.URL + "/realms/test", ClientID: "smart-irrigation",
		ClientSecret: "test-secret", CallbackURL: server.URL + "/auth/callback",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, stateCookie := beginLogin(t, manager, "/")
	r := httptest.NewRequest(http.MethodGet, "/auth/callback?state=attacker&code=test-code", nil)
	r.AddCookie(stateCookie)
	w := httptest.NewRecorder()
	manager.Callback(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/auth/error" {
		t.Fatalf("mismatched state: %d", w.Code)
	}
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == sessionCookieName {
			t.Fatal("mismatched state created a session")
		}
	}
}

func TestOIDCCallbackRejectsInvalidNonce(t *testing.T) {
	server, keycloak := newKeycloakMock(t, "smart-irrigation")
	defer server.Close()
	manager, err := NewOIDCManager(context.Background(), OIDCConfig{
		IssuerURL: server.URL + "/realms/test", ClientID: "smart-irrigation",
		ClientSecret: "test-secret", CallbackURL: server.URL + "/auth/callback",
	})
	if err != nil {
		t.Fatal(err)
	}
	state, nonce, challenge, stateCookie := beginLogin(t, manager, "/")
	keycloak.mu.Lock()
	keycloak.nonce = nonce + "-wrong"
	keycloak.challenge = challenge
	keycloak.mu.Unlock()
	r := httptest.NewRequest(http.MethodGet, "/auth/callback?state="+url.QueryEscape(state)+"&code=test-code", nil)
	r.AddCookie(stateCookie)
	w := httptest.NewRecorder()
	manager.Callback(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/auth/error" {
		t.Fatalf("invalid nonce: %d %s", w.Code, w.Header().Get("Location"))
	}
	if len(manager.sessions) != 0 {
		t.Fatal("invalid nonce created a session")
	}
}

func TestOIDCRefreshFailureEndsSession(t *testing.T) {
	server, keycloak := newKeycloakMock(t, "smart-irrigation")
	defer server.Close()
	clock := &testClock{now: time.Now()}
	manager, err := NewOIDCManager(context.Background(), OIDCConfig{
		IssuerURL: server.URL + "/realms/test", ClientID: keycloak.clientID,
		ClientSecret: "test-secret", CallbackURL: server.URL + "/irrigation/auth/callback",
		BasePath: "/irrigation", CookieSecure: true,
	}, WithOIDCClock(clock.Now))
	if err != nil {
		t.Fatal(err)
	}
	state, nonce, challenge, stateCookie := beginLogin(t, manager, "/")
	keycloak.mu.Lock()
	keycloak.nonce, keycloak.challenge = nonce, challenge
	keycloak.mu.Unlock()
	sessionCookie := finishLogin(t, manager, state, stateCookie)
	clock.Set(manager.sessions[sessionCookie.Value].token.Expiry.Add(time.Second))
	keycloak.mu.Lock()
	keycloak.refreshFail = true
	keycloak.mu.Unlock()

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(sessionCookie)
	done := manager.SessionDone(r)
	if _, err := manager.Identify(r); !errors.Is(err, ErrNotSignedIn) {
		t.Fatalf("refresh failure did not end session: %v", err)
	}
	if !closed(done) {
		t.Fatal("refresh failure did not signal the end of the session")
	}
	if _, exists := manager.sessions[sessionCookie.Value]; exists {
		t.Fatal("refresh failure left the session in memory")
	}
}

func TestLocalReturnPathRejectsExternalAndEncodedHostPaths(t *testing.T) {
	for _, value := range []string{
		"", "//evil.example", "/\\evil.example", "https://evil.example/",
		"/%2f%2fevil.example", "/safe#fragment", "/../admin", "/%2e%2e/admin",
	} {
		if localReturnPath(value) {
			t.Errorf("localReturnPath(%q) accepted", value)
		}
	}
	for _, value := range []string{"/", "/setup", "/schedules?view=week"} {
		if !localReturnPath(value) {
			t.Errorf("localReturnPath(%q) rejected", value)
		}
	}
}

func closed(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}
