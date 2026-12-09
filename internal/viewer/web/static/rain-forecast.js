// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

(() => {
	const root = document.querySelector(".rain-detail[data-base]");
	if (!root) return;
	const labels = new Proxy(root.dataset, {
		get(target, property) {
			if (typeof property !== "string") return Reflect.get(target, property);
			const key = `label${property.charAt(0).toUpperCase()}${property.slice(1)}`;
			return target[property] ?? target[key];
		},
	});
	const base = labels.base;
	const locale = labels.locale === "en" ? "en-GB" : "de-AT";
	const format = new Intl.NumberFormat(locale, { maximumFractionDigits: 1 });
	const number = value => typeof value === "number" && Number.isFinite(value);
	const value = (item, suffix = "") => number(item) ? `${format.format(item)}${suffix}` : "—";
	const el = selector => root.querySelector(selector);
	let busy = false;

	async function request(path, options = {}) {
		const response = await fetch(`${base}${path}`, {
			credentials: "same-origin",
			cache: "no-store",
			...options,
			headers: { ...(options.headers || {}) },
		});
		if (response.status === 401) {
			const target = encodeURIComponent(`${window.location.pathname.replace(base, "")}${window.location.search}`);
			window.location.assign(`${base}/auth/login?return=${target}`);
			throw new Error(labels.error);
		}
		let data = null;
		try {
			data = await response.json();
		} catch {
			if (response.ok) throw new Error(labels.error);
		}
		if (!response.ok || data?.success === false) throw new Error(data?.message || data?.error || `${labels.error} (${response.status})`);
		return data;
	}

	function rainClass(sum) {
		if (sum < 0.5) return labels.rainDry;
		if (sum < 5) return labels.rainLight;
		if (sum < 15) return labels.rainModerate;
		return labels.rainHeavy;
	}

	function render(data) {
		const forecast = data.forecastHourly || {};
		const times = Array.isArray(forecast.time) ? forecast.time : [];
		const fields = [
			["precipitation", labels.rain, " mm"],
			["precipitationProbability", labels.probability, " %"],
			["temperature", labels.temperature, " °C"],
			["humidity", labels.humidity, " %"],
			["windSpeed", labels.wind, " km/h"],
		];
		const rows = el("[data-forecast-rows]");
		rows.replaceChildren();
		const entries = times.slice(0, 24).map((time, index) => ({ time: new Date(time), index }))
			.filter(item => !Number.isNaN(item.time.getTime()));
		if (!entries.length) {
			const row = document.createElement("tr");
			const cell = document.createElement("td");
			cell.colSpan = 6;
			cell.textContent = labels.noHourly;
			row.append(cell);
			rows.append(row);
			el("[data-forecast-analysis]").textContent = labels.noHourly;
			return;
		}
		let validRain = 0;
		let sum = 0;
		for (const item of entries) {
			const row = document.createElement("tr");
			const time = document.createElement("th");
			time.scope = "row";
			time.textContent = item.time.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" });
			row.append(time);
			for (const [key] of fields) {
				const cell = document.createElement("td");
				const raw = forecast[key]?.[item.index];
				const suffix = fields.find(field => field[0] === key)?.[2] || "";
				cell.textContent = value(raw, suffix);
				if (key === "precipitation" && number(raw)) {
					sum += raw;
					validRain++;
				}
				row.append(cell);
			}
			rows.append(row);
		}
		const complete = entries.length === 24 && validRain === 24;
		const analysis = validRain
			? `${labels.rainAnalysis}: ${labels.rainSum} ${value(sum, " mm")} · ${rainClass(sum)}${complete ? "" : ` · ${labels.rainPartial}`}`
			: `${labels.rainAnalysis}: ${labels.noHourly}`;
		el("[data-forecast-analysis]").textContent = analysis;
		el("[data-forecast-location]").textContent = data.location || "—";
		el("[data-forecast-provider]").textContent = data.provider || "—";
		const updated = new Date(data.timestamp || "");
		el("[data-forecast-updated]").textContent = `${labels.updated}: ${Number.isNaN(updated.getTime()) ? "—" : updated.toLocaleString(locale, { dateStyle: "short", timeStyle: "short" })}`;
	}

	async function load() {
		if (busy) return;
		busy = true;
		const button = el("[data-forecast-refresh]");
		button.disabled = true;
		el("[data-forecast-updated]").textContent = labels.loading;
		try {
			render(await request("/api/weather/forecast-hourly"));
		} catch (error) {
			const rows = el("[data-forecast-rows]");
			rows.replaceChildren();
			const row = document.createElement("tr");
			const cell = document.createElement("td");
			cell.colSpan = 6;
			cell.textContent = error.message || labels.unavailable;
			row.append(cell);
			rows.append(row);
			el("[data-forecast-analysis]").textContent = labels.unavailable;
			el("[data-forecast-updated]").textContent = labels.unavailable;
		} finally {
			busy = false;
			button.disabled = false;
		}
	}

	async function refresh() {
		if (busy) return;
		busy = true;
		const button = el("[data-forecast-refresh]");
		button.disabled = true;
		el("[data-forecast-updated]").textContent = labels.loading;
		try {
			await request("/api/weather/refresh", {
				method: "POST",
				headers: { "X-CSRF-Token": labels.csrf },
			});
			render(await request("/api/weather/forecast-hourly"));
		} catch (error) {
			const rows = el("[data-forecast-rows]");
			rows.replaceChildren();
			const row = document.createElement("tr");
			const cell = document.createElement("td");
			cell.colSpan = 6;
			cell.textContent = error.message || labels.unavailable;
			row.append(cell);
			rows.append(row);
			el("[data-forecast-analysis]").textContent = labels.unavailable;
			el("[data-forecast-updated]").textContent = labels.unavailable;
		} finally {
			busy = false;
			button.disabled = false;
		}
	}

	el("[data-forecast-refresh]").addEventListener("click", refresh);
	load();
})();
