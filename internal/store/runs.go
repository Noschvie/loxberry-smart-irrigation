// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

const (
	RunRetention    = 30 * 24 * time.Hour
	MaxFinishedRuns = 500
)

// RunRecord stores a complete backend run snapshot.
// FinishedAt is nil for active runs; retention never removes active runs.
type RunRecord struct {
	ID         string
	FinishedAt *time.Time
	Snapshot   json.RawMessage
}

func pruneRuns(ctx context.Context, tx *sql.Tx, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM irrigation_runs
		WHERE finished_at IS NOT NULL AND finished_at <= ?`, now.Add(-RunRetention).UnixNano()); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM irrigation_runs WHERE id IN (
		SELECT id FROM irrigation_runs WHERE finished_at IS NOT NULL
		ORDER BY finished_at DESC, id DESC LIMIT -1 OFFSET ?)`, MaxFinishedRuns)
	return err
}

// SaveRun atomically replaces a snapshot and enforces both history limits.
func (s *Store) SaveRun(ctx context.Context, r RunRecord, now time.Time) error {
	var finished any
	if r.FinishedAt != nil {
		finished = r.FinishedAt.UnixNano()
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO irrigation_runs (id, finished_at, snapshot)
			VALUES (?, ?, ?) ON CONFLICT(id) DO UPDATE SET
			finished_at = excluded.finished_at, snapshot = excluded.snapshot`,
			r.ID, finished, string(r.Snapshot)); err != nil {
			return err
		}
		return pruneRuns(ctx, tx, now)
	})
}

// RunRecords returns retained snapshots, pruning also on reads so that
// old entries disappear even when no new run finishes.
func (s *Store) RunRecords(ctx context.Context, now time.Time) ([]RunRecord, error) {
	out := []RunRecord{}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := pruneRuns(ctx, tx, now); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id, finished_at, snapshot FROM irrigation_runs ORDER BY rowid`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r RunRecord
			var at sql.NullInt64
			var snapshot string
			if err := rows.Scan(&r.ID, &at, &snapshot); err != nil {
				return err
			}
			if at.Valid {
				t := time.Unix(0, at.Int64).UTC()
				r.FinishedAt = &t
			}
			r.Snapshot = json.RawMessage(snapshot)
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}
