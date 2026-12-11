// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service
//
// Smart Irrigation Viewer - browser scripts. Origin of the theme control and
// the menu handling: Phylax Syslog Viewer (viewer/internal/web/static/app.js).

// Theme (A-1, A-5): the segmented control Light / Dark / Auto in the user
// menu. Light and Dark are stored in localStorage; Auto removes the key and
// follows the system (prefers-color-scheme), also when it changes while the
// page is open. The menu is rendered with Auto pressed; sync() marks the
// stored choice after every load and boosted navigation.
(() => {
	const root = document.documentElement;
	const key = "smart-irrigation-theme";
	const system = window.matchMedia("(prefers-color-scheme: dark)");
	const stored = () => {
		try {
			const value = localStorage.getItem(key);
			return value === "light" || value === "dark" ? value : "auto";
		} catch {
			return "auto";
		}
	};
	const apply = () => {
		const choice = stored();
		root.dataset.theme = choice === "auto" ? (system.matches ? "dark" : "light") : choice;
		for (const button of document.querySelectorAll("[data-theme-choice]")) {
			button.setAttribute("aria-pressed", String(button.dataset.themeChoice === choice));
		}
		for (const note of document.querySelectorAll("[data-theme-note]")) note.hidden = choice !== "auto";
	};

	apply();
	document.addEventListener("DOMContentLoaded", apply);
	document.addEventListener("htmx:afterSettle", apply);
	system.addEventListener("change", apply);
	document.addEventListener("click", (event) => {
		const target = event.target;
		if (!(target instanceof Element)) return;
		const button = target.closest("[data-theme-choice]");
		if (button) {
			try {
				if (button.dataset.themeChoice === "auto") localStorage.removeItem(key);
				else localStorage.setItem(key, button.dataset.themeChoice);
			} catch {
				// storage unavailable: the choice lasts for this page only
				root.dataset.theme = button.dataset.themeChoice === "auto" ? (system.matches ? "dark" : "light") : button.dataset.themeChoice;
				return;
			}
			apply();
			return;
		}
		// Dialogs (11.4, V04): showModal keeps the focus inside, Escape and
		// form method="dialog" close without a request; the focus goes back
		// to the button that opened the dialog.
		const trigger = target.closest("[data-dialog-open]");
		if (!(trigger instanceof HTMLElement)) return;
		const dialog = document.getElementById(trigger.dataset.dialogOpen);
		if (!(dialog instanceof HTMLDialogElement) || dialog.open) return;
		dialog.addEventListener("close", () => {
			if (trigger.isConnected) trigger.focus();
		}, { once: true });
		dialog.showModal();
	});
})();

// Boosted navigation replaces the page inside the shell; start its own
// scroll container at the top just as a full page navigation does.
document.addEventListener("htmx:afterSwap", (event) => {
	if (event.detail.target !== document.body) return;
	const main = document.querySelector(".main-content");
	if (main) main.scrollTop = 0;
});

// Menus (S-4): <details data-menu> opens without JavaScript; this closes it
// on Escape (focus back on its button) and on a click outside it.
(() => {
	const openMenus = () => document.querySelectorAll("details[data-menu][open]");
	document.addEventListener("keydown", (event) => {
		if (event.key !== "Escape") return;
		for (const menu of openMenus()) {
			menu.open = false;
			menu.querySelector("summary")?.focus();
		}
	});
	document.addEventListener("click", (event) => {
		const target = event.target;
		for (const menu of openMenus()) {
			if (!(target instanceof Node) || !menu.contains(target)) menu.open = false;
		}
	});
})();
