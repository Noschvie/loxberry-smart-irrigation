// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	sessionCookieName = "irrigation_session"
	stateCookieName   = "irrigation_oidc_state"
	sessionLifetime   = 48 * time.Hour
	pendingLifetime   = 10 * time.Minute
	refreshSkew       = 30 * time.Second
	maxPendingLogins  = 1024
)

// OIDCConfig configures a confidential-client Keycloak authorization-code
// flow and its server-side sessions.
type OIDCConfig struct {
	IssuerURL    string
	InternalURL  string
	ClientID     string
	ClientSecret string
	CallbackURL  string
	BasePath     string
	CookieSecure bool
}

func validState(state string) bool {
	if len(state) != 43 {
		return false
	}
	for _, c := range state {
		if !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') &&
			!(c >= '0' && c <= '9') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// OIDCOption replaces a dependency for deterministic tests.
type OIDCOption func(*oidcOptions)

type oidcOptions struct {
	httpClient *http.Client
	now        func() time.Time
	random     io.Reader
}

// WithOIDCHTTPClient supplies the HTTP client used for discovery, token
// exchange, refresh and JWKS retrieval.
func WithOIDCHTTPClient(client *http.Client) OIDCOption {
	return func(o *oidcOptions) { o.httpClient = client }
}

// WithOIDCClock supplies the clock used for session and authorization-state
// expiry.
func WithOIDCClock(now func() time.Time) OIDCOption {
	return func(o *oidcOptions) { o.now = now }
}

// WithOIDCRandomSource supplies cryptographic randomness to the flow.
func WithOIDCRandomSource(random io.Reader) OIDCOption {
	return func(o *oidcOptions) { o.random = random }
}

type session struct {
	mu        sync.Mutex
	identity  *Identity
	token     *oauth2.Token
	idToken   string
	subject   string
	expiresAt time.Time
	// done is closed when the session ends (logout, expiry, failed
	// refresh), so open WebSocket connections can be closed (11.9).
	done chan struct{}
}

type pendingLogin struct {
	nonce     string
	verifier  string
	returnTo  string
	expiresAt time.Time
}

// OIDCManager implements OIDC login, identity lookup and logout. Sessions and
// refresh tokens are held only in server memory; browser cookies contain
// opaque random identifiers.
type OIDCManager struct {
	config     OIDCConfig
	verifier   *oidc.IDTokenVerifier
	oauth      oauth2.Config
	endSession string
	httpClient *http.Client
	now        func() time.Time
	random     io.Reader
	mu         sync.Mutex
	sessions   map[string]*session
	pending    map[string]pendingLogin
}

// NewOIDCManager discovers the configured provider and fails if required
// OpenID Connect metadata is unavailable or incomplete.
func NewOIDCManager(ctx context.Context, cfg OIDCConfig, options ...OIDCOption) (*OIDCManager, error) {
	if !validOIDCURL(cfg.IssuerURL) || (cfg.InternalURL != "" && !validOIDCURL(cfg.InternalURL)) ||
		!validOIDCURL(cfg.CallbackURL) || cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, errors.New("invalid or incomplete OIDC configuration")
	}
	opts := oidcOptions{httpClient: &http.Client{Timeout: 15 * time.Second}, now: time.Now, random: rand.Reader}
	for _, option := range options {
		option(&opts)
	}
	if opts.httpClient == nil || opts.now == nil || opts.random == nil {
		return nil, errors.New("OIDC test dependencies must not be nil")
	}

	client := opts.httpClient
	if cfg.InternalURL != "" {
		transport := client.Transport
		if transport == nil {
			transport = http.DefaultTransport
		}
		clientCopy := *client
		clientCopy.Transport = rewriteOIDCTransport{
			base: transport, external: cfg.IssuerURL, internal: cfg.InternalURL,
		}
		client = &clientCopy
	}
	discoveryCtx := oidc.ClientContext(ctx, client)
	provider, err := oidc.NewProvider(discoveryCtx, cfg.IssuerURL)
	if err != nil {
		return nil, fmt.Errorf("discover OIDC provider: %w", err)
	}
	var metadata struct {
		EndSessionEndpoint string `json:"end_session_endpoint"`
	}
	if err := provider.Claims(&metadata); err != nil {
		return nil, fmt.Errorf("read OIDC provider metadata: %w", err)
	}
	if metadata.EndSessionEndpoint == "" {
		return nil, errors.New("OIDC provider does not advertise an end_session_endpoint")
	}
	endSessionURL, err := url.Parse(metadata.EndSessionEndpoint)
	if err != nil || endSessionURL.Host == "" || endSessionURL.User != nil ||
		(endSessionURL.Scheme != "https" && endSessionURL.Scheme != "http") {
		return nil, errors.New("OIDC end_session_endpoint must be an absolute http(s) URL")
	}

	return &OIDCManager{
		config:   cfg,
		verifier: provider.VerifierContext(discoveryCtx, &oidc.Config{ClientID: cfg.ClientID}),
		oauth: oauth2.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			RedirectURL:  cfg.CallbackURL,
			Endpoint:     provider.Endpoint(),
			Scopes:       []string{oidc.ScopeOpenID, "profile"},
		},
		endSession: metadata.EndSessionEndpoint,
		httpClient: client,
		now:        opts.now,
		random:     opts.random,
		sessions:   make(map[string]*session),
		pending:    make(map[string]pendingLogin),
	}, nil
}

// Identify returns the authenticated session identity. It refreshes expiring
// access tokens server-side and ends the session if refresh fails.
func (m *OIDCManager) Identify(r *http.Request) (*Identity, error) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil, ErrNotSignedIn
	}
	m.mu.Lock()
	s := m.sessions[cookie.Value]
	m.mu.Unlock()
	if s == nil {
		return nil, ErrNotSignedIn
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if !m.now().Before(s.expiresAt) {
		m.removeSession(cookie.Value, s)
		return nil, ErrNotSignedIn
	}
	if s.token.Expiry.After(m.now().Add(refreshSkew)) {
		return cloneIdentity(s.identity), nil
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	ctx = oidc.ClientContext(ctx, m.httpClient)
	expired := *s.token
	expired.Expiry = time.Unix(1, 0)
	fresh, err := m.oauth.TokenSource(ctx, &expired).Token()
	if err != nil || fresh.AccessToken == "" || fresh.RefreshToken == "" {
		slog.Warn("Keycloak token refresh failed; ending viewer session")
		m.removeSession(cookie.Value, s)
		return nil, ErrNotSignedIn
	}
	rawIDToken, ok := fresh.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		slog.Warn("Keycloak refresh omitted the ID token; ending viewer session")
		m.removeSession(cookie.Value, s)
		return nil, ErrNotSignedIn
	}
	idToken, verifyErr := m.verifier.Verify(ctx, rawIDToken)
	if verifyErr != nil || idToken.Subject != s.subject {
		slog.Warn("refreshed Keycloak identity rejected; ending viewer session")
		m.removeSession(cookie.Value, s)
		return nil, ErrNotSignedIn
	}
	identity, claimsErr := identityFromIDToken(idToken, m.config.ClientID, s.identity.CSRFToken)
	if claimsErr != nil {
		slog.Warn("refreshed Keycloak claims rejected; ending viewer session")
		m.removeSession(cookie.Value, s)
		return nil, ErrNotSignedIn
	}
	s.identity = identity
	s.idToken = rawIDToken
	s.token = fresh
	return cloneIdentity(s.identity), nil
}

func (m *OIDCManager) removeSession(id string, expected *session) {
	m.mu.Lock()
	if m.sessions[id] == expected {
		m.deleteSessionLocked(id, expected)
	}
	m.mu.Unlock()
}

// deleteSessionLocked removes a session and signals its end. m.mu must be
// held; every session is deleted exactly once, so done is closed once.
func (m *OIDCManager) deleteSessionLocked(id string, s *session) {
	delete(m.sessions, id)
	close(s.done)
}

// SessionDone returns a channel that is closed when the session of r ends,
// or nil if r has no session.
func (m *OIDCManager) SessionDone(r *http.Request) <-chan struct{} {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.sessions[cookie.Value]; s != nil {
		return s.done
	}
	return nil
}

// Login starts a state-, nonce- and PKCE-bound authorization request.
func (m *OIDCManager) Login(w http.ResponseWriter, r *http.Request) {
	state, err := m.randomString(32)
	if err != nil {
		m.signInError(w, r)
		return
	}
	nonce, err := m.randomString(32)
	if err != nil {
		m.signInError(w, r)
		return
	}
	verifier, err := m.randomString(32)
	if err != nil {
		m.signInError(w, r)
		return
	}
	returnTo := r.URL.Query().Get("return")
	if !localReturnPath(returnTo) {
		returnTo = "/"
	}

	m.mu.Lock()
	now := m.now()
	for key, pending := range m.pending {
		if !now.Before(pending.expiresAt) {
			delete(m.pending, key)
		}
	}
	for id, session := range m.sessions {
		if !now.Before(session.expiresAt) {
			m.deleteSessionLocked(id, session)
		}
	}
	if len(m.pending) >= maxPendingLogins {
		m.mu.Unlock()
		m.signInError(w, r)
		return
	}
	m.pending[state] = pendingLogin{
		nonce: nonce, verifier: verifier, returnTo: returnTo,
		expiresAt: now.Add(pendingLifetime),
	}
	m.mu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name: stateCookieName + "_" + state, Value: state, Path: m.cookiePath(),
		MaxAge: int(pendingLifetime.Seconds()), HttpOnly: true,
		Secure: m.config.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, m.oauth.AuthCodeURL(state,
		oidc.Nonce(nonce),
		oauth2.SetAuthURLParam("code_challenge", pkceChallenge(verifier)),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
	), http.StatusFound)
}

// Callback validates the authorization response and creates a server-side
// session only after state, nonce, issuer, signature and audience checks pass.
func (m *OIDCManager) Callback(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	if !validState(state) {
		m.signInError(w, r)
		return
	}
	stateCookie, err := r.Cookie(stateCookieName + "_" + state)
	if err != nil || subtle.ConstantTimeCompare([]byte(state), []byte(stateCookie.Value)) != 1 {
		m.clearStateCookie(w, state)
		m.signInError(w, r)
		return
	}
	m.mu.Lock()
	pending, ok := m.pending[state]
	delete(m.pending, state)
	m.mu.Unlock()
	m.clearStateCookie(w, state)
	if !ok || !m.now().Before(pending.expiresAt) || r.URL.Query().Get("error") != "" {
		m.signInError(w, r)
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		m.signInError(w, r)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	ctx = oidc.ClientContext(ctx, m.httpClient)
	token, err := m.oauth.Exchange(ctx, code, oauth2.VerifierOption(pending.verifier))
	if err != nil {
		m.signInError(w, r)
		return
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		m.signInError(w, r)
		return
	}
	idToken, err := m.verifier.Verify(ctx, rawIDToken)
	if err != nil || subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(pending.nonce)) != 1 ||
		idToken.Subject == "" || token.RefreshToken == "" {
		m.signInError(w, r)
		return
	}
	csrf, err := m.randomString(32)
	if err != nil {
		m.signInError(w, r)
		return
	}
	identity, err := identityFromIDToken(idToken, m.config.ClientID, csrf)
	if err != nil {
		m.signInError(w, r)
		return
	}
	sessionID, err := m.randomString(32)
	if err != nil {
		m.signInError(w, r)
		return
	}
	m.mu.Lock()
	m.sessions[sessionID] = &session{
		identity: identity, token: token, idToken: rawIDToken, subject: idToken.Subject,
		expiresAt: m.now().Add(sessionLifetime), done: make(chan struct{}),
	}
	m.mu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: sessionID, Path: m.cookiePath(),
		Expires: m.now().Add(sessionLifetime), MaxAge: int(sessionLifetime.Seconds()),
		HttpOnly: true, Secure: m.config.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, m.config.BasePath+pending.returnTo, http.StatusSeeOther)
}

// Logout validates the session CSRF token, deletes local state, then redirects
// the browser through Keycloak's RP-initiated logout endpoint.
func (m *OIDCManager) Logout(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid logout request", http.StatusBadRequest)
		return
	}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		m.clearSessionCookie(w)
		http.Redirect(w, r, m.config.BasePath+"/", http.StatusSeeOther)
		return
	}
	m.mu.Lock()
	s := m.sessions[cookie.Value]
	m.mu.Unlock()
	if s == nil {
		m.clearSessionCookie(w)
		http.Redirect(w, r, m.config.BasePath+"/", http.StatusSeeOther)
		return
	}
	s.mu.Lock()
	if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("csrf_token")), []byte(s.identity.CSRFToken)) != 1 {
		s.mu.Unlock()
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return
	}
	idToken := s.idToken
	s.mu.Unlock()
	m.removeSession(cookie.Value, s)
	m.clearSessionCookie(w)

	redirectURL := m.logoutRedirectURL()
	logoutURL, err := url.Parse(m.endSession)
	if err != nil {
		http.Error(w, "logout unavailable", http.StatusServiceUnavailable)
		return
	}
	query := logoutURL.Query()
	query.Set("id_token_hint", idToken)
	query.Set("client_id", m.config.ClientID)
	query.Set("post_logout_redirect_uri", redirectURL)
	logoutURL.RawQuery = query.Encode()
	http.Redirect(w, r, logoutURL.String(), http.StatusSeeOther)
}

// FormActionOrigin is the origin of Keycloak's end_session_endpoint. Browsers
// apply the CSP form-action directive to the redirect that follows the
// sign-out form, so this origin must be allowed there.
func (m *OIDCManager) FormActionOrigin() string {
	u, err := url.Parse(m.endSession)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (m *OIDCManager) cookiePath() string { return m.config.BasePath + "/" }

func (m *OIDCManager) signInError(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, m.config.BasePath+"/auth/error", http.StatusSeeOther)
}

func (m *OIDCManager) clearStateCookie(w http.ResponseWriter, state string) {
	http.SetCookie(w, &http.Cookie{
		Name: stateCookieName + "_" + state, Value: "", Path: m.cookiePath(), MaxAge: -1,
		HttpOnly: true, Secure: m.config.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

func (m *OIDCManager) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: "", Path: m.cookiePath(), MaxAge: -1,
		HttpOnly: true, Secure: m.config.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

func (m *OIDCManager) logoutRedirectURL() string {
	u, _ := url.Parse(m.config.CallbackURL)
	u.Path = strings.TrimSuffix(u.Path, "/auth/callback") + "/"
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func (m *OIDCManager) randomString(size int) (string, error) {
	value := make([]byte, size)
	if _, err := io.ReadFull(m.random, value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func cloneIdentity(identity *Identity) *Identity {
	copy := *identity
	copy.Roles = append([]Role(nil), identity.Roles...)
	return &copy
}

func identityFromIDToken(token *oidc.IDToken, clientID, csrf string) (*Identity, error) {
	if token.Subject == "" {
		return nil, errors.New("ID token has no subject")
	}
	var claims struct {
		Name              string `json:"name"`
		PreferredUsername string `json:"preferred_username"`
		ResourceAccess    map[string]struct {
			Roles []string `json:"roles"`
		} `json:"resource_access"`
	}
	if err := token.Claims(&claims); err != nil {
		return nil, err
	}
	identity := &Identity{
		Name: claims.Name, Username: claims.PreferredUsername, CSRFToken: csrf,
	}
	for _, role := range claims.ResourceAccess[clientID].Roles {
		switch Role(role) {
		case RoleUser, RoleAdmin:
			identity.Roles = append(identity.Roles, Role(role))
		}
	}
	if identity.Name == "" && identity.Username == "" {
		return nil, errors.New("ID token has no usable name or username")
	}
	return identity, nil
}

func localReturnPath(target string) bool {
	if target == "" || len(target) > 2048 || !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") ||
		strings.ContainsAny(target, `\#`) {
		return false
	}
	u, err := url.ParseRequestURI(target)
	if err != nil || u.IsAbs() || u.Host != "" || strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path, `\`) || u.Fragment != "" {
		return false
	}
	for _, segment := range strings.Split(u.Path, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func validOIDCURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" &&
		(u.Scheme == "https" || u.Scheme == "http")
}

// rewriteOIDCTransport directs requests to the advertised public issuer
// through an optional internal realm URL without changing the issuer used
// for token validation.
type rewriteOIDCTransport struct {
	base     http.RoundTripper
	external string
	internal string
}

func (t rewriteOIDCTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	external, err := url.Parse(t.external)
	if err != nil {
		return nil, err
	}
	internal, err := url.Parse(t.internal)
	if err != nil {
		return nil, err
	}
	target := request.URL
	if target.Scheme == external.Scheme && target.Host == external.Host &&
		(target.Path == external.Path || strings.HasPrefix(target.Path, strings.TrimSuffix(external.Path, "/")+"/")) {
		copy := request.Clone(request.Context())
		copyURL := *request.URL
		suffix := strings.TrimPrefix(target.Path, strings.TrimSuffix(external.Path, "/"))
		copyURL.Scheme = internal.Scheme
		copyURL.Host = internal.Host
		copyURL.Path = strings.TrimSuffix(internal.Path, "/") + suffix
		copy.Host = ""
		copy.URL = &copyURL
		request = copy
	}
	return t.base.RoundTrip(request)
}
