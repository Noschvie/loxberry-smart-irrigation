#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-or-later
# Copyright (c) 2026 Noschvie
# Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service
"""List possibly sensitive data in a copy of the irrigation database.

The database is opened read-only; nothing is changed. Optionally the
configuration file (config/config.json) is scanned as well.

Two kinds of findings:
  known   columns that hold personal or installation data by design
          (zone names, Loxone outputs, user accounts, settings values)
  pattern any text value in any table that looks like an IP address, a host
          name, a URL, an e-mail address, credentials, a token or GPS
          coordinates

MQTT topics (tasmota_topic, mqtt_control_topic) are not reported unless
--include-topics is given.

Usage:
  python3 tools/find-sensitive-data.py COPY.db [--config config.json]
                                       [--include-topics] [--csv out.csv]
"""

import argparse
import csv
import json
import re
import sqlite3
import sys
from pathlib import Path

# Columns that hold installation-specific or personal data by design.
KNOWN = {
    ("zones", "name"): "Zonenname",
    ("zones", "valve"): "Ventilname",
    ("zones", "loxone_output"): "Loxone-Ausgang",
    ("zones", "loxone_input"): "Loxone-Eingang",
    ("history", "zone_name"): "Zonenname (Historie)",
    ("sequences", "name"): "Sequenzname",
    ("schedules", "name"): "Zeitplanname",
    ("users", "username"): "Benutzername",
    ("users", "password"): "Passwort-Hash",
    ("config", "value"): "Konfigurationswert",
    ("settings", "value"): "Einstellungswert",
}
TOPICS = {
    ("zones", "tasmota_topic"): "Tasmota-Topic",
    ("zones", "mqtt_control_topic"): "MQTT-Topic",
}

PATTERNS = [
    ("IP-Adresse", re.compile(r"\b(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)\b")),
    ("URL", re.compile(r"\b[a-z][a-z0-9+.-]*://[^\s\"']+", re.I)),
    ("Zugangsdaten in URL", re.compile(r"://[^/\s:@]+:[^/\s@]+@")),
    ("E-Mail", re.compile(r"\b[\w.+-]+@[\w-]+\.[\w.-]+\b")),
    ("Hostname", re.compile(r"\b(?:[a-z0-9-]+\.)+(?:local|lan|home|fritz\.box|duckdns\.org|at|de|com|net|org|io)\b", re.I)),
    ("Passwort/Token/Key", re.compile(r"(?i)\b(pass(word)?|pwd|secret|token|api[_-]?key|apikey)\b\s*[\"':=]")),
    ("Koordinate", re.compile(r"(?<![\d.])-?\d{1,3}\.\d{4,}(?![\d.])")),
    ("MAC-Adresse", re.compile(r"\b(?:[0-9a-f]{2}[:-]){5}[0-9a-f]{2}\b", re.I)),
]
# Values of these settings keys are sensitive regardless of their content.
SENSITIVE_KEYS = re.compile(r"(?i)pass|secret|token|key|user|host|broker|lat|lon|location|coord|ip|mail")


def short(v, n=80):
    s = str(v).replace("\n", " ")
    return s if len(s) <= n else s[: n - 3] + "..."


def scan_db(path, include_topics):
    uri = f"file:{Path(path).resolve()}?mode=ro"
    con = sqlite3.connect(uri, uri=True)
    con.row_factory = sqlite3.Row
    findings = []
    tables = [r[0] for r in con.execute(
        "SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")]
    known = dict(KNOWN)
    if include_topics:
        known.update(TOPICS)
    for t in tables:
        cols = [(r["name"], (r["type"] or "").upper()) for r in con.execute(f'PRAGMA table_info("{t}")')]
        names = [c for c, _ in cols]
        key_col = "key" if "key" in names else None
        id_expr = "rowid"
        for row in con.execute(f'SELECT {id_expr} AS _rid, * FROM "{t}"'):
            for c in names:
                v = row[c]
                if v is None or v == "":
                    continue
                ref = f"{t}.{c}"
                where = f"rowid={row['_rid']}" + (f", key={row[key_col]}" if key_col else "")
                if (t, c) in known:
                    kind = known[(t, c)]
                    if (t, c) in (("config", "value"), ("settings", "value")):
                        if not SENSITIVE_KEYS.search(str(row[key_col])) and not any(p.search(str(v)) for _, p in PATTERNS):
                            continue
                    findings.append(("bekannt", kind, ref, where, v))
                    continue
                if not isinstance(v, str):
                    continue
                if not include_topics and (t, c) in TOPICS:
                    continue
                for kind, p in PATTERNS:
                    if p.search(v):
                        findings.append(("Muster", kind, ref, where, v))
    counts = {t: con.execute(f'SELECT COUNT(*) FROM "{t}"').fetchone()[0] for t in tables}
    con.close()
    return findings, counts


def walk(obj, path=""):
    if isinstance(obj, dict):
        for k, v in obj.items():
            yield from walk(v, f"{path}.{k}" if path else k)
    elif isinstance(obj, list):
        for i, v in enumerate(obj):
            yield from walk(v, f"{path}[{i}]")
    else:
        yield path, obj


def scan_config(path):
    findings = []
    data = json.loads(Path(path).read_text(encoding="utf-8"))
    for key, v in walk(data):
        if v in (None, "", False, True):
            continue
        leaf = key.rsplit(".", 1)[-1]
        if SENSITIVE_KEYS.search(leaf):
            findings.append(("bekannt", "Konfiguration", f"config.json:{key}", "", v))
        elif isinstance(v, str) and any(p.search(v) for _, p in PATTERNS):
            findings.append(("Muster", "Konfiguration", f"config.json:{key}", "", v))
    return findings


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("db", help="Kopie der SQLite-Datenbank (wird nur gelesen)")
    ap.add_argument("--config", help="optional: config.json mitpruefen")
    ap.add_argument("--include-topics", action="store_true", help="auch MQTT-/Tasmota-Topics melden")
    ap.add_argument("--csv", help="Befunde zusaetzlich als CSV schreiben")
    args = ap.parse_args()

    if not Path(args.db).is_file():
        sys.exit(f"Datei nicht gefunden: {args.db}")
    findings, counts = scan_db(args.db, args.include_topics)
    if args.config:
        findings += scan_config(args.config)

    print("Tabellen und Zeilen:")
    for t, n in counts.items():
        print(f"  {t:<20} {n:>7}")
    print()
    by_col = {}
    for f in findings:
        by_col.setdefault((f[0], f[1], f[2]), []).append(f)
    print(f"Befunde: {len(findings)} Werte in {len(by_col)} Spalten/Schluesseln\n")
    for (src, kind, ref), items in sorted(by_col.items(), key=lambda x: (x[0][0] != "bekannt", x[0][2])):
        distinct = sorted({str(i[4]) for i in items})
        print(f"[{src}] {ref}  ({kind}, {len(items)} Zeilen, {len(distinct)} verschiedene Werte)")
        for v in distinct[:15]:
            print(f"    {short(v)}")
        if len(distinct) > 15:
            print(f"    ... {len(distinct) - 15} weitere")
    if args.csv:
        with open(args.csv, "w", newline="", encoding="utf-8") as fh:
            w = csv.writer(fh)
            w.writerow(["quelle", "art", "spalte", "zeile", "wert"])
            w.writerows(findings)
        print(f"\nCSV geschrieben: {args.csv}")
    print("\nDie Datenbank wurde nur gelesen. Die Ausgabe enthaelt die Werte im Klartext:"
          " nicht weitergeben, sondern nur zum Festlegen der Ersetzungen verwenden.")


if __name__ == "__main__":
    try:
        main()
    except BrokenPipeError:  # output piped into head or less
        sys.exit(0)
