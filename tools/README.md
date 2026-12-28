# LazyLens tools

Three standalone CLI tools that pass a JSON array from one to the next. You can use them together in a pipeline or run any of them on its own:

```text
peek  (take a peek → JSON)   │   flag  (raise flags → JSON)   │   memo  (leave a memo → Markdown)
```

| Stage | Docs | What it does |
| --- | --- | --- |
| [`peek/`](./peek/README.md) | Go, stdlib only | Fetches URLs concurrently and emits IP, redirects, `final_url`, TLS days, CDN/PoP, tech, status, and latency |
| [`flag/`](./flag/README.md) | Go, stdlib only | Filters or annotates results using status, latency, redirect, and TLS expiry thresholds |
| [`memo/`](./memo/README.md) | Python 3.11+, stdlib only | Adds GeoIP location and formats a Markdown memo; optionally POSTs it to a webhook |

## Running the pipeline

From this `tools/` folder in **bash / zsh / any POSIX shell**:

```sh
(cd peek && go run . --urls "https://example.com,https://github.com") \
  | (cd flag && go run . --max-ms 500 --include-healthy) \
  | (cd memo && PYTHONPATH=src python3 -m lazylens --no-geo)
```

Or step by step by saving the intermediate JSON — see the [main README](../README.md#quick-start-bash-zsh-or-any-posix-shell) for bash, PowerShell, and fish examples.

## Optional fish runner

[`run.fish`](./run.fish) is a convenience wrapper for fish shell users; it is not required.

```fish
fish run.fish --urls "https://example.com,https://github.com" --max-ms 500 --no-geo
fish run.fish --help
```

By default it passes `--include-healthy` to `flag` so `memo` shows each target's details above `Nothing to report. Back to relaxing.`. Use `--incidents-only` for flags only, or `--show-json` to additionally print the raw `peek` JSON to stderr.
