// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Zones returns all zones ordered by id.
func (s *Store) Zones(ctx context.Context) ([]Row, error) {
	return queryRows(ctx, s.db, `SELECT `+s.selectList("zones", "")+` FROM zones ORDER BY id`)
}

// Zone returns one zone.
func (s *Store) Zone(ctx context.Context, id int64) (Row, bool, error) {
	return queryRow(ctx, s.db, `SELECT `+s.selectList("zones", "")+` FROM zones WHERE id = ?`, id)
}

// ZoneName is one entry of the setup's zone name list.
type ZoneName struct {
	ID   any
	Name any
}

// UpdateZoneNames sets the names of the given zones in the transaction.
// Entries without id or name are skipped, as in the Node backend.
func (t *Tx) UpdateZoneNames(ctx context.Context, zones []ZoneName) error {
	for _, z := range zones {
		if !truthy(z.ID) || !truthy(z.Name) {
			continue
		}
		if _, err := t.tx.ExecContext(ctx, `UPDATE zones SET name = ? WHERE id = ?`, sqlArg(z.Name), sqlArg(z.ID)); err != nil {
			return err
		}
	}
	return nil
}

// Sequences returns all sequences, newest first; zones is the JSON string
// as stored.
func (s *Store) Sequences(ctx context.Context) ([]Row, error) {
	return queryRows(ctx, s.db, `SELECT `+s.selectList("sequences", "")+` FROM sequences ORDER BY created_at DESC`)
}

// scheduleSelect joins the sequence name and steps of every schedule.
func (s *Store) scheduleSelect() string {
	return `SELECT ` + s.selectList("schedules", "s") + `,
		seq.name AS sequence_name,
		seq.zones AS sequence_zones
	FROM schedules s
	LEFT JOIN sequences seq ON s.sequence_id = seq.id`
}

// Schedules returns all schedules ordered by time, with sequence_name and
// sequence_zones.
func (s *Store) Schedules(ctx context.Context) ([]Row, error) {
	return queryRows(ctx, s.db, s.scheduleSelect()+` ORDER BY s.time`)
}

// Schedule returns one schedule with sequence_name and sequence_zones.
func (s *Store) Schedule(ctx context.Context, id int64) (Row, bool, error) {
	return queryRow(ctx, s.db, s.scheduleSelect()+` WHERE s.id = ?`, id)
}

// History returns at most limit entries (clamped to 1..1000), newest first,
// optionally of one zone. zoneID is passed as given in the query string;
// the column affinity compares it as a number.
func (s *Store) History(ctx context.Context, limit int64, zoneID string) ([]Row, error) {
	limit = max(1, min(limit, 1000))
	q := `SELECT ` + s.selectList("history", "") + ` FROM history`
	args := []any{}
	if zoneID != "" {
		q += ` WHERE zone_id = ?`
		args = append(args, zoneID)
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	return queryRows(ctx, s.db, q, args...)
}

// SchemaRow is one column of a table, or a table without columns.
type SchemaRow struct {
	Table      string
	Type       string
	Column     sql.NullString
	ColumnType sql.NullString
	Default    sql.NullString
	NotNull    sql.NullInt64
	PK         sql.NullInt64
}

// Schema returns the tables of the database and their columns.
func (s *Store) Schema(ctx context.Context) ([]SchemaRow, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.name, m.type, p.name, p.type, p.dflt_value, p."notnull", p.pk
		FROM sqlite_master m
		LEFT JOIN pragma_table_info(m.name) p
		WHERE m.type = 'table'
		ORDER BY m.name, p.cid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SchemaRow
	for rows.Next() {
		var r SchemaRow
		if err := rows.Scan(&r.Table, &r.Type, &r.Column, &r.ColumnType, &r.Default, &r.NotNull, &r.PK); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Settings returns the settings whose key matches the LIKE pattern.
func (s *Store) Settings(ctx context.Context, pattern string) (map[string]sql.NullString, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings WHERE key LIKE ?`, pattern)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]sql.NullString{}
	for rows.Next() {
		var k string
		var v sql.NullString
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetSettings writes the settings in one transaction; a nil value stores
// NULL.
func (s *Store) SetSettings(ctx context.Context, kv [][2]any) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for _, e := range kv {
			if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO settings (key, value) VALUES (?, ?)`, e[0], e[1]); err != nil {
				return err
			}
		}
		return nil
	})
}

// WinterMode is the state of the winter lock.
type WinterMode struct {
	Enabled     bool    `json:"enabled"`
	ActivatedAt *string `json:"activatedAt"`
}

// WinterMode returns the state of the winter lock.
func (s *Store) WinterMode(ctx context.Context) (WinterMode, error) {
	var enabled sql.NullInt64
	var at sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT enabled, CAST(activated_at AS TEXT) FROM winter_mode WHERE id = 1`).Scan(&enabled, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return WinterMode{}, nil
	}
	if err != nil {
		return WinterMode{}, err
	}
	w := WinterMode{Enabled: enabled.Valid && enabled.Int64 == 1}
	if at.Valid {
		w.ActivatedAt = &at.String
	}
	return w, nil
}

// SetWinterMode switches the winter lock; activated_at is the time of
// activation (ISO 8601, UTC, milliseconds as in the Node backend) or NULL.
func (s *Store) SetWinterMode(ctx context.Context, enabled bool, now time.Time) error {
	var at any
	flag := 0
	if enabled {
		flag = 1
		at = now.UTC().Format("2006-01-02T15:04:05.000Z")
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE winter_mode SET enabled = ?, activated_at = ?, updated_at = CURRENT_TIMESTAMP WHERE id = 1`, flag, at)
	return err
}

// SeasonalFactors returns the factors ordered by month.
func (s *Store) SeasonalFactors(ctx context.Context) ([]Row, error) {
	return queryRows(ctx, s.db, `SELECT `+s.selectList("seasonal_factors", "")+` FROM seasonal_factors ORDER BY month`)
}

// SeasonalFactor returns the factor of month; a missing row means 1.0, as in
// the Node backend. A NULL factor is returned as nil.
func (s *Store) SeasonalFactor(ctx context.Context, month int) (*float64, error) {
	var f sql.NullFloat64
	err := s.db.QueryRowContext(ctx, `SELECT factor FROM seasonal_factors WHERE month = ?`, month).Scan(&f)
	if errors.Is(err, sql.ErrNoRows) {
		one := 1.0
		return &one, nil
	}
	if err != nil {
		return nil, err
	}
	if !f.Valid {
		return nil, nil
	}
	return &f.Float64, nil
}

// ValidateSeasonalFactor checks month (1..12) and factor (0..1).
func ValidateSeasonalFactor(month int, factor float64) error {
	if month < 1 || month > 12 {
		return errors.New("Monat muss zwischen 1 und 12 liegen")
	}
	if factor < 0 || factor > 1.0 {
		return errors.New("Faktor muss zwischen 0.0 und 1.0 liegen")
	}
	return nil
}

func setSeasonalFactor(ctx context.Context, tx *sql.Tx, month int, factor float64) error {
	// The Node backend clears the description on every update.
	res, err := tx.ExecContext(ctx,
		`UPDATE seasonal_factors SET factor = ?, description = NULL, updated_at = datetime('now','localtime') WHERE month = ?`,
		factor, month)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return fmt.Errorf("seasonal factor of month %d: %w", month, ErrNotFound)
	}
	return nil
}

// SetSeasonalFactor sets the factor of one month.
func (s *Store) SetSeasonalFactor(ctx context.Context, month int, factor float64) error {
	if err := ValidateSeasonalFactor(month, factor); err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error { return setSeasonalFactor(ctx, tx, month, factor) })
}

// SetSeasonalFactors sets all twelve factors (January first) in one
// transaction: either every month changes or none (BE-08).
func (s *Store) SetSeasonalFactors(ctx context.Context, factors [12]float64) error {
	for i, f := range factors {
		if err := ValidateSeasonalFactor(i+1, f); err != nil {
			return err
		}
	}
	return s.setSeasonalFactorsUnchecked(ctx, factors)
}

func (s *Store) setSeasonalFactorsUnchecked(ctx context.Context, factors [12]float64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for i, f := range factors {
			if err := setSeasonalFactor(ctx, tx, i+1, f); err != nil {
				return err
			}
		}
		return nil
	})
}

// truthy is JavaScript truthiness for decoded JSON values.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	default:
		return true
	}
}

// sqlArg converts a decoded JSON value into a bind argument; whole numbers
// become integers.
func sqlArg(v any) any {
	switch x := v.(type) {
	case float64:
		if x == float64(int64(x)) {
			return int64(x)
		}
		return x
	case bool:
		if x {
			return 1
		}
		return 0
	case string, nil:
		return x
	default:
		return fmt.Sprint(x)
	}
}
