# GoPost

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

A native desktop API client built with the [MyGo](https://mygo.egoist.dev) GUI framework, as a Postman alternative written in pure Go.

## Features (Phase 1)

- **HTTP** — all verbs, headers, query params, JSON/text bodies, `{{variable}}` interpolation, timeouts.
- **WebSocket** — handshake headers, initial message, collects inbound frames.
- **gRPC** — dynamic invocation via server reflection or local `.proto` files; JSON request body; metadata; TLS/plaintext.
- **MCP** — stdio and Streamable HTTP transports; `tools/list`, `tools/call`, `resources/list`, `prompts/list`, `ping`.
- **Import** — OpenAPI 3.x and Swagger 2.0 (JSON/YAML) → collection of executable requests with generated examples.
- **Persistence** — collections, requests, execution history and environments in local SQLite (MyGo SQLite plugin).
- **Environments** — named variable sets injected into requests via `{{name}}` placeholders.

## UI Layout

Three panes: collections/requests sidebar, request editor with protocol switcher, and a response viewer. Tabs for Request / History / Environments. `Import Spec` opens a native file dialog.

## Build & Run

Requirements: Go 1.27.5+ (auto toolchain), macOS 12+ / Windows 10+ / Linux.

```bash
cd gopost
go build -o gopost .      # build
go run .                  # run
go test ./...             # tests
```

Data is stored in `~/.gopost/gopost.db`.

## Notes

- The MyGo SQLite plugin uses a bundled native module; no external SQLite or C toolchain is required.
- We used `GOTOOLCHAIN=go1.27.5` and a local module cache because the machine's default cache volume had a corrupted `go-text/typesetting` extraction. If you hit "module does not contain package bidi/segmenter", clear the module cache with `go clean -modcache`.
- gRPC reflection requires the target server to enable the reflection service; otherwise supply `.proto` files in the request (ProtoPaths/ProtoFields) — the UI exposes the JSON body; proto file fields are available in the model for a future UI control.
- WebSocket execution collects up to 20 frames with a 15s quiet timer, then closes the connection.

## Project Structure

```
main.go                  app entry, data dir, window
internal/model/          domain types
internal/store/          SQLite persistence (typed CRUD)
internal/engine/         HTTP / WebSocket / gRPC / MCP executors
internal/importer/       OpenAPI 3.x + Swagger 2.0 importer
internal/ui/             MyGo native UI (immediate mode)
cmd/seed/                demo data generator
preview/, screenshots/   UI preview page and captured screenshots
```

## License

Released under the [MIT License](LICENSE). Free to use, modify and distribute,
including for commercial purposes, provided the copyright notice is retained.
