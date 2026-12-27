"""Command-line interface and optional webhook delivery for digestbot."""

from __future__ import annotations

import argparse
import json
import os
import sys
from typing import NoReturn, Sequence, TextIO
import urllib.error
import urllib.request

from . import __version__
from .report import format_report, parse_results

WEBHOOK_TIMEOUT = 10


class _ArgumentParser(argparse.ArgumentParser):
    def __init__(self, *args: object, stderr: TextIO | None = None, **kwargs: object) -> None:
        super().__init__(*args, **kwargs)
        self._stderr = stderr

    def error(self, message: str) -> NoReturn:
        stream = self._stderr if self._stderr is not None else sys.stderr
        self.print_usage(stream)
        print(f"{self.prog}: error: {message}", file=stream)
        raise SystemExit(1)


def build_parser(stderr: TextIO | None = None) -> argparse.ArgumentParser:
    parser = _ArgumentParser(
        prog="digestbot",
        description="Format PulsePipe healthguard results as a Markdown incident digest.",
        stderr=stderr,
    )
    parser.add_argument(
        "--input",
        help="path to a healthguard JSON file (default: stdin)",
    )
    parser.add_argument(
        "--webhook",
        help='URL to POST {"content": "<markdown>"} to (default: WEBHOOK_URL)',
    )
    parser.add_argument(
        "--version",
        action="store_true",
        help=f"print version ({__version__}) and exit",
    )
    return parser


def deliver_webhook(webhook: str, content: str, stderr: TextIO) -> bool:
    """POST the report as JSON; return True on a successful 2xx response."""
    payload = json.dumps({"content": content}).encode("utf-8")
    request = urllib.request.Request(
        webhook,
        data=payload,
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=WEBHOOK_TIMEOUT) as response:
            status = getattr(response, "status", 0)
            if status and not 200 <= status < 300:
                print(f"digestbot: webhook returned HTTP {status}", file=stderr)
                return False
    except (urllib.error.URLError, OSError) as exc:
        print(f"digestbot: webhook delivery failed: {exc}", file=stderr)
        return False
    return True


def run(
    argv: Sequence[str] | None = None,
    stdin: TextIO | None = None,
    stdout: TextIO | None = None,
    stderr: TextIO | None = None,
) -> int:
    stdin = stdin if stdin is not None else sys.stdin
    stdout = stdout if stdout is not None else sys.stdout
    stderr = stderr if stderr is not None else sys.stderr

    args = build_parser(stderr=stderr).parse_args(list(argv) if argv is not None else None)
    if args.version:
        print(__version__, file=stdout)
        return 0

    try:
        if args.input:
            with open(args.input, encoding="utf-8") as handle:
                raw = handle.read()
        else:
            raw = stdin.read()
        results = parse_results(raw)
    except (OSError, ValueError) as exc:
        print(f"digestbot: {exc}", file=stderr)
        return 1

    report = format_report(results)
    print(report, end="", file=stdout)

    webhook = args.webhook or os.environ.get("WEBHOOK_URL")
    if webhook and not deliver_webhook(webhook, report, stderr):
        return 1
    return 1 if results else 0


def main() -> int:
    return run()


if __name__ == "__main__":
    raise SystemExit(main())
