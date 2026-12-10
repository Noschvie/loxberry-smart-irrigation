// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../../internal/viewer/web/static/logs.js"), "utf8");

class Element {
	constructor(dataset = {}) {
		this.dataset = dataset;
		this.children = [];
		this.listeners = {};
		this.className = "";
		this.value = "";
		this.checked = false;
		this.scrollHeight = 99;
		this.scrollTop = 0;
		this.attributes = {};
		this.classList = {
			toggle: (name, enabled) => {
				const classes = new Set(this.className.split(/\s+/).filter(Boolean));
				if (enabled) classes.add(name);
				else classes.delete(name);
				this.className = [...classes].join(" ");
			},
		};
	}
	addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
	dispatch(type, event = {}) { for (const fn of this.listeners[type] || []) fn(event); }
	append(...nodes) {
		for (const node of nodes) {
			if (node.isFragment) this.children.push(...node.children);
			else this.children.push(node);
		}
	}
	replaceChildren(...nodes) { this.children = []; this.append(...nodes); }
	setAttribute(key, value) { this.attributes[key] = value; }
	get textContent() { return (this._text || "") + this.children.map(node => node.textContent).join(""); }
	set textContent(value) { this._text = String(value); this.children = []; }
}

function harness(logs) {
	const root = new Element({
		base: "/irrigation",
		labelLines: "lines",
		labelEmpty: "No matches",
		labelLoading: "Loading",
		labelLoadFailed: "Load failed",
		labelConnectionFailed: "Connection failed",
		labelClearMessage: "View cleared",
	});
	const list = new Element();
	const feedback = new Element();
	const lines = new Element();
	lines.value = "100";
	const filter = new Element();
	const auto = new Element();
	const refresh = new Element();
	const clear = new Element();
	const parts = {
		"[data-log-list]": list,
		"[data-feedback]": feedback,
		"[data-lines]": lines,
		"[data-filter]": filter,
		"[data-auto]": auto,
		"[data-refresh]": refresh,
		"[data-clear]": clear,
	};
	root.querySelector = selector => parts[selector];

	const documentListeners = {};
	const intervals = new Map();
	let nextInterval = 1;
	const requests = [];
	const document = {
		querySelector: () => root,
		createElement: () => new Element(),
		createDocumentFragment: () => Object.assign(new Element(), { isFragment: true }),
		addEventListener(type, fn) { (documentListeners[type] ||= []).push(fn); },
	};
	const window = {
		location: { pathname: "/irrigation/logs", search: "", assign: value => { window.location.redirect = value; } },
		setInterval(fn, delay) { const id = nextInterval++; intervals.set(id, { fn, delay }); return id; },
		clearInterval(id) { intervals.delete(id); },
	};
	const context = {
		document,
		window,
		encodeURIComponent,
		fetch: async url => {
			requests.push(url);
			return { status: 200, ok: true, json: async () => ({ success: true, logs, count: logs.length }) };
		},
	};
	vm.runInNewContext(source, context);
	documentListeners.DOMContentLoaded[0]();
	return { root, list, feedback, lines, filter, auto, refresh, clear, intervals, requests, documentListeners };
}

test("logs load in order, classify markers, filter locally, and clear only the view", async () => {
	const logs = [
		"INFO started",
		"WARN ERROR has error precedence",
		"✅ ready",
		'<img alt="log">',
	];
	const ui = harness(logs);
	await new Promise(resolve => setImmediate(resolve));

	assert.equal(ui.requests.length, 1);
	assert.equal(ui.requests[0], "/irrigation/api/logs?lines=100");
	assert.deepEqual(ui.list.children.map(row => row.textContent), logs);
	assert.equal(ui.list.children[0].className, "log-line log-info");
	assert.equal(ui.list.children[1].className, "log-line log-error");
	assert.equal(ui.list.children[2].className, "log-line log-success");
	assert.equal(ui.list.children[3].className, "log-line");
	assert.equal(ui.list.scrollTop, ui.list.scrollHeight);

	ui.filter.value = "ready";
	ui.filter.dispatch("input");
	assert.deepEqual(ui.list.children.map(row => row.textContent), ["✅ ready"]);
	assert.equal(ui.requests.length, 1, "local filtering must not call the backend");

	ui.clear.dispatch("click");
	assert.equal(ui.list.children[0].textContent, "View cleared");
	ui.filter.value = "";
	ui.filter.dispatch("input");
	assert.deepEqual(ui.list.children.map(row => row.textContent), logs, "filtering again can restore cached rows");

	ui.auto.checked = true;
	ui.auto.dispatch("change");
	assert.deepEqual([...ui.intervals.values()].map(timer => timer.delay), [5000]);
	ui.auto.checked = false;
	ui.auto.dispatch("change");
	assert.equal(ui.intervals.size, 0);

	ui.lines.value = "200";
	ui.lines.dispatch("change");
	await new Promise(resolve => setImmediate(resolve));
	assert.equal(ui.requests.length, 2);
	assert.equal(ui.requests[1], "/irrigation/api/logs?lines=200");
});

test("log markers are case-sensitive and follow the priority of specification 6.2", async () => {
	const logs = [
		"Information: errors=0, warnings=0",
		"❌ Fehler beim Schalten",
		"Fehler im Wetterdienst",
		"⚠️ Regenwahrscheinlichkeit hoch",
		"SUCCESS WARN warning wins over success",
		"📡 MQTT verbunden",
		"🌤️ Wetter aktualisiert",
		"info lower case is no marker",
	];
	const ui = harness(logs);
	await new Promise(resolve => setImmediate(resolve));

	assert.deepEqual(ui.list.children.map(row => row.className), [
		"log-line",
		"log-line log-error",
		"log-line log-error",
		"log-line log-warning",
		"log-line log-warning",
		"log-line log-info",
		"log-line log-info",
		"log-line",
	]);
});
