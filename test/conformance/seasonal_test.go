// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"testing"
)

// factors reads the twelve factors, ordered by month.
func (e *Env) factors(t *testing.T) []float64 {
	t.Helper()
	list := e.Call(t, "GET /seasonal-factors", nil).Expect(t, 200).Array(t)
	if len(list) != 12 {
		t.Fatalf("seasonal factors: %d entries, want 12", len(list))
	}
	out := make([]float64, 12)
	for i, f := range list {
		f.Kinds(t, "month", KInteger, "factor", KNumber, "description", "string|null|missing", "updated_at", "string|missing")
		if m := f.Int(t, "month"); m != int64(i+1) {
			t.Errorf("entry %d: month %d, want %d", i, m, i+1)
		}
		out[i] = f.Float(t, "factor")
	}
	return out
}

// keepFactors restores the factors at the end of the test.
func (e *Env) keepFactors(t *testing.T) []float64 {
	t.Helper()
	prev := e.factors(t)
	t.Cleanup(func() { e.Call(t, "POST /seasonal-factors/bulk", map[string]any{"factors": prev}) })
	return prev
}

func TestSeasonalFactors(t *testing.T) {
	e := setup(t)
	e.keepFactors(t)
	e.Call(t, "GET /seasonal-factors/current", nil).Expect(t, 200).Object(t).
		Kinds(t, "month", KInteger, "month_name", KString, "factor", KNumber, "percentage", KNumber)

	e.Call(t, "PUT /seasonal-factors/{month}", map[string]any{"factor": 0.5}, 7).Expect(t, 200).Object(t).
		Equal(t, "success", true).Equal(t, "month", 7).Equal(t, "factor", 0.5).Equal(t, "percentage", 50)
	if f := e.factors(t); f[6] != 0.5 {
		t.Errorf("July factor %v, want 0.5", f[6])
	}

	e.Call(t, "PUT /seasonal-factors/{month}", map[string]any{"factor": 0.5}, 13).Expect(t, 400).Object(t).ErrorOnly(t)
	e.Call(t, "PUT /seasonal-factors/{month}", map[string]any{"factor": 1.5}, 7).Expect(t, 400).Object(t).ErrorOnly(t)
}

func TestSeasonalFactorsBulk(t *testing.T) {
	e := setup(t)
	e.keepFactors(t)
	want := []float64{0, 0, 0.2, 0.6, 0.8, 0.9, 1, 1, 0.8, 0.6, 0.3, 0}
	e.Call(t, "POST /seasonal-factors/bulk", map[string]any{"factors": want}).Expect(t, 200).Object(t).Success(t)
	got := e.factors(t)
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("month %d: factor %v, want %v", i+1, got[i], want[i])
		}
	}
	e.Call(t, "POST /seasonal-factors/bulk", map[string]any{"factors": []float64{1}}).Expect(t, 400).Object(t).ErrorOnly(t)
}

func TestSeasonalFactorsBulkAtomic(t *testing.T) {
	e := setup(t)
	e.keepFactors(t)
	base := []float64{0, 0, 0.2, 0.6, 0.8, 0.9, 1, 1, 0.8, 0.6, 0.3, 0}
	e.Call(t, "POST /seasonal-factors/bulk", map[string]any{"factors": base}).Expect(t, 200)

	// Month 3 is invalid; months 1 and 2 come before it.
	bad := []float64{0.4, 0.4, 9, 0.6, 0.8, 0.9, 1, 1, 0.8, 0.6, 0.3, 0}
	r := e.Call(t, "POST /seasonal-factors/bulk", map[string]any{"factors": bad}).Expect(t, 400)
	r.Object(t).Kind(t, "error", KString)
	got := e.factors(t)
	if e.Deviates(t, "BE-08-PARTIAL") {
		if got[0] != 0.4 || got[1] != 0.4 {
			t.Errorf("Node reference: months 1-2 = %v, %v, documented partial update 0.4", got[0], got[1])
		}
		return
	}
	for i := range base {
		if got[i] != base[i] {
			t.Errorf("month %d changed to %v by a rejected bulk update", i+1, got[i])
		}
	}
}
