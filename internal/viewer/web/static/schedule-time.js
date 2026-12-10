// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

(() => {
	function scheduleDays(value) {
		if (typeof value === "string") {
			try { value = JSON.parse(value); } catch { value = value.split(","); }
		}
		if (!Array.isArray(value)) return [];
		return value.filter(v => (typeof v === "number" && Number.isInteger(v)) ||
			(typeof v === "string" && /^[0-6]$/.test(v.trim())))
			.map(Number).filter(n => n >= 0 && n <= 6);
	}

	function zonedParts(instant, timeZone) {
		const parts = {};
		for (const part of new Intl.DateTimeFormat("en-US", {
			timeZone, hourCycle: "h23", year: "numeric", month: "numeric", day: "numeric",
			hour: "numeric", minute: "numeric", second: "numeric",
		}).formatToParts(instant)) parts[part.type] = Number(part.value);
		return parts;
	}

	function zoneOffset(instant, timeZone) {
		const p = zonedParts(instant, timeZone);
		const ms = instant.getTime() - instant.getUTCMilliseconds();
		return Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second) - Math.floor(ms / 1000) * 1000;
	}

	function zonedInstant(year, month, day, hour, minute, timeZone) {
		const wall = Date.UTC(year, month - 1, day, hour, minute);
		const before = zoneOffset(new Date(wall - 43200000), timeZone);
		const after = zoneOffset(new Date(wall + 43200000), timeZone);
		const valid = [before, after].map(offset => new Date(wall - offset)).filter(date => {
			const p = zonedParts(date, timeZone);
			return p.year === year && p.month === month && p.day === day && p.hour === hour && p.minute === minute;
		}).sort((a, b) => a - b);
		return valid.length ? valid[0] : new Date(wall - before);
	}

	function nextSchedule(schedule, now, timeZone) {
		const match = /^([01]\d|2[0-3]):([0-5]\d)$/.exec(schedule.time || "");
		if (!match) return null;
		const days = scheduleDays(schedule.days);
		if (!days.length) return null;
		const hour = Number(match[1]);
		const minute = Number(match[2]);
		if (timeZone) {
			const today = zonedParts(now, timeZone);
			for (let offset = 0; offset <= 7; offset++) {
				const day = new Date(Date.UTC(today.year, today.month - 1, today.day + offset));
				if (!days.includes(day.getUTCDay())) continue;
				const candidate = zonedInstant(day.getUTCFullYear(), day.getUTCMonth() + 1, day.getUTCDate(), hour, minute, timeZone);
				if (candidate > now) return candidate;
			}
			return null;
		}
		for (let offset = 0; offset <= 7; offset++) {
			const candidate = new Date(now);
			candidate.setDate(now.getDate() + offset);
			candidate.setHours(hour, minute, 0, 0);
			if (candidate > now && days.includes(candidate.getDay())) return candidate;
		}
		return null;
	}

	function validTimeZone(value) {
		if (typeof value !== "string" || !value) return null;
		try {
			new Intl.DateTimeFormat("en-US", { timeZone: value });
			return value;
		} catch { return null; }
	}

	const api = { scheduleDays, zonedInstant, nextSchedule, validTimeZone };
	if (typeof module !== "undefined" && module.exports) module.exports = api;
	if (typeof globalThis !== "undefined") globalThis.ScheduleTime = api;
})();
