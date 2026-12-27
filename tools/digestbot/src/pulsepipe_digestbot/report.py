"""Parsing and Markdown formatting for PulsePipe healthguard results."""

from __future__ import annotations

import json
import re
from dataclasses import dataclass
from typing import Any, Sequence

HEALTHY_MESSAGE = "All systems healthy."
_WHITESPACE = re.compile(r"\s+")


@dataclass(frozen=True)
class TargetResult:
    """One entry of the shared PulsePipe JSON contract."""

    url: str
    status: int = 0
    latency_ms: int = 0
    ok: bool = False
    error: str = ""

    @classmethod
    def from_dict(cls, data: dict[str, Any]) -> TargetResult:
        return cls(
            url=_as_text(data.get("url")),
            status=_as_int(data.get("status")),
            latency_ms=_as_int(data.get("latency_ms")),
            ok=bool(data.get("ok", False)),
            error=_as_text(data.get("error")),
        )


def parse_results(raw: str) -> list[TargetResult]:
    """Decode a JSON array of target results, rejecting malformed input."""
    text = raw.strip()
    if not text:
        raise ValueError("empty input: expected a JSON array of target results")
    try:
        payload = json.loads(text)
    except json.JSONDecodeError as exc:
        raise ValueError(f"invalid JSON input: {exc}") from exc
    if not isinstance(payload, list):
        raise ValueError("expected a JSON array of target results")
    results: list[TargetResult] = []
    for index, item in enumerate(payload):
        if not isinstance(item, dict):
            raise ValueError(f"item {index} is not a JSON object")
        results.append(TargetResult.from_dict(item))
    return results


def format_report(results: Sequence[TargetResult]) -> str:
    """Render a clean Markdown digest of failing or degraded targets."""
    if not results:
        return f"# PulsePipe Health Digest\n\n{HEALTHY_MESSAGE}\n"

    lines = [
        "# PulsePipe Health Digest",
        "",
        f"## Incident Summary ({len(results)} affected)",
        "",
    ]
    for target in results:
        status = str(target.status) if target.status else "no response"
        detail = _clean(target.error) if target.error else ("unhealthy" if not target.ok else "degraded")
        url = _clean(target.url).replace("`", "'")
        lines.append(
            f"- `{url}` — status: {status}; latency: {target.latency_ms}ms; {detail}"
        )
    return "\n".join(lines) + "\n"


def _as_text(value: Any) -> str:
    if value is None:
        return ""
    return str(value)


def _as_int(value: Any) -> int:
    try:
        return int(value)
    except (TypeError, ValueError):
        return 0


def _clean(value: str) -> str:
    return _WHITESPACE.sub(" ", value).strip()
