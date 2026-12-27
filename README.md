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
[{"url":"https://example.com","ip":"93.184.216.34","status":200,"latency_ms":142,"tech":["Cloudflare","Next.js"],"redirects":0,"final_url":"https://example.com","ok":true,"error":""}]
```

## Run locally

`pingcheck` (`--urls`, `--file`, or `--stdin`; `--timeout` default `5s`, `--concurrency` default `5`):

```sh
cd tools/pingcheck
go test ./...
go run . --urls "$TARGET_URLS" --timeout 5s --concurrency 5
```

`pingcheck` also resolves the target IP (`net.LookupIP`) and detects lightweight tech
signatures from response headers and the first 32KB of the body (`tech` is always an
array, never `null`).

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
digestbot --no-geo < incidents.json   # skip external GeoIP lookup
```

For failing targets with a non-empty `ip`, `digestbot` looks up location via
`http://ip-api.com/json/{ip}?fields=status,country,city,isp` (2s timeout, graceful
fallback). Use `--no-geo` for offline/isolated runs. The Markdown report includes IP,
location, and detected tech.

All three tools support `--version` (default output: `dev`). A fish shell pipeline runner
is also available from `tools/`:

```fish
fish run.fish --urls "$TARGETS" --max-ms 500 --no-geo
fish run.fish --urls "$TARGETS" --incidents-only  # only failing/degraded targets in the digest
fish run.fish --urls "$TARGETS" --show-json       # also print full pingcheck JSON to stderr
```

By default `run.fish` passes `--include-healthy` to `healthguard`, so `digestbot` shows
each target's details (IP, location, status, latency, tech, redirects) alongside
`All systems healthy.` even when nothing is degraded.

Full pipeline (POSIX shell):

```sh
(cd tools/pingcheck && go run . --urls "$TARGET_URLS") \
  | (cd tools/healthguard && go run . --max-ms 500) \
  | (cd tools/digestbot && python3 -m pulsepipe_digestbot --webhook "$WEBHOOK_URL")
```
