package shell

import (
	"strings"
	"testing"
)

func TestShellOutputs(t *testing.T) {
	mcpHTML := BuildMCPAppShellHTML()
	if !strings.Contains(mcpHTML, "ui/initialize") || !strings.Contains(mcpHTML, "card_detach") || !strings.Contains(mcpHTML, "card_fork_to_board") {
		t.Fatalf("MCP app shell missing bridge hooks (card_detach / card_fork_to_board)")
	}
	if !strings.Contains(mcpHTML, `aria-label="弹出为独立窗口"`) || !strings.Contains(mcpHTML, `aria-label="收到黑板"`) {
		t.Fatalf("MCP app shell missing 2-button icon aria-labels")
	}
	if !strings.Contains(mcpHTML, "M21 9V6a2") || !strings.Contains(mcpHTML, "M3 9h18") || !strings.Contains(mcpHTML, "m6 9 6 6 6-6") {
		t.Fatalf("MCP app shell missing Lucide PictureInPicture2 / PanelsTopLeft / ChevronDown icons")
	}
	if strings.Contains(mcpHTML, "⌄") || strings.Contains(mcpHTML, "⌃") {
		t.Fatalf("MCP app shell must not use raw Unicode fold glyphs")
	}
	if !strings.Contains(mcpHTML, "FOLD_THRESHOLD = 900") {
		t.Fatalf("MCP app shell should default to generous 900px threshold so normal cards show in full")
	}
	if strings.Contains(mcpHTML, "https://cdn.") {
		t.Fatalf("MCP app shell must not depend on external CDN")
	}
	if strings.Contains(mcpHTML, "width: Math.ceil") {
		t.Fatalf("MCP app shell must not report width in size-changed notifications (avoids host resize feedback loops)")
	}
	for _, must := range []string{"IntersectionObserver", "waitUntilActive", "ui/resource-teardown", "hostBlocksWidgetRpc"} {
		if !strings.Contains(mcpHTML, must) {
			t.Fatalf("MCP app shell missing stability guard %q", must)
		}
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

	// Complete HTML document splicing (official Hana Folio / Magic Cards templates)
	fullDoc := `<!DOCTYPE html><html lang="en"><head><title>Folio</title><script type="application/json" data-card-state>{"title":"Old"}</script></head><body><div id="pc-root"></div></body></html>`
	spliced := BuildDetachedCardHTML(CardSnapshot{
		ID:    "card-folio1",
		Title: "New Folio",
		HTML:  fullDoc,
		State: map[string]any{"uiLanguage": "zh", "title": "Updated"},
	}, "http://127.0.0.1:9999")
	if strings.Contains(spliced, "sc-viewport-body") {
		t.Fatalf("complete HTML document should be spliced directly, not wrapped in sc-viewport-body")
	}
	if !strings.Contains(spliced, `data-card-sizing="viewport"`) || !strings.Contains(spliced, "--hana-bg-card") || !strings.Contains(spliced, `"Updated"`) {
		t.Fatalf("spliced complete HTML missing viewport attr, --hana-* vars, or updated state")
	}
	if !strings.Contains(spliced, "__showcardFrame") {
		t.Fatalf("detached bridge missing embedded iframe postMessage support")
	}

	// Visualize HTML fragment for ChatGPT Work (no <!doctype>/<html>/<head>/<body>, no fetch)
	for _, tc := range []struct {
		name string
		snap CardSnapshot
	}{
		{"custom", snap},
		{"complete-doc", CardSnapshot{ID: "card-folio1", Title: "Folio", HTML: fullDoc, State: map[string]any{"title": "Updated"}}},
	} {
		frag := BuildVisualizeFragmentHTML(tc.snap)
		lower := strings.ToLower(frag)
		for _, forbidden := range []string{"<!doctype", "<html", "<head", "<body", "fetch("} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("visualize fragment (%s) must not contain %q", tc.name, forbidden)
			}
		}
		if !strings.Contains(frag, "#sc-viz-") || !strings.Contains(frag, "data-card-state") || !strings.Contains(frag, "--bg-card: #FCFAF5") {
			t.Fatalf("visualize fragment (%s) missing required Hana tokens or root", tc.name)
		}
		if !strings.Contains(frag, "card_detach") || !strings.Contains(frag, "card_fork_to_board") || !strings.Contains(frag, `aria-label="弹出为独立窗口"`) || !strings.Contains(frag, `aria-label="收到黑板"`) || !strings.Contains(frag, "M21 9V6a2") || !strings.Contains(frag, "M3 9h18") {
			t.Fatalf("visualize fragment (%s) missing Hana icon capsule actions", tc.name)
		}
	}
}
