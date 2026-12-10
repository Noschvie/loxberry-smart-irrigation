// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

// Request contracts of sequences and schedules (plan step 7, A07 to A09).

const test = require("node:test");
const assert = require("node:assert/strict");
const model = require("../../internal/viewer/web/static/planning.js");
const confirm = require("../../internal/viewer/web/static/confirm-dialog.js");

test("sequence payload keeps the step order and integer values (A07)", () => {
	const result = model.sequencePayload(" Morgenrunde ", [
		{ zone_id: "3", duration: "5" }, { zone_id: "1", duration: "10" },
	]);
	assert.deepEqual(result.body, { name: "Morgenrunde", zones: [{ zone_id: 3, duration: 5 }, { zone_id: 1, duration: 10 }] });
});

test("sequence payload needs a name, a step, valid durations and distinct zones", () => {
	assert.equal(model.sequencePayload("", [{ zone_id: 1, duration: 10 }]).error, "name");
	assert.equal(model.sequencePayload("A", []).error, "stepsRequired");
	assert.equal(model.sequencePayload("A", [{ zone_id: 1, duration: 0 }]).error, "invalidStep");
	assert.equal(model.sequencePayload("A", [{ zone_id: 1, duration: 61 }]).error, "invalidStep");
	assert.equal(model.sequencePayload("A", [{ zone_id: 1, duration: 1.5 }]).error, "invalidStep");
	assert.equal(model.sequencePayload("A", [{ zone_id: 1, duration: 5 }, { zone_id: 1, duration: 5 }]).error, "duplicateZone");
});

test("schedule payload sends days as a JSON string and enabled as a number (A09)", () => {
	const result = model.schedulePayload({ name: "", sequenceId: "2", days: ["5", "1", "3", "1"], time: "06:00", enabled: true });
	assert.deepEqual(result.body, { name: null, sequence_id: 2, days: "[1,3,5]", time: "06:00", enabled: 1 });
	assert.equal(typeof result.body.days, "string");
});

test("editing a disabled schedule keeps it disabled", () => {
	const result = model.schedulePayload({ name: "Abend", sequenceId: 1, days: [0], time: "20:30", enabled: false });
	assert.equal(result.body.enabled, 0);
	assert.equal(result.body.name, "Abend");
});

test("schedule payload needs a sequence, a time and a weekday", () => {
	assert.equal(model.schedulePayload({ sequenceId: "", days: [1], time: "06:00" }).error, "sequence");
	assert.equal(model.schedulePayload({ sequenceId: 1, days: [1], time: "6:00" }).error, "time");
	assert.equal(model.schedulePayload({ sequenceId: 1, days: [], time: "06:00" }).error, "daysRequired");
	assert.equal(model.schedulePayload({ sequenceId: 1, days: [7], time: "06:00" }).error, "daysRequired");
});

test("toggle is a partial update of the active flag", () => {
	assert.deepEqual(model.togglePayload({ id: 1, enabled: 1, time: "06:00" }), { enabled: 0 });
	assert.deepEqual(model.togglePayload({ id: 1, enabled: 0 }), { enabled: 1 });
	assert.deepEqual(model.togglePayload({ id: 1, enabled: true }), { enabled: 0 });
});

test("total and proposed zone", () => {
	assert.equal(model.totalDuration([{ duration: 10 }, { duration: "5" }, { duration: null }]), 15);
	assert.equal(model.totalDuration(undefined), 0);
	const zones = [{ id: 1 }, { id: 2 }, { id: 3 }];
	assert.equal(model.nextZone(zones, ["1", "2"]), 3);
	assert.equal(model.nextZone(zones, ["1", "2", "3"]), 1);
});

class FakeDialog {
	constructor() {
		this.listeners = {};
		this.open = false;
		const node = () => ({ textContent: "", hidden: false });
		this.parts = { h2: node(), "[data-confirm-message]": node(), "[data-confirm-hint]": node() };
		this.accept = { textContent: "", listeners: {}, addEventListener(type, fn) { this.listeners[type] = fn; },
			removeEventListener(type) { delete this.listeners[type]; }, click() { this.listeners.click?.(); } };
		this.parts["[data-confirm-accept]"] = this.accept;
	}
	querySelector(selector) { return this.parts[selector]; }
	addEventListener(type, fn) { this.listeners[type] = fn; }
	showModal() { this.open = true; }
	close() { this.open = false; this.listeners.close?.(); }
}

test("confirmation resolves true only by the confirm button and returns the focus", async () => {
	const dialog = new FakeDialog();
	let focused = false;
	const trigger = { isConnected: true, focus() { focused = true; } };
	const accepted = confirm.ask(dialog, { title: "Start", message: "Start A?", hint: "only accepted", confirmLabel: "Start", trigger });
	assert.equal(dialog.open, true);
	assert.equal(dialog.parts["[data-confirm-message]"].textContent, "Start A?");
	assert.equal(dialog.parts["[data-confirm-hint]"].hidden, false);
	dialog.accept.click();
	assert.equal(await accepted, true);
	await new Promise(resolve => setTimeout(resolve, 1));
	assert.equal(focused, true);

	const second = new FakeDialog();
	const cancelled = confirm.ask(second, { title: "Delete", message: "Delete A?", trigger });
	assert.equal(second.parts["[data-confirm-hint]"].hidden, true);
	second.close(); // Escape or the cancel button
	assert.equal(await cancelled, false);
});
