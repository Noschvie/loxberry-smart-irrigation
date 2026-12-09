// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package clock

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestFakeTimers(t *testing.T) {
	start := time.Date(2026, 6, 1, 6, 0, 0, 0, time.UTC)
	f := NewFake(start)
	t1 := f.NewTimer(2 * time.Minute)
	t2 := f.NewTimer(time.Minute)
	t3 := f.NewTimer(3 * time.Minute)
	if !t3.Stop() || t3.Stop() {
		t.Fatal("Stop: want true once")
	}
	f.Advance(90 * time.Second)
	select {
	case at := <-t2.C():
		if !at.Equal(start.Add(time.Minute)) {
			t.Fatalf("fired at %v", at)
		}
	default:
		t.Fatal("timer due after 1 min did not fire")
	}
	select {
	case <-t1.C():
		t.Fatal("timer due after 2 min fired early")
	default:
	}
	f.Advance(time.Minute)
	<-t1.C()
	if f.Pending() != 0 {
		t.Fatalf("pending %d", f.Pending())
	}
	if t1.Stop() {
		t.Fatal("Stop of a fired timer returned true")
	}
	if !f.Now().Equal(start.Add(150 * time.Second)) {
		t.Fatalf("Now = %v", f.Now())
	}
}

func TestSleep(t *testing.T) {
	f := NewFake(time.Now())
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { done <- Sleep(ctx, f, time.Hour) }()
	wctx, wcancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer wcancel()
	if err := f.WaitTimers(wctx, 1); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Sleep = %v, want cancelled", err)
	}
	if f.Pending() != 0 {
		t.Fatal("timer of a cancelled sleep is still pending")
	}

	go func() { done <- Sleep(context.Background(), f, time.Minute) }()
	if err := f.WaitTimers(wctx, 1); err != nil {
		t.Fatal(err)
	}
	f.Advance(time.Minute)
	if err := <-done; err != nil {
		t.Fatalf("Sleep = %v", err)
	}
	if err := Sleep(context.Background(), Real{}, 0); err != nil {
		t.Fatal(err)
	}
}
