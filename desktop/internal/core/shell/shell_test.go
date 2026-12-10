package shell

import (
	"strings"
	"testing"
)

func TestShellOutputs(t *testing.T) {
	mcpHTML := BuildMCPAppShellHTML()
	if !strings.Contains(mcpHTML, "ui/initialize") || !strings.Contains(mcpHTML, "card_detach") {
		t.Fatalf("MCP app shell missing bridge hooks")
	}
	if strings.Contains(mcpHTML, "https://cdn.") {
		t.Fatalf("MCP app shell must not depend on external CDN")
	}

	snap := CardSnapshot{
		ID:            "card-abc123",
		Title:         "倍数阶梯",
		HTML:          `<div class="sc-doc"><h1>倍数阶梯</h1></div>`,
		State:         map[string]any{"checked": true},
		StateRevision: 2,
	}

	det := BuildDetachedCardHTML(snap, "http://127.0.0.1:9999")
	if !strings.Contains(det, `data-card-sizing="viewport"`) || !strings.Contains(det, "EventSource") {
		t.Fatalf("detached HTML missing viewport sizing or SSE")
	}

	exp := BuildStandaloneExportHTML(snap)
	if !strings.Contains(exp, `data-card-state`) || !strings.Contains(exp, "CARD_HOST_TOOL_UNAVAILABLE") {
		t.Fatalf("standalone export missing §6.4 equipment")
	}
}
