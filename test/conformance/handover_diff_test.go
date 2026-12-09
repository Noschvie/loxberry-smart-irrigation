// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"encoding/json"
	"testing"
)

// TestDiffHandover checks the comparison of the handover test without a
// backend.
func TestDiffHandover(t *testing.T) {
	parse := func(s string) any {
		var v any
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	node := `[{"id":1,"name":"a","moisture":0},{"id":2,"name":"b","moisture":5}]`
	cases := []struct {
		name    string
		a, b    string
		needAll bool
		diffs   int
	}{
		{"same, other order, Go-only fields", node,
			`[{"id":2,"name":"b","moisture":5,"moisture_status":"measured"},{"id":1,"name":"a","moisture":0,"moisture_updated_at":null}]`, true, 0},
		{"changed value", node, `[{"id":1,"name":"a","moisture":0},{"id":2,"name":"c","moisture":5}]`, true, 1},
		{"missing entry", node, `[{"id":1,"name":"a","moisture":0}]`, true, 2},
		{"missing field, Node to Go", node, `[{"id":1,"name":"a"},{"id":2,"name":"b","moisture":5}]`, true, 1},
		{"missing field, Go to Node", node, `[{"id":1,"name":"a"},{"id":2,"name":"b","moisture":5}]`, false, 0},
		{"0 is not null", `{"moisture":0}`, `{"moisture":null}`, true, 1},
		{"integer 1 is not true", `{"enabled":1}`, `{"enabled":true}`, true, 1},
		{"runtime state", `{"mqtt":{"enabled":true,"connected":false}}`, `{"mqtt":{"enabled":true,"connected":true}}`, true, 0},
		{"months", `[{"month":1,"factor":0.5}]`, `[{"month":1,"factor":0.6}]`, true, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := diffHandover("x", parse(c.a), parse(c.b), c.needAll)
			if len(d) != c.diffs {
				t.Errorf("%d differences %v, want %d", len(d), d, c.diffs)
			}
		})
	}
}
