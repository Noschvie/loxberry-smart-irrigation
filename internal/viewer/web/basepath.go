// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
)

// The viewer can be published by a reverse proxy below a path prefix
// (IRRIGATION_BASE_PATH, e.g. "/irrigation"). Routes work with paths
// relative to that prefix; appURL adds it wherever a URL leaves the server:
// in templates, redirects and cookies. The prefix comes from the
// configuration only, never from X-Forwarded-* headers (11.6).
// Origin: Phylax Syslog Viewer, viewer/internal/web/basepath.go.

type basePathKey struct{}

// withBasePath puts the base path into the request context for the templates.
func withBasePath(basePath string, next http.Handler) http.Handler {
	if basePath == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), basePathKey{}, basePath)))
	})
}

// basePathFrom returns the base path of the request, "" at the root.
func basePathFrom(ctx context.Context) string {
	basePath, _ := ctx.Value(basePathKey{}).(string)
	return basePath
}

// appURL returns the URL of the viewer path p (which starts with "/") below
// the base path: "/rain" becomes "/irrigation/rain". It is the only way
// templates build links, form actions and asset URLs.
func appURL(ctx context.Context, p string) templ.SafeURL {
	return templ.SafeURL(basePathFrom(ctx) + p)
}

// assetURL returns the URL of a static file with the asset version as query,
// so browsers load the new file after an update (cacheStatic).
func assetURL(ctx context.Context, version, p string) templ.SafeURL {
	return appURL(ctx, p+"?v="+url.QueryEscape(version))
}

// mount serves handler below basePath. Requests outside the base path get
// 404, except /healthz, which the Docker health check calls at the root.
// The base path without trailing slash redirects to the start page.
func mount(basePath string, handler, healthz http.Handler) http.Handler {
	if basePath == "" {
		return handler
	}
	root := http.NewServeMux()
	root.Handle("GET /healthz", healthz)
	root.Handle(basePath+"/", http.StripPrefix(basePath, handler))
	root.Handle(basePath, http.RedirectHandler(basePath+"/", http.StatusMovedPermanently))
	return root
}

// localPath reports whether p is a path of this viewer that is safe as a
// redirect target: it starts with one slash and contains no backslash, so
// it cannot become a URL of another host ("//evil", "/\evil").
func localPath(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !strings.Contains(p, `\`)
}

// assetVersion is the release version for release builds (they start with
// the date, e.g. "2026.12.09"). Development builds change without a new
// version, so they use the start time: every restart loads the static files
// again.
func assetVersion(version string, start time.Time) string {
	if version != "" && version[0] >= '0' && version[0] <= '9' {
		return version
	}
	return strconv.FormatInt(start.Unix(), 36)
}
