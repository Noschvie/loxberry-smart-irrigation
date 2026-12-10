// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	e := loadEnv()
	if e != nil {
		if e.Backend != BackendGo {
			fmt.Fprintln(os.Stderr, "IRRIGATION_TEST_BACKEND must be go")
			os.Exit(1)
		}
		if err := waitHealthy(e, 90*time.Second); err != nil {
			fmt.Fprintln(os.Stderr, "backend not ready:", err)
			os.Exit(1)
		}
	}
	code := m.Run()
	if e != nil {
		fmt.Println()
		fmt.Print(deviationSummary(e.Backend))
	}
	os.Exit(code)
}

// waitHealthy waits until GET /api/health answers 200.
func waitHealthy(e *Env, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		resp, err := e.HTTP.Get(e.BaseURL + "/api/health")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			err = fmt.Errorf("status %d", resp.StatusCode)
		}
		if time.Now().After(deadline) {
			return err
		}
		time.Sleep(time.Second)
	}
}
