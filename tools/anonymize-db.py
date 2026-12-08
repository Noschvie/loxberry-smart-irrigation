#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Replace terms in the names of a database copy.

Replaces every occurrence of OLD by NEW (case-sensitive, inside the text)
in these columns:

  zones.name, history.zone_name, sequences.name, schedules.name

Everything else stays unchanged. Without --apply the script only shows
what would change; with --apply it writes all changes in one transaction.
Run it on a copy only, never on the live database.

Usage:
  python3 tools/anonymize-db.py COPY.db --replace OLD=NEW [--replace OLD=NEW ...] [--apply]
"""

import argparse
import sqlite3
import sys
from pathlib import Path

COLUMNS = [
    ("zones", "name"),
    ("history", "zone_name"),
    ("sequences", "name"),
    ("schedules", "name"),
]


def parse_pair(s):
    old, sep, new = s.partition("=")
    if not sep or not old:
        raise argparse.ArgumentTypeError(f"erwartet ALT=NEU, erhalten: {s!r}")
    return old, new


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("db", help="Kopie der SQLite-Datenbank")
    ap.add_argument("--replace", action="append", type=parse_pair, required=True, metavar="ALT=NEU",
                    help="Begriff ersetzen; mehrfach angebbar, Reihenfolge wie angegeben")
    ap.add_argument("--apply", action="store_true", help="Aenderungen schreiben (sonst nur anzeigen)")
    args = ap.parse_args()

    path = Path(args.db)
    if not path.is_file():
        sys.exit(f"Datei nicht gefunden: {path}")

    con = sqlite3.connect(path)
    tables = {r[0] for r in con.execute("SELECT name FROM sqlite_master WHERE type='table'")}
    total = 0
    try:
        con.execute("BEGIN")
        for table, col in COLUMNS:
            if table not in tables:
                print(f"{table}.{col}: Tabelle fehlt, uebersprungen")
                continue
            changed = 0
            for rowid, value in con.execute(f'SELECT rowid, "{col}" FROM "{table}" WHERE "{col}" IS NOT NULL').fetchall():
                new = value
                for old, repl in args.replace:
                    new = new.replace(old, repl)
                if new != value:
                    changed += 1
                    con.execute(f'UPDATE "{table}" SET "{col}" = ? WHERE rowid = ?', (new, rowid))
            print(f"{table}.{col}: {changed} Zeilen {'geaendert' if args.apply else 'wuerden geaendert'}")
            total += changed
        # What is left of the old terms (e.g. other spelling such as lower case).
        for old, _ in args.replace:
            for table, col in COLUMNS:
                if table in tables:
                    n = con.execute(f'SELECT COUNT(*) FROM "{table}" WHERE lower("{col}") LIKE ?',
                                    (f"%{old.lower()}%",)).fetchone()[0]
                    if n:
                        print(f"Hinweis: {table}.{col} enthaelt '{old}' noch {n}x in anderer Schreibweise")
        if args.apply:
            con.commit()
            con.execute("VACUUM")  # drop old values from free pages of the file
            print(f"\n{total} Zeilen geschrieben.")
        else:
            con.rollback()
            print(f"\nProbelauf: {total} Zeilen betroffen, nichts geschrieben. Mit --apply ausfuehren.")
    except Exception:
        con.rollback()
        raise
    finally:
        con.close()


if __name__ == "__main__":
    main()
