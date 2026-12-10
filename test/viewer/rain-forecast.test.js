// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../../internal/viewer/web/static/rain-forecast.js"), "utf8");

class Node {
	constructor(tag = "div") {
		this.tagName = tag.toUpperCase();
		this.children = [];
		this._text = "";
		this.listeners = {};
		this.disabled = false;
	}
	append(...nodes) { this.children.push(...nodes); }
	replaceChildren(...nodes) { this.children = nodes; this._text = ""; }
	get textContent() { return this._text + this.children.map(node => node.textContent).join(""); }
	set textContent(value) { this._text = String(value); this.children = []; }
	addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
	click() { for (const fn of this.listeners.click || []) fn({}); }
}

const labels = {
	base: "",
	locale: "en",
	csrf: "csrf-test",
	labelError: "Request failed",
	labelLoading: "Loading",
	labelUnavailable: "Unavailable",
	labelUpdated: "Updated",
	labelRainSum: "Total",
	labelRainDry: "Dry",
	labelRainLight: "Light rain",
	labelRainModerate: "Moderate rain",
	labelRainHeavy: "Heavy rain",
	labelRainPartial: "partial data",
	labelAnalysis: "Analysis",
	labelNoHourly: "No hourly data for this provider",
	labelFirstRain: "First precipitation from %s",
	labelHeaviestRain: "heaviest %s at %s",
	labelRefreshFailed: "Refresh failed",
};

const selectors = [
	"[data-forecast-rows]", "[data-forecast-analysis]", "[data-forecast-updated]",
	"[data-forecast-location]", "[data-forecast-provider]", "[data-forecast-data-time]",
	"[data-forecast-temperature]", "[data-forecast-humidity]", "[data-forecast-wind]",
	"[data-forecast-sum]", "[data-forecast-refresh]",
];

function response(data, status = 200) {
	return { status, ok: status >= 200 && status < 300, json: async () => data };
}

function hourly(rain) {
	const start = Date.UTC(2026, 11, 9, 0, 0);
	return {
		time: rain.map((_, i) => new Date(start + i * 3600000).toISOString()),
		precipitation: rain,
		temperature: rain.map(() => 5),
	};
}

function setup(routes) {
	const nodes = new Map(selectors.map(selector => [selector, new Node(selector === "[data-forecast-refresh]" ? "button" : "div")]));
	const root = { dataset: { ...labels }, querySelector: selector => nodes.get(selector) || null };
	const document = {
		querySelector: selector => selector === ".rain-detail[data-base]" ? root : null,
		createElement: tag => new Node(tag),
	};
	const calls = [];
	const fetch = async (url, options = {}) => {
		calls.push({ url, options });
		const route = routes[`${options.method || "GET"} ${url}`];
		if (!route) throw new Error(`unexpected request ${url}`);
		return route();
	};
	const window = { location: { pathname: "/rain", search: "", assign() {} } };
	vm.runInNewContext(source, { document, window, fetch, Intl, Date, Number, String, Error, Array, Math });
	return { nodes, calls };
}

async function settle() {
	for (let i = 0; i < 20; i++) await new Promise(resolve => setImmediate(resolve));
}

test("hourly forecast shows current values, analysis with real times and keeps missing values", async () => {
	const rain = Array.from({ length: 24 }, (_, i) => (i === 3 ? 0.4 : i === 5 ? 6 : i === 7 ? null : 0));
	const { nodes } = setup({
		"GET /api/weather/forecast-hourly": () => response({
			forecastHourly: hourly(rain),
			current: { temperature: 7.5, humidity: 80, windSpeed: 12 },
			location: "Garden",
			provider: "open-meteo",
			timestamp: "2026-12-09T00:00:00Z",
		}),
	});
	await settle();
	assert.equal(nodes.get("[data-forecast-location]").textContent, "Garden");
	assert.equal(nodes.get("[data-forecast-temperature]").textContent, "7.5 °C");
	assert.equal(nodes.get("[data-forecast-humidity]").textContent, "80 %");
	assert.equal(nodes.get("[data-forecast-wind]").textContent, "12 km/h");
	assert.equal(nodes.get("[data-forecast-sum]").textContent, "6.4 mm · partial data");
	assert.equal(nodes.get("[data-forecast-rows]").children.length, 24);
	assert.equal(nodes.get("[data-forecast-rows]").children[7].children[1].textContent, "—");
	const analysis = nodes.get("[data-forecast-analysis]").textContent;
	assert.match(analysis, /Total 6\.4 mm · Moderate rain/);
	const first = new Date(Date.UTC(2026, 11, 9, 3)).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });
	const heaviest = new Date(Date.UTC(2026, 11, 9, 5)).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });
	assert.match(analysis, new RegExp(`First precipitation from ${first}`));
	assert.match(analysis, new RegExp(`heaviest 6\\.0 mm at ${heaviest}`));
	assert.match(analysis, /partial data$/);
	assert.match(nodes.get("[data-forecast-updated]").textContent, /^Updated: /);
	assert.equal(nodes.get("[data-forecast-refresh]").disabled, false);
});

test("503 without hourly data is shown as unavailable detail, not as an empty forecast", async () => {
	const { nodes } = setup({
		"GET /api/weather/forecast-hourly": () => response({ success: false, error: "Stündliche Vorhersagedaten nicht verfügbar" }, 503),
	});
	await settle();
	assert.equal(nodes.get("[data-forecast-analysis]").textContent, "No hourly data for this provider");
	assert.equal(nodes.get("[data-forecast-rows]").textContent, "No hourly data for this provider");
	assert.equal(nodes.get("[data-forecast-updated]").textContent, "Unavailable");
	assert.equal(nodes.get("[data-forecast-sum]").textContent, "");
});

test("manual refresh posts once with CSRF, then loads the hourly forecast", async () => {
	const { nodes, calls } = setup({
		"GET /api/weather/forecast-hourly": () => response({ forecastHourly: hourly(Array(24).fill(0)), current: {} }),
		"POST /api/weather/refresh": () => response({ success: true }),
	});
	await settle();
	nodes.get("[data-forecast-refresh]").click();
	await settle();
	const posts = calls.filter(call => call.url === "/api/weather/refresh");
	assert.equal(posts.length, 1);
	assert.equal(posts[0].options.headers["X-CSRF-Token"], "csrf-test");
	assert.equal(calls.filter(call => call.url === "/api/weather/forecast-hourly").length, 2);
	assert.match(nodes.get("[data-forecast-analysis]").textContent, /Total 0\.0 mm · Dry$/);
});
