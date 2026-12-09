// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// setCommonHeaders sets the headers the Node backend sends on every
// response: CORS for every origin (cors() without options) and the
// security headers of helmet that matter for these pages, without a
// Content-Security-Policy (the pages use inline scripts).
func setCommonHeaders(h http.Header) {
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Referrer-Policy", "no-referrer")
}

// preflight answers CORS preflight requests like the cors package: 204
// with the allowed methods and the requested headers.
func preflight(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Access-Control-Allow-Methods", "GET,HEAD,PUT,PATCH,POST,DELETE")
	if req := r.Header.Get("Access-Control-Request-Headers"); req != "" {
		h.Set("Access-Control-Allow-Headers", req)
		h.Add("Vary", "Access-Control-Request-Headers")
	}
	h.Set("Content-Length", "0")
	w.WriteHeader(http.StatusNoContent)
}

// staticRoutes serves the pages of Options.Static like the Node backend:
// html at /, wall-panel at /wall-panel/, static at /static/ and docs at
// /docs/. Only GET and HEAD; other methods get 404 like Express.
func (s *server) staticRoutes(mux *http.ServeMux) {
	if s.Static == nil {
		return
	}
	for prefix, dir := range map[string]string{"/": "html", "/wall-panel/": "wall-panel", "/static/": "static", "/docs/": "docs"} {
		sub, err := fs.Sub(s.Static, dir)
		if err != nil {
			continue
		}
		files := noListing(sub, http.FileServerFS(sub))
		if prefix != "/" {
			files = http.StripPrefix(strings.TrimSuffix(prefix, "/"), files)
		}
		mux.Handle(prefix, getOnly(files))
	}
}

// noListing answers 404 for a directory without index.html instead of a
// listing, like express.static.
func noListing(fsys fs.FS, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.Trim(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "."
		}
		if st, err := fs.Stat(fsys, name); err == nil && st.IsDir() {
			if _, err := fs.Stat(fsys, path.Join(name, "index.html")); err != nil {
				http.NotFound(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func getOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}
