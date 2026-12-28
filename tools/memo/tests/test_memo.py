"""Unit tests for lazylens-memo CLI, Markdown formatting, and webhook delivery."""

from __future__ import annotations

import io
import json
import urllib.error
import urllib.request

import pytest

from lazylens import cli

HEALTHY_INPUT = "[]\n"
INCIDENT_INPUT = json.dumps(
    [
        {
            "url": "https://slow.example",
            "final_url": "https://www.slow.example/landing",
            "ip": "203.0.113.10",
            "status": 200,
            "latency_ms": 820,
            "redirects": 2,
            "tls_days_left": 64,
            "cdn": "Cloudflare",
            "cdn_location": "NBO",
            "tech": ["Next.js"],
            "ok": False,
            "error": "latency 820ms exceeds 500ms",
        },
        {
            "url": "https://down.example",
            "final_url": "https://down.example",
            "ip": "",
            "status": 0,
            "latency_ms": 12,
            "redirects": 0,
            "tls_days_left": -1,
            "cdn": "",
            "cdn_location": "",
            "tech": [],
            "ok": False,
            "error": "dial tcp: no such host",
        },
    ]
)


class FakeResponse:
    def __init__(self, status: int = 204) -> None:
        self.status = status

    def __enter__(self) -> FakeResponse:
        return self

    def __exit__(self, *_args: object) -> bool:
        return False


@pytest.fixture
def streams():
    stdin = io.StringIO()
    stdout = io.StringIO()
    stderr = io.StringIO()
    return stdin, stdout, stderr


def test_healthy_input(streams) -> None:
    stdin, stdout, stderr = streams
    stdin.write(HEALTHY_INPUT)
    stdin.seek(0)

    code = cli.run([], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 0
    assert "Nothing to report. Back to relaxing." in stdout.getvalue()
    assert stderr.getvalue() == ""


def test_incident_report(streams) -> None:
    stdin, stdout, stderr = streams
    stdin.write(INCIDENT_INPUT)
    stdin.seek(0)

    code = cli.run(["--no-geo"], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 1
    report = stdout.getvalue()
    assert "# LazyLens Memo" in report
    assert "## Flags (2 raised)" in report
    assert "`https://slow.example`" in report
    assert "ip: 203.0.113.10" in report
    assert "location: unavailable" in report
    assert "cdn: Cloudflare (NBO)" in report
    assert "status: 200; latency: 820ms" in report
    assert "tls_days_left: 64" in report
    assert "tech: Next.js" in report
    assert "redirects: 2" in report
    assert "final_url: `https://www.slow.example/landing`" in report
    assert "flag: latency 820ms exceeds 500ms" in report
    assert "`https://down.example`" in report
    assert "ip: unknown" in report
    assert "status: no response; latency: 12ms" in report
    assert "tech: none detected" in report
    assert "cdn:" not in report.split("`https://down.example`")[1]
    assert "tls_days_left:" not in report.split("`https://down.example`")[1]
    assert "flag: dial tcp: no such host" in report
    assert stderr.getvalue() == ""


def test_healthy_target_details_shown(streams) -> None:
    stdin, stdout, stderr = streams
    stdin.write(json.dumps([{
        "url": "https://github.com",
        "final_url": "https://github.com/",
        "ip": "140.82.112.3",
        "status": 200,
        "latency_ms": 42,
        "redirects": 1,
        "tls_days_left": 120,
        "cdn": "Cloudflare",
        "cdn_location": "NBO",
        "tech": ["Next.js"],
        "ok": True,
        "error": "",
    }]))
    stdin.seek(0)

    code = cli.run(["--no-geo"], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 0
    report = stdout.getvalue()
    assert "Nothing to report. Back to relaxing." in report
    assert "## All Quiet (1)" in report
    assert report.index("## All Quiet (1)") < report.index("Nothing to report. Back to relaxing.")
    assert "`https://github.com`" in report
    assert "ip: 140.82.112.3" in report
    assert "cdn: Cloudflare (NBO)" in report
    assert "status: 200; latency: 42ms" in report
    assert "tls_days_left: 120" in report
    assert "tech: Next.js" in report
    assert "redirects: 1" in report
    assert "final_url: `https://github.com/`" in report
    assert "state: healthy" in report
    assert "## Flags" not in report
    assert stderr.getvalue() == ""


def test_mixed_healthy_and_incident_report(streams) -> None:
    stdin, stdout, stderr = streams
    payload = json.loads(INCIDENT_INPUT)
    payload.append({
        "url": "https://ok.example",
        "final_url": "https://ok.example",
        "ip": "1.2.3.4",
        "status": 200,
        "latency_ms": 20,
        "redirects": 0,
        "tls_days_left": -1,
        "cdn": "",
        "cdn_location": "",
        "tech": [],
        "ok": True,
        "error": "",
    })
    stdin.write(json.dumps(payload))
    stdin.seek(0)

    code = cli.run(["--no-geo"], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 1
    report = stdout.getvalue()
    assert "## Flags (2 raised)" in report
    assert "## All Quiet (1)" in report
    assert "Nothing to report. Back to relaxing." not in report
    assert "state: healthy" in report


def test_no_redirect_lines_when_zero(streams) -> None:
    stdin, stdout, stderr = streams
    stdin.write(json.dumps([{
        "url": "https://down.example",
        "final_url": "https://down.example",
        "ip": "",
        "status": 503,
        "latency_ms": 12,
        "redirects": 0,
        "tls_days_left": -1,
        "cdn": "",
        "cdn_location": "",
        "tech": [],
        "ok": False,
        "error": "HTTP 503",
    }]))
    stdin.seek(0)

    code = cli.run(["--no-geo"], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 1
    report = stdout.getvalue()
    assert "redirects:" not in report
    assert "final_url:" not in report


def test_cdn_without_edge_and_tls_omitted_when_negative(streams) -> None:
    stdin, stdout, stderr = streams
    stdin.write(json.dumps([{
        "url": "https://akamai.example",
        "final_url": "https://akamai.example",
        "ip": "203.0.113.20",
        "status": 404,
        "latency_ms": 35,
        "redirects": 0,
        "tls_days_left": -1,
        "cdn": "Akamai",
        "cdn_location": "",
        "tech": ["nginx"],
        "ok": False,
        "error": "HTTP 404",
    }]))
    stdin.seek(0)

    code = cli.run(["--no-geo"], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 1
    report = stdout.getvalue()
    assert "cdn: Akamai" in report
    assert "cdn: Akamai ()" not in report
    assert "tls_days_left:" not in report


def test_parse_results_full_contract() -> None:
    from lazylens.report import parse_results

    payload = [{
        "url": "https://example.com",
        "final_url": "https://www.example.com",
        "ip": "93.184.216.34",
        "status": 200,
        "latency_ms": 142,
        "redirects": 1,
        "tls_days_left": 64,
        "cdn": "Cloudflare",
        "cdn_location": "NBO",
        "tech": ["Next.js"],
        "ok": True,
        "error": "",
    }]
    results = parse_results(json.dumps(payload))
    assert len(results) == 1
    target = results[0]
    assert target.url == "https://example.com"
    assert target.final_url == "https://www.example.com"
    assert target.ip == "93.184.216.34"
    assert target.status == 200
    assert target.latency_ms == 142
    assert target.redirects == 1
    assert target.tls_days_left == 64
    assert target.cdn == "Cloudflare"
    assert target.cdn_location == "NBO"
    assert target.tech == ["Next.js"]
    assert target.ok is True
    assert target.error == ""


def test_input_file(streams, tmp_path) -> None:
    _, stdout, stderr = streams
    path = tmp_path / "incidents.json"
    path.write_text(INCIDENT_INPUT, encoding="utf-8")

    code = cli.run(["--input", str(path), "--no-geo"], stdin=io.StringIO(""), stdout=stdout, stderr=stderr)

    assert code == 1
    assert "https://down.example" in stdout.getvalue()
    assert stderr.getvalue() == ""


def test_webhook_delivery(streams, monkeypatch: pytest.MonkeyPatch) -> None:
    stdin, stdout, stderr = streams
    stdin.write(INCIDENT_INPUT)
    stdin.seek(0)
    captured: list[urllib.request.Request] = []

    def fake_urlopen(request, timeout=10):
        captured.append(request)
        return FakeResponse(status=204)

    monkeypatch.setattr(cli.urllib.request, "urlopen", fake_urlopen)

    code = cli.run(
        ["--webhook", "https://hooks.example/incidents", "--no-geo"],
        stdin=stdin,
        stdout=stdout,
        stderr=stderr,
    )

    assert code == 1
    assert stderr.getvalue() == ""
    assert len(captured) == 1
    request = captured[0]
    assert request.full_url == "https://hooks.example/incidents"
    assert request.get_method() == "POST"
    assert request.get_header("Content-type") == "application/json"
    assert json.loads(request.data.decode("utf-8")) == {"content": stdout.getvalue()}


def test_webhook_from_env(streams, monkeypatch: pytest.MonkeyPatch) -> None:
    stdin, stdout, stderr = streams
    stdin.write(HEALTHY_INPUT)
    stdin.seek(0)
    captured: list[str] = []
    monkeypatch.setenv("WEBHOOK_URL", "https://hooks.example/from-env")
    monkeypatch.setattr(
        cli.urllib.request,
        "urlopen",
        lambda request, timeout=10: captured.append(request.full_url) or FakeResponse(),
    )

    code = cli.run([], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 0
    assert captured == ["https://hooks.example/from-env"]


def test_webhook_flag_overrides_env(streams, monkeypatch: pytest.MonkeyPatch) -> None:
    stdin, stdout, stderr = streams
    stdin.write(HEALTHY_INPUT)
    stdin.seek(0)
    captured: list[str] = []
    monkeypatch.setenv("WEBHOOK_URL", "https://hooks.example/from-env")
    monkeypatch.setattr(
        cli.urllib.request,
        "urlopen",
        lambda request, timeout=10: captured.append(request.full_url) or FakeResponse(),
    )

    code = cli.run(
        ["--webhook", "https://hooks.example/from-flag"],
        stdin=stdin,
        stdout=stdout,
        stderr=stderr,
    )

    assert code == 0
    assert captured == ["https://hooks.example/from-flag"]


@pytest.mark.parametrize(
    "error",
    [
        urllib.error.HTTPError("https://hooks.example", 500, "Server Error", {}, None),
        urllib.error.URLError("connection refused"),
    ],
)
def test_webhook_failure(streams, monkeypatch: pytest.MonkeyPatch, error: Exception) -> None:
    stdin, stdout, stderr = streams
    stdin.write(HEALTHY_INPUT)
    stdin.seek(0)

    def failing_urlopen(_request, timeout=10):
        raise error

    monkeypatch.setattr(cli.urllib.request, "urlopen", failing_urlopen)

    code = cli.run(
        ["--webhook", "https://hooks.example/broken"],
        stdin=stdin,
        stdout=stdout,
        stderr=stderr,
    )

    assert code == 1
    assert "lazylens-memo: webhook delivery failed" in stderr.getvalue()
    assert "Nothing to report. Back to relaxing." in stdout.getvalue()


def test_geoip_lookup_included_in_report(streams, monkeypatch: pytest.MonkeyPatch) -> None:
    stdin, stdout, stderr = streams
    stdin.write(INCIDENT_INPUT)
    stdin.seek(0)

    def fake_urlopen(request, timeout=10):
        assert timeout == 2
        assert request.full_url == "http://ip-api.com/json/203.0.113.10?fields=status,country,city,isp"
        payload = json.dumps(
            {"status": "success", "country": "United States", "city": "San Francisco", "isp": "Example ISP"}
        ).encode("utf-8")
        response = FakeResponse(status=200)
        response.read = lambda: payload  # type: ignore[attr-defined]
        return response

    monkeypatch.setattr(cli.urllib.request, "urlopen", fake_urlopen)

    code = cli.run([], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 1
    report = stdout.getvalue()
    assert "location: San Francisco, United States - Example ISP" in report
    assert "ip: 203.0.113.10" in report
    assert stderr.getvalue() == ""


def test_no_geo_flag_skips_lookup(streams, monkeypatch: pytest.MonkeyPatch) -> None:
    stdin, stdout, stderr = streams
    stdin.write(INCIDENT_INPUT)
    stdin.seek(0)

    def fail_if_called(_request, timeout=10):
        raise AssertionError("geoip lookup should not be called when --no-geo is set")

    monkeypatch.setattr(cli.urllib.request, "urlopen", fail_if_called)

    code = cli.run(["--no-geo"], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 1
    assert "location: unavailable" in stdout.getvalue()
    assert stderr.getvalue() == ""


def test_geoip_failure_is_graceful(streams, monkeypatch: pytest.MonkeyPatch) -> None:
    stdin, stdout, stderr = streams
    stdin.write(INCIDENT_INPUT)
    stdin.seek(0)

    def failing_urlopen(_request, timeout=10):
        raise urllib.error.URLError("timed out")

    monkeypatch.setattr(cli.urllib.request, "urlopen", failing_urlopen)

    code = cli.run([], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 1
    report = stdout.getvalue()
    assert "location: unavailable" in report
    assert "geoip lookup skipped for 203.0.113.10" in stderr.getvalue()


def test_geoip_rate_limit_is_graceful(streams, monkeypatch: pytest.MonkeyPatch) -> None:
    stdin, stdout, stderr = streams
    stdin.write(INCIDENT_INPUT)
    stdin.seek(0)

    response = FakeResponse(status=200)
    response.read = lambda: json.dumps({"status": "fail", "message": "rate limited"}).encode("utf-8")  # type: ignore[attr-defined]
    monkeypatch.setattr(cli.urllib.request, "urlopen", lambda _request, timeout=2: response)

    code = cli.run([], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 1
    assert "location: unavailable" in stdout.getvalue()
    assert stderr.getvalue() == ""


def test_version(streams) -> None:
    _, stdout, stderr = streams
    code = cli.run(["--version"], stdin=io.StringIO(""), stdout=stdout, stderr=stderr)
    assert code == 0
    assert stdout.getvalue().strip() == "dev"
    assert stderr.getvalue() == ""


def test_no_data_on_stdin(streams) -> None:
    stdin, stdout, stderr = streams
    stdin.write("")
    stdin.seek(0)

    code = cli.run([], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 0
    assert "Nothing to report. Back to relaxing." in stdout.getvalue()
    assert stderr.getvalue().strip() == "lazylens-memo: no incident data received on stdin; nothing to report"


def test_terminal_stdin_reports_no_data(streams) -> None:
    class TerminalStdin(io.StringIO):
        def isatty(self) -> bool:
            return True

    _, stdout, stderr = streams
    code = cli.run([], stdin=TerminalStdin(), stdout=stdout, stderr=stderr)

    assert code == 0
    assert "Nothing to report. Back to relaxing." in stdout.getvalue()
    assert "no incident data received on stdin; nothing to report" in stderr.getvalue()


def test_missing_input_file(streams, tmp_path) -> None:
    _, stdout, stderr = streams
    missing = tmp_path / "does-not-exist.json"

    code = cli.run(["--input", str(missing)], stdin=io.StringIO(""), stdout=stdout, stderr=stderr)

    assert code == 0
    assert "Nothing to report. Back to relaxing." in stdout.getvalue()
    assert "input file not found" in stderr.getvalue()
    assert "nothing to report" in stderr.getvalue()


@pytest.mark.parametrize("raw", ["not json", "{}"])
def test_invalid_json_input(streams, raw: str) -> None:
    stdin, stdout, stderr = streams
    stdin.write(raw)
    stdin.seek(0)

    code = cli.run([], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 1
    assert stdout.getvalue() == ""
    assert "lazylens-memo:" in stderr.getvalue()


def test_invalid_cli_usage(streams) -> None:
    stdin, stdout, stderr = streams
    stdin.write(HEALTHY_INPUT)
    stdin.seek(0)

    with pytest.raises(SystemExit) as excinfo:
        cli.run(["--unknown"], stdin=stdin, stdout=stdout, stderr=stderr)

    assert excinfo.value.code == 1
    assert "lazylens-memo: error:" in stderr.getvalue()
