# Simple Radio

Simple Radio is an internet radio backend written in Go. It broadcasts a loop of local MP3s or relays a live MP3 feed over HTTP. Both modes use the same listening endpoint. The backend uses the Go standard library.

- **Playlist mode** loops eight CC0 lo-fi tracks in about 30 minutes and 41 seconds. A shared timeline tells every player which track is on air and where to start.
- **Upstream mode** shares one connection to an HTTP(S) MP3 feed across listeners. The relay keeps recent audio in a bounded buffer and reconnects when the feed drops.

## Quick start

From the repository root, with Go 1.27.5 or newer:

```sh
go run .
```

The server starts in playlist mode by default. Open [the HTML player](frontend/index.html) directly in a browser on the same machine and select the record to play or pause the radio. The local player defaults to `http://127.0.0.1:8448/`.

To host the player separately, publish the `frontend/` directory as static files. Before deploying, set the `radio-api-base` meta tag in `index.html` to your public HTTPS backend URL. Replace the example with your own address.

```html
<meta name="radio-api-base" content="https://your-radio.onrender.com">
```

If the tag is empty on a hosted page, the player uses the page's own origin for requests. To test locally on a custom port, set the tag to the matching local backend address.

The frontend uses locally installed system fonts through CSS font stacks. It ships no font files and makes no webfont requests.

## Configuration

Copy [`.env.example`](.env.example) to `.env` in the project root and edit the settings you need. From the project root, `go run .` loads `.env` at startup. Variables already set in the process environment take precedence. The file is optional and Git ignores it.

For a Render deployment, set the Go server's `RADIO_*` variables in the service dashboard. If you host the static frontend on Cloudflare Pages, set `radio-api-base` in `frontend/index.html` to the public backend URL. [Render environment variables](https://render.com/docs/configure-environment-variables) · [Cloudflare Pages build configuration](https://developers.cloudflare.com/pages/configuration/build-configuration/)

Use one `KEY=value` per line. Blank lines and lines starting with `#` are ignored. Single and double quotes can surround literal values.

| Variable | Default | Purpose |
| --- | --- | --- |
| `RADIO_HOST` | Empty | Bind address. Empty listens on all interfaces. Use `127.0.0.1` for local-only access. |
| `RADIO_PORT` | `8448` | HTTP port from 1 to 65535. |
| `RADIO_SOURCE` | `playlist` | Selects `playlist` or `upstream`. |
| `RADIO_PLAYLIST_FILE` | `app/files/playlist.json` | Playlist JSON file. Relative paths here are resolved from the server's working directory. |
| `RADIO_UPSTREAM_URL` | Empty | Required in upstream mode. Use a direct HTTP(S) MP3 stream URL. |
| `RADIO_READ_HEADER_TIMEOUT` | `5s` | Time limit for reading HTTP request headers. |
| `RADIO_IDLE_TIMEOUT` | `60s` | Time limit for idle HTTP keep-alive connections between requests. |

For live mode, set `RADIO_SOURCE` and `RADIO_UPSTREAM_URL` in `.env` or in the server's environment. Replace the example URL with your feed.

```dotenv
RADIO_SOURCE=upstream
RADIO_UPSTREAM_URL=https://radio.example.org/live.mp3
```

To switch back, set `RADIO_SOURCE=playlist`. Restart the process whenever you change the configuration. You can reuse the same binary.

### Testing a live relay

Use [`.env.upstream.example`](.env.upstream.example) as your local `.env` and run `go run .`. It points to the public [GWES WeatherRadio relay for NOAA station KXI87](https://www.weatherradio.org/state/tx). After startup, `GET /api/now-playing` reports `mode: "live"` and `status: "on_air"` once the server receives audio. `GET /` carries the relayed MP3 stream.

To test with your own source, start another instance in playlist mode on port `9448` and set `RADIO_UPSTREAM_URL=http://127.0.0.1:9448/` in the relay's environment.

## Editing the playlist

The array in [`app/files/playlist.json`](app/files/playlist.json) defines playback order. Each entry requires `title` and `filePath` and may include `artist` and `album`. Relative `filePath` values are resolved from the JSON file's directory. Restart the server after changing the playlist. When distributing a built binary, include `app/files/` for playlist mode and start the binary from the directory containing `app/`.

## HTTP API

| Endpoint | Playlist mode | Upstream mode |
| --- | --- | --- |
| `GET /` | Continuous MP3 stream from the current position in the playlist. | Continuous MP3 relay. Returns `503` while the feed is unavailable. |
| `GET /api/now-playing` | Returns `mode: "playlist"`, track metadata, `trackUrl`, `startedAt`, `serverTime`, `durationMs`, and `positionMs`. | Returns `mode: "live"`, `status` (`connecting`, `on_air`, or `reconnecting`), and `serverTime`. The current connection start time and station name are included when available. |
| `GET /api/tracks/{id}` | Serves a track by its playlist ID. HTTP Range requests return `206 Partial Content` for valid ranges. | Returns `404`. |

For synchronized playlist playback, resolve `trackUrl` against the API origin and seek to `positionMs / 1000`. This is the track position at `serverTime`. Recheck the position after buffering or resuming playback, and use `trackId` together with `startedAt` to identify each play of a track. Actual playback timing depends on the player's buffer and network delay.

A live player should reconnect to `/` after a relay interruption and retry with backoff while it receives `503`.

## How it works

```mermaid
flowchart LR
    A["Local MP3 files"] --> B["MP3 frame index and playlist clock"]
    C["Live MP3 URL"] --> D["One upstream connection and shared audio buffer"]
    B --> E["GET /"]
    D --> E
    B --> F["GET /api/now-playing"]
    D --> F
    B --> G["GET /api/tracks/{id}"]
```

In playlist mode, the backend indexes complete MP3 frames at startup and schedules delivery using their playback durations. In live mode, it reads the feed once and shares the latest complete chunks with active listeners. Each listener has a write deadline, so a slow connection can close independently.

## Performance and tests

In a short localhost benchmark of the playlist stream, 250 concurrent listeners stayed connected. Process CPU use dropped from about 70% to 10% of one logical core after the streaming loop was changed to send frame-aligned chunks. The benchmark used the earlier 192 kbps playlist and ran for about five seconds at each load level.

The current assets average 320 kbps. At that bitrate, 250 concurrent listeners need about 80 Mbps of outbound bandwidth before protocol overhead.

```sh
go test -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
go vet ./...
```

Tests cover environment validation, startup mode selection, MP3 parsing and file errors, playlist rollover, HTTP routing and Range requests, stream flushing and cancellation, and upstream reconnection with multiple listeners sharing a single feed.

## Project layout

| Path | Contents |
| --- | --- |
| [`main.go`](main.go) | Environment configuration, source selection, and server startup |
| [`app/`](app/) | Playlist timeline, HTTP handlers, live relay, and tests |
| [`app/helper/`](app/helper/) | Environment file loader |
| [`.env.example`](.env.example) | Template for local backend settings |
| [`frontend/`](frontend/) | Standalone radio player using HTML, CSS, and JavaScript |
| [`app/files/playlist.json`](app/files/playlist.json) | Playlist order and metadata |
| [`app/files/audio/lofi/`](app/files/audio/lofi/) | Local lo-fi playlist assets |

The bundled recordings are by **HoliznaCC0** and released under CC0 1.0 Universal. Track-by-track credits and download provenance are in the [audio sources file](app/files/audio/lofi/SOURCES.md).
