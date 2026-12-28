"""Parsing and Markdown formatting for PulsePipe healthguard results."""

from __future__ import annotations

import json
import re
from dataclasses import dataclass, field
from typing import Any, Sequence

HEALTHY_MESSAGE = "All systems healthy."
_WHITESPACE = re.compile(r"\s+")


@dataclass(frozen=True)
class TargetResult:
    """One entry of the shared PulsePipe JSON contract."""

    url: str
    final_url: str = ""
    ip: str = ""
    status: int = 0
    latency_ms: int = 0
    redirects: int = 0
    tls_days_left: int = -1
    cdn: str = ""
    cdn_location: str = ""
    tech: list[str] = field(default_factory=list)
    ok: bool = False
    error: str = ""

    @classmethod
    def from_dict(cls, data: dict[str, Any]) -> TargetResult:
        return cls(
            url=_as_text(data.get("url")),
            final_url=_as_text(data.get("final_url")),
            ip=_as_text(data.get("ip")),
            status=_as_int(data.get("status")),
            latency_ms=_as_int(data.get("latency_ms")),
            redirects=_as_int(data.get("redirects")),
            tls_days_left=_as_int(data.get("tls_days_left"), -1),
            cdn=_as_text(data.get("cdn")),
            cdn_location=_as_text(data.get("cdn_location")),
            tech=_as_text_list(data.get("tech")),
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


def format_report(
    results: Sequence[TargetResult],
    locations: dict[str, str] | None = None,
) -> str:
    """Render a Markdown digest of incidents plus any healthy targets provided."""
    locations = locations or {}
    incidents = [r for r in results if not r.ok or _clean(r.error)]
    healthy = [r for r in results if r.ok and not _clean(r.error)]

    lines = ["# PulsePipe Health Digest", ""]
    if incidents:
        lines += _section(f"Incident Summary ({len(incidents)} affected)", incidents, locations)
    if healthy:
        lines += _section(f"Healthy Targets ({len(healthy)})", healthy, locations)
    if not incidents:
        lines += [HEALTHY_MESSAGE, ""]
    return "\n".join(lines).rstrip("\n") + "\n"


def _section(title: str, targets: Sequence[TargetResult], locations: dict[str, str]) -> list[str]:
    lines = [f"## {title}", ""]
    for target in targets:
        lines += _target_lines(target, locations)
    lines.append("")
    return lines


def _target_lines(target: TargetResult, locations: dict[str, str]) -> list[str]:
    failing = not target.ok or bool(_clean(target.error))
    status = str(target.status) if target.status else "no response"
    detail = _clean(target.error) if target.error else ("unhealthy" if not target.ok else "healthy")
    url = _clean(target.url).replace("`", "'")
    ip = _clean(target.ip) or "unknown"
    location = _clean(locations.get(target.ip, "")) if target.ip else ""
    location_text = location or "unavailable"
    tech = ", ".join(_clean(t) for t in target.tech if _clean(t)) or "none detected"
    lines = [
        f"- `{url}`",
        f"  - ip: {ip}",
        f"  - location: {location_text}",
    ]
    cdn = _clean(target.cdn)
    if cdn:
        edge = _clean(target.cdn_location)
        lines.append(f"  - cdn: {cdn} ({edge})" if edge else f"  - cdn: {cdn}")
    lines.append(f"  - status: {status}; latency: {target.latency_ms}ms")
    if target.tls_days_left >= 0:
        lines.append(f"  - tls_days_left: {target.tls_days_left}")
    lines.append(f"  - tech: {tech}")
    if target.redirects > 0:
        destination = _clean(target.final_url).replace("`", "'") or "unknown"
        lines.append(f"  - redirects: {target.redirects}")
        lines.append(f"  - final_url: `{destination}`")
    lines.append(f"  - issue: {detail}" if failing else f"  - state: {detail}")
    return lines


def _as_text(value: Any) -> str:
    if value is None:
        return ""
    return str(value)


def _as_int(value: Any, fallback: int = 0) -> int:
    try:
        return int(value)
    except (TypeError, ValueError):
        return fallback


def _as_text_list(value: Any) -> list[str]:
    if not isinstance(value, list):
        return []
    return [_as_text(item) for item in value if _as_text(item)]


def _clean(value: str) -> str:
    return _WHITESPACE.sub(" ", value).strip()
