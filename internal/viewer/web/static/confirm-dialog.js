// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

// Confirmation dialogs of the feature views (O-31): a native <dialog>
// opened with showModal. Only the confirm button resolves with true;
// Escape and the cancel button close it without a write request. The focus
// goes back to the element that asked, or to a fallback if a reload of the
// list removed it.
(() => {
	function ask(dialog, { title, message, hint = "", confirmLabel, trigger, fallback }) {
		return new Promise(resolve => {
			const accept = dialog.querySelector("[data-confirm-accept]");
			dialog.querySelector("h2").textContent = title;
			dialog.querySelector("[data-confirm-message]").textContent = message;
			const hintNode = dialog.querySelector("[data-confirm-hint]");
			hintNode.textContent = hint;
			hintNode.hidden = !hint;
			if (confirmLabel) accept.textContent = confirmLabel;
			let accepted = false;
			const onAccept = () => {
				accepted = true;
				dialog.close();
			};
			accept.addEventListener("click", onAccept);
			dialog.addEventListener("close", () => {
				accept.removeEventListener("click", onAccept);
				resolve(accepted);
				// The caller may reload the list first; focus afterwards.
				setTimeout(() => {
					if (trigger?.isConnected) trigger.focus();
					else fallback?.focus();
				}, 0);
			}, { once: true });
			dialog.showModal();
		});
	}

	const api = { ask };
	if (typeof module !== "undefined" && module.exports) module.exports = api;
	if (typeof globalThis !== "undefined") globalThis.ViewerConfirm = api;
})();
