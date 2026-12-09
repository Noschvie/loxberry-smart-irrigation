// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func render(t *testing.T, c templ.Component) string {
	t.Helper()
	var b strings.Builder
	if err := c.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestButton(t *testing.T) {
	for _, tc := range []struct {
		spec ButtonSpec
		want string
	}{
		{ButtonSpec{Variant: ButtonPrimary, Label: "Start"}, `<button class="button button-primary" type="button">Start</button>`},
		{ButtonSpec{Variant: ButtonDanger, Label: "Stop", Disabled: true}, `<button class="button button-danger" type="button" disabled>Stop</button>`},
		{ButtonSpec{Label: "Save", Submit: true}, `<button class="button button-secondary" type="submit">Save</button>`},
		{ButtonSpec{Variant: "unknown", Label: "x"}, `<button class="button button-secondary" type="button">x</button>`},
		{ButtonSpec{Label: "<b>"}, `<button class="button button-secondary" type="button">&lt;b&gt;</button>`},
	} {
		if got := render(t, Button(tc.spec)); got != tc.want {
			t.Errorf("got  %s\nwant %s", got, tc.want)
		}
	}
	got := render(t, Button(ButtonSpec{Label: "Open", Attrs: DialogTrigger("d1")}))
	for _, want := range []string{`data-dialog-open="d1"`, `aria-haspopup="dialog"`, `type="button"`} {
		if !strings.Contains(got, want) {
			t.Errorf("dialog trigger lacks %s: %s", want, got)
		}
	}
}

// A badge always shows its text; unknown kinds fall back to neutral.
func TestStatusBadge(t *testing.T) {
	for kind, class := range map[StatusKind]string{
		StatusGood: "status-good", StatusWarning: "status-warning", StatusBad: "status-bad",
		StatusNeutral: "status-neutral", "other": "status-neutral",
	} {
		want := `<span class="status ` + class + `">Text</span>`
		if got := render(t, StatusBadge(kind, "Text")); got != want {
			t.Errorf("%s: got %s, want %s", kind, got, want)
		}
	}
}

// Label, hint and error belong to the input (11.4).
func TestTextField(t *testing.T) {
	got := render(t, TextField(FieldSpec{ID: "f", Name: "n", Label: "Dauer", Hint: "Minuten", Error: "Zu lang", Required: true}))
	for _, want := range []string{
		`<label for="f">Dauer</label>`,
		`id="f"`, `name="n"`, `type="text"`, `required`,
		`aria-invalid="true"`, `aria-describedby="f-hint f-error"`,
		`<span class="field-hint" id="f-hint">Minuten</span>`,
		`<span class="field-error" id="f-error">Zu lang</span>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("field lacks %s: %s", want, got)
		}
	}
	plain := render(t, TextField(FieldSpec{ID: "p", Label: "L", Type: "number"}))
	for _, unwanted := range []string{"aria-invalid", "aria-describedby", "name=", "disabled", "field-hint", "field-error"} {
		if strings.Contains(plain, unwanted) {
			t.Errorf("plain field has %s: %s", unwanted, plain)
		}
	}
	if !strings.Contains(plain, `type="number"`) {
		t.Errorf("type not kept: %s", plain)
	}
}

// The dialog is labelled by its title and closes without a request.
func TestDialog(t *testing.T) {
	got := render(t, Dialog(DialogSpec{ID: "d", Title: "Titel", CloseLabel: "Schließen"}))
	for _, want := range []string{
		`<dialog class="dialog" id="d" aria-labelledby="d-title">`,
		`<h2 id="d-title">Titel</h2>`,
		`<form method="dialog" class="dialog-actions">`,
		`type="submit">Schließen</button>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("dialog lacks %s: %s", want, got)
		}
	}
	for _, unwanted := range []string{"hx-", "action="} {
		if strings.Contains(got, unwanted) {
			t.Errorf("dialog contains %s: %s", unwanted, got)
		}
	}
}
