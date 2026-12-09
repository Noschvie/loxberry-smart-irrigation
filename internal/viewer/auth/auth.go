// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package auth defines who uses the viewer: the identity of a signed-in user
// and the two GUI roles (docs/WEB-GUI-SPEZIFIKATION.md, 11.10).
//
// Keycloak sign-in, server-side sessions, CSRF and RP-initiated logout are
// implemented by OIDCManager. Pending remains useful for tests and for
// fail-closed construction.
package auth

import (
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Role is a client role of the irrigation client in Keycloak.
type Role string

// The interactive GUI roles. RoleAdmin includes every right of RoleUser.
const (
	RoleUser  Role = "irrigation-users"
	RoleAdmin Role = "irrigation-admins"
)

// Identity is a signed-in user.
type Identity struct {
	// Name is the display name, e.g. "Anna Gruber"; Username the login.
	Name     string
	Username string
	// Roles holds the GUI roles of the user; others are dropped.
	Roles []Role
	// CSRFToken protects the forms of the session (sign-out).
	CSRFToken string
}

// IsAdmin reports whether the user may configure (irrigation-admins).
func (i *Identity) IsAdmin() bool { return i.has(RoleAdmin) }

// HasAccess reports whether the user has one of the two GUI roles; without
// one there is no data access (11.10).
func (i *Identity) HasAccess() bool { return i.has(RoleUser) || i.has(RoleAdmin) }

func (i *Identity) has(role Role) bool {
	if i == nil {
		return false
	}
	for _, r := range i.Roles {
		if r == role {
			return true
		}
	}
	return false
}

// Role returns the effective role shown in the user menu: irrigation-admins
// before irrigation-users, "" without access.
func (i *Identity) Role() Role {
	switch {
	case i.IsAdmin():
		return RoleAdmin
	case i.has(RoleUser):
		return RoleUser
	}
	return ""
}

// DisplayName is the name, or the login when Keycloak sends no name.
func (i *Identity) DisplayName() string {
	if strings.TrimSpace(i.Name) != "" {
		return strings.TrimSpace(i.Name)
	}
	return i.Username
}

// FirstName is the first word of the display name, for the menu button.
func (i *Identity) FirstName() string {
	first, _, _ := strings.Cut(i.DisplayName(), " ")
	return first
}

// Initials are up to two capital letters from the first and last word of
// the display name ("Anna Maria Gruber" -> "AG").
func (i *Identity) Initials() string {
	words := strings.Fields(i.DisplayName())
	if len(words) == 0 {
		return "?"
	}
	initial := func(w string) string {
		r, _ := utf8.DecodeRuneInString(w)
		return string(unicode.ToUpper(r))
	}
	if len(words) == 1 {
		return initial(words[0])
	}
	return initial(words[0]) + initial(words[len(words)-1])
}

// ErrNotSignedIn means the request has no valid session.
var ErrNotSignedIn = errors.New("not signed in")

// ErrSignInUnavailable means sign-in is not possible at all, e.g. because
// it is not built yet (Pending) or Keycloak cannot be reached.
var ErrSignInUnavailable = errors.New("sign-in not available")

// Authenticator finds the identity of a request.
type Authenticator interface {
	Identify(r *http.Request) (*Identity, error)
}

// SessionWatcher is implemented by authenticators whose sessions can end
// while a long-lived connection such as a WebSocket is open.
type SessionWatcher interface {
	// SessionDone returns a channel that is closed when the session of r
	// ends, or nil if r has no session.
	SessionDone(r *http.Request) <-chan struct{}
}

// SignInHandlers are the browser-facing OIDC routes.
type SignInHandlers interface {
	Login(http.ResponseWriter, *http.Request)
	Callback(http.ResponseWriter, *http.Request)
	Logout(http.ResponseWriter, *http.Request)
	FormActionOrigin() string
}

// Pending identifies nobody and fails closed.
type Pending struct{}

// Identify always fails with ErrSignInUnavailable.
func (Pending) Identify(*http.Request) (*Identity, error) { return nil, ErrSignInUnavailable }
