// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package store is the persistence layer of the backend: the SQLite
// database of the Node backend, opened with the same schema (plan 5.3), and
// the queries the API needs. Multi-statement writes run in transactions.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"

	_ "modernc.org/sqlite" // database/sql driver "sqlite", no cgo
)

// ErrNotFound is returned when an updated row does not exist.
var ErrNotFound = errors.New("not found")

// Store is the database of the backend.
type Store struct {
	db *sql.DB
	// columns holds the columns per table; see selectList. Reset replaces
	// it, so it is read under mu.
	mu      sync.RWMutex
	columns map[string][]column
}

// Open opens (or creates) the database at path, applies pending migrations
// and the default rows of the Node backend.
func Open(ctx context.Context, path string) (*Store, error) {
	q := url.Values{}
	// Same settings as the Node backend (better-sqlite3): WAL journal and
	// foreign keys on. busy_timeout lets a writer wait instead of failing
	// while another connection writes.
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Set("_txlock", "immediate")
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.ensureDefaults(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.loadSelectLists(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Ping checks that the database answers.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// SchemaVersion returns the number of applied migrations.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v)
	return v, err
}

// migrate applies the migrations after user_version, each in its own
// transaction together with the new user_version.
func (s *Store) migrate(ctx context.Context) error {
	version, err := s.SchemaVersion(ctx)
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if version > len(migrations) {
		return fmt.Errorf("database schema version %d is newer than this program (%d)", version, len(migrations))
	}
	for i := version; i < len(migrations); i++ {
		err := s.inTx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1))
			return err
		})
		if err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}
	return nil
}

// ensureDefaults adds the default rows exactly as the Node backend does on
// every start: winter mode row, daily check settings, the twelve seasonal
// factors if the table is empty and twelve Tasmota zones if there are no
// zones.
func (s *Store) ensureDefaults(ctx context.Context) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		stmts := []string{
			`INSERT OR IGNORE INTO winter_mode (id, enabled) VALUES (1, 0)`,
			`INSERT OR IGNORE INTO settings (key, value) VALUES
				('daily_check_enabled', '0'),
				('daily_check_time', '04:00'),
				('daily_check_mode', 'zones'),
				('daily_check_sequence_id', NULL)`,
		}
		for _, q := range stmts {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("default rows: %w", err)
			}
		}

		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM seasonal_factors`).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			for _, f := range defaultSeasonalFactors {
				if _, err := tx.ExecContext(ctx,
					`INSERT INTO seasonal_factors (month, factor, description) VALUES (?, ?, ?)`,
					f.Month, f.Factor, f.Description); err != nil {
					return fmt.Errorf("default seasonal factors: %w", err)
				}
			}
		}

		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM zones`).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			for i := 1; i <= defaultZoneCount; i++ {
				// tasmota_relay is a string in the Node backend; the column
				// affinity stores it as an integer.
				if _, err := tx.ExecContext(ctx,
					`INSERT INTO zones (name, tasmota_topic, tasmota_relay, valve, position, control_method)
					 VALUES (?, ?, ?, ?, ?, 'tasmota')`,
					fmt.Sprintf("Zone %d", i), fmt.Sprintf("Power%d", i), fmt.Sprint(i), fmt.Sprintf("Valve%d", i), i); err != nil {
					return fmt.Errorf("default zones: %w", err)
				}
			}
		}
		return nil
	})
}

// inTx runs fn in a transaction and commits if fn returns nil.
func (s *Store) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Tx is a write transaction for callers outside the package that combine
// database changes with other steps (BE-07: the setup writes zone names and
// the configuration file together).
type Tx struct {
	tx *sql.Tx
}

// InTx runs fn in a transaction; an error of fn rolls back every change.
func (s *Store) InTx(ctx context.Context, fn func(*Tx) error) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return fn(&Tx{tx: tx}) })
}

// timeTypes are the declared column types that the SQLite driver turns into
// time.Time. The API returns these columns as stored (strings), like the
// Node backend.
var timeTypes = map[string]bool{"DATE": true, "DATETIME": true, "TIMESTAMP": true}

type column struct {
	name   string
	isTime bool
}

// loadSelectLists reads the columns of every table the queries read with
// SELECT *, in table order, so that columns of older installations are
// returned as well.
func (s *Store) loadSelectLists(ctx context.Context) error {
	columns := map[string][]column{}
	for _, table := range []string{"zones", "sequences", "schedules", "history", "seasonal_factors", "settings"} {
		rows, err := s.db.QueryContext(ctx, `SELECT name, type FROM pragma_table_info(?) ORDER BY cid`, table)
		if err != nil {
			return fmt.Errorf("columns of %s: %w", table, err)
		}
		var cols []column
		for rows.Next() {
			var c column
			var typ string
			if err := rows.Scan(&c.name, &typ); err != nil {
				rows.Close()
				return err
			}
			c.isTime = timeTypes[strings.ToUpper(typ)]
			cols = append(cols, c)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(cols) == 0 {
			return fmt.Errorf("table %s missing", table)
		}
		columns[table] = cols
	}
	s.mu.Lock()
	s.columns = columns
	s.mu.Unlock()
	return nil
}

// selectList replaces "alias.*" for table: all columns in table order, date
// columns as +column. The unary plus keeps the stored value but hides the
// declared type, so the driver returns the string instead of time.Time.
func (s *Store) selectList(table, alias string) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	s.mu.RLock()
	cols := s.columns[table]
	s.mu.RUnlock()
	out := make([]string, len(cols))
	for i, c := range cols {
		if c.isTime {
			out[i] = fmt.Sprintf("+%s%s AS %s", prefix, quoteIdent(c.name), quoteIdent(c.name))
		} else {
			out[i] = prefix + quoteIdent(c.name)
		}
	}
	return strings.Join(out, ", ")
}

func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
