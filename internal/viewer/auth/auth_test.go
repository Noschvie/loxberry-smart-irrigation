// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package auth

import (
	"errors"
	"net/http/httptest"
	"testing"
)

func TestRoles(t *testing.T) {
	admin := &Identity{Roles: []Role{RoleUser, RoleAdmin}}
	user := &Identity{Roles: []Role{RoleUser}}
	adminOnly := &Identity{Roles: []Role{RoleAdmin}}
	none := &Identity{Roles: []Role{"syslog-viewer"}}
	var nobody *Identity
	for _, tt := range []struct {
		id            *Identity
		admin, access bool
		role          Role
	}{
		{admin, true, true, RoleAdmin},
		{adminOnly, true, true, RoleAdmin},
		{user, false, true, RoleUser},
		{none, false, false, ""},
		{nobody, false, false, ""},
	} {
		if tt.id.IsAdmin() != tt.admin || tt.id.HasAccess() != tt.access || tt.id.Role() != tt.role {
			t.Errorf("%+v: admin %v access %v role %q", tt.id, tt.id.IsAdmin(), tt.id.HasAccess(), tt.id.Role())
		}
	}
}

func TestNames(t *testing.T) {
	for _, tt := range []struct{ name, username, first, initials string }{
		{"Anna Maria Gruber", "agruber", "Anna", "AG"},
		{"  örjan  ", "o", "örjan", "Ö"},
		{"", "gardener", "gardener", "G"},
		{"", "", "", "?"},
	} {
		id := &Identity{Name: tt.name, Username: tt.username}
		if id.FirstName() != tt.first || id.Initials() != tt.initials {
			t.Errorf("%q/%q: first %q initials %q", tt.name, tt.username, id.FirstName(), id.Initials())
		}
	}
}

func TestPendingIdentifiesNobody(t *testing.T) {
	id, err := Pending{}.Identify(httptest.NewRequest("GET", "/", nil))
	if id != nil || !errors.Is(err, ErrSignInUnavailable) {
		t.Fatalf("Pending: %v, %v", id, err)
	}
}
