# flag

`flag` is the middle stage of [LazyLens](../../README.md). It reads the JSON array from [`peek`](../peek/README.md), applies your thresholds, and writes JSON back out.

It's standard-library Go only, and it **preserves every metadata field untouched** (`final_url`, `ip`, `redirects`, `tls_days_left`, `cdn`, `cdn_location`, `tech`, `status`, `latency_ms`) so the next stage has the full picture.

## Run it

From this folder (`tools/flag`):

```sh
# Read from stdin (the usual case in a pipeline)
go run . --max-ms 500 < ../peek/results.json

# Or read from a file
go run . --input ../peek/results.json --max-ms 300

# Keep quiet targets in the output too (useful for memo)
go run . --max-ms 500 --include-healthy < ../peek/results.json
```

In a pipeline:

```sh
(cd tools/peek && go run . --urls "https://example.com") \
  | (cd tools/flag && go run . --max-ms 500 --include-healthy) \
  | (cd tools/memo && PYTHONPATH=src python3 -m lazylens --no-geo)
```

**PowerShell:**

```powershell
Get-Content ../peek/results.json -Raw | go run . --max-ms 500 --include-healthy | Set-Content flagged.json
```

## Flags and environment variables

| Flag | Default | Env fallback | Meaning |
| --- | --- | --- | --- |
| `--input PATH` | stdin | `FLAG_INPUT` | Read the peek JSON array from a file |
| `--max-ms MS` | `500` | `FLAG_MAX_MS` | Flag targets with `latency_ms > MS` (`>= 0`) |
| `--expected-status CODE` | `200` | `FLAG_EXPECTED_STATUS` | Flag targets whose status differs (`> 0`) |
| `--max-redirects N` | `-1` | `FLAG_MAX_REDIRECTS` | Flag targets with `redirects > N` when `N >= 0`; `-1` disables |
| `--min-tls-days N` | `-1` | `FLAG_MIN_TLS_DAYS` | Flag targets with `0 <= tls_days_left < N` when `N >= 0`; `-1` disables |
| `--include-healthy` | off | `FLAG_INCLUDE_HEALTHY=1` | Output every target, annotating only the ones that fail |
| `--version` | — | — | Print `dev` and exit |

`--help` prints usage.

### How decisions are made

A target gets flagged when **any** of these is true:

- `error` is non-empty, or `ok` is `false`
- `status != --expected-status`
- `latency_ms > --max-ms`
- `redirects > --max-redirects` (only when `--max-redirects >= 0`)
- `tls_days_left >= 0` **and** `tls_days_left < --min-tls-days` (only when `--min-tls-days >= 0`)

Plain HTTP and failed connections have `tls_days_left: -1`, so `--min-tls-days` never flags them as "expiring".

Flagged targets get `ok: false` and a semicolon-joined explanation in `error`, for example:

```text
latency 820ms exceeds 500ms; redirects 2 exceeds 0
```

By default only flagged targets are written to stdout. With `--include-healthy`, all targets are written in their original order, with quiet ones left as-is — handy when you want [`memo`](../memo/README.md) to show full details above `Nothing to report. Back to relaxing.`.

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | No flagged targets (also used for empty/terminal stdin, which prints `[]` and a note on stderr) |
| `1` | At least one target was flagged, or bad flags / malformed JSON |

Note that `--include-healthy` does **not** change the exit code — alerts are still based on failures only.

## Tests

```sh
go test ./...
go vet ./...
```
