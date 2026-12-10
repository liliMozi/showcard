package hosts

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Env supplies filesystem paths so host detection and installation stay 100% testable in t.TempDir().
type Env struct {
	HomeDir string
	DataDir string
	ExePath string
}

// HostStatus describes a Coding Agent's detection state, inline rendering mode, and installability.
type HostStatus struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Detected      bool   `json:"detected"`
	Connected     bool   `json:"connected"`
	InlineMode    string `json:"inlineMode"` // "mcp-apps" | "slot-plugin"
	InlineLabel   string `json:"inlineLabel"`
	ConfigPath    string `json:"configPath"`
	Snippet       string `json:"snippet"`
	CanAutoInstall bool  `json:"canAutoInstall"`
}

const triggerSkillMD = `---
name: showcard
description: >-
  Present reading digests, structured comparisons, timelines, slide decks (PPT),
  and interactive Hana Magic Cards inline in chat using the showcard MCP server.
---

# Showcard & Hana Official Cards

When the user asks for a visual summary card, comparison table, timeline, PPT slide deck, or interactive mini-card:

1. Call ` + "`list_recipes`" + ` to inspect installed recipes, then call ` + "`get_card_recipe(recipeId)`" + ` for its exact schema and House Style guide.
2. **Official Hana templates (` + "`castMode: \"state\"`" + ` — fastest, no HTML needed)**: pass ` + "`recipeId`" + ` and ` + "`state`" + ` directly to ` + "`show_card({ title, recipeId, state })`" + `:
   - ` + "`hana-folio-overview`" + `: 花笺 · 概览卡（导语、分节、要点、表格、来源、结论）
   - ` + "`hana-folio-comparison`" + `: 花笺 · 对比卡（多列对比矩阵与结论）
   - ` + "`hana-folio-timeline`" + `: 花笺 · 时间线卡（阶段与事件脉络）
   - ` + "`hana-folio-slides`" + `: 花笺 · 幻灯片 PPT（12 种页型、7 种 SVG 图表、键盘翻页）
   - ` + "`hana-magic-todo`" + `: 魔法卡片 · 待办清单（可勾选、增删、双向同步）
   - ` + "`hana-magic-pomodoro`" + `: 魔法卡片 · 专注番茄钟
   - ` + "`hana-magic-piano`" + `: 魔法卡片 · 双八度钢琴
   - ` + "`hana-magic-note`" + `: 魔法卡片 · 纸感便签
3. **Custom HTML cards (` + "`hana-card-style`" + `)**: when no template fits, author clean self-contained HTML using host CSS variables (` + "`--bg-card`" + `, ` + "`--text`" + `, ` + "`--border`" + `, ` + "`--accent`" + `, ` + "`--font-serif`" + `, ` + "`--font-ui`" + `) and ` + "`window.card.state`" + `, then call ` + "`show_card({ title, html, state })`" + `.
4. **ChatGPT Work / Codex inline rendering (` + "`visualize`" + `)**:
   - Always mint the card via ` + "`show_card`" + ` first so it syncs to the Showcard desktop Chalkboard and supports Detach.
   - ` + "`show_card`" + ` returns a ` + "`visualizePath`" + ` pointing to a ready-to-render Hana warm-paper HTML fragment (no ` + "`<!doctype>`" + `/wrapper tags, no ` + "`fetch`" + `).
   - When running in ChatGPT Work / Codex where inline ` + "`visualize`" + ` display is supported, copy ` + "`visualizePath`" + ` untouched into your thread's writable visualization/work directory if needed (so the conversation can read it), and emit a standalone line in your final response:
     ` + "```text\n\ue200visualize\ue202{\"path\":\"<absolute-path-to-fragment>.html\"}\ue201\n```" + `
   - Do NOT strip or rewrite the Hana warm-paper styling; keep the fragment intact so the card renders inline in authentic Hana style.
5. **Inline card actions (` + "`弹出`" + ` & ` + "`收到黑板`" + `)**:
   - Call ` + "`card_detach({ cardId })`" + ` when the user asks to pop a card out into a standalone desktop window.
   - Call ` + "`card_fork_to_board({ cardId })`" + ` when the user asks to fork a card instance onto their Showcard desktop Chalkboard.
6. **Shared Chalkboard & Live card operation (` + "`list_board_cards`" + ` & ` + "`card_action`" + `)**:
   - Cards summoned by ` + "`show_card`" + ` stay private to this app until the user clicks ` + "`收到黑板`" + ` or asks for ` + "`card_fork_to_board({ cardId })`" + `.
   - Call ` + "`list_board_cards`" + ` to inspect shared live cards currently docked on the Infinity Chalkboard (无限黑板) across agents.
   - Call ` + "`card_action({ cardId, action: \"describe_elements\", agentName })`" + ` first to read visible interactive controls and their ` + "`elementId`" + `s (on ` + "`hana-magic-piano`" + `, every key reports its ` + "`label`" + ` like ` + "`C4`" + `–` + "`C6`" + ` and ` + "`midi`" + ` ` + "`60`" + `–` + "`84`" + `).
   - Call ` + "`card_action({ cardId, action: \"click_sequence\", agentName, startAtUnixMs, steps: [{ elementIds: [...], atMs, holdMs }, ...] })`" + ` to play melodies, polyphonic chords, or synchronized multi-agent duets directly on the piano card (each agent gets a distinct colored ripple), or ` + "`click_element`" + ` / ` + "`type_text`" + ` / ` + "`drag_element`" + ` / ` + "`press_key`" + ` on any interactive card.
`

const antigravityUIMockupSkillMD = `---
name: ui-mockup
description: >-
  Design and render interactive UI mockups, component prototypes, layout A/B
  explorations, wireframes, diagrams, and live stateful widgets inline in chat
  using Showcard (with one-click standalone Detach window and Chalkboard
  side-by-side comparison). Use whenever the user asks for a UI mockup,
  interface prototype, visual layout exploration, or interactive widget.
---

# UI Mockups & Interactive Prototypes via Showcard (Antigravity)

Use the ` + "`showcard`" + ` MCP server (` + "`show_card`" + ` / ` + "`update_card`" + `) as your primary canvas for UI mockups, component prototypes, layout comparisons, interactive diagrams, and data visualizations. Unlike static one-off HTML files, Showcard renders live inline in chat **and** lets the user click **弹出** (` + "`card_detach`" + `) to inspect a mockup in a full desktop window or **收到黑板** (` + "`card_fork_to_board`" + `) to compare multiple design variants side by side on their desktop Chalkboard.

## 1. Self-Contained CSP & Semantic Theme Tokens

- **Zero external CDNs**: Showcard sandboxes frames with ` + "`default-src 'none'`" + `. Do NOT include external ` + "`<script src=\"...\">`" + ` (including Tailwind CDN) or external font links. Write clean, modern inline CSS (Flexbox + CSS Grid) and vanilla JS/SVG/Canvas.
- **Always use host-injected semantic variables** instead of hardcoded light/dark hex colors so every mockup adapts cleanly to both **Warm Paper (Light)** and **Midnight (Dark)** themes:
  - Surfaces: ` + "`--bg`" + `, ` + "`--bg-card`" + `, ` + "`--sidebar-bg`" + `, ` + "`--overlay-subtle`" + `
  - Ink: ` + "`--text`" + `, ` + "`--text-light`" + `, ` + "`--text-muted`" + `
  - Structure & accents: ` + "`--border`" + `, ` + "`--accent`" + `, ` + "`--accent-hover`" + `, ` + "`--accent-light`" + `, ` + "`--green`" + `, ` + "`--danger`" + `
  - Typography & radii: ` + "`--font-serif`" + `, ` + "`--font-ui`" + `, ` + "`--font-mono`" + `, ` + "`--radius-card`" + `, ` + "`--control-radius`" + `, ` + "`--space-xs`" + `..` + "`--space-lg`" + `
- **Canvas & Typography**: For ` + "`<canvas>`" + `, read computed styles from ` + "`document.documentElement`" + ` and redraw when ` + "`data-theme`" + ` changes. Keep ` + "`12px`" + ` as the minimum text size (including SVG ` + "`<text>`" + ` labels) and apply ` + "`font-variant-numeric: tabular-nums`" + ` on live numbers and metrics.

## 2. Flush Inline Layout & Dual-Mode Sizing

- **Flush inline layout (no card-in-card)**: The Showcard inline shell already provides the outer warm-paper frame and shadow. Keep your top-level mockup flush without wrapping the whole body in a second bordered card box; separate internal regions with ` + "`1px solid var(--border)`" + ` hairlines or ` + "`var(--sidebar-bg)`" + ` sub-panels.
- **Think compact inline (` + "`<= 480px`" + ` target)**: Keep at most one compact top control row (e.g., variant switcher or state toggles). Avoid stacking multiple rows of filters/search/toolbars or nested fixed-height ` + "`overflow-y: auto`" + ` scroll traps inside inline embeds.
- **Never size inline containers with viewport height**: NEVER put ` + "`100vh`" + `, ` + "`min-height: 100vh`" + `, or unconditional ` + "`height: 100%`" + ` on top-level containers — inline height derives from content. Put full-window flex expansion strictly behind ` + "`html[data-card-sizing=\"viewport\"]`" + ` so the mockup stays compact inline while filling the frame gracefully when popped out via **弹出** or placed on the **Chalkboard**.
- **Responsive grids & narrow viewports**: Use fluid widths (` + "`width: 100%; min-width: 0`" + `), responsive CSS Grid (` + "`repeat(auto-fit, minmax(200px, 1fr))`" + `), and horizontally scrollable tab strips / wide tables (` + "`overflow-x: auto; white-space: nowrap`" + `) rather than shrinking labels below ` + "`12px`" + `.

## 3. Interactive Mockup Workflows

- **In-Card Variant & State Switcher**: For design explorations, add a compact top segmented control (e.g., ` + "`方案 A / 方案 B`" + ` or ` + "`默认 / 空状态 / 加载中 / 错误`" + `) backed by ` + "`window.card.state.set('variant', ...)`" + ` (or ` + "`[data-persist]`" + `) so the user can toggle states live and keep their selection synced across chat and detached windows.
- **Side-by-Side Chalkboard Comparison**: When the user wants to compare 2–3 distinct UI directions simultaneously, mint one card per direction (or offer to fork variants) so they can click **收到黑板** on each and arrange them side by side.
- **Iterative In-Place Updates**: When refining an existing mockup ("把圆角改小一点" / "换紧凑布局"), call ` + "`update_card({ cardId, title, html })`" + ` to hot-update the same card entity in place rather than spawning redundant cards.
- **Hana UI Craft**: Use crisp inline Lucide-style SVGs (` + "`stroke-width=\"1.75\" stroke-linecap=\"round\" stroke-linejoin=\"round\"`" + `), serif editorial headlines paired with crisp sans-serif UI controls, and natural user-facing copy (no developer jargon or redundant default labels).
`

const showcardLogoSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="128" height="128" viewBox="0 0 128 128" fill="none">
  <rect x="20" y="28" width="76" height="82" rx="14" transform="rotate(-6 20 28)" fill="#F4F0EA" stroke="#7A6058" stroke-opacity="0.28" stroke-width="3"/>
  <rect x="28" y="20" width="78" height="86" rx="14" fill="#FCFAF5" stroke="#537D96" stroke-width="3.5"/>
  <rect x="42" y="36" width="32" height="6" rx="3" fill="#537D96" fill-opacity="0.85"/>
  <rect x="42" y="50" width="50" height="8" rx="4" fill="#3B3D3F" fill-opacity="0.88"/>
  <rect x="42" y="66" width="42" height="5" rx="2.5" fill="#6B6F73" fill-opacity="0.45"/>
  <rect x="42" y="77" width="48" height="5" rx="2.5" fill="#6B6F73" fill-opacity="0.35"/>
  <circle cx="88" cy="39" r="5" fill="#537D96" fill-opacity="0.22"/>
</svg>
`

// DetectAll inspects the 4 target Coding Agents read-only.
func DetectAll(env Env) []HostStatus {
	exe := env.ExePath
	if exe == "" {
		exe = "showcard-desktop"
	}

	agyPluginsDir := filepath.Join(env.HomeDir, ".gemini", "config", "plugins")
	agyInstalled := fileExists(filepath.Join(agyPluginsDir, "showcard", "plugin.json"))

	codexDir := filepath.Join(env.HomeDir, ".codex")
	codexConfig := filepath.Join(codexDir, "config.toml")
	codexConnected := fileContains(codexConfig, "[mcp_servers.showcard]")

	claudeDir := filepath.Join(env.HomeDir, ".claude")
	claudeSkill := filepath.Join(claudeDir, "skills", "showcard", "SKILL.md")
	claudeConnected := fileExists(claudeSkill)

	dshDir := filepath.Join(env.HomeDir, ".dsh")
	dshPatch := filepath.Join(env.DataDir, "dsh-showcard-patch.yml")
	dshConnected := fileExists(dshPatch)

	hanaDir := filepath.Join(env.HomeDir, ".hanako")
	hanaDetected := dirExists(hanaDir) || dirExists("/Applications/HanaAgent.app")

	return []HostStatus{
		{
			ID:             "hana",
			Name:           "Hana (HanaAgent)",
			Detected:       hanaDetected,
			Connected:      hanaDetected,
			InlineMode:     "native-app",
			InlineLabel:    "内置无限黑板 App（与会话内卡片零冲突）",
			ConfigPath:     hanaDir,
			Snippet:        "Hana 内置 showcard-board 应用，启动 Showcard 后自动连通无限黑板（无需配置 MCP）。",
			CanAutoInstall: false,
		},
		{
			ID:             "antigravity",
			Name:           "Antigravity",
			Detected:       dirExists(filepath.Join(env.HomeDir, ".gemini")),
			Connected:      agyInstalled,
			InlineMode:     "mcp-apps",
			InlineLabel:    "聊天流原生内联 (MCP Apps)",
			ConfigPath:     filepath.Join(agyPluginsDir, "showcard"),
			Snippet:        antigravitySnippet(exe),
			CanAutoInstall: true,
		},
		{
			ID:             "codex",
			Name:           "Codex",
			Detected:       dirExists(codexDir),
			Connected:      codexConnected,
			InlineMode:     "mcp-apps",
			InlineLabel:    "聊天流内联 (MCP Apps)",
			ConfigPath:     codexConfig,
			Snippet:        codexSnippet(exe),
			CanAutoInstall: true,
		},
		{
			ID:             "claude-code",
			Name:           "Claude Code",
			Detected:       dirExists(claudeDir) || fileExists(filepath.Join(env.HomeDir, ".claude.json")),
			Connected:      claudeConnected,
			InlineMode:     "mcp-apps",
			InlineLabel:    "MCP + 触发 Skill",
			ConfigPath:     claudeSkill,
			Snippet:        claudeSnippet(exe),
			CanAutoInstall: true,
		},
		{
			ID:             "dsh",
			Name:           "DeepSeek Harness",
			Detected:       dirExists(dshDir),
			Connected:      dshConnected,
			InlineMode:     "slot-plugin",
			InlineLabel:    "MCP + DSH 槽位插件",
			ConfigPath:     dshPatch,
			Snippet:        dshSnippet(exe),
			CanAutoInstall: true,
		},
	}
}

// Install writes the integration config for a single Coding Agent upon explicit user action.
func Install(env Env, hostID string) (string, error) {
	exe := env.ExePath
	if exe == "" {
		return "", fmt.Errorf("executable path is empty")
	}
	switch hostID {
	case "hana":
		return "Hana 已内置无限黑板桥接 App（showcard-board），启动 Showcard 后自动连通，无需额外配置", nil

	case "antigravity":
		base := filepath.Join(env.HomeDir, ".gemini", "config", "plugins", "showcard")
		for _, sub := range []string{
			filepath.Join(base, "assets"),
			filepath.Join(base, "skills", "showcard"),
			filepath.Join(base, "skills", "ui-mockup"),
		} {
			if err := os.MkdirAll(sub, 0o755); err != nil {
				return "", err
			}
		}
		pluginJSON := map[string]any{
			"name":        "showcard",
			"displayName": "Showcard",
			"description": "Warm-paper interactive Showcards and live UI mockups inline in chat, with standalone Detach windows and desktop Chalkboard.",
			"version":     "0.1.0",
			"logo":        "assets/logo.svg",
			"suggestedPrompts": []string{
				"用 Showcard 帮我画一张「倍数阶梯」对比卡片",
				"用 Showcard 做一个可交互的设置面板 UI Mockup，带方案 A/B 切换",
				"用 Showcard 铸一张双八度钢琴卡片，并直接弹一段《小星星》",
			},
		}
		mcpJSON := map[string]any{
			"mcpServers": map[string]any{
				"showcard": map[string]any{
					"command": exe,
					"args":    []string{"mcp"},
					"env": map[string]string{
						"SHOWCARD_HOST_ID": "antigravity",
					},
				},
			},
		}
		if err := os.WriteFile(filepath.Join(base, "assets", "logo.svg"), []byte(showcardLogoSVG), 0o644); err != nil {
			return "", err
		}
		if err := writeJSON(filepath.Join(base, "plugin.json"), pluginJSON); err != nil {
			return "", err
		}
		if err := writeJSON(filepath.Join(base, "mcp_config.json"), mcpJSON); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(base, "skills", "showcard", "SKILL.md"), []byte(triggerSkillMD), 0o644); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(base, "skills", "ui-mockup", "SKILL.md"), []byte(antigravityUIMockupSkillMD), 0o644); err != nil {
			return "", err
		}
		return "已安装 Antigravity 插件（含 Showcard 与 UI Mockup 技能），无需重启即可生效", nil

	case "codex":
		_ = os.RemoveAll(filepath.Join(env.HomeDir, ".codex", "skills", "showcard"))
		cfgPath := filepath.Join(env.HomeDir, ".codex", "config.toml")
		if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
			return "", err
		}
		existing := ""
		if b, err := os.ReadFile(cfgPath); err == nil {
			existing = string(b)
			_ = os.WriteFile(cfgPath+".showcard.bak", b, 0o600)
		}
		block := fmt.Sprintf("\n# BEGIN SHOWCARD MCP\n[mcp_servers.showcard]\ncommand = %q\nargs = [\"mcp\"]\nenabled = true\nenv = { SHOWCARD_HOST_ID = \"codex\" }\n# END SHOWCARD MCP\n", exe)
		updated := upsertMarkedBlock(existing, "# BEGIN SHOWCARD MCP", "# END SHOWCARD MCP", block)
		if err := os.WriteFile(cfgPath, []byte(updated), 0o600); err != nil {
			return "", err
		}
		skillDir := filepath.Join(env.HomeDir, ".codex", "skills", "showcard")
		if err := os.MkdirAll(skillDir, 0o755); err == nil {
			_ = os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(triggerSkillMD), 0o644)
		}
		return "已写入 Codex MCP 配置与触发 Skill（原配置已备份为 config.toml.showcard.bak）", nil

	case "claude-code":
		skillPath := filepath.Join(env.HomeDir, ".claude", "skills", "showcard", "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(skillPath), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(skillPath, []byte(triggerSkillMD), 0o644); err != nil {
			return "", err
		}
		return "已安装 Claude Code 触发 Skill；请在终端执行复制的 claude mcp add 命令完成 MCP 注册", nil

	case "dsh":
		patchPath := filepath.Join(env.DataDir, "dsh-showcard-patch.yml")
		if err := os.MkdirAll(filepath.Dir(patchPath), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(patchPath, []byte(dshSnippet(exe)+"\n"), 0o644); err != nil {
			return "", err
		}
		pluginDir, err := writeDSHPluginFiles(env)
		if err != nil {
			return "", err
		}
		if err := mountDSHIntoProfiles(env, pluginDir); err != nil {
			return "", err
		}
		return "已接入 DeepSeek Harness（MCP + 聊天流内联槽位插件已挂载至 DSH profiles）", nil

	default:
		return "", fmt.Errorf("unknown host: %s", hostID)
	}
}

// Uninstall removes the Showcard integration for a single Coding Agent.
func Uninstall(env Env, hostID string) error {
	switch hostID {
	case "hana":
		return nil
	case "antigravity":
		return os.RemoveAll(filepath.Join(env.HomeDir, ".gemini", "config", "plugins", "showcard"))
	case "codex":
		_ = os.RemoveAll(filepath.Join(env.HomeDir, ".codex", "skills", "showcard"))
		cfgPath := filepath.Join(env.HomeDir, ".codex", "config.toml")
		b, err := os.ReadFile(cfgPath)
		if err != nil {
			return nil
		}
		updated := removeMarkedBlock(string(b), "# BEGIN SHOWCARD MCP", "# END SHOWCARD MCP")
		return os.WriteFile(cfgPath, []byte(updated), 0o600)
	case "claude-code":
		return os.RemoveAll(filepath.Join(env.HomeDir, ".claude", "skills", "showcard"))
	case "dsh":
		_ = os.Remove(filepath.Join(env.DataDir, "dsh-showcard-patch.yml"))
		_ = unmountDSHFromProfiles(env)
		return nil
	default:
		return fmt.Errorf("unknown host: %s", hostID)
	}
}

func antigravitySnippet(exe string) string {
	return fmt.Sprintf("{\n  \"mcpServers\": {\n    \"showcard\": {\n      \"command\": %q,\n      \"args\": [\"mcp\"],\n      \"env\": {\n        \"SHOWCARD_HOST_ID\": \"antigravity\"\n      }\n    }\n  }\n}", exe)
}

func codexSnippet(exe string) string {
	return fmt.Sprintf("[mcp_servers.showcard]\ncommand = %q\nargs = [\"mcp\"]\nenabled = true\nenv = { SHOWCARD_HOST_ID = \"codex\" }", exe)
}

func claudeSnippet(exe string) string {
	return fmt.Sprintf("claude mcp add --scope user -e SHOWCARD_HOST_ID=claude showcard -- %q mcp", exe)
}

func dshSnippet(exe string) string {
	return fmt.Sprintf("- id: mcp-showcard\n  name: '@deepseek-ai/dsh-mcp-client'\n  config:\n    serverName: showcard\n    transport: stdio\n    command: %q\n    args:\n      - \"mcp\"\n    env:\n      SHOWCARD_HOST_ID: dsh", exe)
}

func upsertMarkedBlock(src, startMarker, endMarker, replacement string) string {
	cleaned := removeMarkedBlock(src, startMarker, endMarker)
	return strings.TrimRight(cleaned, "\n") + "\n" + strings.TrimLeft(replacement, "\n")
}

func removeMarkedBlock(src, startMarker, endMarker string) string {
	sIdx := strings.Index(src, startMarker)
	if sIdx == -1 {
		return src
	}
	eIdx := strings.Index(src[sIdx:], endMarker)
	if eIdx == -1 {
		return src
	}
	endPos := sIdx + eIdx + len(endMarker)
	return strings.TrimRight(src[:sIdx], "\n") + "\n" + strings.TrimLeft(src[endPos:], "\n")
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func fileContains(p, sub string) bool {
	b, err := os.ReadFile(p)
	return err == nil && strings.Contains(string(b), sub)
}
