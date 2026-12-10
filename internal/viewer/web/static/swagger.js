// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

(() => {
	let activeRoot = null;

	function start(root) {
		if (!root || activeRoot !== root || typeof window.SwaggerUIBundle !== "function") return;
		const base = root.dataset.base;
		window.SwaggerUIBundle({
			url: `${base}/docs/openapi.yaml`,
			dom_id: "#swagger-ui",
			deepLinking: true,
			presets: [window.SwaggerUIBundle.presets.apis],
			layout: "BaseLayout",
			filter: true,
			tryItOutEnabled: true,
			requestInterceptor(request) {
				const parsed = new URL(request.url, window.location.href);
				const match = parsed.pathname.match(/\/api(\/.*)?$/);
				if (!match) throw new Error("Only API paths through this viewer are allowed.");
				const apiPath = match[1] || "";
				request.url = `${window.location.origin}${base}/api${apiPath}${parsed.search}`;
				request.credentials = "same-origin";
				request.headers = request.headers || {};
				if (!["GET", "HEAD", "OPTIONS"].includes(String(request.method || "GET").toUpperCase())) {
					request.headers["X-CSRF-Token"] = root.dataset.csrf;
				}
				return request;
			},
		});
	}

	function init() {
		const root = document.querySelector(".swagger-document[data-base]");
		if (root === activeRoot) return;
		activeRoot = root;
		if (!root) return;
		if (!document.querySelector("[data-swagger-css]")) {
			const stylesheet = document.createElement("link");
			stylesheet.rel = "stylesheet";
			stylesheet.href = "https://unpkg.com/swagger-ui-dist@5.11.0/swagger-ui.css";
			stylesheet.dataset.swaggerCss = "true";
			document.head.append(stylesheet);
		}
		if (typeof window.SwaggerUIBundle === "function") return start(root);
		const script = document.createElement("script");
		script.src = "https://unpkg.com/swagger-ui-dist@5.11.0/swagger-ui-bundle.js";
		script.onload = () => start(root);
		script.onerror = () => {
			const error = root.querySelector("[data-docs-error]");
			if (error) error.hidden = false;
		};
		document.head.append(script);
	}

	document.addEventListener("DOMContentLoaded", init);
	document.addEventListener("htmx:afterSettle", init);
})();
