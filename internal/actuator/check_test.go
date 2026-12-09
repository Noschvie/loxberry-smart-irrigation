// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package actuator

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/Noschvie/loxberry-smart-irrigation/internal/appconfig"
)

func TestLoxoneURL(t *testing.T) {
	for host, want := range map[string]string{
		"192.168.1.50":          "http://192.168.1.50/dev/cfg/api",
		"lox:8080":              "http://lox:8080/dev/cfg/api",
		"http://lox:8080/":      "http://lox:8080/dev/cfg/api",
		"https://lox.example":   "https://lox.example/dev/cfg/api",
		" http://lox/prefix/  ": "http://lox/prefix/dev/cfg/api",
	} {
		u, err := loxoneURL(host, "/dev/cfg/api")
		if err != nil || u.String() != want {
			t.Errorf("%q: %v %v, want %s", host, u, err, want)
		}
	}
	if _, err := loxoneURL("http://", "/x"); err == nil {
		t.Error("URL without host accepted")
	}
}

func TestLoxoneCheck(t *testing.T) {
	status := 200
	l, _ := loxone(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dev/cfg/api" {
			t.Errorf("path %s", r.URL.Path)
		}
		w.WriteHeader(status)
	})
	if err := l.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	for code, want := range map[int]string{
		401: "Ungültige Zugangsdaten (Benutzername/Passwort falsch)",
		403: "Zugriff verweigert (Berechtigungen prüfen)",
		404: "Miniserver antwortete mit Status 404",
	} {
		status = code
		if err := l.Check(context.Background()); err == nil || err.Error() != want {
			t.Errorf("%d: %v", code, err)
		}
	}
	l.Config = func() appconfig.Loxone { return appconfig.Loxone{Host: "h", Username: "u"} }
	if err := l.Check(context.Background()); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("without password: %v", err)
	}
}

func TestProbe(t *testing.T) {
	hub := NewFeedbackHub()
	pub := &fakePub{connected: true}
	pub.device = func(topic string, payload []byte) {
		if topic == "cmnd/dev/POWER2" && len(payload) == 0 {
			for _, r := range ParseStat("stat/dev/POWER2", []byte("OFF")) {
				hub.Report(r)
			}
		}
	}
	on, err := Probe(context.Background(), pub, hub, "dev", 2, 200*time.Millisecond)
	if err != nil || on {
		t.Fatalf("Probe = %v, %v", on, err)
	}
	if _, err := Probe(context.Background(), pub, hub, "dev", 1, 50*time.Millisecond); !errors.Is(err, ErrNoAnswer) {
		t.Fatalf("silent relay: %v", err)
	}
	pub.connected = false
	if _, err := Probe(context.Background(), pub, hub, "dev", 2, 50*time.Millisecond); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("not connected: %v", err)
	}
}
