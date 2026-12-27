# pulsepipe

A Website & API Health Monitoring pipeline built from three standalone CLI tools.
Each tool reads structured JSON on stdin and writes structured output on stdout;
errors and logs go to stderr. Exit codes: `0` = success, `1` = failure/alert.

```
pulsepipe/
├── tools/
│   ├── pingcheck/      # Go: HTTP checks -> JSON array on stdout
│   ├── healthguard/    # Go: threshold filter -> failing/degraded JSON array
│   └── digestbot/      # Python: Markdown incident summary (+ optional webhook)
└── README.md
```

Shared JSON contract (one object per target in a JSON array):

```json
[{"url": "https://example.com", "status": 200, "latency_ms": 142, "ok": true, "error": ""}]
```

## Run locally

`pingcheck` (`--urls`, `--file`, or `--stdin`; `--timeout` default `5s`, `--concurrency` default `5`):

```sh
cd tools/pingcheck
go test ./...
go run . --urls "$TARGET_URLS" --timeout 5s --concurrency 5
```

`healthguard` (`stdin` or `--input`; `--max-ms` default `500`, `--expected-status` default `200`):

```sh
cd tools/healthguard
go test ./...
go run . --max-ms 500 --expected-status 200 < results.json
```

`digestbot` (`stdin` or `--input`; `--webhook` or `WEBHOOK_URL` for optional POST of `{"content": "..."}`):

```sh
cd tools/digestbot
python3 -m venv .venv && . .venv/bin/activate
python3 -m pip install -e '.[test]'
pytest
digestbot --input incidents.json
digestbot --webhook "$WEBHOOK_URL" < incidents.json
```

All three tools support `--version` (default output: `dev`). Full pipeline:

```sh
(cd tools/pingcheck && go run . --urls "$TARGET_URLS") \
  | (cd tools/healthguard && go run . --max-ms 500) \
  | (cd tools/digestbot && python3 -m pulsepipe_digestbot --webhook "$WEBHOOK_URL")
```
