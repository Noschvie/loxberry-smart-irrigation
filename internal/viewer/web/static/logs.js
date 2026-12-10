// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

(() => {
	let activeRoot = null;
	let refreshTimer = null;

	// logKind classifies a line by the text markers of specification 6.2,
	// in their order and case-sensitive as the existing GUI does: "INFO" is
	// a marker, "Information" or "errors=0" are not.
	function logKind(line) {
		if (line.includes("ERROR") || line.includes("❌") || line.includes("Fehler")) return "error";
		if (line.includes("WARN") || line.includes("⚠️")) return "warning";
		if (line.includes("SUCCESS") || line.includes("✅")) return "success";
		if (line.includes("INFO") || line.includes("📡") || line.includes("🌤️")) return "info";
		return "";
	}

	function stopAutoRefresh() {
		if (refreshTimer !== null) window.clearInterval(refreshTimer);
		refreshTimer = null;
	}

	function init() {
		const root = document.querySelector(".logs-page[data-base]");
		if (root === activeRoot) return;
		stopAutoRefresh();
		activeRoot = root;
		if (!root) return;

		const labels = root.dataset;
		const list = root.querySelector("[data-log-list]");
		const feedback = root.querySelector("[data-feedback]");
		const lines = root.querySelector("[data-lines]");
		const filter = root.querySelector("[data-filter]");
		const auto = root.querySelector("[data-auto]");
		let allLogs = [];
		let pending = false;

		function showStatus(message, error = false) {
			feedback.textContent = message;
			feedback.classList.toggle("is-error", error);
		}

		function render(entries) {
			list.replaceChildren();
			if (entries.length === 0) {
				const empty = document.createElement("p");
				empty.className = "logs-empty";
				empty.textContent = labels.labelEmpty;
				list.append(empty);
				return;
			}
			const fragment = document.createDocumentFragment();
			for (const line of entries) {
				const row = document.createElement("div");
				const kind = logKind(line);
				row.className = `log-line${kind ? ` log-${kind}` : ""}`;
				row.textContent = line;
				fragment.append(row);
			}
			list.append(fragment);
			list.scrollTop = list.scrollHeight;
		}

		function renderFiltered() {
			const query = filter.value.trim().toLocaleLowerCase();
			render(allLogs.filter(line => line.toLocaleLowerCase().includes(query)));
			showStatus(`${allLogs.length} ${labels.labelLines}`);
		}

		async function refresh() {
			if (pending || activeRoot !== root) return;
			pending = true;
			showStatus(labels.labelLoading);
			try {
				try {
					const response = await fetch(`${labels.base}/api/logs?lines=${encodeURIComponent(lines.value)}`, {
						credentials: "same-origin",
						cache: "no-store",
					});
					if (response.status === 401) {
						const target = encodeURIComponent(`${window.location.pathname.replace(labels.base, "")}${window.location.search}`);
						window.location.assign(`${labels.base}/auth/login?return=${target}`);
						return;
					}
					if (!response.ok) {
						showStatus(`${labels.labelLoadFailed} (${response.status})`, true);
						return;
					}
					let data;
					try {
						data = await response.json();
					} catch {
						showStatus(labels.labelLoadFailed, true);
						return;
					}
					if (data?.success !== true || !Array.isArray(data.logs) || !data.logs.every(line => typeof line === "string")) {
						showStatus(labels.labelLoadFailed, true);
						return;
					}
					allLogs = data.logs;
					renderFiltered();
				} catch {
					showStatus(labels.labelConnectionFailed, true);
				}
			} finally {
				pending = false;
			}
		}

		root.querySelector("[data-refresh]").addEventListener("click", refresh);
		lines.addEventListener("change", refresh);
		filter.addEventListener("input", renderFiltered);
		root.querySelector("[data-clear]").addEventListener("click", () => {
			list.replaceChildren();
			const message = document.createElement("p");
			message.className = "logs-empty";
			message.textContent = labels.labelClearMessage;
			list.append(message);
			showStatus(labels.labelClearMessage);
		});
		auto.addEventListener("change", () => {
			stopAutoRefresh();
			if (auto.checked) refreshTimer = window.setInterval(refresh, 5000);
		});
		refresh();
	}

	document.addEventListener("DOMContentLoaded", init);
	document.addEventListener("htmx:afterSettle", init);
	document.addEventListener("htmx:beforeSwap", () => {
		if (!document.querySelector(".logs-page[data-base]")) {
			stopAutoRefresh();
			activeRoot = null;
		}
	});
})();
