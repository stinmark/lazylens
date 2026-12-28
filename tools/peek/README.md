# peek

`peek` is the first stage of [LazyLens](../../README.md). It takes a quick look at each target URL using Go's standard library and prints a JSON array with everything the rest of the pipeline needs.

No third-party Go packages — just `net/http`, `net/http/httptrace`, `crypto/tls`, and friends.

## Run it

From this folder (`tools/peek`):

```sh
# A few URLs straight from the command line
go run . --urls "https://example.com,https://github.com"

# A newline-delimited list (blank lines and # comments are ignored)
go run . --file urls.txt

# Piped in from another command
printf "example.com\ngithub.com\n" | go run . --stdin

# Save the results for the next tool
go run . --urls "https://example.com" > results.json
```

URLs without a scheme automatically get `https://` (so `example.com` becomes `https://example.com`).

**PowerShell:**

```powershell
go run . --urls "https://example.com,https://github.com" | Set-Content results.json
Get-Content urls.txt | go run . --stdin
```

## Flags and environment variables

| Flag | Default | Env fallback | Meaning |
| --- | --- | --- | --- |
| `--urls LIST` | — | `PEEK_URLS` | Comma-separated target URLs |
| `--file PATH` | — | — | File with one target URL per line |
| `--stdin` | `false` | — | Read target URLs from stdin (also automatic when stdin is piped and no `--urls`/`--file` is given) |
| `--timeout DUR` | `5s` | `PEEK_TIMEOUT` | Per-request timeout (Go duration, e.g. `2s`, `500ms`) |
| `--concurrency N` | `5` | `PEEK_CONCURRENCY` | Maximum concurrent requests |
| `--version` | — | — | Print `dev` and exit |

`--help` prints usage. Exit code is `0` when the JSON array was written, `1` for bad flags, missing targets, or input/output errors. An unhealthy website is **not** a CLI error — it appears in the JSON with `"ok": false` and a message in `"error"`.

## What each field means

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

| Field | How it's found |
| --- | --- |
| `url` | Normalized input URL |
| `final_url` | Destination after redirects; defaults to `url` |
| `ip` | Connected server IP from `httptrace.GotConn`, with DNS lookup fallback; `""` if resolution fails |
| `status` | Final HTTP status code (`0` if no response) |
| `latency_ms` | Total request time in milliseconds |
| `redirects` | Number of redirects followed (capped at 10, Go's default limit) |
| `tls_days_left` | Full days until the leaf certificate's `NotAfter`; `-1` for plain HTTP or failed connections |
| `cdn`, `cdn_location` | Detected from response headers (see below); `""` when unknown |
| `tech` | Detected technologies; **always an array**, never `null` |
| `ok` | `true` only for a 2xx/3xx response with no transport error |
| `error` | Empty on success; otherwise a transport error or `HTTP <status>` |

### CDN & edge detection

| Header | `cdn` | `cdn_location` |
| --- | --- | --- |
| `CF-Ray: 8f1a2b3c4d5e-NBO` | `Cloudflare` | `NBO` (after `-`) |
| `X-Amz-Cf-Id` / `X-Amz-Cf-Pop: NBO50-P1` | `CloudFront` | `NBO` (first 3 characters of the PoP) |
| `X-Served-By: cache-jnb1234-JNB` | `Fastly` | `JNB` (last 3 characters after `-`) |
| `X-Vercel-Id: cpt1::iad1::...` | `Vercel` | `cpt1` (before `::`) |
| `X-Akamai-Transformed` or `Server: AkamaiGHost` | `Akamai` | `""` |

### Tech detection

Signatures come from `Server`, `X-Powered-By`, `X-AspNet-Version`, `X-Generator`, and the first 32 KB of the response body — for example `nginx`, `Apache`, `OpenResty`, `Caddy`, `PHP`, `Express`, `ASP.NET`, `Drupal`, `Next.js` (`__NEXT_DATA__` / `/_next/`), and `WordPress` (`/wp-content/`). CDN names live in `cdn`, not in `tech`.

## Next step

Pipe this JSON into [`flag`](../flag/README.md), or feed it directly to [`memo`](../memo/README.md).

## Tests

```sh
go test ./...
go vet ./...
```
