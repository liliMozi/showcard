<div align="center">

<img src="./docs/assets/readme/icon.png" width="88" alt="Showcard" />

# showcard

**Higher-craft Generative UI for Claude Code, Codex, Antigravity, DeepSeek Harness & Hana — save it to your desk, and let different agents operate the exact same UI together.**

*Move past scrolling walls of plain text: conjure refined interactive interfaces inside your agents, lift them onto your desk, and collaborate across agents on one live surface.*

[中文](./README.zh.md) · [Download Desktop (`v0.1.1-beta`)](https://github.com/liliMozi/showcard/releases) · [Desktop Guide](./desktop/README.md) · [showcard.org](https://showcard.org) · [Specification 1.0](./spec/1.0.en.md)

<p><sub>Spec: CC BY 4.0 · Code: Apache-2.0 · Cross-Agent MCP Apps Companion</sub></p>

<p><img src="./docs/assets/readme/hero.jpg" width="100%" alt="Showcard — Generative UI breaking out of chat streams onto a sunlit desk" /></p>

</div>

| Higher-Craft Generative UI | Save & Lift to Your Desk | Operate Across Agents |
| --- | --- | --- |
| Ships with 10 curated recipes (decision matrix, timeline, slide deck, API bench, two-octave piano, and more) so Claude Code, Codex, and friends produce tactile, editorial-grade interfaces — not rough throwaway snippets. | Chats scroll away; great tools shouldn't. Pop any generated UI into a floating window, or dock it onto your persistent **Infinity Chalkboard** and **Collection** stacks. | Put one live UI on the shared board and multiple agents can reach into it together — what Claude Code builds, Codex, Antigravity, or Hana can inspect, click, and co-operate alongside you. |

### Use It in 30 Seconds

1. **Install the companion app**: Download **Showcard Desktop** from [GitHub Releases](https://github.com/liliMozi/showcard/releases) (notarized macOS Apple Silicon DMG/ZIP, or per-user Windows graphical Setup EXE).
2. **Connect your coding agents**: Open **Connect & Appearance** from the menu bar / system tray for one-click MCP setup across Claude Code, Codex, Antigravity, DeepSeek Harness, or any MCP host.
3. **Summon & dock**: Ask your agent for a decision matrix, API workbench, or piano — click the top-right action to detach it into a floating window, or fork it onto **Infinity Chalkboard** so another agent can operate it with you.

---

## I. Out of the Narrow Chat Box

<p align="center">
  <img src="./docs/assets/readme/chalkboard.jpg" width="100%" alt="Breaking out of the chat stream onto a persistent warm-paper Chalkboard desk" />
</p>

Conversational AI let us steer computers in plain language — at the cost of squeezing the entire graphical world back into a narrow scrolling text column. Ask for a tradeoff analysis and you get three pages of Markdown; ask for a tool and you get code you have to run yourself.

**Until the interface breaks out of the frame.** The Generative UI you ask for grows live inside the conversation, and never has to vanish into chat history: lift it onto your desktop as a floating window or place it on your **Infinity Chalkboard** to keep beside your work. Stream cards stay strictly private to the originating agent until *you* place them on the shared board.

---

## II. When Another Hand Touches the Same Keys

<p align="center">
  <img src="./docs/assets/readme/four-hands.jpg" width="100%" alt="Four hands on one surface — a human and multiple agents playing the same piano UI with colored ripples" />
</p>

An interface only a human can click is still half the story. The moment a generated UI rests on the shared Chalkboard, **you and multiple independent agents share one live surface.**

Claude Code can lay out an architecture decision matrix while Codex inspects its controls and toggles scenarios beside you in real time. Place a two-octave piano on the board and play a synchronized four-hands duet (`startAtUnixMs`) with multiple agents — every key press ripples across the live UI in each collaborator's own color and quiet badge. AI stops passing notes through glass and sits down at the same desk.

<p align="center">
  <img src="./docs/assets/readme/live-surfaces.jpg" width="100%" alt="Showcard Desktop live surfaces — multi-agent ripple piano duet, decision matrix, and open recipe library" />
</p>

---

## III. The Road to Generative UI

<p align="center">
  <img src="./docs/assets/readme/horizon.jpg" width="100%" alt="Open recipe folios releasing luminous cards into a golden-hour sky — the road to Generative UI" />
</p>

Software does not end in a single chat box that swallows every task, nor in a hundred walled-off apps that never speak to one another. It grows into living interfaces born on demand, kept on your desk, and shared across agents — backed by an open specification and reusable **Recipes**. An interface craft you refine with one agent today works across every compatible agent tomorrow.

---

## Download Showcard Desktop (`v0.1.1-beta`)

Get the single-binary companion app from **[GitHub Releases](https://github.com/liliMozi/showcard/releases)** (built with Go and `mygo`, bundling the MCP Apps server, Infinity Chalkboard, Collection stacks, frameless detached windows, and 10 official recipes):

| Platform | Download | Notes |
| --- | --- | --- |
| **macOS (Apple Silicon)** | `Showcard-0.1.1-beta-macOS-arm64.dmg` / `.zip` | Developer ID signed & Apple notarized |
| **Windows (x64 Installer)** | `Showcard-0.1.1-beta-Setup-x64.exe` | Per-user graphical installer with tray autostart & uninstaller (unsigned) |
| **Windows (x64 Portable)** | `Showcard-0.1.1-beta-Windows-x64.zip` | Extract and run `Showcard.exe` directly (unsigned) |

---

## Specification, Guides & Development

| Your goal | Start with |
| --- | --- |
| Make an interactive card | [Card authoring](guides/card-authoring.md) |
| Add Showcard support to your Agent | [Host integration](guides/host-integration.md) |
| Check your implementation | [Testing and adapter guide](guides/testing.md) |
| Teach an Agent a reusable UI recipe | [Recipe Creator](creator/README.md) |
| Read the normative contract | [Specification 1.0](spec/1.0.en.md) |
| Desktop MCP setup & source build | [Showcard Desktop](desktop/README.md) · [Releases](https://github.com/liliMozi/showcard/releases) |

### Run a Complete Example

Node.js 22.13+ or 24+ is required for specification & conformance development.

```sh
git clone https://github.com/liliMozi/showcard.git
cd showcard
npm ci
npm run demo
```

Open the loopback URL printed by the server. Edit a note and reload it; call the declared time tool and inspect the result.

```sh
npm run check:examples
npm run cli -- validate examples/host/card
npm run cli -- conformance --adapter ./examples/host/adapter.mjs
npm test
```

The reference adapter covers L1. Production authorization (L2), entity lifetimes and export (L3), and optional extensions require further host integration and validation. Passing L1 does not certify those features. See the [CLI documentation](packages/showcard/README.md) for source commands and adapter usage.

### Repository Layout

| Path | What is in it |
| --- | --- |
| `desktop/` | Cross-agent Showcard Desktop companion app (single-binary MCP Apps server, Infinity Chalkboard, Collection view, detached windows, built-in Recipe Store, and Windows graphical installer) |
| `spec/` | The specification in English and Chinese |
| `reference/` | A minimal L1 host shim in plain ES modules |
| `conformance/` | The tests behind chapter 9: static checks, an L0 harmlessness run, a sugar equivalence matrix for an injection layer, and a probe suite for a host |
| `creator/` | The Recipe Creator: a card skill (chapter 8) that interviews someone and builds a recipe package out of the answers |

## License

- Specification: [CC BY 4.0](LICENSE-SPEC)
- Code: [Apache-2.0](LICENSE-CODE)
- Examples and artwork: [Credits & licenses](docs/credits.html)
