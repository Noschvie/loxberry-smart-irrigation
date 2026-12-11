#!/usr/bin/env python3
"""Verify that tracked source and configuration files use LF line endings."""

import subprocess
import sys
from pathlib import Path


LINE_ENDING_SUFFIXES = {
    ".be",
    ".bat",
    ".cmd",
    ".cjs",
    ".conf",
    ".css",
    ".example",
    ".go",
    ".js",
    ".json",
    ".md",
    ".mjs",
    ".mod",
    ".ps1",
    ".py",
    ".sh",
    ".sum",
    ".svg",
    ".templ",
    ".txt",
    ".yaml",
    ".yml",
}

LINE_ENDING_FILENAMES = {".dockerignore", ".gitattributes", ".gitignore", "LICENSE"}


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
        if (
            path.suffix.lower() not in LINE_ENDING_SUFFIXES
            and path.name not in LINE_ENDING_FILENAMES
            and not path.name.startswith(".env")
            and not path.name.startswith("Dockerfile")
        ):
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

    print("All tracked source and configuration files use LF line endings.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
