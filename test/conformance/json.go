// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// JSON kinds as the conformance tests distinguish them. "integer" is a
// number without fraction; "int01" an integer 0 or 1 (SQLite boolean), which
// the API returns instead of true/false in several models.
const (
	KString  = "string"
	KNumber  = "number"
	KInteger = "integer"
	KInt01   = "int01"
	KBool    = "boolean"
	KNull    = "null"
	KArray   = "array"
	KObject  = "object"
	KMissing = "missing"
)

// Obj is a decoded JSON object with assertion helpers. Numbers are
// json.Number, so 0 and 0.0 and null stay distinguishable.
type Obj struct {
	op string
	m  map[string]any
}

// Raw returns the underlying map.
func (o Obj) Raw() map[string]any { return o.m }

func kindOf(v any) string {
	switch x := v.(type) {
	case nil:
		return KNull
	case string:
		return KString
	case bool:
		return KBool
	case json.Number:
		if _, err := x.Int64(); err == nil {
			return KInteger
		}
		return KNumber
	case float64:
		if x == float64(int64(x)) {
			return KInteger
		}
		return KNumber
	case []any:
		return KArray
	case map[string]any:
		return KObject
	}
	return fmt.Sprintf("%T", v)
}

func matchesKind(v any, present bool, kind string) bool {
	if !present {
		return kind == KMissing
	}
	k := kindOf(v)
	switch kind {
	case k:
		return true
	case KNumber:
		return k == KInteger
	case KInt01:
		if n, ok := v.(json.Number); ok {
			return n.String() == "0" || n.String() == "1"
		}
	}
	return false
}

// Kind fails unless field has one of the kinds ("missing" allows absence).
func (o Obj) Kind(t *testing.T, field string, kinds ...string) Obj {
	t.Helper()
	v, ok := o.m[field]
	for _, k := range kinds {
		if matchesKind(v, ok, k) {
			return o
		}
	}
	got := KMissing
	if ok {
		got = kindOf(v)
	}
	t.Errorf("%s: field %q is %s (%v), want %s", o.op, field, got, v, strings.Join(kinds, "|"))
	return o
}

// Kinds checks several fields: Kinds(t, "id", KInteger, "name", KString).
// A kind may be a union "integer|null".
func (o Obj) Kinds(t *testing.T, pairs ...string) Obj {
	t.Helper()
	if len(pairs)%2 != 0 {
		t.Fatalf("Kinds: odd number of arguments")
	}
	for i := 0; i < len(pairs); i += 2 {
		o.Kind(t, pairs[i], strings.Split(pairs[i+1], "|")...)
	}
	return o
}

// Has fails for every missing field.
func (o Obj) Has(t *testing.T, fields ...string) Obj {
	t.Helper()
	for _, f := range fields {
		if _, ok := o.m[f]; !ok {
			t.Errorf("%s: field %q missing; fields: %v", o.op, f, o.keys())
		}
	}
	return o
}

// Lacks fails for every present field (e.g. secrets).
func (o Obj) Lacks(t *testing.T, fields ...string) Obj {
	t.Helper()
	for _, f := range fields {
		if _, ok := o.m[f]; ok {
			t.Errorf("%s: field %q must not be present", o.op, f)
		}
	}
	return o
}

func (o Obj) keys() []string {
	ks := make([]string, 0, len(o.m))
	for k := range o.m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// Equal compares field with want after JSON normalisation (so 1 == int 1).
func (o Obj) Equal(t *testing.T, field string, want any) Obj {
	t.Helper()
	v, ok := o.m[field]
	if !ok {
		t.Errorf("%s: field %q missing, want %v", o.op, field, want)
		return o
	}
	if !jsonEqual(v, want) {
		t.Errorf("%s: field %q = %v, want %v", o.op, field, v, want)
	}
	return o
}

func jsonEqual(a, b any) bool {
	ja, err1 := json.Marshal(a)
	jb, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(ja) == string(jb)
}

// Get returns the raw field value.
func (o Obj) Get(field string) (any, bool) {
	v, ok := o.m[field]
	return v, ok
}

// Int returns an integer field or fails.
func (o Obj) Int(t *testing.T, field string) int64 {
	t.Helper()
	n, ok := o.m[field].(json.Number)
	if !ok {
		t.Fatalf("%s: field %q is %s, want integer", o.op, field, kindOf(o.m[field]))
	}
	i, err := n.Int64()
	if err != nil {
		t.Fatalf("%s: field %q = %s, want integer", o.op, field, n)
	}
	return i
}

// Float returns a numeric field or fails.
func (o Obj) Float(t *testing.T, field string) float64 {
	t.Helper()
	n, ok := o.m[field].(json.Number)
	if !ok {
		t.Fatalf("%s: field %q is %s, want number", o.op, field, kindOf(o.m[field]))
	}
	f, _ := n.Float64()
	return f
}

// Str returns a string field or fails.
func (o Obj) Str(t *testing.T, field string) string {
	t.Helper()
	s, ok := o.m[field].(string)
	if !ok {
		t.Fatalf("%s: field %q is %s, want string", o.op, field, kindOf(o.m[field]))
	}
	return s
}

// Bool returns a boolean field or fails.
func (o Obj) Bool(t *testing.T, field string) bool {
	t.Helper()
	b, ok := o.m[field].(bool)
	if !ok {
		t.Fatalf("%s: field %q is %s, want boolean", o.op, field, kindOf(o.m[field]))
	}
	return b
}

// Obj returns a nested object or fails.
func (o Obj) Obj(t *testing.T, field string) Obj {
	t.Helper()
	m, ok := o.m[field].(map[string]any)
	if !ok {
		t.Fatalf("%s: field %q is %s, want object", o.op, field, kindOf(o.m[field]))
	}
	return Obj{op: o.op + "." + field, m: m}
}

// Arr returns a nested array or fails.
func (o Obj) Arr(t *testing.T, field string) []any {
	t.Helper()
	a, ok := o.m[field].([]any)
	if !ok {
		t.Fatalf("%s: field %q is %s, want array", o.op, field, kindOf(o.m[field]))
	}
	return a
}

// ObjArr returns a nested array of objects or fails.
func (o Obj) ObjArr(t *testing.T, field string) []Obj {
	t.Helper()
	a := o.Arr(t, field)
	out := make([]Obj, 0, len(a))
	for i, e := range a {
		m, ok := e.(map[string]any)
		if !ok {
			t.Fatalf("%s.%s[%d] is %s, want object", o.op, field, i, kindOf(e))
		}
		out = append(out, Obj{op: fmt.Sprintf("%s.%s[%d]", o.op, field, i), m: m})
	}
	return out
}

// Success checks the common write answer {success:true, message:string}.
func (o Obj) Success(t *testing.T) Obj {
	t.Helper()
	return o.Equal(t, "success", true).Kind(t, "message", KString)
}

// Failure checks the error form {success:false, error:string}.
func (o Obj) Failure(t *testing.T) Obj {
	t.Helper()
	return o.Equal(t, "success", false).Kind(t, "error", KString)
}

// ErrorOnly checks the short error form {error:string} without success.
func (o Obj) ErrorOnly(t *testing.T) Obj {
	t.Helper()
	return o.Kind(t, "error", KString).Kind(t, "success", KMissing)
}
