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

	return []HostStatus{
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
	case "antigravity":
		base := filepath.Join(env.HomeDir, ".gemini", "config", "plugins", "showcard")
		if err := os.MkdirAll(filepath.Join(base, "skills", "showcard"), 0o755); err != nil {
			return "", err
		}
		pluginJSON := map[string]any{
			"name":        "showcard",
			"displayName": "Showcard",
			"description": "Warm-paper interactive Showcards with same-entity Detach and Recipe Store.",
			"version":     "0.1.0",
			"suggestedPrompts": []string{
				"用 Showcard 帮我画一张「倍数阶梯」对比卡片",
				"用 Showcard 做一个可勾选行动清单",
			},
		}
		mcpJSON := map[string]any{
			"mcpServers": map[string]any{
				"showcard": map[string]any{
					"command": exe,
					"args":    []string{"mcp"},
				},
			},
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
		return "已安装 Antigravity 插件，无需重启即可生效", nil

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
		block := fmt.Sprintf("\n# BEGIN SHOWCARD MCP\n[mcp_servers.showcard]\ncommand = %q\nargs = [\"mcp\"]\nenabled = true\n# END SHOWCARD MCP\n", exe)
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
	return fmt.Sprintf("{\n  \"mcpServers\": {\n    \"showcard\": {\n      \"command\": %q,\n      \"args\": [\"mcp\"]\n    }\n  }\n}", exe)
}

func codexSnippet(exe string) string {
	return fmt.Sprintf("[mcp_servers.showcard]\ncommand = %q\nargs = [\"mcp\"]\nenabled = true", exe)
}

func claudeSnippet(exe string) string {
	return fmt.Sprintf("claude mcp add showcard -- %q mcp", exe)
}

func dshSnippet(exe string) string {
	return fmt.Sprintf("- id: mcp-showcard\n  name: '@deepseek-ai/dsh-mcp-client'\n  config:\n    serverName: showcard\n    transport: stdio\n    command: %q\n    args:\n      - \"mcp\"", exe)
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
