// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

(() => {
	const root = document.querySelector(".setup-page[data-base]");
	if (!root) return;
	const t = key => root.dataset[key];
	const base = t("base");
	const csrf = t("csrf");
	const locale = t("locale") === "en" ? "en-GB" : "de-AT";
	const state = { config: null, zones: [], sequences: [], weatherTested: "" };
	const $ = selector => root.querySelector(selector);
	const el = (tag, text, cls) => {
		const node = document.createElement(tag);
		if (text != null) node.textContent = text;
		if (cls) node.className = cls;
		return node;
	};

	async function request(path, options = {}) {
		const response = await fetch(`${base}${path}`, {
			credentials: "same-origin", cache: "no-store",
			...options,
			headers: { ...(options.headers || {}) },
		});
		if (response.status === 401) {
			const target = encodeURIComponent(`${location.pathname.replace(base, "")}${location.search}`);
			location.assign(`${base}/auth/login?return=${target}`);
			throw new Error("session ended");
		}
		let data;
		try { data = await response.json(); } catch { if (response.ok) throw new Error(t("error")); }
		if (!response.ok || data?.success === false) throw new Error(data?.message || data?.error || `${t("error")} (${response.status})`);
		return data;
	}

	function notify(message, failed = false) {
		const box = $("[data-feedback]");
		box.hidden = false;
		box.className = `dashboard-feedback${failed ? " is-error" : ""}`;
		box.textContent = message;
	}

	function inputField(form, key, title, type, value, attrs = {}) {
		const wrapper = el("div", null, "field");
		const id = `setup-${key}`;
		const label = el("label", title);
		label.htmlFor = id;
		const input = el("input");
		input.type = type;
		input.name = key;
		input.id = id;
		if (value != null) input.value = String(value);
		for (const [name, val] of Object.entries(attrs)) input.setAttribute(name, val);
		wrapper.append(label, input);
		form.append(wrapper);
		return input;
	}

	function selectField(form, key, title, options, value) {
		const wrapper = el("div", null, "field");
		const id = `setup-${key}`;
		const label = el("label", title);
		label.htmlFor = id;
		const select = el("select");
		select.name = key;
		select.id = id;
		for (const option of options) {
			const item = el("option", option.label);
			item.value = option.value;
			item.selected = option.value === value;
			select.append(item);
		}
		wrapper.append(label, select);
		form.append(wrapper);
		return select;
	}

	function checkboxField(form, key, title, checked) {
		const label = el("label", null, "setup-check");
		const input = el("input");
		input.type = "checkbox";
		input.name = key;
		input.checked = Boolean(checked);
		label.append(input, document.createTextNode(` ${title}`));
		form.append(label);
		return input;
	}

	function payloadWeather() {
		const form = $("[data-weather-form]");
		const value = name => form.elements.namedItem(name).value;
		return {
			provider: value("provider"),
			apiKey: value("apiKey").trim(),
			location: { latitude: Number(value("latitude")), longitude: Number(value("longitude")) },
			rain: { thresholdMm: Number(value("thresholdMm")), forecastDays: Number(value("forecastDays")) },
			temperature: { minimumCelsius: Number(value("minimumCelsius")) },
		};
	}

	function validWeather(weather) {
		return Number.isFinite(weather.location.latitude) && weather.location.latitude >= -90 && weather.location.latitude <= 90 &&
			Number.isFinite(weather.location.longitude) && weather.location.longitude >= -180 && weather.location.longitude <= 180 &&
			Number.isFinite(weather.rain.thresholdMm) && weather.rain.thresholdMm >= 0 &&
			Number.isInteger(weather.rain.forecastDays) && weather.rain.forecastDays >= 1 && weather.rain.forecastDays <= 5 &&
			Number.isFinite(weather.temperature.minimumCelsius);
	}

	function renderWeather(config) {
		const form = $("[data-weather-form]");
		form.replaceChildren();
		const weather = config.weather || {};
		const provider = selectField(form, "provider", t("provider"), [
			{ value: "open-meteo", label: "Open-Meteo" },
			{ value: "openweathermap", label: "OpenWeatherMap" },
		], weather.provider || "open-meteo");
		inputField(form, "apiKey", t("apiKey"), "password", "", { autocomplete: "new-password" }).placeholder =
			weather.apiKeyConfigured ? "••••••••" : "";
		const keyHint = el("p", t("apiKeyHint"), "field-hint");
		form.append(keyHint);
		const location = weather.location || {};
		const rain = weather.rain || {};
		const temperature = weather.temperature || {};
		inputField(form, "latitude", t("latitude"), "number", location.latitude ?? 50.1109, { min: "-90", max: "90", step: "any", required: "" });
		inputField(form, "longitude", t("longitude"), "number", location.longitude ?? 8.6821, { min: "-180", max: "180", step: "any", required: "" });
		inputField(form, "thresholdMm", t("threshold"), "number", rain.thresholdMm ?? 2, { min: "0", step: "0.1", required: "" });
		inputField(form, "forecastDays", t("forecastDays"), "number", rain.forecastDays ?? 1, { min: "1", max: "5", step: "1", required: "" });
		inputField(form, "minimumCelsius", t("minTemperature"), "number", temperature.minimumCelsius ?? 5, { step: "0.1", required: "" });
		const keyInput = form.elements.namedItem("apiKey");
		keyInput.hidden = provider.value !== "openweathermap";
		keyInput.closest(".field").hidden = provider.value !== "openweathermap";
		keyHint.hidden = provider.value !== "openweathermap";
		provider.addEventListener("change", () => {
			keyInput.closest(".field").hidden = provider.value !== "openweathermap";
			keyHint.hidden = provider.value !== "openweathermap";
			state.weatherTested = "";
		});
		form.addEventListener("input", () => { state.weatherTested = ""; }, { once: true });
	}

	function weatherPayload() {
		return {
			weather: payloadWeather(),
			zones: state.zones.map(zone => ({ id: zone.id, name: zone.name })),
		};
	}

	async function testWeather() {
		if (!$("[data-weather-form]").reportValidity()) return;
		const weather = payloadWeather();
		if (!validWeather(weather)) { notify(t("error"), true); return; }
		const button = $("[data-weather-test]");
		button.disabled = true;
		try {
			const result = await request("/api/weather/test", {
				method: "POST",
				headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
				body: JSON.stringify({ weather }),
			});
			state.weatherTested = JSON.stringify(weather);
			notify(`${t("weatherOk")}: ${result.currentTemperature ?? "—"} °C · ${result.forecastRainMm ?? "—"} mm`);
		} catch (error) { notify(`${t("error")}: ${error.message}`, true); }
		finally { button.disabled = false; }
	}

	async function saveWeather() {
		if (!$("[data-weather-form]").reportValidity()) return;
		const weather = payloadWeather();
		if (!validWeather(weather)) { notify(t("error"), true); return; }
		if (state.weatherTested !== JSON.stringify(weather)) { notify(t("weatherRequired"), true); return; }
		try {
			await request("/api/settings/config", {
				method: "POST",
				headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
				body: JSON.stringify(weatherPayload()),
			});
			state.config.weather = weather;
			notify(t("saveOk"));
			await loadZones();
		} catch (error) { notify(`${t("error")}: ${error.message}`, true); }
	}

	async function loadZones() {
		state.zones = await request("/api/zones");
		if (!Array.isArray(state.zones)) throw new Error(t("error"));
		const target = $("[data-zones]");
		target.replaceChildren();
		for (const zone of state.zones) {
			const row = el("div", null, "setup-zone-row");
			const name = inputField(row, `zone-name-${zone.id}`, t("zoneName"), "text", zone.name || "", { maxlength: "120" });
			name.dataset.zoneName = String(zone.id);
			const duration = inputField(row, `zone-duration-${zone.id}`, t("defaultDuration"), "number", zone.default_duration ?? 10, { min: "1", max: "120", step: "1" });
			duration.dataset.zoneDuration = String(zone.id);
			const remove = el("button", t("delete"), "button button-danger");
			remove.type = "button";
			remove.addEventListener("click", async () => {
				if (!window.confirm(`${t("deleteConfirm")} ${zone.name || `${t("zone")} ${zone.id}`}?`)) return;
				try {
					await request(`/api/zones/${encodeURIComponent(zone.id)}`, { method: "DELETE", headers: { "X-CSRF-Token": csrf } });
					await loadZones();
					notify(t("saveOk"));
				} catch (error) { notify(`${t("error")}: ${error.message}`, true); }
			});
			duration.addEventListener("change", async () => {
				const value = Number(duration.value);
				if (!duration.reportValidity() || !Number.isInteger(value) || value < 1 || value > 120) { notify(t("error"), true); return; }
				try {
					await request(`/api/zones/${encodeURIComponent(zone.id)}`, {
						method: "PUT", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
						body: JSON.stringify({ default_duration: value }),
					});
					zone.default_duration = value;
					notify(t("saveOk"));
				} catch (error) { notify(`${t("error")}: ${error.message}`, true); }
			});
			row.append(remove);
			target.append(row);
		}
		renderMoistureZones();
	}

	async function saveZoneNames() {
		if (!$("[data-weather-form]").reportValidity()) return;
		if (state.weatherTested !== JSON.stringify(payloadWeather())) {
			notify(t("weatherRequired"), true);
			return;
		}
		try {
			await request("/api/settings/config", {
				method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
				body: JSON.stringify({
					weather: payloadWeather(),
					zones: state.zones.map(zone => ({
						id: zone.id,
						name: $(`[data-zone-name="${CSS.escape(String(zone.id))}"]`).value,
					})),
				}),
			});
			state.zones.forEach(zone => {
				zone.name = $(`[data-zone-name="${CSS.escape(String(zone.id))}"]`).value;
			});
			state.config.weather = payloadWeather();
			renderMoistureZones();
			notify(t("saveOk"));
		} catch (error) { notify(`${t("error")}: ${error.message}`, true); }
	}

	function renderZoneCreate() {
		const form = $("[data-zone-create]");
		form.replaceChildren();
		inputField(form, "name", t("zoneName"), "text", "", { required: "", maxlength: "120" });
		inputField(form, "position", t("position"), "text", "unbekannt");
		inputField(form, "loxone_output", t("loxoneOutput"), "text", "");
		inputField(form, "default_duration", t("defaultDuration"), "number", 10, { min: "1", max: "120", step: "1", required: "" });
		selectField(form, "control_method", t("controlMethod"), [{ value: "loxone", label: "Loxone" }], "loxone");
		const submit = el("button", t("createZone"), "button button-primary");
		submit.type = "submit";
		const cancel = el("button", t("cancel"), "button button-secondary");
		cancel.type = "button";
		cancel.addEventListener("click", () => { form.hidden = true; });
		form.append(submit, cancel);
	}

	async function createZone(event) {
		event.preventDefault();
		if (!event.currentTarget.reportValidity()) return;
		const data = new FormData(event.currentTarget);
		try {
			await request("/api/zones", {
				method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
				body: JSON.stringify({
					name: data.get("name").trim(), position: data.get("position"),
					loxone_output: data.get("loxone_output"), control_method: data.get("control_method"),
					default_duration: Number(data.get("default_duration")),
				}),
			});
			event.currentTarget.reset();
			event.currentTarget.hidden = true;
			await loadZones();
			notify(t("addSuccess"));
		} catch (error) { notify(`${t("error")}: ${error.message}`, true); }
	}

	function renderSeasonal(rows) {
		const form = $("[data-seasonal-form]");
		form.replaceChildren();
		for (let month = 1; month <= 12; month++) {
			const row = Array.isArray(rows) ? rows.find(item => Number(item.month) === month) : null;
			const percentage = row && Number.isFinite(Number(row.factor)) ? Number(row.factor) * 100 : 100;
			const input = inputField(form, `factor-${month}`, t(`month${month}`), "number", percentage, { min: "0", max: "100", step: "1", required: "" });
			input.dataset.factor = String(month);
		}
	}

	async function saveSeasonal() {
		const form = $("[data-seasonal-form]");
		if (!form.reportValidity()) return;
		const inputs = [...form.querySelectorAll("[data-factor]")];
		const values = inputs.map(input => Number(input.value) / 100);
		if (values.length !== 12 || values.some(value => !Number.isFinite(value) || value < 0 || value > 1)) {
			notify(t("error"), true);
			return;
		}
		try {
			await request("/api/seasonal-factors/bulk", {
				method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
				body: JSON.stringify({ factors: values }),
			});
			notify(t("saveOk"));
		} catch (error) { notify(`${t("error")}: ${error.message}`, true); }
	}

	function renderDaily(config) {
		const form = $("[data-daily-form]");
		form.replaceChildren();
		checkboxField(form, "enabled", t("enabled"), config.enabled);
		inputField(form, "time", t("time"), "time", config.time || "04:00", { required: "" });
		selectField(form, "mode", t("mode"), [
			{ value: "zones", label: t("zonesMode") },
			{ value: "sequence", label: t("sequenceMode") },
		], config.mode || "zones");
		const sequence = selectField(form, "sequence_id", t("sequence"), state.sequences.map(item => ({ value: String(item.id), label: item.name })), config.sequence_id == null ? "" : String(config.sequence_id));
		sequence.insertBefore(new Option(t("not_configured"), ""), sequence.firstChild);
		const update = () => {
			const isSequence = form.elements.mode.value === "sequence";
			sequence.closest(".field").hidden = !isSequence;
			sequence.required = isSequence && form.elements.enabled.checked;
		};
		form.elements.mode.addEventListener("change", update);
		form.elements.enabled.addEventListener("change", update);
		update();
	}

	async function saveDaily() {
		const form = $("[data-daily-form]");
		if (!form.reportValidity()) return;
		const enabled = form.elements.enabled.checked;
		const mode = form.elements.mode.value;
		const sequenceID = form.elements.sequence_id.value;
		if (enabled && mode === "sequence" && !sequenceID) { notify(t("error"), true); return; }
		try {
			await request("/api/settings/daily-check", {
				method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
				body: JSON.stringify({
					enabled, time: form.elements.time.value, mode,
					sequence_id: mode === "sequence" && sequenceID ? sequenceID : null,
				}),
			});
			notify(t("saveOk"));
		} catch (error) { notify(`${t("error")}: ${error.message}`, true); }
	}

	function renderMqtt(config, status) {
		$("[data-mqtt-status]").textContent = `${t("mqttStatus")}: ${status.connected ? t("connected") : t("disconnected")} · ${status.broker || "—"}`;
		const form = $("[data-mqtt-form]");
		form.replaceChildren();
		inputField(form, "baseTopic", t("baseTopic"), "text", config.baseTopic || "irrigation", { required: "" });
	}

	async function saveMqtt() {
		const baseTopic = $("[data-mqtt-form]").elements.baseTopic.value.trim();
		if (!baseTopic) { notify(t("error"), true); return; }
		try {
			await request("/api/mqtt/config", {
				method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
				body: JSON.stringify({ baseTopic }),
			});
			notify(t("saveOk"));
			const status = await request("/api/mqtt/status");
			renderMqtt(state.config.mqtt, status);
		} catch (error) { notify(`${t("error")}: ${error.message}`, true); }
	}

	function renderMoistureZones() {
		const target = $("[data-moisture-zones]");
		target.replaceChildren(el("h3", t("moisture")));
		for (const zone of state.zones) {
			const row = el("div", null, "setup-zone-row");
			const title = el("strong", zone.name || `${t("zone")} ${zone.id}`);
			const sensor = zone.loxone_input || t("noSensor");
			const moisture = zone.moisture == null || zone.moisture_status === "missing" || zone.moisture_status === "invalid"
				? "—"
				: `${zone.moisture} %${zone.moisture_status === "stale" ? ` · ${t("stale")}` : ""}`;
			const detail = el("p", `${t("moisture")}: ${moisture} · ${sensor}`);
			const threshold = inputField(row, `threshold-${zone.id}`, t("moistureThreshold"), "number", zone.moisture_threshold ?? 30, { min: "0", max: "100", step: "1" });
			const optimal = inputField(row, `optimal-${zone.id}`, t("moistureOptimal"), "number", zone.moisture_optimal ?? 60, { min: "0", max: "100", step: "1" });
			const auto = checkboxField(row, `auto-${zone.id}`, t("autoWater"), zone.auto_water_enabled);
			const saveField = async (input, key, value) => {
				if (!input.reportValidity()) return;
				if (key !== "auto_water_enabled" && (!Number.isFinite(value) || value < 0 || value > 100)) {
					notify(t("error"), true);
					return;
				}
				input.disabled = true;
				try {
					await request(`/api/zones/${encodeURIComponent(zone.id)}`, {
						method: "PUT", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
						body: JSON.stringify({ [key]: value }),
					});
					notify(t("saveOk"));
				} catch (error) { notify(`${t("error")}: ${error.message}`, true); }
				finally { input.disabled = false; }
			};
			threshold.addEventListener("change", () => saveField(threshold, "moisture_threshold", Number(threshold.value)));
			optimal.addEventListener("change", () => saveField(optimal, "moisture_optimal", Number(optimal.value)));
			auto.addEventListener("change", () => saveField(auto, "auto_water_enabled", auto.checked ? 1 : 0));
			row.prepend(title, detail);
			target.append(row);
		}
		target.append(el("p", t("moistureHint"), "field-hint"));
	}

	async function load() {
		try {
			const [config, zones, sequences, winter, daily, seasonal, mqtt] = await Promise.all([
				request("/api/settings/config"), request("/api/zones"), request("/api/sequences"),
				request("/api/settings/winter-mode"), request("/api/settings/daily-check"),
				request("/api/seasonal-factors"), request("/api/mqtt/status"),
			]);
			state.config = config;
			state.zones = zones;
			state.sequences = sequences;
			renderWeather(config);
			$("[data-loxone-host]").textContent = `${t("host")}: ${config.loxone?.host || t("notConfigured")}`;
			$("[data-winter]").checked = Boolean(winter.enabled);
			renderSeasonal(seasonal);
			renderDaily(daily);
			renderMqtt(config.mqtt || {}, mqtt);
			await loadZones();
			$("[data-zones]").setAttribute("aria-busy", "false");
		} catch (error) {
			notify(`${t("error")}: ${error.message}`, true);
			$("[data-zones]").setAttribute("aria-busy", "false");
		}
	}

	$("[data-weather-test]").addEventListener("click", testWeather);
	$("[data-weather-save]").addEventListener("click", saveWeather);
	$("[data-zone-names-save]").addEventListener("click", saveZoneNames);
	$("[data-add-zone]").addEventListener("click", () => { $("[data-zone-create]").hidden = false; });
	$("[data-zone-create]").addEventListener("submit", createZone);
	$("[data-winter]").addEventListener("change", async event => {
		const checkbox = event.currentTarget;
		checkbox.disabled = true;
		try {
			await request("/api/settings/winter-mode", {
				method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
				body: JSON.stringify({ enabled: checkbox.checked }),
			});
			notify(t("saveOk"));
		} catch (error) {
			checkbox.checked = !checkbox.checked;
			notify(`${t("error")}: ${error.message}`, true);
		} finally { checkbox.disabled = false; }
	});
	$("[data-seasonal-save]").addEventListener("click", saveSeasonal);
	$("[data-daily-save]").addEventListener("click", saveDaily);
	$("[data-mqtt-save]").addEventListener("click", saveMqtt);
	$("[data-loxone-test]").addEventListener("click", async event => {
		event.currentTarget.disabled = true;
		try {
			await request("/api/setup/test-connection", { method: "POST", headers: { "X-CSRF-Token": csrf } });
			notify(t("connectionTest"));
		} catch (error) { notify(`${t("error")}: ${error.message}`, true); }
		finally { event.currentTarget.disabled = false; }
	});
	$("[data-export]").addEventListener("click", async event => {
		event.currentTarget.disabled = true;
		try {
			const result = await request("/api/backup/export", { method: "POST", headers: { "X-CSRF-Token": csrf } });
			$("[data-export-result]").textContent = result.saved_to || t("saveOk");
		} catch (error) { notify(`${t("error")}: ${error.message}`, true); }
		finally { event.currentTarget.disabled = false; }
	});
	renderZoneCreate();
	load();
})();
