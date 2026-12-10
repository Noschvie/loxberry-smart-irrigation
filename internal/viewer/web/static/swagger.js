// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

// Swagger UI for administrators (plan step 8, specification 6.3). The
// Swagger UI files are served by the viewer itself (static/swagger-ui-*,
// O-43); nothing is loaded from other origins.

// SwaggerRequests rewrites the requests of Swagger UI without DOM access,
// so the tests can check them (test/viewer/swagger.test.js).
const SwaggerRequests = (() => {
	const readMethods = ["GET", "HEAD", "OPTIONS"];

	// intercept keeps every request of Swagger UI inside this viewer: the
	// OpenAPI document itself is fetched unchanged, every "Try it out" call
	// goes to BASE_PATH/api, whatever server the OpenAPI document names.
	// Writes carry the CSRF token; the viewer's allowlist and role checks
	// decide as for the GUI (O-44).
	function intercept(request, { base, csrf, origin }) {
		const parsed = new URL(request.url, `${origin}/`);
		const documentPath = `${base}/docs/openapi.yaml`;
		if (parsed.origin === origin && parsed.pathname === documentPath) return request;
		const match = parsed.pathname.match(/\/api(\/.*)?$/);
		if (!match) throw new Error("Only API paths through this viewer are allowed.");
		request.url = `${origin}${base}/api${match[1] || ""}${parsed.search}`;
		request.credentials = "same-origin";
		request.headers = request.headers || {};
		if (!readMethods.includes(String(request.method || "GET").toUpperCase())) {
			request.headers["X-CSRF-Token"] = csrf;
		}
		return request;
	}

	return { intercept };
})();

(() => {
	let activeRoot = null;

	function fail(root) {
		const error = root.querySelector("[data-docs-error]");
		if (error) error.hidden = false;
	}

	function start(root) {
		if (!root || activeRoot !== root) return;
		if (typeof window.SwaggerUIBundle !== "function") return fail(root);
		const { base, csrf } = root.dataset;
		window.SwaggerUIBundle({
			url: `${base}/docs/openapi.yaml`,
			dom_id: "#swagger-ui",
			deepLinking: true,
			presets: [window.SwaggerUIBundle.presets.apis],
			layout: "BaseLayout",
			filter: true,
			tryItOutEnabled: false,
			validatorUrl: null,
			requestInterceptor: request => SwaggerRequests.intercept(request, { base, csrf, origin: window.location.origin }),
		});
	}

	// init runs after a full load and after a boosted navigation; with
	// hx-boost htmx may run this file before the bundle, so the bundle is
	// loaded here unless it is already present.
	function init() {
		const root = document.querySelector(".swagger-document[data-base]");
		if (root === activeRoot) return;
		activeRoot = root;
		if (!root) return;
		if (!document.querySelector("link[data-swagger-css]")) {
			const stylesheet = document.createElement("link");
			stylesheet.rel = "stylesheet";
			stylesheet.href = root.dataset.css;
			stylesheet.dataset.swaggerCss = "true";
			document.head.append(stylesheet);
		}
		if (typeof window.SwaggerUIBundle === "function") return start(root);
		const script = document.createElement("script");
		script.src = root.dataset.bundle;
		script.onload = () => start(root);
		script.onerror = () => fail(root);
		document.head.append(script);
	}

	document.addEventListener("DOMContentLoaded", init);
	document.addEventListener("htmx:afterSettle", init);
	if (document.readyState !== "loading") init();
})();
