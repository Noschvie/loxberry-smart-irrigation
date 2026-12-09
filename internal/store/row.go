// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// Row is a result row as the Node backend returns it: every column with its
// stored SQLite value (integer, real, text or null), in column order. The
// API spec relies on these raw values, e.g. flags as 0/1 instead of booleans.
type Row struct {
	Cols []string
	Vals []any
}

// Get returns the value of column name and whether the column exists.
func (r Row) Get(name string) (any, bool) {
	for i, c := range r.Cols {
		if c == name {
			return r.Vals[i], true
		}
	}
	return nil, false
}

// Set replaces the value of column name or appends the column.
func (r *Row) Set(name string, v any) {
	for i, c := range r.Cols {
		if c == name {
			r.Vals[i] = v
			return
		}
	}
	// Rows of one query share Cols: never append in place.
	r.Cols = append(r.Cols[:len(r.Cols):len(r.Cols)], name)
	r.Vals = append(r.Vals[:len(r.Vals):len(r.Vals)], v)
}

// MarshalJSON writes the row as an object with the columns in order.
func (r Row) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, c := range r.Cols {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(c)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		v := r.Vals[i]
		if bs, ok := v.([]byte); ok {
			v = string(bs)
		}
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(v); err != nil {
			return nil, fmt.Errorf("column %s: %w", c, err)
		}
		b.Truncate(b.Len() - 1) // newline of Encode
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// queryRows runs a query and returns all rows.
func queryRows(ctx context.Context, q querier, query string, args ...any) ([]Row, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []Row{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		out = append(out, Row{Cols: cols, Vals: vals})
	}
	return out, rows.Err()
}

// queryRow returns the first row or false.
func queryRow(ctx context.Context, q querier, query string, args ...any) (Row, bool, error) {
	rows, err := queryRows(ctx, q, query, args...)
	if err != nil || len(rows) == 0 {
		return Row{}, false, err
	}
	return rows[0], true, nil
}
