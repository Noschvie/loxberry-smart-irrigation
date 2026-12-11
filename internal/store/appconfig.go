// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
)

const appConfigPrefix = "app."

// AppConfig returns application configuration values stored in the config
// key/value table.
func (s *Store) AppConfig(ctx context.Context) (map[string]string, error) {
	return readAppConfig(ctx, s.db)
}

func readAppConfig(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) (map[string]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT key, value FROM config WHERE key LIKE 'app.%' ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := map[string]string{}
	for rows.Next() {
		var key string
		var value sql.NullString
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		if value.Valid {
			values[key] = value.String
		}
	}
	return values, rows.Err()
}

// SetAppConfig replaces all app.* keys within the current transaction.
func (t *Tx) SetAppConfig(ctx context.Context, values map[string]string) error {
	if _, err := t.tx.ExecContext(ctx, `DELETE FROM config WHERE key LIKE 'app.%'`); err != nil {
		return err
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if len(key) <= len(appConfigPrefix) || key[:len(appConfigPrefix)] != appConfigPrefix {
			return fmt.Errorf("invalid application configuration key %q", key)
		}
		if _, err := t.tx.ExecContext(ctx, `INSERT INTO config (key, value) VALUES (?, ?)`, key, values[key]); err != nil {
			return err
		}
	}
	if _, ok := values["app.schema_version"]; !ok {
		if _, err := t.tx.ExecContext(ctx, `INSERT INTO config (key, value) VALUES ('app.schema_version', '1')`); err != nil {
			return err
		}
	}
	return nil
}

// SaveAppConfig stores application configuration values atomically.
func (s *Store) SaveAppConfig(ctx context.Context, values map[string]string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		return (&Tx{tx: tx}).SetAppConfig(ctx, values)
	})
}
