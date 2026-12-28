# LazyLens

> **You be lazy. We'll keep an eye on it.**

`lazylens` is a small, hands-off health monitor for your websites and APIs — a quiet lens pointed at far-away servers so you don't have to babysit them. It's built from **three standalone CLI tools** using **only the Go and Python standard libraries**: no agents, no databases, no third-party runtime packages.

```text
peek  (take a peek → JSON)   │   flag  (raise flags → JSON)   │   memo  (leave a memo → Markdown)
```

They talk through plain JSON on stdin/stdout, so you can pipe them together, save the intermediate files, or run each one by itself. Errors and logs go to stderr. Every tool prints `dev` for `--version` and exits `0` on success, `1` on failure/alert.

## What LazyLens notices

- Resolved server **IP**, plus **GeoIP** location (`City, Country - ISP`) in `memo`
- **CDN** and edge/PoP (`Cloudflare (NBO)`, `CloudFront (JNB)`, `Fastly`, `Vercel`, `Akamai`)
- **Tech stack** from headers and the first 32 KB of HTML (`nginx`, `Next.js`, `WordPress`, …)
- **Redirect hops** and final destination URL
- **TLS certificate days left** (`-1` for plain HTTP or failed connections)
- Status code, latency in ms, and a clear `flag:` when something is off

## Project layout

```text
lazylens/
├── README.md                      ← you are here
├── assets/                        ← drop the mascot + your screenshots / demos here
└── tools/
    ├── README.md                  ← quick index of the tools
    ├── run.fish                   ← optional fish-shell pipeline runner
    ├── peek/
    │   ├── README.md              ← full peek docs
    │   ├── go.mod, main.go, checker.go, checker_test.go
    ├── flag/
    │   ├── README.md              ← full flag docs
    │   ├── go.mod, main.go, guard.go, guard_test.go
    └── memo/
        ├── README.md              ← full memo docs
        ├── pyproject.toml
        ├── src/lazylens/
        └── tests/test_memo.py
```

Each tool has its own README in its folder with every flag, env var, and example.

## Mascot & screenshots

Drop your captures into `./assets/` and link them here. Suggested files:

- `./assets/lazylens-mascot.png` — a sleepy little lens watching servers from a far-away shelf (great banner)
- `./assets/demo-healthy.png` — healthy details above `Nothing to report. Back to relaxing.`
- `./assets/demo-flags.png` — a flagged target with IP, location, CDN/edge, TLS, tech, redirects
- `./assets/demo-json.png` — raw `peek` JSON output

To embed them right in this page, uncomment and rename as needed:

<!--
![LazyLens](./assets/lazylens-mascot.png)
*You be lazy. We'll keep an eye on it.*

![All quiet](./assets/demo-healthy.png)
*Target details shown in full above `Nothing to report. Back to relaxing.`*

![Flags raised](./assets/demo-flags.png)
*GeoIP, CDN/edge, TLS expiry, tech stack, and redirect info when something is off*

![Raw JSON](./assets/demo-json.png)
*The 12-field JSON contract that flows between peek, flag, and memo*
-->

## Quick start (bash, zsh, or any POSIX shell)

You only need **Go 1.22+** and **Python 3.11+**. Run these from the repo root.

**Step 1 — take a peek:**

```sh
(cd tools/peek && go run . --urls "https://example.com,https://github.com") > results.json
```

**Step 2 — raise flags:**

```sh
(cd tools/flag && go run . --max-ms 500 --include-healthy) < results.json > flagged.json
```

`--include-healthy` passes quiet targets through too, so `memo` can show their details above `Nothing to report. Back to relaxing.`. Leave it out if you only want flagged targets.

**Step 3 — leave a memo:**

```sh
(cd tools/memo && PYTHONPATH=src python3 -m lazylens --no-geo) < flagged.json
```

Drop `--no-geo` to include GeoIP location lookups (uses `ip-api.com`, 2 s timeout, fails gracefully offline).

Example output:

```markdown
# LazyLens Memo

## All Quiet (1)

- `https://github.com`
  - ip: 20.87.245.0
  - location: Johannesburg, South Africa - Microsoft Corporation
  - status: 200; latency: 270ms
  - tech: none detected
  - state: healthy

Nothing to report. Back to relaxing.
```

### Or pipe it all in one line

```sh
(cd tools/peek && go run . --urls "https://example.com,https://github.com") \
  | (cd tools/flag && go run . --max-ms 500 --include-healthy) \
  | (cd tools/memo && PYTHONPATH=src python3 -m lazylens)
```

### Using PowerShell?

```powershell
Push-Location tools/peek
go run . --urls "https://example.com,https://github.com" | Set-Content ../results.json
Pop-Location

Push-Location tools/flag
Get-Content ../results.json -Raw | go run . --max-ms 500 --include-healthy | Set-Content ../flagged.json
Pop-Location

Push-Location tools/memo
$env:PYTHONPATH = "src"
Get-Content ../flagged.json -Raw | python -m lazylens
Pop-Location
```

### Prefer fish shell?

There's an optional runner that wires all three together. Run it from `tools/`:

```fish
fish run.fish --urls "https://example.com,https://github.com"
fish run.fish --urls "https://example.com" --incidents-only   # flags only
fish run.fish --urls "https://example.com" --show-json        # raw JSON on stderr
```

By default `run.fish` passes `--include-healthy` to `flag`, so `memo` shows each target's details above the healthy message even when nothing is flagged.

## The shared JSON contract

Each element of the JSON array passed between tools has this exact shape:

```json
[
  {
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
    "ok": true,
    "error": ""
  }
]
```

`flag` preserves every field untouched; it only updates `ok` and `error` on flagged targets.

## Flags at a glance

| Tool | Common flags | Env fallbacks |
| --- | --- | --- |
| `peek` | `--urls`, `--file`, `--stdin`, `--timeout 5s`, `--concurrency 5` | `PEEK_URLS`, `PEEK_TIMEOUT`, `PEEK_CONCURRENCY` |
| `flag` | `--input`, `--max-ms 500`, `--expected-status 200`, `--max-redirects -1`, `--min-tls-days -1`, `--include-healthy` | `FLAG_INPUT`, `FLAG_MAX_MS`, `FLAG_EXPECTED_STATUS`, `FLAG_MAX_REDIRECTS`, `FLAG_MIN_TLS_DAYS`, `FLAG_INCLUDE_HEALTHY=1` |
| `memo` | `--input`, `--webhook`, `--no-geo` | `WEBHOOK_URL`, `LAZYLENS_NO_GEO=1` (in `run.fish`) |

`-1` for `--max-redirects` / `--min-tls-days` means "don't check this". See each tool's README for all details and examples.

## Tests

```sh
(cd tools/peek && go test ./... && go vet ./...)
(cd tools/flag && go test ./... && go vet ./...)
(cd tools/memo && PYTHONPATH=src python3 -m pytest -q)
```

`memo` also ships an optional `pytest` extra: `python3 -m pip install -e '.[test]'` in `tools/memo`.
