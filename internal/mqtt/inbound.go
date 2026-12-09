// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package mqtt

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// zoneTopic returns the zone id of <base>/<kind>/zone/<id>.
func zoneTopic(base, kind, topic string) (int64, bool) {
	rest, ok := strings.CutPrefix(topic, base+"/"+kind+"/zone/")
	if !ok || rest == "" || strings.Contains(rest, "/") {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// leadingNumber matches what JavaScript parseFloat reads.
var leadingNumber = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?`)

// parseFloatJS is JavaScript parseFloat: the leading number of s.
func parseFloatJS(s string) (float64, bool) {
	m := leadingNumber.FindString(strings.TrimLeft(s, " \t\r\n"))
	if m == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(m, 64)
	return f, err == nil
}

// ParseMoisture reads <base>/moisture/zone/<id> with the moisture in
// percent as payload.
func ParseMoisture(base string, m Message) (zoneID int64, value float64, ok bool) {
	id, ok := zoneTopic(base, "moisture", m.Topic)
	if !ok {
		return 0, 0, false
	}
	v, ok := parseFloatJS(string(m.Payload))
	return id, v, ok
}

// Commands of <base>/command/zone/<id>.
const (
	CommandStart = "start"
	CommandStop  = "stop"
)

// ParseCommand reads <base>/command/zone/<id> with "start" or "stop" (any
// case) as payload.
func ParseCommand(base string, m Message) (zoneID int64, command string, ok bool) {
	id, ok := zoneTopic(base, "command", m.Topic)
	if !ok {
		return 0, "", false
	}
	cmd := strings.ToLower(strings.TrimSpace(string(m.Payload)))
	if cmd != CommandStart && cmd != CommandStop {
		return id, cmd, false
	}
	return id, cmd, true
}

// ParseSensor reads tele/<device>/SENSOR with a top-level "Moisture"
// value, as the Node backend does.
func ParseSensor(m Message) (device string, moisture float64, ok bool) {
	parts := strings.Split(m.Topic, "/")
	if len(parts) != 3 || parts[0] != "tele" || parts[2] != "SENSOR" || parts[1] == "" {
		return "", 0, false
	}
	var data map[string]any
	if json.Unmarshal(m.Payload, &data) != nil {
		return "", 0, false
	}
	switch v := data["Moisture"].(type) {
	case float64:
		return parts[1], v, true
	case string:
		f, ok := parseFloatJS(v)
		return parts[1], f, ok
	}
	return "", 0, false
}
