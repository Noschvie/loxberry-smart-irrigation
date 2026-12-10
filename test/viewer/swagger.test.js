// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../../internal/viewer/web/static/swagger.js"), "utf8");

test("Swagger UI stays under BASE_PATH and adds CSRF to writes", () => {
	const root = { dataset: { base: "/irrigation", csrf: "secret-csrf" } };
	const listeners = {};
	const options = [];
	const addedAssets = [];
	const document = {
		querySelector(selector) {
			return selector === ".swagger-document[data-base]" ? root : null;
		},
		createElement: () => ({ dataset: {}, setAttribute() {} }),
		head: { append: asset => addedAssets.push(asset) },
		addEventListener(type, fn) { listeners[type] = fn; },
	};
	const SwaggerUIBundle = config => options.push(config);
	SwaggerUIBundle.presets = { apis: {} };
	const window = {
		location: { origin: "https://viewer.example", href: "https://viewer.example/irrigation/api-docs" },
		SwaggerUIBundle,
	};
	vm.runInNewContext(source, { document, window, URL });
	listeners.DOMContentLoaded();

	assert.equal(options.length, 1);
	assert.equal(options[0].url, "/irrigation/docs/openapi.yaml");
	assert.equal(addedAssets.length, 1);
	assert.equal(addedAssets[0].href, "https://unpkg.com/swagger-ui-dist@5.11.0/swagger-ui.css");

	const write = options[0].requestInterceptor({
		url: "http://localhost:3000/api/zones/2/start?source=docs",
		method: "POST",
		headers: {},
	});
	assert.equal(write.url, "https://viewer.example/irrigation/api/zones/2/start?source=docs");
	assert.equal(write.credentials, "same-origin");
	assert.equal(write.headers["X-CSRF-Token"], "secret-csrf");

	const read = options[0].requestInterceptor({
		url: "http://localhost:3000/api/zones",
		method: "GET",
		headers: {},
	});
	assert.equal(read.url, "https://viewer.example/irrigation/api/zones");
	assert.equal(read.headers["X-CSRF-Token"], undefined);
	assert.throws(() => options[0].requestInterceptor({ url: "https://example.org/admin", method: "POST" }));
});
