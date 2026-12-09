// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"context"
	"database/sql"
	"time"
)

// WriteWeatherLog stores a successful weather update in weather_log, as
// the Node backend does; timestamp is the default CURRENT_TIMESTAMP.
func (s *Store) WriteWeatherLog(ctx context.Context, temperature, humidity, rainProbability, windSpeed float64, description string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO weather_log (temperature, humidity, rain_probability, wind_speed, description)
		VALUES (?, ?, ?, ?, ?)`, temperature, humidity, rainProbability, windSpeed, description)
	return err
}

// ScheduleTime is what the scheduler needs of an enabled schedule.
type ScheduleTime struct {
	ID   int64
	Days string // JSON array of weekdays 0..6 (0 = Sunday)
	Time string // HH:MM
}

// EnabledSchedules returns the enabled schedules.
func (s *Store) EnabledSchedules(ctx context.Context) ([]ScheduleTime, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, COALESCE(days, ''), COALESCE(time, '') FROM schedules WHERE enabled = 1 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScheduleTime
	for rows.Next() {
		var st ScheduleTime
		if err := rows.Scan(&st.ID, &st.Days, &st.Time); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// ZoneRef names a zone.
type ZoneRef struct {
	ID   int64
	Name string
}

// SetMoistureByTasmota stores a moisture measurement for every zone
// switched by Tasmota device topic (tele/<topic>/SENSOR) and returns
// those zones.
func (s *Store) SetMoistureByTasmota(ctx context.Context, topic string, moisture int64, at time.Time) ([]ZoneRef, error) {
	if moisture < 0 || moisture > 100 {
		return nil, invalid("Feuchtigkeit muss zwischen 0 und 100 liegen")
	}
	rows, err := s.db.QueryContext(ctx, `UPDATE zones SET moisture = ?, moisture_updated_at = ?
		WHERE tasmota_topic = ? RETURNING id, name`, moisture, at.UTC().Format(time.RFC3339), topic)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ZoneRef
	for rows.Next() {
		var z ZoneRef
		var name sql.NullString
		if err := rows.Scan(&z.ID, &name); err != nil {
			return nil, err
		}
		z.Name = name.String
		out = append(out, z)
	}
	return out, rows.Err()
}
