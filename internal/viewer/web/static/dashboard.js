// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

(() => {
	const root = document.querySelector(".dashboard[data-base]");
	if (!root || root.classList.contains("rain-detail")) return;
	const labels = new Proxy(root.dataset, {
		get(target, property) {
			if (typeof property !== "string") return Reflect.get(target, property);
			const key = `label${property.charAt(0).toUpperCase()}${property.slice(1)}`;
			return target[property] ?? target[key];
		},
	});
	const base = labels.base;
	const locale = labels.locale === "en" ? "en-GB" : "de-AT";
	const el = (selector, scope = root) => scope.querySelector(selector);
	const all = (selector, scope = root) => [...scope.querySelectorAll(selector)];
	const text = (selector, value) => {
		const target = el(selector);
		if (target) target.textContent = value;
	};
	const number = value => typeof value === "number" && Number.isFinite(value);
	const formatter = new Intl.NumberFormat(locale, { maximumFractionDigits: 1 });
	const format = (value, suffix = "") => number(value) ? `${formatter.format(value)}${suffix}` : "—";
	const timestamp = value => {
		if (typeof value !== "string" || !value) return "—";
		const date = new Date(value);
		return Number.isNaN(date.getTime()) ? "—" : date.toLocaleString(locale, { dateStyle: "short", timeStyle: "short" });
	};
	const bool = value => value === true || value === 1 || value === "1";
	const state = { zones: [], config: null, weather: null, weatherStatus: null, socket: null, retry: null, live: false, winterEnabled: null };
	const zoneEvents = [];
	const pending = new Set();
	let eventSequence = 0;
	let zonesLoading = false;
	let weatherLoading = false;
	let statusesLoading = false;
	let feedbackTimer = null;
	let stopPending = false;
	let ended = false;
	let cleaned = false;
	const intervals = [];

	function badge(name, kind, value) {
		const item = el(`[data-status="${name}"]`);
		if (!item) return;
		item.className = `status status-${kind}`;
		item.textContent = value;
	}

	async function request(path, options = {}) {
		const response = await fetch(`${base}${path}`, {
			credentials: "same-origin",
			cache: "no-store",
			...options,
			headers: { ...(options.headers || {}) },
		});
		if (response.status === 401) {
			ended = true;
			const target = encodeURIComponent(`${window.location.pathname.replace(base, "")}${window.location.search}`);
			window.location.assign(`${base}/auth/login?return=${target}`);
			throw new Error("session ended");
		}
		let data = null;
		try {
			data = await response.json();
		} catch {
			if (response.ok) throw new Error(labels.error);
		}
		if (!response.ok || (data && data.success === false)) {
			const error = new Error(data?.message || data?.error || `${labels.error} (${response.status})`);
			error.status = response.status;
			error.data = data;
			throw error;
		}
		return data;
	}

	function showFeedback(message, isError = false) {
		const feedback = el("[data-feedback]");
		if (!feedback) return;
		window.clearTimeout(feedbackTimer);
		feedback.hidden = false;
		feedback.className = `dashboard-feedback${isError ? " is-error" : ""}`;
		feedback.textContent = message;
		feedbackTimer = window.setTimeout(() => { feedback.hidden = true; }, 8000);
	}

	function markRequestFailure(message) {
		badge("rest", "bad", labels.unavailable);
		showFeedback(message, true);
	}

	function relativeWatered(value) {
		if (value == null || value === "") return labels.never;
		const date = new Date(value);
		if (Number.isNaN(date.getTime())) return "—";
		const hours = Math.max(0, Math.floor((Date.now() - date.getTime()) / 3600000));
		if (hours < 1) return labels.justNow;
		if (hours < 24) return labels.hoursAgo.replace("%d", String(hours));
		return labels.daysAgo.replace("%d", String(Math.floor(hours / 24)));
	}

	function valveName(value) {
		if (typeof value !== "string" || !value) return "—";
		return value.replace("IrrigationValve", "V");
	}

	function renderZones() {
		const list = el("[data-zone-list]");
		const focused = list.contains(document.activeElement)
			? {
				id: document.activeElement.dataset.zoneId,
				action: document.activeElement.dataset.zoneAction,
			}
			: null;
		list.replaceChildren();
		list.setAttribute("aria-busy", String(zonesLoading));
		if (!Array.isArray(state.zones) || state.zones.length === 0) {
			const empty = document.createElement("p");
			empty.className = "dashboard-empty";
			empty.textContent = labels.noZones;
			list.append(empty);
			return;
		}
		for (const zone of state.zones) {
			const active = bool(zone.is_active);
			const card = document.createElement("article");
			card.className = "zone-card";
			const heading = document.createElement("div");
			heading.className = "zone-card-heading";
			const title = document.createElement("h3");
			title.textContent = zone.name || `${labels.zone} ${zone.id}`;
			const status = document.createElement("span");
			status.className = `status ${active ? "status-warning" : "status-neutral"}`;
			status.textContent = active ? labels.active : labels.inactive;
			heading.append(title, status);

			const details = document.createElement("dl");
			details.className = "zone-facts";
			const addFact = (label, value) => {
				const wrapper = document.createElement("div");
				const dt = document.createElement("dt");
				const dd = document.createElement("dd");
				dt.textContent = label;
				dd.textContent = value;
				wrapper.append(dt, dd);
				details.append(wrapper);
			};
			addFact(labels.valve, valveName(zone.loxone_output));
			addFact(labels.lastWatered, relativeWatered(zone.last_watered));
			addFact(labels.moisture, zone.moisture == null || zone.moisture_status === "missing" || zone.moisture_status === "invalid"
				? labels.notReported
				: `${format(zone.moisture, "%")}${zone.moisture_status === "stale" ? ` · ${labels.stale}` : ""}`);

			const action = document.createElement("button");
			action.className = `button ${active ? "button-secondary" : "button-primary"}`;
			action.type = "button";
			action.dataset.zoneAction = active ? "stop" : "start";
			action.dataset.zoneId = String(zone.id);
			action.disabled = pending.has(String(zone.id));
			action.textContent = action.disabled
				? (active ? labels.stopping : labels.starting)
				: (active ? labels.stop : labels.start);
			card.append(heading, details, action);
			list.append(card);
		}
		if (focused) {
			const replacement = all("[data-zone-action]", list).find(button =>
				button.dataset.zoneId === focused.id && button.dataset.zoneAction === focused.action);
			replacement?.focus({ preventScroll: true });
		}
	}

	function applyZoneEvent(message) {
		const data = message?.data || {};
		const zone = state.zones.find(item => String(item.id) === String(data.zone_id));
		if (!zone) return;
		if (message.type === "zone_update" && data.is_active != null) zone.is_active = data.is_active;
		if (message.type === "moisture_update" && data.moisture != null) {
			zone.moisture = data.moisture;
			zone.moisture_status = "valid";
		}
	}

	async function loadZones() {
		if (zonesLoading || ended) return;
		zonesLoading = true;
		const startedAt = eventSequence;
		renderZones();
		try {
			const zones = await request("/api/zones");
			if (!Array.isArray(zones)) throw new Error(labels.error);
			state.zones = zones;
			for (const event of zoneEvents) if (event.sequence > startedAt) applyZoneEvent(event.message);
			zoneEvents.length = 0;
			badge("rest", "good", labels.connected);
			text("[data-zone-updated]", `${labels.updated} ${new Date().toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" })}`);
		} catch (error) {
			if (!ended) markRequestFailure(error.message || labels.error);
		} finally {
			zonesLoading = false;
			renderZones();
		}
	}

	function weatherCondition(value) {
		const key = `wallCondition${String(value || "").split("_").map(part => part ? part[0].toUpperCase() + part.slice(1) : "").join("")}`;
		return labels[key] || value || labels.weatherUnknown;
	}

	function renderWeather(data) {
		state.weather = data;
		const current = data.current || {};
		const forecast = data.forecast || {};
		const history = data.history || {};
		text("[data-weather-icon]", current.emoji || current.icon || "—");
		text("[data-weather-temperature]", format(current.temperature, " °C"));
		text("[data-weather-description]", current.description || weatherCondition(current.condition));
		text("[data-weather-location]", data.location || "—");
		text("[data-weather-humidity]", format(current.humidity, " %"));
		text("[data-weather-wind]", format(current.windSpeed, " km/h"));
		text("[data-weather-rain-24]", format(history.rainLast24h, " mm"));
		text("[data-weather-rain-48]", format(history.rainLast48h, " mm"));
		text("[data-weather-provider]", data.provider || "—");
		text("[data-weather-updated]", `${labels.weatherUpdated}: ${timestamp(data.timestamp)}`);

		const rule = state.weatherStatus?.restriction;
		let ruleText = labels.weatherUnknown;
		if (rule && typeof rule.reason === "string") {
			const amount = format(rule.rainForecastMm, " mm");
			const threshold = format(rule.rainThresholdMm, " mm");
			const temp = format(rule.temperatureCelsius, " °C");
			const minimum = format(rule.minimumTemperatureCelsius, " °C");
			switch (rule.reason) {
			case "none": ruleText = labels.weatherHealthy; break;
			case "rain": ruleText = labels.weatherRain.replace("%s", amount).replace("%s", threshold); break;
			case "temperature": ruleText = labels.weatherTemperature.replace("%s", temp).replace("%s", minimum); break;
			case "setup_incomplete": case "invalid_settings": ruleText = labels.weatherSetup; break;
			case "no_data": case "invalid_data": ruleText = labels.weatherNoData; break;
			case "stale_data": ruleText = labels.weatherStale.replace("%s", timestamp(rule.staleAfter)); break;
			default: ruleText = labels.weatherUnknown;
			}
		}
		text("[data-weather-rule]", ruleText);

		const warning = el("[data-rain-warning]");
		const threshold = state.config?.rainThresholdMm;
		const rain = number(forecast.rainAmountForecastMm)
			? forecast.rainAmountForecastMm
			: forecast.rainAmountNext24h;
		if (number(threshold) && number(rain) && rain >= threshold) {
			warning.hidden = false;
			const days = state.config.forecastDays;
			warning.textContent = labels.rainWarning
				.replace("%s", format(rain, " mm"))
				.replace("%s", number(days) ? String(days) : "—")
				.replace("%s", format(threshold, " mm"));
		} else {
			warning.hidden = true;
			warning.textContent = "";
		}
		renderHourly(data.forecastHourly);
		renderDailyPeriods(forecast);
	}

	function renderHourly(hourly) {
		const target = el("[data-hourly-bars]");
		target.replaceChildren();
		const times = Array.isArray(hourly?.time) ? hourly.time : [];
		const precipitation = Array.isArray(hourly?.precipitation) ? hourly.precipitation : [];
		const entries = times.slice(0, 24).map((value, index) => ({
			time: new Date(value),
			rain: precipitation[index],
		})).filter(item => !Number.isNaN(item.time.getTime()));
		if (!entries.length) {
			text("[data-rain-summary]", labels.forecastUnknown);
			const empty = document.createElement("p");
			empty.className = "field-hint";
			empty.textContent = labels.forecastEmpty;
			target.append(empty);
			return;
		}
		const available = entries.map(item => item.rain).filter(number);
		const sum = available.reduce((total, value) => total + value, 0);
		const complete = entries.length === 24 && available.length === 24;
		const summary = rainClass(sum);
		text("[data-rain-summary]", available.length
			? `${labels.rainSum}: ${format(sum, " mm")} · ${labels[summary]}${complete ? "" : ` · ${labels.rainPartial}`}`
			: `${labels.forecastUnknown} · ${labels.rainPartial}`);
		for (const item of entries) {
			const figure = document.createElement("div");
			figure.className = "hourly-bar";
			const time = document.createElement("span");
			time.className = "hourly-bar-time";
			time.textContent = item.time.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" });
			const value = document.createElement("span");
			value.className = "hourly-bar-value";
			value.textContent = format(item.rain, " mm");
			const progress = document.createElement("progress");
			progress.max = 15;
			if (number(item.rain)) progress.value = Math.min(item.rain, progress.max);
			else progress.removeAttribute("value");
			progress.setAttribute("aria-label", `${time.textContent}: ${value.textContent}`);
			figure.append(time, progress, value);
			target.append(figure);
		}
	}

	function rainClass(sum) {
		if (sum < 0.5) return "rainDry";
		if (sum < 5) return "rainLight";
		if (sum < 15) return "rainModerate";
		return "rainHeavy";
	}

	function renderDailyPeriods(forecast) {
		const target = el("[data-daily-periods]");
		target.replaceChildren();
		const periods = Array.isArray(forecast.dailyPeriods) ? forecast.dailyPeriods.slice(0, 3) : null;
		if (periods) {
			for (const [index, period] of periods.entries()) {
				const card = document.createElement("article");
				card.className = "daily-period";
				const heading = document.createElement("h4");
				heading.textContent = period.start && period.end
					? `${timestamp(period.start)} – ${timestamp(period.end)}`
					: `${index * 24}–${(index + 1) * 24} h`;
				const value = document.createElement("p");
				value.textContent = period.available && number(period.rainProbability)
					? `${formatter.format(period.rainProbability)} %`
					: labels.forecastUnknown;
				if (number(period.hours) && period.hours < 24) value.textContent += ` · ${labels.rainPartial}`;
				card.append(heading, value);
				target.append(card);
			}
		}
		if (!target.childElementCount) target.textContent = labels.forecastUnknown;
	}

	async function loadWeather() {
		if (weatherLoading || ended) return;
		weatherLoading = true;
		try {
			if (!state.config) {
				try {
					state.config = await request("/dashboard/weather-config");
				} catch (error) {
					showFeedback(`${labels.weatherUnknown}: ${error.message || labels.error}`, true);
				}
			}
			const data = await request("/api/weather/complete");
			try {
				state.weatherStatus = await request("/api/weather/status");
				const status = state.weatherStatus.status;
				const statusLabel = {
					healthy: labels.weatherHealthy,
					degraded: labels.weatherDegraded,
					unavailable: labels.weatherUnavailable,
					suspended: labels.weatherSuspended,
				}[status] || labels.weatherUnknown;
				badge("weather", status === "healthy" ? "good" : status === "degraded" ? "warning" : "bad", statusLabel);
			} catch {
				state.weatherStatus = null;
				badge("weather", "neutral", labels.weatherUnknown);
			}
			renderWeather(data);
		} catch (error) {
			badge("weather", "bad", labels.weatherUnavailable);
			text("[data-weather-description]", labels.noWeather);
			text("[data-weather-rule]", labels.weatherUnknown);
			text("[data-rain-summary]", labels.unavailable);
			text("[data-daily-periods]", labels.unavailable);
			el("[data-hourly-bars]").replaceChildren();
			showFeedback(error.message || labels.weatherUnavailable, true);
		} finally {
			weatherLoading = false;
		}
	}

	async function loadStatuses() {
		if (statusesLoading || ended) return;
		statusesLoading = true;
		const [mqtt, winter] = await Promise.allSettled([
			request("/api/mqtt/status"),
			request("/api/settings/winter-mode"),
		]);
		if (mqtt.status === "fulfilled") {
			const connected = bool(mqtt.value.connected);
			const enabled = bool(mqtt.value.enabled);
			badge("mqtt", connected ? "good" : enabled ? "warning" : "neutral",
				!enabled ? labels.mqttDisabled : connected ? labels.mqttConnected : labels.mqttDisconnected);
		} else badge("mqtt", "neutral", labels.unavailable);
		if (winter.status === "fulfilled") {
			const enabled = bool(winter.value.enabled);
			badge("winter", enabled ? "warning" : "good", enabled ? labels.winterEnabled : labels.winterDisabled);
			if (enabled && state.winterEnabled !== true) showFeedback(labels.winterActive);
			state.winterEnabled = enabled;
		} else badge("winter", "neutral", labels.unavailable);
		statusesLoading = false;
	}

	async function zoneAction(button) {
		const id = button.dataset.zoneId;
		const action = button.dataset.zoneAction;
		if (!id || pending.has(id)) return;
		pending.add(id);
		renderZones();
		try {
			const options = {
				method: "POST",
				headers: { [ "X-CSRF-Token" ]: labels.csrf },
			};
			if (action === "start") {
				options.headers["Content-Type"] = "application/json";
				options.body = "{}";
			}
			await request(`/api/zones/${encodeURIComponent(id)}/${action}`, options);
			if (state.live) badge("websocket", "good", labels.connected);
			showFeedback(`${labels.zone} ${id}: ${action === "start" ? labels.start : labels.stop}`);
		} catch (error) {
			if (!ended) showFeedback(`${labels.zoneFailed}: ${error.message || labels.error}`, true);
		} finally {
			pending.delete(id);
			renderZones();
			window.setTimeout(loadZones, 2000);
		}
	}

	async function stopAll(button) {
		if (stopPending || ended) return;
		stopPending = true;
		button.disabled = true;
		try {
			const result = await request("/api/operations/stop-all", {
				method: "POST",
				headers: { "X-CSRF-Token": labels.csrf },
			});
			const zonesStopped = Number(result.zones_stopped) || 0;
			const sequencesStopped = Number(result.sequences_stopped) || 0;
			const message = zonesStopped === 0 && sequencesStopped === 0
				? labels.stopNone
				: labels.stopResult.replace("%d", String(zonesStopped)).replace("%d", String(sequencesStopped));
			showFeedback(message);
			el("#stop-all-dialog").close();
			window.setTimeout(loadZones, 2000);
		} catch (error) {
			if (!ended) {
				const result = error.data;
				const partial = result && (number(result.zones_stopped) || number(result.sequences_stopped))
					? ` ${labels.stopResult.replace("%d", String(Number(result.zones_stopped) || 0)).replace("%d", String(Number(result.sequences_stopped) || 0))}`
					: "";
				showFeedback(`${labels.stopFailed}: ${error.message || labels.error}${partial}`, true);
			}
		} finally {
			stopPending = false;
			button.disabled = false;
			window.setTimeout(loadZones, 2000);
		}
	}

	function connect() {
		if (ended || document.hidden || (state.socket && state.socket.readyState <= WebSocket.OPEN)) return;
		window.clearTimeout(state.retry);
		const url = new URL(`${base}/ws`, window.location.href);
		url.protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
		const socket = new WebSocket(url);
		state.socket = socket;
		socket.addEventListener("open", () => {
			if (socket !== state.socket || ended) return;
			state.live = true;
			badge("websocket", "good", labels.connected);
			loadZones();
		});
		socket.addEventListener("message", event => {
			try {
				const message = JSON.parse(event.data);
				if (message.type === "zone_update" || message.type === "moisture_update") {
					zoneEvents.push({ sequence: ++eventSequence, message });
					applyZoneEvent(message);
					renderZones();
				} else if (message.type === "zone_error") {
					const data = message.data || {};
					showFeedback(`${labels.zoneFailed}: ${data.error || data.zone_name || labels.error}`, true);
					loadZones();
				}
			} catch (error) {
				showFeedback(`${labels.error}: ${error.message}`, true);
			}
		});
		socket.addEventListener("close", event => {
			if (socket !== state.socket) return;
			state.socket = null;
			state.live = false;
			badge("websocket", "warning", labels.disconnected);
			if (event.code === 1008) {
				ended = true;
				const target = encodeURIComponent(`${window.location.pathname.replace(base, "")}${window.location.search}`);
				window.location.assign(`${base}/auth/login?return=${target}`);
				return;
			}
			if (!ended && !document.hidden) {
				loadZones();
				state.retry = window.setTimeout(connect, 5000);
			}
		});
		socket.addEventListener("error", () => {
			badge("websocket", "warning", labels.disconnected);
		});
	}

	function resume() {
		if (ended || document.hidden) return;
		if (state.socket) {
			const previous = state.socket;
			state.socket = null;
			previous.close();
		}
		loadZones();
		loadWeather();
		loadStatuses();
		connect();
	}

	function cleanup() {
		if (cleaned) return;
		cleaned = true;
		ended = true;
		for (const interval of intervals) window.clearInterval(interval);
		window.clearTimeout(state.retry);
		window.clearTimeout(feedbackTimer);
		if (state.socket) {
			const socket = state.socket;
			state.socket = null;
			socket.close();
		}
		document.removeEventListener("visibilitychange", resume);
		document.removeEventListener("htmx:beforeSwap", onBeforeSwap);
		window.removeEventListener("pageshow", onPageShow);
		window.removeEventListener("online", resume);
	}

	function onBeforeSwap(event) {
		const target = event.detail?.target;
		if (target === document.body || target === root || target?.contains(root)) cleanup();
	}

	function onPageShow(event) {
		if (event.persisted) resume();
	}

	root.addEventListener("click", event => {
		const button = event.target instanceof Element ? event.target.closest("button") : null;
		if (!button) return;
		if (button.matches("[data-zone-action]")) zoneAction(button);
		else if (button.matches("[data-global-stop-confirm]")) stopAll(button);
	});

	badge("rest", "neutral", labels.loading);
	badge("websocket", "neutral", labels.loading);
	badge("weather", "neutral", labels.loading);
	badge("mqtt", "neutral", labels.loading);
	badge("winter", "neutral", labels.loading);
	resume();
	intervals.push(window.setInterval(loadZones, 30000));
	intervals.push(window.setInterval(loadWeather, 300000));
	intervals.push(window.setInterval(loadStatuses, 30000));
	document.addEventListener("visibilitychange", resume);
	document.addEventListener("htmx:beforeSwap", onBeforeSwap);
	window.addEventListener("pageshow", onPageShow);
	window.addEventListener("online", resume);
})();
