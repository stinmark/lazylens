# memo

`memo` is the last stage of [LazyLens](../../README.md). It reads the JSON array from [`flag`](../flag/README.md) (or straight from [`peek`](../peek/README.md)), optionally looks up GeoIP location for each IP, and prints a short Markdown memo. It can also POST that memo to a webhook.

Requires **Python 3.11+** and uses **only the standard library** at runtime.

## Run it

From this folder (`tools/memo`):

```sh
# Read from stdin — no install needed
PYTHONPATH=src python3 -m lazylens < flagged.json

# Or read a file
PYTHONPATH=src python3 -m lazylens --input flagged.json

# Offline / isolated runs: skip external GeoIP lookups
PYTHONPATH=src python3 -m lazylens --no-geo < flagged.json

# Send the Markdown to a webhook
PYTHONPATH=src python3 -m lazylens --webhook "$WEBHOOK_URL" < flagged.json
```

Optional editable install (adds a `lazylens-memo` command and `pytest` for tests):

```sh
python3 -m pip install -e '.[test]'
lazylens-memo --no-geo < flagged.json
pytest
```

**PowerShell:**

```powershell
$env:PYTHONPATH = "src"
Get-Content flagged.json -Raw | python -m lazylens --no-geo
```

## Flags and environment variables

| Flag | Env fallback | Meaning |
| --- | --- | --- |
| `--input PATH` | — | Read JSON from a file instead of stdin |
| `--webhook URL` | `WEBHOOK_URL` | POST `{"content": "<markdown>"}` to this URL (10 s timeout) |
| `--no-geo` | — | Skip external GeoIP lookups |
| `--version` | — | Print `dev` and exit |

`--help` prints usage.

## GeoIP location

For targets with a non-empty `ip`, `memo` calls:

```text
http://ip-api.com/json/{ip}?fields=status,country,city,isp
```

with a **2-second timeout**. Successful responses render as `City, Country - ISP`. Network errors, timeouts, rate limits, or malformed responses fall back to `location: unavailable` with a short note on stderr — they never break the memo. Use `--no-geo` to disable the lookup entirely (recommended for offline runs and CI tests).

## What the memo looks like

When everything is quiet (with `--include-healthy` on `flag`), details come first and the summary sits at the bottom:

```markdown
# LazyLens Memo

## All Quiet (1)

- `https://github.com`
  - ip: 20.87.245.0
  - location: Johannesburg, South Africa - Microsoft Corporation
  - cdn: Cloudflare (NBO)
  - status: 200; latency: 270ms
  - tls_days_left: 64
  - tech: Next.js
  - state: healthy

Nothing to report. Back to relaxing.
```

When something gets flagged, each entry shows the full context:

```markdown
# LazyLens Memo

## Flags (1 raised)

- `https://example.com`
  - ip: 93.184.216.34
  - location: Johannesburg, South Africa - Cloudflare
  - cdn: Cloudflare (NBO)
  - status: 200; latency: 820ms
  - tls_days_left: 12
  - tech: Next.js
  - redirects: 1
  - final_url: `https://www.example.com`
  - flag: latency 820ms exceeds 500ms
```

Conditional lines: `cdn` only when a CDN is detected (edge in parentheses when known), `tls_days_left` only when `>= 0`, and `redirects` / `final_url` only when `redirects > 0`.

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | No flags, or no input data (prints `Nothing to report. Back to relaxing.` and a note on stderr) |
| `1` | At least one flag, failed webhook delivery, invalid JSON, or bad flags |

## Tests

```sh
PYTHONPATH=src python3 -m pytest -q
```

Tests mock `urllib.request.urlopen`, so they never hit the network.
