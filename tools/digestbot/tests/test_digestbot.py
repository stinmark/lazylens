"""Unit tests for digestbot CLI, Markdown formatting, and webhook delivery."""

from __future__ import annotations

import io
import json
import urllib.error
import urllib.request

import pytest

from pulsepipe_digestbot import cli

HEALTHY_INPUT = "[]\n"
INCIDENT_INPUT = json.dumps(
    [
        {
            "url": "https://slow.example",
            "status": 200,
            "latency_ms": 820,
            "ok": False,
            "error": "latency 820ms exceeds 500ms",
        },
        {
            "url": "https://down.example",
            "status": 0,
            "latency_ms": 12,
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
    assert "All systems healthy." in stdout.getvalue()
    assert stderr.getvalue() == ""


def test_incident_report(streams) -> None:
    stdin, stdout, stderr = streams
    stdin.write(INCIDENT_INPUT)
    stdin.seek(0)

    code = cli.run([], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 1
    report = stdout.getvalue()
    assert "# PulsePipe Health Digest" in report
    assert "## Incident Summary (2 affected)" in report
    assert "`https://slow.example`" in report
    assert "status: 200; latency: 820ms; latency 820ms exceeds 500ms" in report
    assert "`https://down.example`" in report
    assert "status: no response; latency: 12ms; dial tcp: no such host" in report
    assert stderr.getvalue() == ""


def test_input_file(streams, tmp_path) -> None:
    _, stdout, stderr = streams
    path = tmp_path / "incidents.json"
    path.write_text(INCIDENT_INPUT, encoding="utf-8")

    code = cli.run(["--input", str(path)], stdin=io.StringIO(""), stdout=stdout, stderr=stderr)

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
        ["--webhook", "https://hooks.example/incidents"],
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
    assert "digestbot: webhook delivery failed" in stderr.getvalue()
    assert "All systems healthy." in stdout.getvalue()


def test_version(streams) -> None:
    _, stdout, stderr = streams
    code = cli.run(["--version"], stdin=io.StringIO(""), stdout=stdout, stderr=stderr)
    assert code == 0
    assert stdout.getvalue().strip() == "dev"
    assert stderr.getvalue() == ""


@pytest.mark.parametrize("raw", ["", "not json", "{}"])
def test_invalid_json_input(streams, raw: str) -> None:
    stdin, stdout, stderr = streams
    stdin.write(raw)
    stdin.seek(0)

    code = cli.run([], stdin=stdin, stdout=stdout, stderr=stderr)

    assert code == 1
    assert stdout.getvalue() == ""
    assert "digestbot:" in stderr.getvalue()


def test_invalid_cli_usage(streams) -> None:
    stdin, stdout, stderr = streams
    stdin.write(HEALTHY_INPUT)
    stdin.seek(0)

    with pytest.raises(SystemExit) as excinfo:
        cli.run(["--unknown"], stdin=stdin, stdout=stdout, stderr=stderr)

    assert excinfo.value.code == 1
    assert "digestbot: error:" in stderr.getvalue()
