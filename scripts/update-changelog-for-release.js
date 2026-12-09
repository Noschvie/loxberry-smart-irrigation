#!/usr/bin/env node
// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

/**
 * Update CHANGELOG.md for a release: move the "Unreleased" section to a dated version.
 * Usage: node scripts/update-changelog-for-release.js <version>
 * Example: node scripts/update-changelog-for-release.js v2026.12.09
 *          node scripts/update-changelog-for-release.js v2026.12.09.1  (further release on the same day)
 *
 * Taken from phylax-syslog-service (scripts/update-changelog-for-release.js).
 * Difference: this repository's CHANGELOG uses Keep a Changelog headings
 * ("## [Unreleased]"), so the release heading is "## [v2026.12.09] - 2026-12-09"
 * instead of a setext heading "2026-12-09".
 *
 * The script will:
 * - Check the version string (vYYYY.MM.DD or vYYYY.MM.DD.N) and its date
 * - Insert a dated heading for the version below "## [Unreleased]", so the
 *   content of "Unreleased" becomes the release and "Unreleased" starts empty
 * - Verify the change was made successfully
 */

import fs from 'fs';
import path from 'path';
import { fileURLToPath } from 'url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

const version = process.argv[2];

if (!version) {
  console.error('❌ Error: Version argument required (e.g., v2026.12.09 or v2026.12.09.1)');
  process.exit(1);
}

// Extract date from version: v2026.12.09 -> 2026-12-09, v2026.12.09.1 -> 2026-12-09
const dateMatch = version.match(/^v(\d{4})\.(\d{2})\.(\d{2})(?:\.(\d+))?$/);
if (!dateMatch) {
  console.error(
    `❌ Error: Invalid version format "${version}" (expected: v2026.12.09 or v2026.12.09.1)`,
  );
  process.exit(1);
}

const [, year, month, day] = dateMatch;
const releaseDate = `${year}-${month}-${day}`;
const parsed = new Date(`${releaseDate}T00:00:00Z`);
if (Number.isNaN(parsed.getTime()) || parsed.toISOString().slice(0, 10) !== releaseDate) {
  console.error(`❌ Error: "${version}" is not a valid date`);
  process.exit(1);
}

const changelogPath = path.resolve(__dirname, '../CHANGELOG.md');

if (!fs.existsSync(changelogPath)) {
  console.error(`❌ Error: CHANGELOG.md not found at ${changelogPath}`);
  process.exit(1);
}

let content = fs.readFileSync(changelogPath, 'utf-8');
const originalContent = content;
const usesCrlf = content.includes('\r\n');

// Normalize line endings to LF for consistent regex matching
content = content.replace(/\r\n/g, '\n');

const releaseHeading = `## [${version}] - ${releaseDate}`;
if (content.split('\n').some((line) => line.startsWith(`## [${version}]`))) {
  console.error(`❌ Error: CHANGELOG.md already has a section for ${version}`);
  process.exit(1);
}

// Match the "## [Unreleased]" heading (Keep a Changelog format)
const unreleasedPattern = /^## \[Unreleased\][ \t]*\n/m;

if (!unreleasedPattern.test(content)) {
  console.error('❌ Error: Could not find "Unreleased" section in CHANGELOG.md');
  console.error('Expected format:');
  console.error('## [Unreleased]');
  process.exit(1);
}

// Keep "## [Unreleased]" at the top, add the dated section below it
content = content.replace(unreleasedPattern, `## [Unreleased]\n\n${releaseHeading}\n`);

// Verify the replacement was made
if (content === originalContent.replace(/\r\n/g, '\n')) {
  console.error('❌ Error: CHANGELOG.md was not modified');
  process.exit(1);
}

// Restore original line endings
if (usesCrlf) {
  content = content.replace(/\n/g, '\r\n');
}

// Write back
fs.writeFileSync(changelogPath, content, 'utf-8');

console.log(`✅ Successfully updated CHANGELOG.md`);
console.log(`   Moved "Unreleased" → "${releaseHeading}"`);
console.log(`   Created new "Unreleased" section for next release`);
