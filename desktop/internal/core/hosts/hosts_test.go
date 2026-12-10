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
	_ = os.MkdirAll(filepath.Join(home, ".gemini", "config", "plugins"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("model = \"test\"\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".dsh", "profiles", "desktop"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".dsh", "profiles", "headless"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".dsh", "profiles", "desktop", "package.json"), []byte(`{"name":"dsh-profile-desktop","dsh":{"profile":{"bundles":["@deepseek-ai/dsh-base"]}}}`), 0o600)
	_ = os.WriteFile(filepath.Join(home, ".dsh", "profiles", "headless", "cordis.patch.yml"), []byte("[]\n"), 0o644)

	before := DetectAll(env)
	if len(before) != 4 {
		t.Fatalf("expected 4 hosts, got %d", len(before))
	}
	for _, h := range before {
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

	for _, id := range []string{"antigravity", "codex", "claude-code", "dsh"} {
		if err := Uninstall(env, id); err != nil {
			t.Fatalf("Uninstall(%s): %v", id, err)
		}
	}
	final := DetectAll(env)
	for _, h := range final {
		if h.Connected {
			t.Fatalf("expected connected=false for %s after Uninstall", h.ID)
		}
	}
}
