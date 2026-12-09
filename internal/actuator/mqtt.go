// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package actuator

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// PublishTimeout limits the wait for the broker's acknowledgement.
const PublishTimeout = 5 * time.Second

// GenericMQTT publishes the valve state to the control topic of the zone
// with QoS 1. The broker acknowledges the message; the device reports
// nothing, so a success has NoFeedback.
type GenericMQTT struct {
	Pub Publisher
	// Now returns the time of the json payload.
	Now func() time.Time
}

// Payload returns the message for format (text, json or binary) as the
// Node backend sends it.
func Payload(format string, z Zone, on bool, now time.Time) []byte {
	switch format {
	case "json":
		b, _ := json.Marshal(struct {
			State     string `json:"state"`
			Zone      string `json:"zone"`
			Timestamp string `json:"timestamp"`
		}{onOff(on), z.Name, now.UTC().Format("2006-01-02T15:04:05.000Z")})
		return b
	case "binary":
		if on {
			return []byte("1")
		}
		return []byte("0")
	default:
		return []byte(onOff(on))
	}
}

// Switch publishes the command.
func (g *GenericMQTT) Switch(ctx context.Context, z Zone, on bool) (Result, error) {
	if strings.TrimSpace(z.MQTTTopic) == "" {
		return Result{}, fmt.Errorf("MQTT: %w", ErrNoTarget)
	}
	if !g.Pub.Connected() {
		return Result{}, ErrNotConnected
	}
	now := time.Now
	if g.Now != nil {
		now = g.Now
	}
	ctx, cancel := context.WithTimeout(ctx, PublishTimeout)
	defer cancel()
	if err := g.Pub.Publish(ctx, z.MQTTTopic, Payload(z.MQTTFormat, z, on, now()), 1, z.MQTTRetain); err != nil {
		return Result{}, fmt.Errorf("MQTT: %w", err)
	}
	return Result{Feedback: NoFeedback}, nil
}
