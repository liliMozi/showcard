# Showcard Desktop (`mygo`)

A lightweight, single-binary cross-agent **Showcard** companion app built with Go and [`github.com/egoist/mygo`](https://github.com/egoist/mygo) (`v1.0.0-beta.10`).

## Architecture

- **Infinity Chalkboard (`无限黑板`) & Collection Shell**: Menu-bar resident tray app with warm-paper / midnight dual themes, multi-page drag-and-tile Infinity Chalkboard, messy-stack Collection piles, built-in **Recipe Store**, Coding Agent setup hub, and frameless detached card windows with cameo provenance avatars.
- **Strict Per-App Privacy vs. Shared Chalkboard**: Ephemeral cards summoned inside an Agent's chat (`show_card`) remain private to the summoning app (`SHOWCARD_HOST_ID`) until explicitly docked onto **无限黑板** (`收到黑板` / `card_fork_to_board` / `dock-back`). Only cards on **无限黑板** are returned by `list_board_cards` and open to cross-agent collaboration.
- **Multi-Agent Live Interaction (`card_action`)**: Authorized Agents can inspect visible controls (`describe_elements`) and drive live cards (`click_element`, polyphonic `click_sequence` with `startAtUnixMs` duet sync, `type_text`, `drag_element`, `press_key`) with per-agent colored contact ripples and badges.
- **Single-Binary MCP Apps & Native Bridge Plane**: Running `showcard-desktop mcp` or `showcard-desktop ctl ...` uses pure Go stdlib before any GUI initialization, serving `ui://showcard/card-v2.html` (`text/html;profile=mcp-app`) to **Antigravity**, **Codex**, **Claude Code**, and **DeepSeek Harness**, while **HanaAgent** connects natively via its built-in `showcard-board` v2 App with zero conflict against Hana's internal `show_card` / `ui_action`.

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

# Cross-build Windows x64 graphical installer & portable archive
sh tools/win-installer/build.sh --version 0.1.0-beta --out dist
```
