"""Command-line interface and optional webhook delivery for lazylens-memo."""

from __future__ import annotations

import argparse
import json
import os
import sys
from typing import NoReturn, Sequence, TextIO
import urllib.error
import urllib.request

from . import __version__
from .report import TargetResult, format_report, parse_results

WEBHOOK_TIMEOUT = 10
GEOIP_TIMEOUT = 2
GEOIP_URL = "http://ip-api.com/json/{ip}?fields=status,country,city,isp"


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
        prog="lazylens-memo",
        description="Format LazyLens flag results as a Markdown memo.",
        stderr=stderr,
    )
    parser.add_argument(
        "--input",
        help="path to a flag JSON file (default: stdin)",
    )
    parser.add_argument(
        "--webhook",
        help='URL to POST {"content": "<markdown>"} to (default: WEBHOOK_URL)',
    )
    parser.add_argument(
        "--no-geo",
        action="store_true",
        help="disable external GeoIP lookups (useful offline or in isolated tests)",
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
                print(f"lazylens-memo: webhook returned HTTP {status}", file=stderr)
                return False
    except (urllib.error.URLError, OSError) as exc:
        print(f"lazylens-memo: webhook delivery failed: {exc}", file=stderr)
        return False
    return True


def lookup_geoip(ip: str, stderr: TextIO) -> str:
    """Resolve an IP to "City, Country - ISP" using ip-api.com.

    Returns an empty string on any lookup failure (network, timeout, rate limit,
    or malformed response) so report generation remains offline-safe.
    """
    url = GEOIP_URL.format(ip=ip)
    request = urllib.request.Request(url, headers={"Accept": "application/json"})
    try:
        with urllib.request.urlopen(request, timeout=GEOIP_TIMEOUT) as response:
            body = response.read().decode("utf-8", errors="replace")
        data = json.loads(body)
    except (urllib.error.URLError, OSError, json.JSONDecodeError, UnicodeDecodeError) as exc:
        print(f"lazylens-memo: geoip lookup skipped for {ip}: {exc}", file=stderr)
        return ""
    if not isinstance(data, dict) or data.get("status") != "success":
        return ""
    city = _clean_text(data.get("city"))
    country = _clean_text(data.get("country"))
    isp = _clean_text(data.get("isp"))
    location = ", ".join(part for part in (city, country) if part)
    if location and isp:
        return f"{location} - {isp}"
    return location or isp


def resolve_locations(results: Sequence[TargetResult], enabled: bool, stderr: TextIO) -> dict[str, str]:
    if not enabled:
        return {}
    locations: dict[str, str] = {}
    for target in results:
        ip = (target.ip or "").strip()
        if not ip or ip in locations:
            continue
        locations[ip] = lookup_geoip(ip, stderr)
    return locations


def _stdin_is_terminal(stdin: TextIO) -> bool:
    try:
        return stdin.isatty()
    except (AttributeError, OSError):
        return False


def _no_data(reason: str, stdout: TextIO, stderr: TextIO) -> int:
    """Report a clean, non-alerting result when no input data is available."""
    print(f"lazylens-memo: {reason}; nothing to report", file=stderr)
    print(format_report([]), end="", file=stdout)
    return 0


def _clean_text(value: object) -> str:
    if value is None:
        return ""
    return " ".join(str(value).split())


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

    if not args.input and _stdin_is_terminal(stdin):
        return _no_data("no incident data received on stdin", stdout, stderr)

    try:
        if args.input:
            with open(args.input, encoding="utf-8") as handle:
                raw = handle.read()
        else:
            raw = stdin.read()
    except FileNotFoundError:
        return _no_data(f"input file not found: '{args.input}'", stdout, stderr)
    except OSError as exc:
        print(f"lazylens-memo: cannot read input '{args.input}': {exc}", file=stderr)
        return 1

    if not raw.strip():
        source = f"input file '{args.input}' is empty" if args.input else "no incident data received on stdin"
        return _no_data(source, stdout, stderr)

    try:
        results = parse_results(raw)
    except ValueError as exc:
        print(f"lazylens-memo: {exc}", file=stderr)
        return 1

    locations = resolve_locations(results, enabled=not args.no_geo, stderr=stderr)
    report = format_report(results, locations=locations)
    print(report, end="", file=stdout)

    webhook = args.webhook or os.environ.get("WEBHOOK_URL")
    if webhook and not deliver_webhook(webhook, report, stderr):
        return 1
    return 1 if any(not r.ok or r.error.strip() for r in results) else 0


def main() -> int:
    return run()


if __name__ == "__main__":
    raise SystemExit(main())
