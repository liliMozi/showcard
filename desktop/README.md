# Showcard Desktop (`mygo`)

A lightweight, single-binary cross-agent **Showcard** companion app built with Go and [`github.com/egoist/mygo`](https://github.com/egoist/mygo) (`v1.0.0-beta.10`).

## Architecture

- **Native `mygo/ui` Shell (Evergarden aesthetic)**: Menu-bar resident tray app, warm-paper / midnight dual themes, concentric card-in-card panel, Cards desk, built-in **Recipe Store**, Coding Agent setup hub, and native detached window titlebars.
- **On-Demand Embedded `ui.WebView`**: Only actual Showcard HTML bodies (detached windows and live Recipe Store previews) mount a sandboxed native WebView (`WKWebView` / `WebView2` / `WebKitGTK`).
- **Single-Binary MCP Apps & CLI Plane**: Running `showcard-desktop mcp` or `showcard-desktop ctl ...` uses pure Go stdlib before any GUI initialization (zero Dock flash, auto-connects to or spawns the local daemon), serving `ui://showcard/card.html` (`text/html;profile=mcp-app`, `prefersBorder: false`) to **Antigravity**, **Codex**, **Claude Code**, and **DeepSeek Harness**.

## Build & Test

```sh
# Run all unit tests (including headless mygo/ui panel interaction tests)
go test ./...

# Build native binary (CGO_ENABLED=0)
CGO_ENABLED=0 go build -o build/showcard-desktop .

# Run MCP Apps stdio server
./build/showcard-desktop mcp

# Run headless daemon or inspect CLI
./build/showcard-desktop ctl --help
```
