#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-or-later
# Copyright (c) 2026 Noschvie
# Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service
"""Replace terms in the names of a database copy.

Replaces every occurrence of OLD by NEW (case-sensitive, inside the text)
in these columns:

  zones.name, history.zone_name, sequences.name, schedules.name

Everything else stays unchanged. Without --apply the script only shows
what would change; with --apply it writes all changes in one transaction.
Run it on a copy only, never on the live database.

The backend keeps its database in WAL mode: committed changes first go to
COPY.db-wal and reach COPY.db only once no other program has the file open.
With --apply the script therefore switches the copy to the rollback journal
(it stops if another program still holds the file) and afterwards re-opens
COPY.db alone to check that no old term is left.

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

    con = sqlite3.connect(path, timeout=1)
    if args.apply:
        # Fold a WAL into the file and keep all writes in COPY.db itself. This
        # needs the only connection: it fails while the backend, a DB browser
        # or a sqlite3 shell still has the file open.
        try:
            mode = con.execute("PRAGMA journal_mode=DELETE").fetchone()[0]
        except sqlite3.OperationalError as err:
            mode = str(err)
        if mode.lower() != "delete":
            con.close()
            sys.exit(f"FEHLER: {path} ist noch von einem anderen Programm geoeffnet ({mode}).\n"
                     "Backend, DB-Browser oder sqlite3 schliessen und erneut ausfuehren. Nichts geschrieben.")
    else:
        print("PROBELAUF: es wird nichts geschrieben (zum Schreiben --apply angeben).\n")
        if Path(f"{path}-wal").exists():
            print(f"Hinweis: {path}-wal existiert; --apply fuehrt sie in {path} zusammen.\n")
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

    if args.apply:
        verify(path, tables, args.replace)


def verify(path, tables, pairs):
    """Re-open the file alone and count what is left of the old terms."""
    for suffix in ("-wal", "-journal"):
        if Path(f"{path}{suffix}").exists():
            sys.exit(f"FEHLER: {path}{suffix} ist nach dem Schreiben noch vorhanden; "
                     f"{path} allein enthaelt die Aenderungen eventuell nicht.")
    con = sqlite3.connect(f"file:{path}?mode=ro", uri=True)
    try:
        left = 0
        for old, new in pairs:
            if old in new:  # e.g. Pool=Poolhaus: the old term stays by design
                continue
            for table, col in COLUMNS:
                if table in tables:
                    left += con.execute(f'SELECT COUNT(*) FROM "{table}" WHERE instr("{col}", ?) > 0',
                                        (old,)).fetchone()[0]
    finally:
        con.close()
    if left:
        sys.exit(f"FEHLER: Kontrolle von {path}: {left} Werte enthalten noch einen alten Begriff.")
    print(f"Kontrolle: {path} enthaelt keinen der alten Begriffe mehr (Schreibweise wie angegeben).")


if __name__ == "__main__":
    main()
