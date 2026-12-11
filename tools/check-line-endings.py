#!/usr/bin/env python3
"""Verify that tracked scripts and workflow definitions use LF line endings."""

import subprocess
import sys
from pathlib import Path


LINE_ENDING_SUFFIXES = {
    ".be",
    ".bat",
    ".cmd",
    ".cjs",
    ".js",
    ".mjs",
    ".ps1",
    ".py",
    ".sh",
    ".yaml",
    ".yml",
}


def main() -> int:
    tracked_files = subprocess.run(
        ["git", "ls-files", "-z"],
        check=True,
        stdout=subprocess.PIPE,
    ).stdout.split(b"\0")
    invalid_files = []

    for raw_path in tracked_files:
        if not raw_path:
            continue
        path = Path(raw_path.decode())
        if path.suffix.lower() not in LINE_ENDING_SUFFIXES:
            continue

        content = path.read_bytes()
        carriage_return = content.find(b"\r")
        if carriage_return >= 0:
            line = content[:carriage_return].count(b"\n") + 1
            invalid_files.append((path, line))

    if invalid_files:
        for path, line in invalid_files:
            print(f"::error file={path},line={line}::CR character found; use LF line endings")
        return 1

    print("All tracked scripts and workflow definitions use LF line endings.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
