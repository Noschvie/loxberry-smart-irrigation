// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"strings"

	"github.com/a-h/templ"
)

// Shared UI components (plan step 5, spec 11.4 and 11.5). The views of
// steps 6 to 8 build on these instead of writing their own markup, so
// look, focus, touch size and labelling stay the same everywhere.

// ButtonVariant tells primary, neutral and destructive actions apart
// (11.5: at most one primary action per area, destructive ones distinct).
type ButtonVariant string

const (
	ButtonPrimary   ButtonVariant = "primary"
	ButtonSecondary ButtonVariant = "secondary"
	ButtonDanger    ButtonVariant = "danger"
)

// ButtonSpec describes a button. A button is type="button" unless Submit
// is set, so it never submits a form by accident.
type ButtonSpec struct {
	Variant  ButtonVariant
	Label    string
	Submit   bool
	Disabled bool
	// Attrs are further attributes, such as data-dialog-open or hx-*.
	Attrs templ.Attributes
}

func (b ButtonSpec) class() string {
	switch b.Variant {
	case ButtonPrimary, ButtonDanger:
		return "button button-" + string(b.Variant)
	default:
		return "button button-secondary"
	}
}

func (b ButtonSpec) buttonType() string {
	if b.Submit {
		return "submit"
	}
	return "button"
}

// StatusKind is the state a status badge shows. The badge always carries
// a text, so the state never depends on its color alone (11.4).
type StatusKind string

const (
	StatusGood    StatusKind = "good"
	StatusWarning StatusKind = "warning"
	StatusBad     StatusKind = "bad"
	StatusNeutral StatusKind = "neutral"
)

func statusClass(k StatusKind) string {
	switch k {
	case StatusGood, StatusWarning, StatusBad:
		return "status status-" + string(k)
	default:
		return "status status-neutral"
	}
}

// FieldSpec describes a labelled input. Hint and Error are tied to the
// input with aria-describedby; an Error also sets aria-invalid (11.4).
type FieldSpec struct {
	ID       string
	Name     string
	Label    string
	Type     string // text when empty
	Value    string
	Hint     string
	Error    string
	Disabled bool
	Required bool
}

func (f FieldSpec) inputType() string {
	if f.Type == "" {
		return "text"
	}
	return f.Type
}

func (f FieldSpec) hintID() string  { return f.ID + "-hint" }
func (f FieldSpec) errorID() string { return f.ID + "-error" }

func (f FieldSpec) describedBy() string {
	var ids []string
	if f.Hint != "" {
		ids = append(ids, f.hintID())
	}
	if f.Error != "" {
		ids = append(ids, f.errorID())
	}
	return strings.Join(ids, " ")
}

// DialogSpec describes a modal dialog. It opens from a button with
// DialogTrigger; app.js returns the focus to that button on close.
type DialogSpec struct {
	ID         string
	Title      string
	CloseLabel string
}

func (d DialogSpec) titleID() string { return d.ID + "-title" }

// DialogTrigger returns the attributes that make a button open the dialog.
func DialogTrigger(dialogID string) templ.Attributes {
	return templ.Attributes{"data-dialog-open": dialogID, "aria-haspopup": "dialog"}
}
