// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package i18n

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// Both language files have the same keys, no empty texts and the same
// format verbs, so no text falls back to German or to its key (S03).
func TestLanguageFilesComplete(t *testing.T) {
	de, en := Keys(German), Keys(English)
	if !slices.Equal(de, en) {
		t.Fatalf("keys differ:\nde only: %v\nen only: %v", missing(de, en), missing(en, de))
	}
	for _, key := range de {
		for _, lang := range Languages {
			if strings.TrimSpace(catalogs[lang][key]) == "" {
				t.Errorf("%s: %s is empty", lang, key)
			}
		}
		if verbs(catalogs[German][key]) != verbs(catalogs[English][key]) {
			t.Errorf("%s: format verbs differ: %q / %q", key, catalogs[German][key], catalogs[English][key])
		}
	}
}

func missing(a, b []string) []string {
	var out []string
	for _, k := range a {
		if !slices.Contains(b, k) {
			out = append(out, k)
		}
	}
	return out
}

func verbs(s string) string {
	var out []string
	for i := 0; i < len(s)-1; i++ {
		if s[i] == '%' {
			out = append(out, s[i:i+2])
			i++
		}
	}
	return strings.Join(out, " ")
}

func TestFromAcceptLanguage(t *testing.T) {
	for header, want := range map[string]Lang{
		"":                        German,
		"en":                      English,
		"en-GB,en;q=0.9":          English,
		"fr-FR,fr;q=0.9,en;q=0.8": English,
		"fr,it":                   German,
		"de-AT,de;q=0.9,en;q=0.8": German,
		"en;q=0.5,de;q=0.7":       German,
		"de;q=0.5, EN-us ; q=0.6": English,
		"en;q=bad,de":             German,
		"en;q=0":                  German,
		"de;q=0.8,en;q=0.8":       German,
	} {
		if got := FromAcceptLanguage(header); got != want {
			t.Errorf("FromAcceptLanguage(%q) = %s, want %s", header, got, want)
		}
	}
}

func TestNegotiateCookieWins(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Language", "de")
	r.AddCookie(newCookie("en"))
	if got := Negotiate(r); got != English {
		t.Errorf("cookie en: got %s", got)
	}
	r = httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Language", "en")
	r.AddCookie(newCookie("xx"))
	if got := Negotiate(r); got != English {
		t.Errorf("invalid cookie must fall back to the header: got %s", got)
	}
}

func TestText(t *testing.T) {
	if got := T(English, "page.placeholder", 6); !strings.Contains(got, "step 6") {
		t.Errorf("format: %q", got)
	}
	if got := T(German, "no.such.key"); got != "no.such.key" {
		t.Errorf("missing key: %q", got)
	}
	ctx := WithLang(context.Background(), English)
	if Text(ctx, "menu.signout") != "Sign out" || Text(context.Background(), "menu.signout") != "Abmelden" {
		t.Error("Text does not use the context language")
	}
	if German.Name() != "Deutsch" || English.Name() != "English" {
		t.Error("language names")
	}
}

func newCookie(value string) *http.Cookie { return &http.Cookie{Name: CookieName, Value: value} }
