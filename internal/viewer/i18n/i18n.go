// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package i18n holds the interface texts of the viewer in German and English
// (docs/WEB-GUI-SPEZIFIKATION.md, O-08 and S03). Every text lives in the
// language files locales/<lang>.json under an English key; templates and
// handlers never contain interface text themselves.
//
// The language of a request is the choice stored in the cookie
// (CookieName, set from the user menu), otherwise the best match of the
// Accept-Language header, otherwise German.
package i18n

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// Lang is a supported interface language.
type Lang string

// Supported languages; Default applies when nothing else matches.
const (
	German  Lang = "de"
	English Lang = "en"
	Default      = German
)

// Languages lists the supported languages in the order of the language
// switch in the user menu.
var Languages = []Lang{German, English}

// CookieName stores the language chosen in the user menu.
const CookieName = "irrigation_lang"

//go:embed locales/*.json
var files embed.FS

// catalogs maps each language to its texts, loaded once at start.
var catalogs = mustLoad()

func mustLoad() map[Lang]map[string]string {
	out := make(map[Lang]map[string]string, len(Languages))
	for _, lang := range Languages {
		data, err := files.ReadFile("locales/" + string(lang) + ".json")
		if err != nil {
			panic(fmt.Sprintf("i18n: language file %s missing: %v", lang, err))
		}
		texts := map[string]string{}
		if err := json.Unmarshal(data, &texts); err != nil {
			panic(fmt.Sprintf("i18n: language file %s invalid: %v", lang, err))
		}
		out[lang] = texts
	}
	return out
}

// Keys returns the sorted keys of a language file (for tests).
func Keys(lang Lang) []string {
	keys := make([]string, 0, len(catalogs[lang]))
	for key := range catalogs[lang] {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// Parse returns the supported language for a tag such as "en", "en-GB" or
// "DE-at"; ok is false for other languages.
func Parse(tag string) (Lang, bool) {
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")
	for _, lang := range Languages {
		if base == string(lang) {
			return lang, true
		}
	}
	return "", false
}

// Negotiate picks the language of a request: cookie, then Accept-Language
// (by quality, ties in header order), then Default.
func Negotiate(r *http.Request) Lang {
	if c, err := r.Cookie(CookieName); err == nil {
		if lang, ok := Parse(c.Value); ok {
			return lang
		}
	}
	return FromAcceptLanguage(r.Header.Get("Accept-Language"))
}

// FromAcceptLanguage returns the supported language with the highest
// quality in an Accept-Language header, or Default.
func FromAcceptLanguage(header string) Lang {
	best, bestQ := Default, 0.0
	for part := range strings.SplitSeq(header, ",") {
		tag, params, _ := strings.Cut(part, ";")
		q := 1.0
		if value, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil {
				continue
			}
			q = parsed
		}
		lang, ok := Parse(tag)
		if ok && q > bestQ {
			best, bestQ = lang, q
		}
	}
	return best
}

// T returns the text for key in lang. A missing key returns the key
// itself, so the gap is visible; the tests keep both files complete.
func T(lang Lang, key string, args ...any) string {
	text, ok := catalogs[lang][key]
	if !ok {
		text, ok = catalogs[Default][key]
	}
	if !ok {
		return key
	}
	if len(args) > 0 {
		return fmt.Sprintf(text, args...)
	}
	return text
}

type langKey struct{}

// WithLang stores the language of the request in the context.
func WithLang(ctx context.Context, lang Lang) context.Context {
	return context.WithValue(ctx, langKey{}, lang)
}

// From returns the language stored by WithLang, or Default.
func From(ctx context.Context) Lang {
	if lang, ok := ctx.Value(langKey{}).(Lang); ok {
		return lang
	}
	return Default
}

// Text is T with the language of the context; templates use it.
func Text(ctx context.Context, key string, args ...any) string {
	return T(From(ctx), key, args...)
}

// Name is the name of a language in that language, for the language
// switch; it comes from the language files like every other text.
func (l Lang) Name() string {
	return T(l, "lang."+string(l))
}
