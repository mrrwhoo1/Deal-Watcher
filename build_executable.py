#!/usr/bin/env python3
"""Build a standalone DealWatcher executable for the current OS using PyInstaller.

Output:
    Linux:   dist/DealWatcher
    Windows: dist/DealWatcher.exe

The bundled app includes Python, PySide6 and the Playwright driver.
Chromium itself is downloaded once on first launch into the app's data folder.
"""

from __future__ import annotations

import os
import shutil
import subprocess
import sys
from pathlib import Path

BASE_DIR = Path(__file__).resolve().parent


def main() -> None:
    try:
        import PyInstaller  # noqa: F401
    except ImportError:
        raise SystemExit("PyInstaller is not installed. Run: pip install -r requirements-build.txt")

    dist = BASE_DIR / "dist"
    build = BASE_DIR / "build"
    spec = BASE_DIR / "DealWatcher.spec"
    for p in (dist, build, spec):
        if p.is_dir():
            shutil.rmtree(p)
        elif p.is_file():
            p.unlink()

    sep = os.pathsep
    cmd = [
        sys.executable,
        "-m",
        "PyInstaller",
        "--noconfirm",
        "--clean",
        "--onefile",
        "--name",
        "DealWatcher",
        "--windowed" if os.name == "nt" else "--console",
        "--add-data",
        f"config.example.yaml{sep}.",
        "--collect-all",
        "playwright",
        "app.py",
    ]
    print("Running:", " ".join(cmd))
    subprocess.run(cmd, cwd=BASE_DIR, check=True)
    print("\nBuilt:", dist / ("DealWatcher.exe" if os.name == "nt" else "DealWatcher"))


if __name__ == "__main__":
    main()
