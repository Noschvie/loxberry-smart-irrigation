// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../../internal/viewer/web/static/dashboard.js"), "utf8");

class Events {
	constructor() { this.listeners = {}; }
	addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
	removeEventListener(type, fn) { this.listeners[type] = (this.listeners[type] || []).filter(item => item !== fn); }
	dispatch(type, event = {}) { for (const fn of this.listeners[type] || []) fn(event); }
}

class Element extends Events {
	constructor(tag = "div", dataset = {}) {
		super();
		this.tagName = tag.toUpperCase();
		this.dataset = dataset;
		this.children = [];
		this.attributes = {};
		this._text = "";
		this.hidden = false;
		this.disabled = false;
		this.className = "";
		this.classList = { contains: () => false };
	}
	append(...nodes) { this.children.push(...nodes); }
	replaceChildren(...nodes) { this.children = nodes; this._text = ""; }
	setAttribute(key, value) { this.attributes[key] = String(value); }
	removeAttribute(key) { delete this.attributes[key]; }
	get textContent() { return this._text + this.children.map(node => node.textContent).join(""); }
	set textContent(value) { this._text = String(value); this.children = []; }
	get childElementCount() { return this.children.length; }
	matches(selector) {
		if (selector === "button") return this.tagName === "BUTTON";
		if (selector === "[data-zone-action]") return Boolean(this.dataset.zoneAction);
		if (selector === "[data-global-stop-confirm]") return Object.hasOwn(this.dataset, "globalStopConfirm");
		if (selector === "[data-dialog-open]") return Boolean(this.dataset.dialogOpen);
		return false;
	}
	closest(selector) { return this.matches(selector) ? this : null; }
	contains(target) { return this === target || this.children.some(child => child.contains(target)); }
	querySelectorAll(selector) {
		return this.children.flatMap(child => [
			...(child.matches(selector) ? [child] : []),
			...child.querySelectorAll(selector),
		]);
	}
	querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
	focus() { this.ownerDocument.activeElement = this; }
}

class WebSocket extends Events {
	static OPEN = 1;
	static CONNECTING = 0;
	constructor() { super(); this.readyState = WebSocket.CONNECTING; }
	close() { this.readyState = 3; this.dispatch("close", { code: 1000 }); }
}

const baseLabels = {
	labelError: "Request failed",
	labelLoading: "Loading",
	labelUnavailable: "Unavailable",
	labelStale: "Stale",
	labelConnected: "Connected",
	labelDisconnected: "Disconnected",
	labelUpdated: "Updated",
	labelZone: "Zone",
	labelActive: "Active",
	labelInactive: "Inactive",
	labelNoZones: "No zones",
	labelStart: "Start",
	labelStop: "Stop",
	labelStarting: "Starting",
	labelStopping: "Stopping",
	labelLastWatered: "Last watered",
	labelNever: "Never",
	labelJustNow: "Just now",
	labelHoursAgo: "%d hours ago",
	labelDaysAgo: "%d days ago",
	labelMoisture: "Moisture",
	labelNotReported: "Not reported",
	labelValve: "Valve",
	labelStopResult: "%d zones and %d sequences stopped",
	labelStopNone: "No active zones or sequences",
	labelStopFailed: "Stop failed",
	labelZoneFailed: "Zone action failed",
	labelWinterActive: "Winter lock active",
	labelWeatherUnknown: "Weather status unknown",
	labelWeatherHealthy: "Weather rules report no restriction",
	labelWeatherDegraded: "Weather degraded",
	labelWeatherUnavailable: "Weather unavailable",
	labelWeatherSuspended: "Weather suspended",
	labelWeatherUpdated: "Weather updated",
	labelWeatherSetup: "Weather setup incomplete",
	labelWeatherNoData: "No weather data",
	labelWeatherStale: "Weather stale since %s",
	labelWeatherRain: "Rain %s >= %s",
	labelWeatherTemperature: "Temperature %s below %s",
	labelWeatherRulesOnly: "Weather rules only",
	labelRainWarning: "Rain warning %s in %s days (threshold %s)",
	labelRainSum: "Total",
	labelRainDry: "Dry",
	labelRainLight: "Light rain",
	labelRainModerate: "Moderate rain",
	labelRainHeavy: "Heavy rain",
	labelRainPartial: "partial data",
	labelForecastUnknown: "Not reported",
	labelHumidity: "Humidity",
	labelWind: "Wind",
	labelProvider: "Provider",
	labelMqttConnected: "Connected",
	labelMqttDisconnected: "Disconnected",
	labelMqttDisabled: "Disabled",
	labelWinterEnabled: "Active",
	labelWinterDisabled: "Inactive",
	labelForecastEmpty: "Hourly data unavailable",
	labelNoWeather: "Weather unavailable",
	labelCsrf: "csrf-test",
	labelRain24: "Rain 24 h",
	labelRain48: "Rain 48 h",
	labelWeatherTitle: "Weather",
	labelNext24h: "Next 24 hours",
	labelPeriodForecast: "Forecast period",
	wallConditionClear: "Clear",
	wallConditionPartlyCloudy: "Partly cloudy",
	wallConditionCloudy: "Cloudy",
	wallConditionFog: "Fog",
	wallConditionDrizzle: "Drizzle",
	wallConditionRain: "Rain",
	wallConditionSnow: "Snow",
	wallConditionThunderstorm: "Thunderstorm",
	wallConditionUnknown: "Unknown",
};

function response(data, status = 200) {
	return { status, ok: status >= 200 && status < 300, json: async () => data };
}

function setup({ missingFinalRain = false } = {}) {
	const root = new Element("div", { base: "", locale: "en", ...baseLabels });
	const nodes = new Map();
	const add = (selector, tag = "div", dataset = {}) => {
		const node = new Element(tag, dataset);
		node.ownerDocument = document;
		nodes.set(selector, node);
		root.append(node);
		return node;
	};
	const document = new Events();
	document.hidden = false;
	document.activeElement = new Element("body");
	document.body = new Element("body");
	document.body.ownerDocument = document;
	document.createElement = tag => {
		const node = new Element(tag);
		node.ownerDocument = document;
		return node;
	};
	const dialog = add("#stop-all-dialog");
	dialog.close = () => { dialog.closed = true; };
	for (const name of ["rest", "websocket", "weather", "mqtt", "winter"]) {
		add(`[data-status="${name}"]`, "span", { status: name });
	}
	for (const selector of [
		"[data-zone-list]", "[data-zone-updated]", "[data-feedback]",
		"[data-weather-icon]", "[data-weather-temperature]", "[data-weather-description]",
		"[data-weather-location]", "[data-weather-humidity]", "[data-weather-wind]",
		"[data-weather-rain-24]", "[data-weather-rain-48]", "[data-weather-provider]",
		"[data-weather-updated]", "[data-weather-rule]", "[data-rain-warning]",
		"[data-rain-summary]", "[data-hourly-bars]", "[data-daily-periods]",
	]) add(selector);
	root.querySelector = selector => nodes.get(selector) || Element.prototype.querySelector.call(root, selector);
	root.querySelectorAll = selector => Element.prototype.querySelectorAll.call(root, selector);
	document.querySelector = selector => selector === ".dashboard[data-base]" ? root : null;

	const calls = [];
	const fetch = async (url, options = {}) => {
		calls.push({ url, options });
		if (url === "/api/zones" && options.method !== "POST") {
			return response([{ id: 1, name: "Bed", is_active: 0, loxone_output: "IrrigationValve1", moisture: 0 }]);
		}
		if (url === "/dashboard/weather-config") return response({ rainThresholdMm: 2, forecastDays: 1 });
		if (url === "/api/weather/complete") {
			const now = Date.now();
			return response({
				current: { temperature: 18, humidity: 45, windSpeed: 3, condition: "clear", emoji: "☀️" },
				forecast: { rainAmountForecastMm: 3, dailyPeriods: [] },
				forecastHourly: {
					time: Array.from({ length: 24 }, (_, i) => new Date(now + i * 3600000).toISOString()),
					precipitation: Array.from({ length: 24 }, (_, i) => missingFinalRain && i === 23 ? null : 0.2),
				},
				location: "Test garden",
				provider: "test",
				timestamp: new Date(now).toISOString(),
			});
		}
		if (url === "/api/weather/status") {
			return response({ status: "healthy", restriction: { reason: "rain", rainForecastMm: 3, rainThresholdMm: 2 } });
		}
		if (url === "/api/mqtt/status") return response({ enabled: true, connected: true });
		if (url === "/api/settings/winter-mode") return response({ enabled: false });
		if (url === "/api/zones/1/start") return response({ success: true });
		if (url === "/api/operations/stop-all") return response({ success: true, zones_stopped: 1, sequences_stopped: 0 });
		throw new Error(`unexpected request ${url}`);
	};

	const location = { href: "http://viewer/", pathname: "/", search: "", assign() {} };
	let timer = 0;
	const window = Object.assign(new Events(), {
		location,
		matchMedia: () => ({ matches: false }),
		setInterval: () => ++timer,
		clearInterval() {},
		setTimeout: () => ++timer,
		clearTimeout() {},
	});
	vm.runInNewContext(source, {
		document, window, fetch, WebSocket, Element, URL, Intl, Date,
		Number, String, Set, Error, console,
	});
	return { root, nodes, calls, document };
}

async function settle() {
	for (let i = 0; i < 8; i++) await new Promise(resolve => setImmediate(resolve));
}

test("dashboard loads zones and weather data with explicit status and rain warning", async () => {
	const { nodes } = setup();
	await settle();
	assert.match(nodes.get("[data-zone-list]").textContent, /Bed/);
	assert.match(nodes.get("[data-zone-list]").textContent, /0%/);
	assert.match(nodes.get("[data-weather-description]").textContent, /Clear/);
	assert.equal(nodes.get("[data-weather-provider]").textContent, "test");
	assert.equal(nodes.get("[data-rain-warning]").hidden, false);
	assert.match(nodes.get("[data-rain-summary]").textContent, /Total: 4\.8 mm/);
	assert.equal(nodes.get('[data-status="rest"]').textContent, "Connected");
	assert.equal(nodes.get('[data-status="weather"]').textContent, "Weather rules report no restriction");
	assert.equal(nodes.get('[data-status="mqtt"]').textContent, "Connected");
	assert.equal(nodes.get('[data-status="winter"]').textContent, "Inactive");
});

test("missing hourly rain stays unavailable and marks the total partial", async () => {
	const { nodes } = setup({ missingFinalRain: true });
	await settle();
	assert.match(nodes.get("[data-rain-summary]").textContent, /4\.6 mm.*partial data/);
	const bars = nodes.get("[data-hourly-bars]").children;
	assert.equal(bars[23].children[2].textContent, "—");
});

test("zone and global stop actions use CSRF and the specified endpoints", async () => {
	const { root, nodes, calls } = setup();
	await settle();
	const zoneButton = nodes.get("[data-zone-list]").querySelector("[data-zone-action]");
	assert.equal(zoneButton.dataset.zoneAction, "start");
	root.dispatch("click", { target: zoneButton });
	await settle();
	const start = calls.find(call => call.url === "/api/zones/1/start");
	assert.equal(start.options.method, "POST");
	assert.equal(start.options.body, "{}");
	assert.equal(start.options.headers["X-CSRF-Token"], "csrf-test");

	const stopButton = new Element("button", { globalStopConfirm: "" });
	root.dispatch("click", { target: stopButton });
	await settle();
	const stop = calls.find(call => call.url === "/api/operations/stop-all");
	assert.equal(stop.options.method, "POST");
	assert.equal(stop.options.headers["X-CSRF-Token"], "csrf-test");
	assert.equal(nodes.get("#stop-all-dialog").closed, true);
});
