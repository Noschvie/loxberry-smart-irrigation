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

function harness({ bundleLoaded = true } = {}) {
	const root = {
		dataset: {
			base: "/irrigation",
			csrf: "secret-csrf",
			bundle: "/irrigation/static/swagger-ui-bundle.js?v=1",
			css: "/irrigation/static/swagger-ui.css?v=1",
		},
		querySelector: () => null,
	};
	const listeners = {};
	const options = [];
	const addedAssets = [];
	const document = {
		readyState: "loading",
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
	};
	if (bundleLoaded) window.SwaggerUIBundle = SwaggerUIBundle;
	vm.runInNewContext(source, { document, window, URL });
	listeners.DOMContentLoaded();
	return { options, addedAssets, window, SwaggerUIBundle, listeners };
}

test("Swagger UI loads only files of the viewer and the OpenAPI document unchanged", () => {
	const { options, addedAssets } = harness();
	assert.equal(options.length, 1);
	assert.equal(options[0].url, "/irrigation/docs/openapi.yaml");
	assert.equal(addedAssets.length, 1);
	assert.equal(addedAssets[0].href, "/irrigation/static/swagger-ui.css?v=1");

	// Swagger UI fetches its document through the interceptor too.
	const spec = { url: "https://viewer.example/irrigation/docs/openapi.yaml", method: "GET", headers: {} };
	assert.equal(options[0].requestInterceptor(spec), spec);
	assert.equal(spec.url, "https://viewer.example/irrigation/docs/openapi.yaml");
	const relative = { url: "/irrigation/docs/openapi.yaml", method: "GET", headers: {} };
	assert.equal(options[0].requestInterceptor(relative).url, "/irrigation/docs/openapi.yaml");
});

test("a missing bundle is loaded from BASE_PATH/static, not from another origin", () => {
	const { options, addedAssets, window, SwaggerUIBundle } = harness({ bundleLoaded: false });
	assert.equal(options.length, 0);
	const script = addedAssets.find(asset => asset.src);
	assert.equal(script.src, "/irrigation/static/swagger-ui-bundle.js?v=1");
	window.SwaggerUIBundle = SwaggerUIBundle;
	script.onload();
	assert.equal(options.length, 1);
});

test("Try it out stays under BASE_PATH/api and adds CSRF to writes", () => {
	const { options } = harness();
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
	assert.throws(() => options[0].requestInterceptor({ url: "https://example.org/docs/openapi.yaml", method: "GET" }));
});
