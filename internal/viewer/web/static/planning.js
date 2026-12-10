// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

(() => {
	const root = document.querySelector(".planning-page[data-base]");
	if (!root) return;
	const label = key => root.dataset[key];
	const base = label("base");
	const csrf = label("csrf");
	const locale = label("locale") === "en" ? "en-GB" : "de-AT";
	const state = { zones: [], sequences: [], schedules: [], timeZone: null, editing: null };
	const list = root.querySelector("[data-list]");
	const editor = root.querySelector("[data-editor]");
	const form = root.querySelector("[data-form]");
	const feedback = root.querySelector("[data-feedback]");
	const el = (tag, text, cls) => {
		const node = document.createElement(tag);
		if (text != null) node.textContent = text;
		if (cls) node.className = cls;
		return node;
	};

	async function request(path, options = {}) {
		const response = await fetch(`${base}${path}`, {
			credentials: "same-origin", cache: "no-store",
			...options,
			headers: { ...(options.headers || {}) },
		});
		if (response.status === 401) {
			const target = encodeURIComponent(`${location.pathname.replace(base, "")}${location.search}`);
			location.assign(`${base}/auth/login?return=${target}`);
			throw new Error("session ended");
		}
		let data;
		try { data = await response.json(); } catch { if (response.ok) throw new Error(label("error")); }
		if (!response.ok || data?.success === false) throw new Error(data?.message || data?.error || `${label("error")} (${response.status})`);
		return data;
	}

	function show(message, failed = false) {
		feedback.hidden = false;
		feedback.className = `dashboard-feedback${failed ? " is-error" : ""}`;
		feedback.textContent = message;
	}

	function actionButton(text, action, id, variant = "button-secondary") {
		const button = el("button", text, `button ${variant}`);
		button.type = "button";
		button.dataset.action = action;
		button.dataset.id = String(id);
		return button;
	}

	function zoneName(id) {
		return state.zones.find(zone => String(zone.id) === String(id))?.name || `${label("zone")} ${id}`;
	}

	function sequenceName(id) {
		return state.sequences.find(sequence => String(sequence.id) === String(id))?.name || label("unknown");
	}

	function nextTime(schedule) {
		if (!schedule.enabled || !state.timeZone) return label("nextUnknown");
		const candidate = ScheduleTime.nextSchedule(schedule, new Date(), state.timeZone);
		return candidate
			? candidate.toLocaleString(locale, { timeZone: state.timeZone, dateStyle: "medium", timeStyle: "short" })
			: label("nextUnknown");
	}

	function render() {
		list.replaceChildren();
		list.setAttribute("aria-busy", "false");
		const isSequence = label("kind") === "sequences";
		const items = isSequence ? state.sequences : state.schedules;
		if (!items.length) {
			list.append(el("p", label(isSequence ? "emptySequences" : "empty"), "dashboard-empty"));
			return;
		}
		const grid = el("div", null, "component-grid");
		for (const item of items) {
			const card = el("article", null, "card planning-card");
			const heading = el("div", null, "section-heading");
			heading.append(el("h3", item.name || `${label(isSequence ? "sequence" : "sequence")} ${item.id}`));
			if (!isSequence) heading.append(el("span", item.enabled ? label("enabled") : label("disabled"),
				`status ${item.enabled ? "status-good" : "status-neutral"}`));
			card.append(heading);
			if (isSequence) {
				const steps = Array.isArray(item.zones) ? item.zones : [];
				const listSteps = el("ol", null, "planning-steps");
				for (const step of steps) listSteps.append(el("li", `${zoneName(step.zone_id)} · ${step.duration} ${label("minutes")}`));
				card.append(listSteps);
				const total = steps.reduce((sum, step) => sum + (Number(step.duration) || 0), 0);
				card.append(el("p", `${label("steps")}: ${steps.length} · ${label("total")}: ${total} ${label("minutes")}`));
				buttonsForSequence(card, item);
			} else {
				const days = (() => { try { return JSON.parse(item.days); } catch { return []; } })();
				const dayLabels = [label("sunday"), label("monday"), label("tuesday"), label("wednesday"), label("thursday"), label("friday"), label("saturday")];
				const daysText = Array.isArray(days) ? days.map(day => dayLabels[day]).filter(Boolean).join(", ") : label("unknown");
				card.append(el("p", `${item.time || "—"} · ${daysText}`));
				card.append(el("p", `${label("sequence")}: ${item.sequence_name || sequenceName(item.sequence_id)} · ${label("total")}: ${Number(item.total_duration) || 0} ${label("minutes")}`));
				if (item.enabled) card.append(el("p", `${label("next")}: ${nextTime(item)}`));
			}
			if (!isSequence && label("admin") === "true") {
				const buttons = el("div", null, "button-row");
				buttons.append(actionButton(item.enabled ? label("deactivate") : label("activate"), "toggle", item.id));
				buttons.append(actionButton(label("delete"), "delete", item.id, "button-danger"));
				card.append(buttons);
			}
			grid.append(card);
		}

		function buttonsForSequence(card, item) {
			const buttons = el("div", null, "button-row");
			buttons.append(actionButton(label("start"), "start", item.id, "button-primary"));
			if (label("admin") === "true") buttons.append(actionButton(label("edit"), "edit", item.id));
			if (label("admin") === "true") buttons.append(actionButton(label("delete"), "delete", item.id, "button-danger"));
			card.append(buttons);
		}
		list.append(grid);
	}

	function field(name, title, type = "text", value = "", attrs = {}) {
		const wrapper = el("div", null, "field");
		const inputId = `planning-${name}`;
		const labelNode = el("label", title);
		labelNode.htmlFor = inputId;
		const input = el(type === "select" ? "select" : "input");
		input.id = inputId;
		input.name = name;
		if (type !== "select") input.type = type;
		if (value != null) input.value = String(value);
		for (const [key, val] of Object.entries(attrs)) input.setAttribute(key, val);
		wrapper.append(labelNode, input);
		return { wrapper, input };
	}

	function addSelectOptions(select, options, selected) {
		for (const option of options) {
			const item = el("option", option.label);
			item.value = String(option.value);
			item.selected = String(option.value) === String(selected);
			select.append(item);
		}
	}

	function openEditor(item = null) {
		const isSequence = label("kind") === "sequences";
		state.editing = item;
		form.replaceChildren();
		editor.querySelector("h2").textContent = item ? label("edit") : label("createLabel");
		const nameField = field("name", label("name"), "text", item?.name || "", { required: "", maxlength: "120" });
		form.append(nameField.wrapper);
		if (isSequence) {
			const orderHint = el("p", label("orderHint"), "field-hint");
			form.append(orderHint);
			const stepsWrap = el("div", null, "planning-step-editor");
			form.append(stepsWrap);
			const steps = Array.isArray(item?.zones) ? item.zones.map(step => ({ zone_id: step.zone_id, duration: step.duration })) : [];
			const addStep = step => {
				const row = el("div", null, "planning-step-row");
				const zoneField = field("zone_id", label("zone"), "select", "", { required: "" });
				addSelectOptions(zoneField.input, state.zones.map(zone => ({ value: zone.id, label: zone.name || `${label("zone")} ${zone.id}` })), step?.zone_id ?? state.zones[0]?.id);
				const durationField = field("duration", label("duration"), "number", step?.duration ?? 10, { min: "1", max: "60", step: "1", required: "" });
				const remove = el("button", label("delete"), "button button-danger");
				remove.type = "button";
				remove.addEventListener("click", () => row.remove());
				row.append(zoneField.wrapper, durationField.wrapper, remove);
				stepsWrap.append(row);
			};
			steps.forEach(addStep);
			if (!steps.length) addStep(null);
			const add = el("button", label("addStep"), "button button-secondary");
			add.type = "button";
			add.addEventListener("click", () => addStep(null));
			form.append(add);
		} else {
			const seqField = field("sequence_id", label("sequence"), "select");
			addSelectOptions(seqField.input, state.sequences.map(sequence => ({ value: sequence.id, label: sequence.name })), item?.sequence_id ?? state.sequences[0]?.id);
			seqField.input.required = true;
			form.append(seqField.wrapper);
			const timeField = field("time", label("time"), "time", item?.time || "06:00", { required: "" });
			form.append(timeField.wrapper);
			const selectedDays = item ? (() => { try { return JSON.parse(item.days); } catch { return []; } })() : [];
			const dayBox = el("fieldset", null, "planning-days");
			const legend = el("legend", label("days"));
			dayBox.append(legend);
			[ label("sunday"), label("monday"), label("tuesday"), label("wednesday"), label("thursday"), label("friday"), label("saturday") ].forEach((day, index) => {
				const option = el("label", null, "planning-day");
				const checkbox = el("input");
				checkbox.type = "checkbox";
				checkbox.name = "days";
				checkbox.value = String(index);
				checkbox.checked = selectedDays.includes(index);
				option.append(checkbox, document.createTextNode(day));
				dayBox.append(option);
			});
			form.append(dayBox);
			const enabled = field("enabled", label("enabled"), "select");
			addSelectOptions(enabled.input, [{ value: "1", label: label("enabled") }, { value: "0", label: label("disabled") }], item ? (item.enabled ? "1" : "0") : "1");
			form.append(enabled.wrapper);
		}
		const actions = el("div", null, "dialog-actions");
		const cancel = el("button", label("cancel"), "button button-secondary");
		cancel.type = "button";
		cancel.addEventListener("click", () => editor.close());
		const save = el("button", label("save"), "button button-primary");
		save.type = "submit";
		actions.append(cancel, save);
		form.append(actions);
		editor.showModal();
		nameField.input.focus();
	}

	async function saveForm(event) {
		event.preventDefault();
		if (!form.reportValidity()) return;
		const isSequence = label("kind") === "sequences";
		const data = new FormData(form);
		let body;
		if (isSequence) {
			const zones = [...form.querySelectorAll(".planning-step-row")].map(row => ({
				zone_id: Number(row.querySelector('[name="zone_id"]').value),
				duration: Number(row.querySelector('[name="duration"]').value),
			}));
			if (!zones.length || zones.some(step => !Number.isInteger(step.zone_id) || !Number.isInteger(step.duration) || step.duration < 1)) {
				show(label("failed"), true);
				return;
			}
			if (new Set(zones.map(step => step.zone_id)).size !== zones.length) {
				show(label("duplicateZone"), true);
				return;
			}
			body = { name: data.get("name").trim(), zones };
		} else {
			const days = [...form.querySelectorAll('[name="days"]:checked')].map(input => Number(input.value));
			if (!days.length) { show(label("failed"), true); return; }
			body = {
				name: data.get("name").trim() || null,
				sequence_id: Number(data.get("sequence_id")),
				days: JSON.stringify(days),
				time: data.get("time"),
				enabled: Number(data.get("enabled")),
			};
		}
		const id = state.editing?.id;
		try {
			await request(isSequence ? `/api/sequences${id ? `/${encodeURIComponent(id)}` : ""}` : `/api/schedules${id ? `/${encodeURIComponent(id)}` : ""}`, {
				method: id ? "PUT" : "POST",
				headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
				body: JSON.stringify(body),
			});
			editor.close();
			show(label("saveOk"));
			await load();
		} catch (error) { show(`${label("failed")}: ${error.message}`, true); }
	}

	async function perform(action, id) {
		const isSequence = label("kind") === "sequences";
		const item = (isSequence ? state.sequences : state.schedules).find(value => String(value.id) === id);
		if (!item) return;
		if (action === "edit") { openEditor(item); return; }
		if (action === "start") {
			const total = (Array.isArray(item.zones) ? item.zones : []).reduce((sum, step) => sum + (Number(step.duration) || 0), 0);
			if (!window.confirm(`${label("startConfirm")} ${item.name} · ${total} ${label("minutes")}?`)) return;
			try {
				await request(`/api/sequences/${encodeURIComponent(id)}/start`, {
					method: "POST", headers: { "X-CSRF-Token": csrf },
				});
				show(`${label("startOk")}: ${item.name}`);
			} catch (error) { show(`${label("failed")}: ${error.message}`, true); }
			return;
		}
		if (action === "delete") {
			if (!window.confirm(`${label("deleteConfirm")} ${item.name || `#${id}`}?`)) return;
			try {
				await request(`/api/${isSequence ? "sequences" : "schedules"}/${encodeURIComponent(id)}`, {
					method: "DELETE", headers: { "X-CSRF-Token": csrf },
				});
				show(label("saveOk"));
				await load();
			} catch (error) { show(`${label("failed")}: ${error.message}`, true); }
		}
		if (action === "toggle") {
			try {
				await request(`/api/schedules/${encodeURIComponent(id)}`, {
					method: "PUT",
					headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
					body: JSON.stringify({ enabled: item.enabled ? 0 : 1 }),
				});
				await load();
			} catch (error) { show(`${label("failed")}: ${error.message}`, true); }
		}
	}

	async function load() {
		list.setAttribute("aria-busy", "true");
		try {
			const isSequence = label("kind") === "sequences";
			if (isSequence) {
				const [sequences, zones] = await Promise.all([request("/api/sequences"), request("/api/zones")]);
				state.sequences = Array.isArray(sequences) ? sequences : [];
				state.zones = Array.isArray(zones) ? zones : [];
			} else {
				const [schedules, sequences, zones, timezones] = await Promise.all([
					request("/api/schedules"), request("/api/sequences"), request("/api/zones"),
					request("/api/scheduler/timezones").catch(() => null),
				]);
				state.schedules = Array.isArray(schedules) ? schedules : [];
				state.sequences = Array.isArray(sequences) ? sequences : [];
				state.zones = Array.isArray(zones) ? zones : [];
				state.timeZone = ScheduleTime.validTimeZone(timezones?.weekly_schedules);
			}
			render();
		} catch (error) {
			show(`${label("failed")}: ${error.message}`, true);
			list.replaceChildren(el("p", label("error"), "dashboard-empty"));
		} finally { list.setAttribute("aria-busy", "false"); }
	}

	root.querySelector("[data-create]").addEventListener("click", () => {
		if (label("kind") === "sequences" && !state.zones.length) {
			show(label("noZones"), true);
			return;
		}
		if (label("kind") === "schedules" && !state.sequences.length) {
			show(label("emptySequences"), true);
			return;
		}
		openEditor();
	});
	if (label("admin") !== "true") root.querySelector("[data-create]").hidden = true;
	form.addEventListener("submit", saveForm);
	list.addEventListener("click", event => {
		const button = event.target.closest("[data-action]");
		if (button) perform(button.dataset.action, button.dataset.id);
	});
	load();
})();
