// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service
//
// Origin: Phylax Syslog Viewer (viewer/internal/web/static/theme.js).
// Smart Irrigation Viewer - theme before the first paint (A-2). Loaded as a
// blocking script in <head>, so the page never flashes light in dark mode.
// The stored choice (Light/Dark) wins; without one the system setting
// applies (Auto). app.js keeps it up to date and drives the theme control.
(() => {
	let choice = null;
	try {
		choice = localStorage.getItem("smart-irrigation-theme");
	} catch {
		// storage unavailable: follow the system
	}
	if (choice !== "light" && choice !== "dark") {
		choice = window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
	}
	document.documentElement.dataset.theme = choice;
})();
