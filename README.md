# go-socks5

A tiny vendor-neutral Go CLI for testing SOCKS proxies with Go's standard `net/http.Transport`.

It sends a GET request through a SOCKS proxy, logs each important step to **stderr**, and writes the response payload from the target to **stdout** so it can be inspected or piped into another command.

## Quick start

Set one environment variable with the complete proxy URL, including scheme, optional userinfo, host, and port:

```bash
export SOCKS_PROXY_URL='socks5h://USERNAME:PASSWORD@HOST:PORT'
go run .
```

One-line form:

```bash
SOCKS_PROXY_URL='socks5h://USERNAME:PASSWORD@HOST:PORT' go run .
```

By default, the command requests:

```text
https://httpbin.org/ip
```

To capture only the payload, redirect stdout. Logs still go to stderr:

```bash
SOCKS_PROXY_URL='socks5h://USERNAME:PASSWORD@HOST:PORT' go run . > payload.json
```

## Proxy URL environment variables

The proxy URL may be supplied by either of these environment variables:

1. `SOCKS_PROXY_URL` (preferred)
2. `PROXY_URL` (fallback alias)

If both are set, `SOCKS_PROXY_URL` wins.

Accepted examples:

```text
socks5h://user:pass@proxy.example.com:1080
socks5://user:pass@proxy.example.com:1080
socks5h://proxy.example.com:1080
```

The URL must include:

- scheme: `socks5h://` or `socks5://`
- optional userinfo: `user:password@`
- domain/host: `proxy.example.com`
- explicit port: `1080`

Usernames/passwords are passed to the transport but are never printed in logs.

## Flags

```text
-proxy
    Complete SOCKS proxy URL. Overrides SOCKS_PROXY_URL / PROXY_URL.

-url
    Target URL to request through the proxy.
    Defaults to TARGET_URL or https://httpbin.org/ip.

-timeout
    Overall request timeout.
    Defaults to 30s.

-max-body-bytes
    Maximum response payload bytes to write to stdout.
    Defaults to 16384.
```

Example with flags:

```bash
go run . \
  -proxy 'socks5h://USERNAME:PASSWORD@HOST:PORT' \
  -url 'https://httpbin.org/headers' \
  -timeout 45s \
  -max-body-bytes 4096
```

You can also set the target with `TARGET_URL`:

```bash
SOCKS_PROXY_URL='socks5h://USERNAME:PASSWORD@HOST:PORT' \
TARGET_URL='https://httpbin.org/headers' \
go run .
```

## Output behavior

- Structured trace logs are written to stderr.
- The response body/payload is written to stdout.
- If the body exceeds `-max-body-bytes`, stdout contains the first N bytes and stderr includes a truncation log.

Example shape:

```text
stderr:
[go-socks5] 2026/05/20 09:00:00.000000 step=startup proxy_source="$SOCKS_PROXY_URL" target_source="default" timeout=30s max_body_bytes=16384
[go-socks5] 2026/05/20 09:00:00.000000 step=proxy_parsed url=socks5h://proxy.example.com:1080 host="proxy.example.com" port="1080" original_scheme="socks5h" transport_scheme="socks5" auth_configured=true
[go-socks5] 2026/05/20 09:00:00.000000 step=request_start target=https://httpbin.org/ip proxy=socks5h://proxy.example.com:1080
[go-socks5] 2026/05/20 09:00:01.000000 step=response_received status="200 OK" status_code=200 proto=HTTP/2.0 elapsed=850ms content_length=33 content_type="application/json"
[go-socks5] 2026/05/20 09:00:01.000000 step=payload_write destination=stdout bytes=33

stdout:
{"origin":"203.0.113.10"}
```

## Why `socks5h://` works here

Go's `net/http.Transport` is configured with a `socks5://` proxy URL. This example accepts `socks5h://` for curl-style familiarity and normalizes it to `socks5://` before giving it to the transport.

For HTTP(S) requests through Go's SOCKS5 transport, Go sends the target hostname and port to the SOCKS proxy during the SOCKS CONNECT handshake. That means the SOCKS proxy performs target DNS resolution remotely, which is the behavior usually meant by `socks5h`.

## Credentials with special characters

Because credentials are part of a URL, special characters must be URL-encoded.

For example, if your password is:

```text
pa:ss@word
```

encode it as:

```text
pa%3Ass%40word
```

Then run:

```bash
SOCKS_PROXY_URL='socks5h://user:pa%3Ass%40word@proxy.example.com:1080' go run .
```

Common encodings:

| Character | Encoded |
|---|---|
| `:` | `%3A` |
| `@` | `%40` |
| `/` | `%2F` |
| `?` | `%3F` |
| `#` | `%23` |
| `%` | `%25` |

## Testing/building

```bash
gofmt -w main.go main_test.go
go build ./...
go vet ./...
go test ./...
```

Note: on this local machine, `go test` / `go run` may hit a macOS `dyld: missing LC_UUID load command` issue unrelated to this project. `go build`, `go vet`, and `go test -c` validate compilation.
