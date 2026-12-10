// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

// Request contracts of the settings page (plan step 7, A10 to A18).

const test = require("node:test");
const assert = require("node:assert/strict");
const model = require("../../internal/viewer/web/static/setup.js");

const weather = {
	provider: "open-meteo", apiKey: "secret", latitude: "48.7", longitude: "16.65",
	thresholdMm: "2", forecastDays: "1", minimumCelsius: "5",
};

test("weather payload follows 5.3 and sends no key for Open-Meteo (A10)", () => {
	assert.deepEqual(model.weatherPayload(weather).weather, {
		provider: "open-meteo", apiKey: "",
		location: { latitude: 48.7, longitude: 16.65 },
		rain: { thresholdMm: 2, forecastDays: 1 },
		temperature: { minimumCelsius: 5 },
	});
});

test("an empty OpenWeatherMap key stays empty, the backend keeps the stored one (A11)", () => {
	assert.equal(model.weatherPayload({ ...weather, provider: "openweathermap", apiKey: "  " }).weather.apiKey, "");
	assert.equal(model.weatherPayload({ ...weather, provider: "openweathermap", apiKey: " k " }).weather.apiKey, "k");
});

test("weather payload rejects values outside the backend test", () => {
	for (const change of [{ latitude: "91" }, { longitude: "-181" }, { latitude: "" }, { thresholdMm: "-1" },
		{ forecastDays: "6" }, { forecastDays: "1.5" }, { minimumCelsius: "" }]) {
		assert.equal(model.weatherPayload({ ...weather, ...change }).error, "weather", JSON.stringify(change));
	}
});

test("zone names and default duration are separate saves (A12)", () => {
	assert.deepEqual(model.zoneNamesPayload([{ id: "1", name: " Beet " }]).body, { zones: [{ id: 1, name: "Beet" }] });
	assert.equal(model.zoneNamesPayload([{ id: 1, name: "" }]).error, "zoneName");
	assert.equal("weather" in model.zoneNamesPayload([{ id: 1, name: "A" }]).body, false);
	assert.deepEqual(model.defaultDuration("15").body, { default_duration: 15 });
	for (const value of ["0", "121", "1.5", ""]) assert.equal(model.defaultDuration(value).error, "duration", value);
});

test("new zones are Loxone zones with an output, the backend assigns the ID (A13)", () => {
	const result = model.zoneCreatePayload({ name: "Hecke", position: "", loxoneOutput: "IrrigationValve4", defaultDuration: "10" });
	assert.deepEqual(result.body, {
		name: "Hecke", position: "unbekannt", control_method: "loxone",
		loxone_output: "IrrigationValve4", loxone_input: "", default_duration: 10,
	});
	assert.equal("id" in result.body, false);
	assert.equal(model.zoneCreatePayload({ name: "Hecke", loxoneOutput: " ", defaultDuration: "10" }).error, "zone");
	assert.equal(model.suggestedOutput([{ id: 1 }, { id: 7 }]), "IrrigationValve8");
	assert.equal(model.suggestedOutput([]), "IrrigationValve1");
});

test("seasonal factors are exactly twelve values from 0 to 1, January first (A15)", () => {
	const percentages = ["0", "0", "0", "60", "80", "90", "100", "100", "90", "70", "0", "0"];
	assert.deepEqual(model.seasonalPayload(percentages).body, { factors: [0, 0, 0, 0.6, 0.8, 0.9, 1, 1, 0.9, 0.7, 0, 0] });
	assert.equal(model.seasonalPayload(percentages.slice(1)).error, "seasonal");
	assert.equal(model.seasonalPayload([...percentages.slice(1), "101"]).error, "seasonal");
	assert.equal(model.seasonalPayload([...percentages.slice(1), ""]).error, "seasonal");
	assert.equal(model.seasonalPercent([{ month: 4, factor: 0.6 }], 4), 60);
	assert.equal(model.seasonalPercent([{ month: 4, factor: 0 }], 4), 0);
	assert.equal(model.seasonalPercent([], 4), 100);
});

test("daily check in both modes (A16)", () => {
	assert.deepEqual(model.dailyCheckPayload({ enabled: true, time: "04:00", mode: "sequence", sequenceId: "2" }).body,
		{ enabled: true, time: "04:00", mode: "sequence", sequence_id: "2" });
	assert.deepEqual(model.dailyCheckPayload({ enabled: true, time: "05:30", mode: "zones", sequenceId: "2" }).body,
		{ enabled: true, time: "05:30", mode: "zones", sequence_id: null });
	assert.equal(model.dailyCheckPayload({ enabled: true, time: "04:00", mode: "sequence", sequenceId: "" }).error, "sequence");
	assert.equal(model.dailyCheckPayload({ enabled: false, time: "04:00", mode: "sequence", sequenceId: "" }).body.sequence_id, null);
});

test("MQTT and moisture send only the changed field (A17)", () => {
	assert.deepEqual(model.mqttPayload(" garden ").body, { baseTopic: "garden" });
	assert.equal(model.mqttPayload("").error, "baseTopic");
	assert.deepEqual(model.moisturePayload("moisture_threshold", "0").body, { moisture_threshold: 0 });
	assert.deepEqual(model.moisturePayload("moisture_optimal", "60").body, { moisture_optimal: 60 });
	assert.deepEqual(model.moisturePayload("auto_water_enabled", true).body, { auto_water_enabled: 1 });
	assert.deepEqual(model.moisturePayload("auto_water_enabled", false).body, { auto_water_enabled: 0 });
	assert.equal(model.moisturePayload("moisture_threshold", "101").error, "moisture");
	assert.equal(model.moisturePayload("moisture_threshold", "").error, "moisture");
});
