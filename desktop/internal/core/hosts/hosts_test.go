package hosts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHostsDetectInstallAndUninstallInTempDir(t *testing.T) {
	home := t.TempDir()
	data := t.TempDir()
	env := Env{HomeDir: home, DataDir: data, ExePath: "/opt/bin/showcard-desktop"}

	// Seed simulated host directories
	_ = os.MkdirAll(filepath.Join(home, ".hanako"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".gemini", "config", "plugins"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("model = \"test\"\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".dsh", "profiles", "desktop"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".dsh", "profiles", "headless"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".dsh", "profiles", "desktop", "package.json"), []byte(`{"name":"dsh-profile-desktop","dsh":{"profile":{"bundles":["@deepseek-ai/dsh-base"]}}}`), 0o600)
	_ = os.WriteFile(filepath.Join(home, ".dsh", "profiles", "headless", "cordis.patch.yml"), []byte("[]\n"), 0o644)

	before := DetectAll(env)
	if len(before) != 5 {
		t.Fatalf("expected 5 hosts, got %d", len(before))
	}
	for _, h := range before {
		if h.ID == "hana" {
			if !h.Detected || !h.Connected {
				t.Fatalf("expected hana native host detected=true connected=true: %+v", h)
			}
			continue
		}
		if !h.Detected || h.Connected {
			t.Fatalf("expected detected=true connected=false for %s: %+v", h.ID, h)
		}
	}

	for _, id := range []string{"antigravity", "codex", "claude-code", "dsh"} {
		if _, err := Install(env, id); err != nil {
			t.Fatalf("Install(%s): %v", id, err)
		}
	}
	after := DetectAll(env)
	for _, h := range after {
		if !h.Connected {
			t.Fatalf("expected connected=true for %s after Install", h.ID)
		}
	}

	// Verify codex existing content preserved
	codexBytes, _ := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if !strings.Contains(string(codexBytes), `model = "test"`) {
		t.Fatalf("codex Install wiped existing config!")
	}

	// Verify DSH plugin files use mcpManager.register + srcDoc without recursive mcp-showcard patch
	dshPatchBytes, err := os.ReadFile(filepath.Join(data, "dsh-plugin", "cordis.patch.yml"))
	if err != nil {
		t.Fatalf("read dsh cordis.patch.yml: %v", err)
	}
	dshPatch := string(dshPatchBytes)
	if strings.Contains(dshPatch, "mcp-showcard") || strings.Contains(dshPatch, "e.options.id === 'mcp-showcard'") {
		t.Fatalf("dsh cordis.patch.yml must not contain recursive mcp-showcard entry:\n%s", dshPatch)
	}
	if !strings.Contains(dshPatch, "id: dsh-showcard") || !strings.Contains(dshPatch, "e.options.id !== 'dsh-showcard'") {
		t.Fatalf("dsh cordis.patch.yml missing safe dsh-showcard entry:\n%s", dshPatch)
	}
	dshHostBytes, err := os.ReadFile(filepath.Join(data, "dsh-plugin", "lib", "index.js"))
	if err != nil {
		t.Fatalf("read dsh lib/index.js: %v", err)
	}
	if !strings.Contains(string(dshHostBytes), "mgr.register('showcard'") {
		t.Fatalf("dsh lib/index.js missing mcpManager.register('showcard')")
	}
	dshClientBytes, err := os.ReadFile(filepath.Join(data, "dsh-plugin", "lib", "client.js"))
	if err != nil {
		t.Fatalf("read dsh lib/client.js: %v", err)
	}
	if !strings.Contains(string(dshClientBytes), "srcDoc") || !strings.Contains(string(dshClientBytes), "format=json") {
		t.Fatalf("dsh lib/client.js must fetch format=json and render srcDoc iframe")
	}
	if !strings.Contains(string(dshClientBytes), `groupTree: "turn"`) || !strings.Contains(string(dshClientBytes), `"conversation.chat.node"`) {
		t.Fatalf("dsh lib/client.js must register unfolded groupTree:'turn' conversation.chat.node")
	}
	desktopPkgBytes, _ := os.ReadFile(filepath.Join(home, ".dsh", "profiles", "desktop", "package.json"))
	if !strings.Contains(string(desktopPkgBytes), `"dsh-showcard": "0.1.0"`) {
		t.Fatalf("desktop package.json missing dsh-showcard dependency:\n%s", string(desktopPkgBytes))
	}

	// Verify Antigravity-only ui-mockup skill & logo (and no unexpected rule files, and no ui-mockup leaked into Codex/Claude/DSH)
	agyDir := filepath.Join(home, ".gemini", "config", "plugins", "showcard")
	if !fileExists(filepath.Join(agyDir, "assets", "logo.svg")) || !fileExists(filepath.Join(agyDir, "skills", "ui-mockup", "SKILL.md")) {
		t.Fatalf("antigravity plugin missing logo.svg or ui-mockup skill")
	}
	if fileExists(filepath.Join(agyDir, "rules", "AGENTS.md")) {
		t.Fatalf("antigravity plugin must not create unexpected rule files")
	}
	if fileExists(filepath.Join(home, ".codex", "skills", "ui-mockup", "SKILL.md")) {
		t.Fatalf("ui-mockup skill must stay Antigravity-only")
	}
	if !strings.Contains(claudeSnippet(env.ExePath), "--scope user") {
		t.Fatalf("claudeSnippet should include --scope user")
	}

	for _, id := range []string{"antigravity", "codex", "claude-code", "dsh"} {
		if err := Uninstall(env, id); err != nil {
			t.Fatalf("Uninstall(%s): %v", id, err)
		}
	}
	desktopPkgAfter, _ := os.ReadFile(filepath.Join(home, ".dsh", "profiles", "desktop", "package.json"))
	if strings.Contains(string(desktopPkgAfter), `"dsh-showcard"`) {
		t.Fatalf("desktop package.json still contains dsh-showcard after Uninstall:\n%s", string(desktopPkgAfter))
	}
	final := DetectAll(env)
	for _, h := range final {
		if h.ID == "hana" {
			continue
		}
		if h.Connected {
			t.Fatalf("expected connected=false for %s after Uninstall", h.ID)
		}
	}
}
