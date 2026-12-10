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
	const oneDecimal = new Intl.NumberFormat(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1 });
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
		if (!response.ok || data?.success === false) {
			const error = new Error(data?.message || data?.error || `${labels.error} (${response.status})`);
			error.status = response.status;
			throw error;
		}
		return data;
	}

	function rainClass(sum) {
		if (sum < 0.5) return labels.rainDry;
		if (sum < 5) return labels.rainLight;
		if (sum < 15) return labels.rainModerate;
		return labels.rainHeavy;
	}

	const clock = date => date.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" });
	const dateTime = raw => {
		const date = new Date(raw || "");
		return Number.isNaN(date.getTime()) ? "—" : date.toLocaleString(locale, { dateStyle: "short", timeStyle: "short" });
	};

	function message(text) {
		const rows = el("[data-forecast-rows]");
		rows.replaceChildren();
		const row = document.createElement("tr");
		const cell = document.createElement("td");
		cell.colSpan = 6;
		cell.textContent = text;
		row.append(cell);
		rows.append(row);
	}

	function render(data) {
		const forecast = data.forecastHourly || {};
		const current = data.current || {};
		const times = Array.isArray(forecast.time) ? forecast.time : [];
		const fields = [
			["precipitation", " mm"],
			["precipitationProbability", " %"],
			["temperature", " °C"],
			["humidity", " %"],
			["windSpeed", " km/h"],
		];
		el("[data-forecast-location]").textContent = data.location || "—";
		el("[data-forecast-provider]").textContent = data.provider || "—";
		el("[data-forecast-data-time]").textContent = dateTime(data.timestamp);
		el("[data-forecast-temperature]").textContent = value(current.temperature, " °C");
		el("[data-forecast-humidity]").textContent = value(current.humidity, " %");
		el("[data-forecast-wind]").textContent = value(current.windSpeed, " km/h");
		el("[data-forecast-sum]").textContent = "—";
		const rows = el("[data-forecast-rows]");
		rows.replaceChildren();
		// Shared indices of time, precipitation and temperature (6.1);
		// entries without a valid time are left out, missing values stay
		// "—" and are never counted as 0.
		const entries = times.slice(0, 24).map((time, index) => ({ time: new Date(time), index }))
			.filter(item => !Number.isNaN(item.time.getTime()));
		if (!entries.length) {
			message(labels.noHourly);
			el("[data-forecast-analysis]").textContent = labels.noHourly;
			return;
		}
		let validRain = 0;
		let sum = 0;
		let first = null;
		let heaviest = null;
		for (const item of entries) {
			const row = document.createElement("tr");
			const time = document.createElement("th");
			time.scope = "row";
			time.textContent = clock(item.time);
			row.append(time);
			for (const [key, suffix] of fields) {
				const cell = document.createElement("td");
				const raw = forecast[key]?.[item.index];
				cell.textContent = value(raw, suffix);
				if (key === "precipitation" && number(raw)) {
					sum += raw;
					validRain++;
					if (!first && raw > 0.1) first = item;
					if (!heaviest || raw > heaviest.rain) heaviest = { ...item, rain: raw };
				}
				row.append(cell);
			}
			rows.append(row);
		}
		const complete = entries.length === 24 && validRain === 24;
		if (!validRain) {
			el("[data-forecast-analysis]").textContent = `${labels.rainAnalysis}: ${labels.noHourly}`;
			return;
		}
		el("[data-forecast-sum]").textContent = `${oneDecimal.format(sum)} mm${complete ? "" : ` · ${labels.rainPartial}`}`;
		// Analysis of the existing page (6.1) with the real times of the
		// entries instead of relative indices.
		const parts = [`${labels.rainSum} ${oneDecimal.format(sum)} mm`, rainClass(sum)];
		if (sum >= 0.5 && first) parts.push(labels.firstRain.replace("%s", clock(first.time)));
		if (heaviest && heaviest.rain > 5) {
			parts.push(labels.heaviestRain.replace("%s", `${oneDecimal.format(heaviest.rain)} mm`).replace("%s", clock(heaviest.time)));
		}
		if (!complete) parts.push(labels.rainPartial);
		el("[data-forecast-analysis]").textContent = `${labels.rainAnalysis}: ${parts.join(" · ")}`;
	}

	function fail(error) {
		// OpenWeatherMap has no hourly data: the backend answers 503 (6.1).
		const text = error.status === 503 ? labels.noHourly : (error.message || labels.unavailable);
		message(text);
		el("[data-forecast-analysis]").textContent = text;
	}

	async function run(refresh) {
		if (busy) return;
		busy = true;
		const button = el("[data-forecast-refresh]");
		button.disabled = true;
		const updated = el("[data-forecast-updated]");
		updated.textContent = labels.loading;
		let note = "";
		try {
			if (refresh) {
				// The backend may answer from its cache (4.4): no promise of
				// a new provider request.
				try {
					await request("/api/weather/refresh", {
						method: "POST",
						headers: { "X-CSRF-Token": labels.csrf },
					});
				} catch (error) {
					note = `${labels.refreshFailed}: ${error.message || labels.error}`;
				}
			}
			render(await request("/api/weather/forecast-hourly"));
			const analysis = el("[data-forecast-analysis]");
			if (note) analysis.textContent = `${note} · ${analysis.textContent}`;
			// Last update by this page (6.1), separate from the data time.
			updated.textContent = `${labels.updated}: ${new Date().toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit", second: "2-digit" })}`;
		} catch (error) {
			fail(error);
			updated.textContent = labels.unavailable;
		} finally {
			busy = false;
			button.disabled = false;
		}
	}

	el("[data-forecast-refresh]").addEventListener("click", () => run(true));
	run(false);
})();
