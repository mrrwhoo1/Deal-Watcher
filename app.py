#!/usr/bin/env python3
"""Entry point for packaged builds (opens the desktop GUI by default).

Usage:
    DealWatcher            -> opens desktop GUI
    DealWatcher --gui      -> opens desktop GUI
    DealWatcher --cli ...  -> runs the terminal watcher (passes remaining args through)
"""

from __future__ import annotations

import sys

import watcher


def main() -> int:
    args = sys.argv[1:]
    cli_mode = "--cli" in args
    if cli_mode:
        args = [a for a in args if a != "--cli"]
    else:
        args = [a for a in args if a != "--gui"]
    sys.argv = [sys.argv[0]] + args

    watcher.ensure_default_config()
    if cli_mode:
        watcher.main()
        return 0

    from desktop_gui import run_gui

    return run_gui(watcher.DEFAULT_CONFIG)


if __name__ == "__main__":
    sys.exit(main())
