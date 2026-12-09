// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package webfrontend embeds the pages the backend serves besides the API,
// as the Node backend does with express.static: the old web GUI (html, at
// /), the wall panel (/wall-panel), icons (/static) and the OpenAPI
// document with Swagger UI (/docs). They stay until the viewer replaces
// them (plan 5.7).
package webfrontend

import "embed"

// FS holds the directories html, wall-panel, static and docs.
//
//go:embed html wall-panel static docs
var FS embed.FS
