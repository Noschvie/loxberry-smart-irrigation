// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Command devicesim simulates the devices and external services that the
// irrigation backend talks to, so that the API conformance tests never
// switch a real valve:
//
//   - Loxone Miniserver: HTTP virtual inputs (/dev/sps/io/...) with Basic auth
//   - Tasmota relays: MQTT cmnd/<device>/POWER<n> with stat feedback
//   - generic MQTT receiver: records every message on the broker
//   - weather providers: Open-Meteo, Nominatim and OpenWeatherMap over HTTPS
//     with a certificate of a CA that devicesim generates at start
//
// Tests steer the simulator and read what it received through the control
// API (see control.go). Configuration comes from environment variables with
// the prefix DEVICESIM_.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // the image has no zoneinfo; weather times use DEVICESIM_TIMEZONE
)

type config struct {
	controlAddr string
	loxoneAddr  string
	httpsAddr   string
	broker      string
	caFile      string
	timezone    *time.Location
	loxoneUser  string
	loxonePass  string
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func loadConfig() (config, error) {
	loc, err := time.LoadLocation(env("DEVICESIM_TIMEZONE", "Europe/Vienna"))
	if err != nil {
		return config{}, err
	}
	return config{
		controlAddr: env("DEVICESIM_CONTROL_ADDR", ":8080"),
		loxoneAddr:  env("DEVICESIM_LOXONE_ADDR", ":8081"),
		httpsAddr:   env("DEVICESIM_HTTPS_ADDR", ":443"),
		broker:      env("DEVICESIM_MQTT_BROKER", "mqtt://mosquitto:1883"),
		caFile:      env("DEVICESIM_CA_FILE", "/certs/ca.crt"),
		timezone:    loc,
		loxoneUser:  env("DEVICESIM_LOXONE_USERNAME", "conformance"),
		loxonePass:  env("DEVICESIM_LOXONE_PASSWORD", "conformance"),
	}, nil
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)
	if err := run(); err != nil {
		slog.Error("devicesim stopped", "err", err)
		os.Exit(1)
	}
}

// healthcheck is used by the container HEALTHCHECK: the simulator is ready
// once the MQTT subscriptions are active.
func healthcheck() int {
	resp, err := http.Get(env("DEVICESIM_HEALTH_URL", "http://127.0.0.1:8080/control/ready"))
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func run() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	certs, err := newCertificates(weatherHosts)
	if err != nil {
		return err
	}
	if err := certs.writeCA(cfg.caFile); err != nil {
		return err
	}

	st := newState()
	mq, err := startMQTT(ctx, cfg.broker, st)
	if err != nil {
		return err
	}

	servers := []*http.Server{
		{Addr: cfg.controlAddr, Handler: controlHandler(st, mq, certs)},
		{Addr: cfg.loxoneAddr, Handler: loxoneHandler(st, cfg.loxoneUser, cfg.loxonePass)},
		{
			Addr:      cfg.httpsAddr,
			Handler:   weatherHandler(st, cfg.timezone),
			TLSConfig: &tls.Config{Certificates: []tls.Certificate{certs.leaf}, MinVersion: tls.VersionTLS12},
		},
	}
	errc := make(chan error, len(servers))
	for _, s := range servers {
		go func() {
			slog.Info("listening", "addr", s.Addr)
			var err error
			if s.TLSConfig != nil {
				err = s.ListenAndServeTLS("", "")
			} else {
				err = s.ListenAndServe()
			}
			if !errors.Is(err, http.ErrServerClosed) {
				errc <- err
			}
		}()
	}

	select {
	case <-ctx.Done():
	case err = <-errc:
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, s := range servers {
		_ = s.Shutdown(shutdownCtx)
	}
	mq.disconnect(shutdownCtx)
	return err
}
