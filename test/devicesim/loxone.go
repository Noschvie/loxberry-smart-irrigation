// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"fmt"
	"net/http"
	"time"
)

// timeoutDelay is how long the simulator stalls in mode "timeout". The
// Node backend sets no effective fetch timeout, so the delay is finite.
var timeoutDelay = 15 * time.Second

// loxoneHandler simulates the HTTP web services of a Loxone Miniserver:
//
//	GET /dev/cfg/api                      connection test
//	GET /dev/sps/io/{output}/{value}      set a virtual input
//
// Both require Basic auth with the configured user.
func loxoneHandler(st *state, user, pass string) http.Handler {
	mux := http.NewServeMux()
	handle := func(w http.ResponseWriter, r *http.Request, output, value string) {
		u, p, ok := r.BasicAuth()
		authOK := ok && u == user && p == pass

		st.mu.Lock()
		mode := st.loxoneMode
		st.mu.Unlock()

		status := http.StatusOK
		switch {
		case mode == modeTimeout:
			time.Sleep(timeoutDelay)
			status = http.StatusGatewayTimeout
		case mode == modeError:
			status = http.StatusInternalServerError
		case mode == modeDenied || !authOK:
			status = http.StatusUnauthorized
		}

		st.mu.Lock()
		st.loxoneCalls = append(st.loxoneCalls, loxoneCall{
			Time: time.Now().UTC(), Path: r.URL.Path, Output: output, Value: value,
			Auth: authOK, Status: status,
		})
		if status == http.StatusOK && output != "" {
			st.loxoneOutputs[output] = value
		}
		st.mu.Unlock()

		w.Header().Set("Content-Type", "text/xml")
		w.WriteHeader(status)
		control := r.URL.Path[1:]
		fmt.Fprintf(w, `<?xml version="1.0" encoding="utf-8"?>`+"\n"+`<LL control="%s" value="%s" Code="%d"/>`+"\n", control, value, status)
	}
	mux.HandleFunc("GET /dev/cfg/api", func(w http.ResponseWriter, r *http.Request) {
		handle(w, r, "", "")
	})
	mux.HandleFunc("GET /dev/sps/io/{output}/{value}", func(w http.ResponseWriter, r *http.Request) {
		handle(w, r, r.PathValue("output"), r.PathValue("value"))
	})
	return mux
}
