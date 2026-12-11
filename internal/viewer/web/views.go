// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"crypto/sha256"
	"fmt"

	"github.com/Noschvie/smart-irrigation-service/internal/viewer/auth"
	"github.com/Noschvie/smart-irrigation-service/internal/viewer/i18n"
)

// PageMeta is what the app shell needs for every page.
type PageMeta struct {
	// Title is the localized page title.
	Title string
	// Current is the page shown, nil on error pages.
	Current *Page
	// Groups are the navigation groups the user may open; empty without
	// identity or role.
	Groups []NavGroup
	// Identity is the signed-in user, nil without sign-in.
	Identity *auth.Identity
	Lang     i18n.Lang
	Version  string
	// AssetVersion is appended to static URLs.
	AssetVersion string
	// ReturnPath is the current path below the base path, for the language
	// switch to come back to.
	ReturnPath string
}

// currentGroup returns the navigation group of the current page, if the
// user may see it.
func (m PageMeta) currentGroup() (NavGroup, bool) {
	if m.Current == nil {
		return NavGroup{}, false
	}
	for _, g := range m.Groups {
		if g.Key == m.Current.Group {
			return g, true
		}
	}
	return NavGroup{}, false
}

// groupCurrent returns the aria-current value of a group link: "page" when
// it links to the page shown, "true" when the page is another one of the
// group, "" otherwise.
func (m PageMeta) groupCurrent(g NavGroup) string {
	switch {
	case m.Current == nil || m.Current.Group != g.Key:
		return ""
	case g.Path() == m.Current.Path:
		return "page"
	}
	return "true"
}

// roleLabel is the role shown in the user menu, e.g. "irrigation-admins".
func (m PageMeta) roleLabel() string {
	return string(m.Identity.Role())
}

// userButtonID changes when the visible identity or language changes, so
// htmx preserves the button only while its server-rendered content matches.
func (m PageMeta) userButtonID() string {
	identity := "anonymous"
	if m.Identity != nil {
		identity = "signed-in\x00" + m.Identity.DisplayName()
	}
	sum := sha256.Sum256([]byte(string(m.Lang) + "\x00" + identity))
	return fmt.Sprintf("user-button-%x", sum)
}

func boolString(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
