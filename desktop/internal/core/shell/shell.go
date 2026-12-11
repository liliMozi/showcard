package shell

import (
	"encoding/json"
	"html"
	"regexp"
	"strings"
	"sync"
)

// CardSnapshot carries the minimal card data needed to render a detached or exported Showcard.
type CardSnapshot struct {
	ID            string         `json:"cardId"`
	Title         string         `json:"title"`
	HTML          string         `json:"html"`
	State         map[string]any `json:"state"`
	StateRevision int            `json:"stateRevision"`
	Pinned        bool           `json:"pinned"`
	Theme         string         `json:"theme,omitempty"` // "light" | "dark"
}

// HouseStyleGuide is the concise Showcard warm-paper authoring manual served via MCP.
const HouseStyleGuide = `# Showcard & Hana House Style Guide

## 0. Prefer Installed Official Hana Templates (Fastest & Highest Craft)
When an installed template fits, call get_card_recipe(recipeId) to inspect its state schema and call show_card({ title, recipeId, state }) directly without writing HTML:
- Reading & presentations (Hana Folio): hana-folio-overview, hana-folio-comparison, hana-folio-timeline, hana-folio-slides (12-type PPT deck with 7 chart types)
- Interactive daily cards (Hana Magic Cards): hana-magic-todo, hana-magic-pomodoro, hana-magic-piano, hana-magic-note

## 1. Host-Injected CSS Variables (For Custom HTML Cards)
Always consume CSS variables instead of hardcoded light/dark colors so cards adapt to both Warm Paper and Midnight themes:
- Paper & surface: --bg (#F8F4ED / #383E43), --bg-card (#FCFAF5 / #41484E), --sidebar-bg (#F4F0EA / #31363A)
- Ink: --text (#3B3D3F / #EBEEF0), --text-light, --text-muted (#6B6F73 / #C5CACE)
- Structure & accent: --border, --accent (#537D96 / #93BCD8), --accent-hover, --accent-light, --green, --danger
- Typography & spacing: --font-serif, --font-ui, --font-mono, --radius-chat-card, --space-xs, --space-sm, --space-md, --space-lg

## 2. Hana KAMI Ink-Dyed Palette (Charts & Subtle Accents, Max 2-3 per Card)
1. Distant mountain blue: #537D96 (primary accent)
2. Ink blue: #1B365D (deep emphasis / secondary series)
3. Seal ochre: #9D5F4D (warm stamp accent, sparingly)
4. Ink green: #4A6B4A (success / positive data)
5. Warm gray: #8F867B (neutral baseline)
6. Deep vermilion: #8B2C1F (error / negative only)

## 3. Editorial Layout & Persistent State
- Use serif for headlines (--font-serif) and sans-serif (--font-ui) for tables, labels, and controls. No left accent bars on headings.
- Never declare height: 100vh unconditionally; put full-height flex rules strictly behind html[data-card-sizing="viewport"].
- Never embed external CDN scripts, external fonts, or secrets/tokens.
- Persistent interactive state: window.card.state.get() / window.card.state.set(key, value) (or [data-persist="key"] on inputs/textareas). State syncs live between inline chat cards and detached desktop windows.
`

// HanaThemeVarsCSS defines both standard Showcard CSS variables and Hana's --hana-* custom-profile tokens.
const HanaThemeVarsCSS = `
:root {
  --bg: #F8F4ED;
  --bg-card: #FCFAF5;
  --sidebar-bg: #F4F0EA;
  --text: #3B3D3F;
  --text-light: rgba(59, 61, 63, 0.78);
  --text-muted: #6B6F73;
  --border: rgba(122, 96, 88, 0.18);
  --accent: #537D96;
  --accent-hover: #456A80;
  --accent-light: rgba(83, 125, 150, 0.10);
  --accent-rgb: 83, 125, 150;
  --green: #3F7D58;
  --danger: #8B3A3A;
  --overlay-subtle: rgba(59, 61, 63, 0.05);
  --radius-card: 8px;
  --control-radius: 8px;
  --radius-chat-card: 12px;
  --radius-chat-card-inner: 6px;
  --corner-radius-scale: 1;
  --space-xs: 4px;
  --space-sm: 8px;
  --space-md: 16px;
  --space-lg: 24px;
  --font-serif: 'EB Garamond', 'Noto Serif SC', 'Source Han Serif SC', 'Songti SC', 'STSong', Georgia, serif;
  --font-ui: -apple-system, BlinkMacSystemFont, 'SF Pro Text', 'PingFang SC', 'Hiragino Sans GB', system-ui, sans-serif;
  --font-mono: 'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, monospace;
  --card-shadow: 0 2px 10px rgba(59, 61, 63, 0.08), 0 1px 2px rgba(59, 61, 63, 0.04);

  --hana-bg: var(--bg);
  --hana-bg-card: var(--bg-card);
  --hana-sidebar-bg: var(--sidebar-bg);
  --hana-text: var(--text);
  --hana-text-light: var(--text-light);
  --hana-text-muted: var(--text-muted);
  --hana-border: var(--border);
  --hana-accent: var(--accent);
  --hana-accent-hover: var(--accent-hover);
  --hana-accent-light: var(--accent-light);
  --hana-accent-rgb: var(--accent-rgb);
  --hana-green: var(--green);
  --hana-danger: var(--danger);
  --hana-corner-radius-scale: var(--corner-radius-scale);
  --hana-font-ui: var(--font-ui);
  --hana-font-serif: var(--font-serif);
  --hana-font-mono: var(--font-mono);
}
html[data-theme="dark"] {
  --bg: #383E43;
  --bg-card: #41484E;
  --sidebar-bg: #31363A;
  --text: #EBEEF0;
  --text-light: rgba(235, 238, 240, 0.82);
  --text-muted: #C5CACE;
  --border: rgba(225, 234, 240, 0.18);
  --accent: #93BCD8;
  --accent-hover: #A6C8DF;
  --accent-light: rgba(147, 188, 216, 0.14);
  --accent-rgb: 147, 188, 216;
  --green: #4F946B;
  --danger: #E0938E;
  --overlay-subtle: rgba(235, 238, 240, 0.08);
  --card-shadow: 0 4px 16px rgba(0, 0, 0, 0.34);
}
`

// HanaThemeCSS provides the warm-paper and midnight CSS token system + editorial defaults.
const HanaThemeCSS = HanaThemeVarsCSS + `
* { box-sizing: border-box; }
.sc-doc {
  font-family: var(--font-ui);
  color: var(--text);
  line-height: 1.65;
  font-size: 14px;
}
.sc-eyebrow {
  color: var(--accent);
  font-size: 13px;
  font-weight: 500;
  letter-spacing: 0.01em;
  margin: 0 0 8px 0;
}
.sc-title, .sc-doc h1 {
  font-family: var(--font-serif);
  color: var(--text);
  font-size: 27px;
  font-weight: 700;
  line-height: 1.25;
  margin: 0 0 10px 0;
  letter-spacing: -0.01em;
}
.sc-doc h2 {
  font-family: var(--font-serif);
  font-size: 20px;
  font-weight: 600;
  margin: 18px 0 8px 0;
}
.sc-sub {
  color: var(--text-muted);
  font-size: 14px;
  margin: 0 0 18px 0;
}
.sc-table, .sc-doc table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13.5px;
  border: 1px solid var(--border);
  border-radius: 8px;
  overflow: hidden;
}
.sc-table th, .sc-doc th {
  background: var(--sidebar-bg);
  color: var(--text);
  font-weight: 600;
  text-align: left;
  padding: 11px 14px;
  border-bottom: 1px solid var(--border);
}
.sc-table td, .sc-doc td {
  color: var(--text-light);
  padding: 12px 14px;
  border-bottom: 1px solid var(--border);
  vertical-align: top;
}
.sc-table tr:last-child td, .sc-doc tr:last-child td {
  border-bottom: none;
}
.sc-btn {
  appearance: none;
  border: 1px solid var(--border);
  background: var(--bg);
  color: var(--text);
  border-radius: 6px;
  padding: 5px 10px;
  font-size: 12.5px;
  font-family: var(--font-ui);
  cursor: pointer;
}
.sc-btn:hover {
  border-color: var(--accent);
  color: var(--accent);
}
` + UIActionCSS

const dataPersistBinderJS = `
  function bindDataPersist(root) {
    if (!root || !window.card || !window.card.state) return;
    const els = root.querySelectorAll('[data-persist]');
    if (!els.length) return;
    const hydrate = (st) => {
      if (!st || typeof st !== 'object') return;
      for (const el of els) {
        const key = el.getAttribute('data-persist');
        if (!key || !(key in st)) continue;
        if (document.activeElement === el) continue;
        if (el.type === 'checkbox') el.checked = Boolean(st[key]);
        else if (st[key] !== undefined && st[key] !== null) el.value = String(st[key]);
      }
    };
    window.card.state.get().then((env) => {
      if (env && env.ok && env.result && env.result.state) hydrate(env.result.state);
    }, () => {});
    if (typeof window.card.state.onChange === 'function') {
      window.card.state.onChange((st) => hydrate(st));
    }
    for (const el of els) {
      if (el.__scPersistBound) continue;
      el.__scPersistBound = true;
      const key = el.getAttribute('data-persist');
      if (!key) continue;
      const evName = (el.type === 'checkbox' || el.tagName === 'SELECT') ? 'change' : 'input';
      el.addEventListener(evName, () => {
        const val = el.type === 'checkbox' ? Boolean(el.checked) : el.value;
        const p = window.card.state.set(key, val);
        if (p && typeof p.catch === 'function') p.catch(() => {});
      });
    }
  }
`

var (
	reHTMLOpenTag       = regexp.MustCompile(`(?i)<html\b([^>]*)>`)
	reHeadOpenTag       = regexp.MustCompile(`(?i)<head\b[^>]*>`)
	reDataCardStateTag  = regexp.MustCompile(`(?is)<script\b[^>]*\bdata-card-state\b[^>]*>.*?</script>`)
	reDataSizingAttr    = regexp.MustCompile(`(?i)\bdata-card-sizing\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)`)
	reDataThemeAttr     = regexp.MustCompile(`(?i)\bdata-theme\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)`)
	reStyleBlock        = regexp.MustCompile(`(?is)<style\b[^>]*>(.*?)</style>`)
	reBodyBlock         = regexp.MustCompile(`(?is)<body\b[^>]*>(.*?)</body>`)
	reScriptBlock       = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)
	reNonIDChars        = regexp.MustCompile(`[^A-Za-z0-9_-]+`)
	reRootOrBodySel     = regexp.MustCompile(`(?m)(^|[},;\s])(:root|html|body)([\s\[.:,{])`)
)

func safeJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return strings.ReplaceAll(string(b), "<", `\u003c`)
}

// isCompleteHTMLDocument reports whether raw is a complete HTML document (e.g. official Hana templates).
func isCompleteHTMLDocument(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 512 {
		trimmed = trimmed[:512]
	}
	lower := strings.ToLower(trimmed)
	return strings.HasPrefix(lower, "<!doctype html") || strings.Contains(lower, "<html")
}

// spliceCompleteDocument injects host theme tokens, bridge scripts, and state snapshot into a complete HTML document
// without wrapping it in extra containers or disturbing custom style profiles.
func spliceCompleteDocument(raw, theme, sizing, extraHead string, state map[string]any) string {
	doc := raw

	// Ensure <html> carries data-card-sizing and data-theme.
	if loc := reHTMLOpenTag.FindStringSubmatchIndex(doc); loc != nil {
		attrs := doc[loc[2]:loc[3]]
		attrs = reDataSizingAttr.ReplaceAllString(attrs, "")
		attrs = reDataThemeAttr.ReplaceAllString(attrs, "")
		attrs = strings.TrimSpace(attrs)
		var b strings.Builder
		b.WriteString("<html")
		if attrs != "" {
			b.WriteByte(' ')
			b.WriteString(attrs)
		}
		if sizing != "" {
			b.WriteString(` data-card-sizing="`)
			b.WriteString(sizing)
			b.WriteByte('"')
		}
		if theme != "" {
			b.WriteString(` data-theme="`)
			b.WriteString(theme)
			b.WriteByte('"')
		}
		b.WriteByte('>')
		doc = doc[:loc[0]] + b.String() + doc[loc[1]:]
	}

	// Replace existing data-card-state block when host state is non-empty.
	stateBlock := ""
	if len(state) > 0 {
		stateBlock = `<script type="application/json" data-card-state>` + safeJSON(state) + `</script>`
		if reDataCardStateTag.MatchString(doc) {
			doc = reDataCardStateTag.ReplaceAllStringFunc(doc, func(_ string) string {
				return stateBlock
			})
			stateBlock = ""
		}
	}

	inject := extraHead
	if stateBlock != "" {
		inject += "\n" + stateBlock
	}

	if loc := reHeadOpenTag.FindStringIndex(doc); loc != nil {
		doc = doc[:loc[1]] + "\n" + inject + "\n" + doc[loc[1]:]
	} else if loc := reHTMLOpenTag.FindStringIndex(doc); loc != nil {
		doc = doc[:loc[1]] + "\n<head>\n" + inject + "\n</head>\n" + doc[loc[1]:]
	} else {
		doc = inject + "\n" + doc
	}
	return doc
}

var (
	mcpAppShellOnce   sync.Once
	mcpAppShellCached string
)

// BuildMCPAppShellHTML returns the self-contained HTML served as ui://showcard/card-v2.html.
// Cached via sync.Once to avoid rebuilding ~55 KiB of HTML on every resources/read call.
func BuildMCPAppShellHTML() string {
	mcpAppShellOnce.Do(func() {
		mcpAppShellCached = buildMCPAppShellHTMLUncached()
	})
	return mcpAppShellCached
}

func buildMCPAppShellHTMLUncached() string {
	return `<!DOCTYPE html>
<html lang="zh-CN" data-card-sizing="content" data-theme="light">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>Showcard</title>
<style>
` + HanaThemeCSS + `
html, body { margin: 0; padding: 0; background: transparent; }
.sc-stage { padding: 4px 2px 12px 2px; background: transparent; }
.sc-shell {
  position: relative;
  background: var(--bg-card);
  border: 1px solid var(--border);
  border-radius: var(--radius-chat-card);
  box-shadow: var(--card-shadow);
  overflow: hidden;
  transition: max-height 180ms ease;
}
.sc-shell.is-folded { max-height: 900px; }
.sc-toolbar {
  position: absolute;
  top: 8px; right: 8px;
  z-index: 40;
  display: inline-flex;
  align-items: center;
  gap: 0;
  background-color: color-mix(in srgb, color-mix(in srgb, var(--bg-card) 96%, var(--bg) 4%) 88%, transparent);
  border: 1px solid color-mix(in srgb, var(--border) 72%, transparent);
  -webkit-backdrop-filter: blur(8px);
  backdrop-filter: blur(8px);
  border-radius: 10px;
  box-shadow: none;
  opacity: 0.9;
  pointer-events: auto;
  transition: opacity 150ms cubic-bezier(0.16, 1, 0.3, 1);
}
.sc-shell:hover .sc-toolbar,
.sc-toolbar:focus-within,
.sc-toolbar[data-active="true"] {
  opacity: 1;
  pointer-events: auto;
}
@media (hover: none) {
  .sc-toolbar { opacity: 1; pointer-events: auto; }
}
.sc-icon-btn {
  appearance: none;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  box-sizing: border-box;
  padding: 0;
  border: 3px solid transparent;
  border-radius: 8px;
  background-clip: padding-box;
  background-color: transparent;
  color: var(--text-muted);
  cursor: pointer;
  outline: none;
  transition: background-color 100ms ease-out, color 100ms ease-out;
}
.sc-icon-btn:hover { background-color: var(--overlay-subtle); color: var(--text); }
.sc-icon-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: -1px; }
.sc-icon-btn:disabled { opacity: 0.45; cursor: default; }
.sc-icon-btn[data-active="true"] { color: var(--accent); }
.sc-icon-btn svg { display: block; flex: none; }
.sc-body { padding: 24px 24px 26px 24px; }
.sc-body.sc-body--fullbleed { padding: 0; }
.sc-empty { color: var(--text-muted); font-family: var(--font-ui); font-size: 13px; padding: 20px 24px; }
.sc-fold-fade {
  display: none;
  position: absolute; left: 0; right: 0; bottom: 0; height: 76px;
  background: linear-gradient(to bottom, rgba(252,250,245,0), var(--bg-card) 78%);
  pointer-events: none; z-index: 10;
}
html[data-theme="dark"] .sc-fold-fade {
  background: linear-gradient(to bottom, rgba(65,72,78,0), var(--bg-card) 78%);
}
.sc-shell.is-folded .sc-fold-fade { display: block; }
.sc-fold-btn {
  display: none;
  position: absolute; left: 50%; bottom: 8px; transform: translateX(-50%);
  z-index: 25;
  width: 30px; height: 30px; border-radius: 999px;
  border: 1px solid var(--border);
  background: var(--bg-card); color: var(--text-muted);
  box-shadow: 0 2px 6px rgba(59,61,63,0.10);
  cursor: pointer; align-items: center; justify-content: center;
  padding: 0; line-height: 0; outline: none;
  transition: border-color 140ms ease, color 140ms ease;
}
.sc-fold-btn svg {
  display: block;
  transition: transform 180ms cubic-bezier(0.16, 1, 0.3, 1);
}
.sc-fold-btn[data-expanded="true"] svg {
  transform: rotate(180deg);
}
.sc-shell.has-overflow .sc-fold-btn { display: inline-flex; }
.sc-fold-btn:hover { border-color: var(--accent); color: var(--accent); }
.sc-fold-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
</style>
</head>
<body>
<div class="sc-stage">
<div id="sc-shell" class="sc-shell">
  <div id="sc-toolbar" class="sc-toolbar">
    <button id="sc-detach-btn" type="button" class="sc-icon-btn" title="弹出为独立窗口" aria-label="弹出为独立窗口"><svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 9V6a2 2 0 0 0-2-2H4a2 2 0 0 0-2 2v10c0 1.1.9 2 2 2h4"/><rect width="10" height="7" x="12" y="13" rx="2"/></svg></button>
    <button id="sc-fork-btn" type="button" class="sc-icon-btn" title="收到黑板" aria-label="收到黑板"><svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect width="18" height="18" x="3" y="3" rx="2"/><path d="M3 9h18"/><path d="M9 21V9"/></svg></button>
  </div>
  <div id="sc-mount" class="sc-body"><div class="sc-empty">正在加载卡片…</div></div>
  <div class="sc-fold-fade" aria-hidden="true"></div>
  <button id="sc-fold-btn" type="button" class="sc-fold-btn" aria-label="展开或收起卡片" title="展开或收起卡片"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m6 9 6 6 6-6"/></svg></button>
</div>
</div>
<script>
(function () {
  const FOLD_THRESHOLD = 900;
  const FORK_ICON_SVG = '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect width="18" height="18" x="3" y="3" rx="2"/><path d="M3 9h18"/><path d="M9 21V9"/></svg>';
  const CHECK_ICON_SVG = '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 6 9 17l-5-5"/></svg>';
  let nextRpcId = 1;
  const pendingRpc = new Map();
  let currentCard = null;
  let currentState = {};
  let currentRevision = 0;
  let hostCapabilities = {};
  let userExpanded = false;
  let mountedCardId = null;

  const shellEl = document.getElementById('sc-shell');
  const mountEl = document.getElementById('sc-mount');
  const toolbarEl = document.getElementById('sc-toolbar');
  const detachBtn = document.getElementById('sc-detach-btn');
  const forkBtn = document.getElementById('sc-fork-btn');
  const foldBtn = document.getElementById('sc-fold-btn');

  function postToParent(msg) {
    try {
      if (window.parent && window.parent !== window) window.parent.postMessage(msg, '*');
    } catch (_) {}
  }
  function sendRequest(method, params, timeoutMs) {
    return new Promise((resolve) => {
      const id = nextRpcId++;
      const timer = setTimeout(() => {
        pendingRpc.delete(id);
        resolve({ ok: false, code: 'CARD_HOST_TIMEOUT', error: 'Host request timed out', result: {} });
      }, typeof timeoutMs === 'number' && timeoutMs > 0 ? timeoutMs : 5000);
      pendingRpc.set(id, { resolve, timer });
      postToParent({ jsonrpc: '2.0', id, method, params: params || {} });
    });
  }
  function sendNotification(method, params) {
    postToParent({ jsonrpc: '2.0', method, params: params || {} });
  }
  async function callServerTool(name, args, timeoutMs) {
    const resp = await sendRequest('tools/call', { name, arguments: args || {} }, timeoutMs);
    if (resp && resp.ok === false && resp.code) return resp;
    if (resp && resp.isError) {
      return { ok: false, code: 'CARD_HOST_TOOL_UNAVAILABLE', error: 'Tool returned error', result: resp.structuredContent || {} };
    }
    const sc = resp && resp.structuredContent ? resp.structuredContent : resp;
    return { ok: true, result: sc && typeof sc === 'object' ? sc : {} };
  }
  function applyTheme(ctx) {
    if (!ctx || typeof ctx !== 'object') return;
    if (ctx.theme === 'dark' || ctx.theme === 'light') {
      document.documentElement.setAttribute('data-theme', ctx.theme);
    }
  }
  let lastReportedHeight = 0;
  let sizeRafPending = false;
  function reportSize() {
    if (sizeRafPending) return;
    sizeRafPending = true;
    requestAnimationFrame(() => {
      sizeRafPending = false;
      const rect = shellEl.getBoundingClientRect();
      const nextHeight = Math.ceil(rect.height + 16);
      if (nextHeight > 0 && Math.abs(nextHeight - lastReportedHeight) >= 1) {
        lastReportedHeight = nextHeight;
        sendNotification('ui/notifications/size-changed', { height: nextHeight });
      }
    });
  }
  function updateFoldState() {
    const isSlides = Boolean(mountEl.querySelector('.sl-root'));
    const hasOverflow = !isSlides && (mountEl.scrollHeight + 4) > FOLD_THRESHOLD;
    shellEl.classList.toggle('has-overflow', hasOverflow);
    shellEl.classList.toggle('is-folded', hasOverflow && !userExpanded);
    foldBtn.setAttribute('data-expanded', userExpanded ? 'true' : 'false');
    foldBtn.setAttribute('aria-expanded', userExpanded ? 'true' : 'false');
    reportSize();
  }
  function updateDetachedUi(isDetached) {
    toolbarEl.setAttribute('data-active', isDetached ? 'true' : 'false');
    detachBtn.setAttribute('data-active', isDetached ? 'true' : 'false');
    detachBtn.title = isDetached ? '聚焦独立窗口' : '弹出为独立窗口';
    detachBtn.setAttribute('aria-label', detachBtn.title);
  }
  function installCardApi() {
    const listeners = new Set();
    window.card = {
      state: {
        async get(key) {
          if (key === undefined) return { ok: true, result: { state: Object.assign({}, currentState), revision: currentRevision } };
          return { ok: true, result: { value: currentState[key], state: Object.assign({}, currentState), revision: currentRevision } };
        },
        async set(keyOrObj, value) {
          const isObj = keyOrObj && typeof keyOrObj === 'object' && !Array.isArray(keyOrObj);
          currentState = isObj ? Object.assign({}, keyOrObj) : Object.assign({}, currentState, { [String(keyOrObj)]: value });
          if (!currentCard || !currentCard.cardId) {
            return { ok: true, result: { state: currentState, revision: currentRevision } };
          }
          const payload = isObj
            ? { cardId: currentCard.cardId, state: keyOrObj, replace: true }
            : { cardId: currentCard.cardId, key: String(keyOrObj), value };
          const res = await callServerTool('card_state_set', payload);
          if (res.ok && res.result && res.result.state) {
            currentState = res.result.state;
            currentRevision = res.result.stateRevision || currentRevision;
          }
          for (const fn of listeners) { try { fn(currentState, currentRevision); } catch (_) {} }
          return { ok: true, result: { state: currentState, revision: currentRevision } };
        },
        onChange(fn) { listeners.add(fn); return () => listeners.delete(fn); }
      },
      async invoke() { return { ok: false, code: 'CARD_HOST_TOOL_UNAVAILABLE', error: 'No tool bindings declared', result: {} }; },
      async emit(name, payload) {
        if (hostCapabilities && hostCapabilities.message) {
          await sendRequest('ui/message', { role: 'user', content: [{ type: 'text', text: '[showcard.emit:' + name + '] ' + JSON.stringify(payload || {}) }] });
          return { ok: true, result: { accepted: true } };
        }
        return { ok: false, code: 'CARD_HOST_CAPABILITY_NOT_SUPPORTED', error: 'Host does not expose message capability', result: {} };
      },
      async capabilities() {
        return {
          ok: true,
          result: {
            environment: 'host',
            capabilities: {
              state: 'available',
              invoke: 'requires_host',
              emit: hostCapabilities && hostCapabilities.message ? 'available' : 'requires_host'
            }
          }
        };
      },
      async request(cap, payload) {
        if (cap === 'state.get') return window.card.state.get(payload && payload.key);
        if (cap === 'state.set') return window.card.state.set(payload && payload.state ? payload.state : payload && payload.key, payload && payload.value);
        if (cap === 'capabilities') return window.card.capabilities();
        if (cap === 'emit') return window.card.emit(payload && payload.name, payload && payload.payload);
        return { ok: false, code: 'CARD_HOST_CAPABILITY_NOT_SUPPORTED', error: 'Unsupported capability: ' + cap, result: {} };
      }
    };
  }
` + dataPersistBinderJS + `
` + UIActionEngineJS + `
  const runUiAction = window.__showcardCreateUiActionRunner(() => (mountEl.querySelector('.sc-author-root') || mountEl));
  const pollClientId = 'mcp-' + Math.random().toString(36).slice(2, 10);
  let actionPollStarted = false;
  let destroyed = false;
  let inViewport = true;
  let hostBlocksWidgetRpc = false;
  let activeUntil = 0;
  let wakePollResolve = null;
  let hydrating = false;
  let lastHydrateAt = 0;

  function wakePoll() {
    if (wakePollResolve) {
      const fn = wakePollResolve;
      wakePollResolve = null;
      fn();
    }
  }
  function touchActivity(ms) {
    const next = Date.now() + (ms || 90000);
    if (next > activeUntil) activeUntil = next;
    wakePoll();
  }
  function canPollNow() {
    return !destroyed
      && !hostBlocksWidgetRpc
      && Boolean(currentCard && currentCard.cardId)
      && document.visibilityState !== 'hidden'
      && inViewport
      && Date.now() < activeUntil;
  }
  function waitUntilActive() {
    if (destroyed || canPollNow()) return Promise.resolve();
    return new Promise((resolve) => {
      wakePollResolve = resolve;
    });
  }
  async function pollActionsLoop() {
    if (actionPollStarted) return;
    actionPollStarted = true;
    let consecutiveFailures = 0;
    while (!destroyed) {
      if (!canPollNow()) {
        await waitUntilActive();
        continue;
      }
      const cid = currentCard.cardId;
      const res = await callServerTool('card_action_poll', { cardId: cid, clientId: pollClientId, waitMs: 8000 }, 14000);
      if (destroyed) break;
      if (res && res.ok && res.result && res.result.pending && res.result.request) {
        consecutiveFailures = 0;
        touchActivity(120000);
        const req = res.result.request;
        // Run asynchronously so concurrent agents (e.g. four-hands piano duet) never block each other.
        void Promise.resolve(runUiAction(req)).then((out) =>
          callServerTool('card_action_reply', Object.assign({ cardId: cid, requestId: req.requestId }, out), 8000)
        ).catch(() => {});
        await new Promise((r) => setTimeout(r, 20));
        continue;
      }
      if (!res || !res.ok) {
        consecutiveFailures++;
        if ((res && res.code === 'CARD_HOST_INVALID_RESPONSE') || consecutiveFailures >= 3) {
          hostBlocksWidgetRpc = true;
          continue;
        }
        await new Promise((r) => setTimeout(r, 2000));
        continue;
      }
      consecutiveFailures = 0;
      if (res.result && res.result.transient) {
        await new Promise((r) => setTimeout(r, 1200));
      } else {
        await new Promise((r) => setTimeout(r, 40));
      }
    }
  }
  function extractDocument(rawHtml) {
    const str = String(rawHtml || '');
    const isCompleteDoc = /^\s*<!doctype\s+html|<html[\s>]/i.test(str);
    const doc = new DOMParser().parseFromString(str, 'text/html');
    const styles = Array.from(doc.querySelectorAll('style')).map((s) => s.textContent || '').join('\n');
    const manifestEl = doc.querySelector('script[type="application/json"][data-card-manifest]');
    const stateEl = doc.querySelector('script[type="application/json"][data-card-state]');
    const execScripts = [];
    for (const sc of Array.from(doc.querySelectorAll('script'))) {
      const t = (sc.getAttribute('type') || '').trim().toLowerCase();
      if (t && t !== 'text/javascript' && t !== 'application/javascript') continue;
      if (sc.src) continue;
      execScripts.push(sc.textContent || '');
    }
    const bodyClone = doc.body ? doc.body.cloneNode(true) : null;
    if (bodyClone) {
      for (const sc of Array.from(bodyClone.querySelectorAll('script'))) {
        sc.parentNode && sc.parentNode.removeChild(sc);
      }
    }
    return {
      isCompleteDoc,
      styles,
      manifestJSON: manifestEl ? (manifestEl.textContent || '') : '',
      stateJSON: stateEl ? (stateEl.textContent || '') : '',
      bodyHtml: bodyClone ? bodyClone.innerHTML : str,
      execScripts
    };
  }
  function renderCard(cardData) {
    if (!cardData) return;
    const isNewCard = !mountedCardId || mountedCardId !== cardData.cardId;
    currentCard = Object.assign({}, currentCard || {}, cardData);
    if (cardData.state && typeof cardData.state === 'object') currentState = Object.assign({}, cardData.state);
    if (typeof cardData.stateRevision === 'number') currentRevision = cardData.stateRevision;
    updateDetachedUi(Boolean(currentCard.detached));
    if (!isNewCard && !cardData._forceRerender) return;
    mountedCardId = currentCard.cardId || 'inline';
    const parsed = extractDocument(currentCard.html || '');
    mountEl.className = parsed.isCompleteDoc ? 'sc-body sc-body--fullbleed' : 'sc-body';
    mountEl.innerHTML = '';
    if (parsed.manifestJSON) {
      const m = document.createElement('script');
      m.type = 'application/json';
      m.setAttribute('data-card-manifest', '');
      m.textContent = parsed.manifestJSON;
      mountEl.appendChild(m);
    }
    const hasLiveState = currentState && typeof currentState === 'object' && Object.keys(currentState).length > 0;
    if (hasLiveState || parsed.stateJSON) {
      const stNode = document.createElement('script');
      stNode.type = 'application/json';
      stNode.setAttribute('data-card-state', '');
      stNode.textContent = hasLiveState ? JSON.stringify(currentState) : parsed.stateJSON;
      mountEl.appendChild(stNode);
    }
    if (parsed.styles) {
      const styleTag = document.createElement('style');
      styleTag.textContent = parsed.styles;
      mountEl.appendChild(styleTag);
    }
    const contentWrap = document.createElement('div');
    contentWrap.className = 'sc-author-root';
    contentWrap.innerHTML = parsed.bodyHtml;
    mountEl.appendChild(contentWrap);
    for (const code of parsed.execScripts) {
      const s = document.createElement('script');
      s.textContent = code;
      mountEl.appendChild(s);
    }
    bindDataPersist(contentWrap);
    requestAnimationFrame(updateFoldState);
    if (currentCard && currentCard.cardId) {
      touchActivity(90000);
      void pollActionsLoop();
    }
  }
  async function hydrateFromDaemon(force) {
    if (destroyed || hostBlocksWidgetRpc || hydrating || !currentCard || !currentCard.cardId) return;
    const now = Date.now();
    if (!force && now - lastHydrateAt < 3000) return;
    hydrating = true;
    lastHydrateAt = now;
    try {
      const res = await callServerTool('card_hydrate', { cardId: currentCard.cardId });
      if (res && !res.ok && res.code === 'CARD_HOST_INVALID_RESPONSE') {
        hostBlocksWidgetRpc = true;
        return;
      }
      if (res.ok && res.result && res.result.card) {
        const card = res.result.card;
        const revChanged = typeof card.stateRevision === 'number' && card.stateRevision > currentRevision;
        currentState = card.state || currentState;
        currentRevision = card.stateRevision || currentRevision;
        updateDetachedUi(Boolean(card.detached));
        if (!mountedCardId || revChanged) {
          renderCard(Object.assign({}, card, { _forceRerender: !mountedCardId }));
        }
      }
    } finally {
      hydrating = false;
    }
  }
  foldBtn.addEventListener('click', () => { userExpanded = !userExpanded; updateFoldState(); });
  detachBtn.addEventListener('click', async () => {
    if (!currentCard || !currentCard.cardId) return;
    detachBtn.disabled = true;
    try {
      const res = await callServerTool('card_detach', { cardId: currentCard.cardId });
      if (res.ok) { currentCard.detached = true; updateDetachedUi(true); }
    } finally { detachBtn.disabled = false; }
  });
  forkBtn.addEventListener('click', async () => {
    if (!currentCard || !currentCard.cardId) return;
    forkBtn.disabled = true;
    try {
      const res = await callServerTool('card_fork_to_board', { cardId: currentCard.cardId });
      if (res.ok) {
        forkBtn.setAttribute('data-active', 'true');
        toolbarEl.setAttribute('data-active', 'true');
        forkBtn.innerHTML = CHECK_ICON_SVG;
        forkBtn.title = '已收到黑板';
        setTimeout(() => {
          forkBtn.removeAttribute('data-active');
          if (!currentCard || !currentCard.detached) toolbarEl.removeAttribute('data-active');
          forkBtn.innerHTML = FORK_ICON_SVG;
          forkBtn.title = '收到黑板';
        }, 1600);
      }
    } finally { forkBtn.disabled = false; }
  });
  window.addEventListener('message', (event) => {
    const msg = event.data;
    if (!msg || typeof msg !== 'object') return;
    if (msg.id !== undefined && pendingRpc.has(msg.id)) {
      const entry = pendingRpc.get(msg.id);
      pendingRpc.delete(msg.id);
      clearTimeout(entry.timer);
      if (msg.error) entry.resolve({ ok: false, code: 'CARD_HOST_INVALID_RESPONSE', error: msg.error.message || 'RPC error', result: {} });
      else entry.resolve(msg.result);
      return;
    }
    if (msg.method === 'ping' && msg.id !== undefined) { postToParent({ jsonrpc: '2.0', id: msg.id, result: {} }); return; }
    if (msg.method === 'ui/resource-teardown' || msg.method === 'ui/notifications/sandbox-resource-teardown') {
      destroyed = true;
      wakePoll();
      if (msg.id !== undefined) { postToParent({ jsonrpc: '2.0', id: msg.id, result: {} }); }
      return;
    }
    if (msg.method === 'ui/notifications/host-context-changed') { applyTheme(msg.params); return; }
    if (msg.method === 'ui/notifications/tool-input') {
      const args = msg.params && msg.params.arguments;
      if (!mountedCardId && args && typeof args.title === 'string' && args.title.trim()) {
        mountEl.innerHTML = '<div class="sc-empty">正在铸造卡片 · ' + args.title.trim().replace(/[&<>]/g, '') + '</div>';
      }
      return;
    }
    if (msg.method === 'ui/notifications/tool-result') {
      const payload = (msg.params && msg.params.structuredContent) || msg.params;
      if (payload && (payload.html || payload.cardId)) {
        hostBlocksWidgetRpc = false;
        renderCard(payload);
        if (payload.html && typeof payload.stateRevision === 'number') {
          lastHydrateAt = Date.now();
        } else {
          hydrateFromDaemon(true);
        }
      }
    }
  });
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible') {
      wakePoll();
      hydrateFromDaemon(false);
    }
  });
  window.addEventListener('focus', () => { touchActivity(90000); hydrateFromDaemon(false); });
  window.addEventListener('pagehide', () => { destroyed = true; wakePoll(); });
  shellEl.addEventListener('pointerdown', () => { hostBlocksWidgetRpc = false; touchActivity(90000); }, { passive: true });
  shellEl.addEventListener('keydown', () => { touchActivity(90000); }, { passive: true });
  shellEl.addEventListener('focusin', () => { touchActivity(90000); }, { passive: true });
  window.addEventListener('openai:set_globals', (ev) => {
    const g = ev && ev.detail && ev.detail.globals;
    if (g && g.theme) applyTheme({ theme: g.theme });
    if (g && g.toolOutput && (g.toolOutput.html || g.toolOutput.cardId)) {
      hostBlocksWidgetRpc = false;
      renderCard(g.toolOutput);
      if (g.toolOutput.html && typeof g.toolOutput.stateRevision === 'number') {
        lastHydrateAt = Date.now();
      } else {
        hydrateFromDaemon(true);
      }
    }
  });
  installCardApi();
  if (typeof ResizeObserver !== 'undefined') { new ResizeObserver(() => reportSize()).observe(shellEl); }
  if (typeof IntersectionObserver !== 'undefined') {
    new IntersectionObserver((entries) => {
      const visible = entries.some((e) => e.isIntersecting);
      inViewport = visible;
      if (visible) wakePoll();
    }, { threshold: 0.01 }).observe(shellEl);
  }
  sendRequest('ui/initialize', {
    protocolVersion: '2026-01-26',
    appInfo: { name: 'showcard-desktop', version: '0.1.1' },
    appCapabilities: {}
  }).then((res) => {
    if (res && res.hostContext) applyTheme(res.hostContext);
    if (res && res.hostCapabilities) hostCapabilities = res.hostCapabilities;
    sendNotification('ui/notifications/initialized', {});
    reportSize();
    if (window.openai && window.openai.toolOutput) {
      renderCard(window.openai.toolOutput);
      if (window.openai.toolOutput.html && typeof window.openai.toolOutput.stateRevision === 'number') {
        lastHydrateAt = Date.now();
      } else {
        hydrateFromDaemon(true);
      }
    }
  });
})();
</script>
</body>
</html>`
}

func detachedBridgeScript(meta map[string]any, apiBase string) string {
	return `<script>
(function () {
  const META = ` + safeJSON(meta) + `;
  const API = ` + safeJSON(apiBase) + `;
  const isEmbedded = (function () { try { return window.parent && window.parent !== window; } catch (_) { return true; } })();
  let state = Object.assign({}, META.state);
  let rev = META.stateRevision;
  const listeners = new Set();
  const pending = new Map();
  let nextReq = 1;

  function notify() {
    for (const fn of listeners) { try { fn(state, rev); } catch (_) {} }
  }

  function postBridge(action, payload) {
    return new Promise((resolve) => {
      const reqId = 'sc-' + (nextReq++);
      const timer = setTimeout(() => {
        pending.delete(reqId);
        resolve({ ok: false, code: 'CARD_HOST_TIMEOUT', error: 'Host bridge timeout', result: {} });
      }, 6000);
      pending.set(reqId, { resolve, timer });
      try {
        window.parent.postMessage({ __showcardFrame: true, cardId: META.cardId, reqId, action, payload }, '*');
      } catch (e) {
        clearTimeout(timer);
        pending.delete(reqId);
        resolve({ ok: false, code: 'CARD_HOST_STORAGE_FAILED', error: String(e), result: {} });
      }
    });
  }

` + UIActionEngineJS + `
  const runUiAction = window.__showcardCreateUiActionRunner(() => document.body);
  if (isEmbedded) {
    window.addEventListener('message', (event) => {
      const msg = event.data;
      if (!msg || typeof msg !== 'object' || !msg.__showcardHost) return;
      if (msg.reqId && pending.has(msg.reqId)) {
        const entry = pending.get(msg.reqId);
        pending.delete(msg.reqId);
        clearTimeout(entry.timer);
        entry.resolve(msg.response || { ok: false, result: {} });
        return;
      }
      if (msg.type === 'state' && msg.cardId === META.cardId) {
        if (msg.state && typeof msg.state === 'object') state = msg.state;
        if (typeof msg.stateRevision === 'number') rev = msg.stateRevision;
        notify();
        return;
      }
      if (msg.type === 'ui_action' && msg.requestId) {
        runUiAction(msg.payload || {}).then((out) => {
          try {
            window.parent.postMessage({
              __showcardFrame: true,
              cardId: META.cardId,
              action: 'ui_action_result',
              requestId: msg.requestId,
              response: out
            }, '*');
          } catch (_) {}
        });
      }
    });
  }

  window.card = {
    state: {
      async get(key) {
        if (key === undefined) return { ok: true, result: { state: Object.assign({}, state), revision: rev } };
        return { ok: true, result: { value: state[key], state: Object.assign({}, state), revision: rev } };
      },
      async set(keyOrObj, value) {
        const isObj = keyOrObj && typeof keyOrObj === 'object' && !Array.isArray(keyOrObj);
        const body = isObj ? { state: keyOrObj, replace: true } : { key: String(keyOrObj), value };
        if (isEmbedded) {
          if (isObj) state = Object.assign({}, keyOrObj);
          else state = Object.assign({}, state, { [String(keyOrObj)]: value });
          notify();
          const res = await postBridge('state.set', body);
          if (res && res.ok && res.result) {
            if (res.result.state) state = res.result.state;
            if (typeof res.result.revision === 'number') rev = res.result.revision;
            notify();
            return res;
          }
          return res || { ok: true, result: { state: Object.assign({}, state), revision: rev } };
        }
        const res = await fetch(API + '/api/cards/' + encodeURIComponent(META.cardId) + '/state', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body)
        }).then((r) => r.json());
        if (res && res.ok) {
          state = res.state || state;
          rev = res.stateRevision || rev;
          notify();
          return { ok: true, result: { state, revision: rev } };
        }
        return { ok: false, code: (res && res.code) || 'CARD_HOST_STORAGE_FAILED', error: (res && res.error) || 'State update failed', result: {} };
      },
      onChange(fn) { listeners.add(fn); return () => listeners.delete(fn); }
    },
    async detach() {
      if (isEmbedded) return postBridge('detach', {});
      return { ok: true, result: { detached: true } };
    },
    async invoke() { return { ok: false, code: 'CARD_HOST_TOOL_UNAVAILABLE', error: 'No tool bindings configured', result: {} }; },
    async emit() { return { ok: false, code: 'CARD_HOST_CAPABILITY_NOT_SUPPORTED', error: 'Detached window has no direct chat route', result: {} }; },
    async capabilities() {
      return { ok: true, result: { environment: 'host', capabilities: { state: 'available', invoke: 'requires_host', emit: 'requires_host' } } };
    }
  };
` + dataPersistBinderJS + `
  document.addEventListener('contextmenu', (ev) => {
    const t = ev.target;
    if (t && typeof t.closest === 'function' && t.closest('input, textarea, [contenteditable="true"], [contenteditable=""]')) return;
    ev.preventDefault();
    if (isEmbedded) {
      try {
        window.parent.postMessage({
          __showcardFrame: true,
          cardId: META.cardId,
          action: 'contextmenu',
          payload: { clientX: ev.clientX, clientY: ev.clientY }
        }, '*');
      } catch (_) {}
    }
  }, true);
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', () => bindDataPersist(document));
  } else {
    bindDataPersist(document);
  }
  if (isEmbedded) {
    let lastSentHeight = 0;
    const reportEmbedHeight = () => {
      try {
        const docEl = document.documentElement;
        const body = document.body;
        const h = Math.ceil(Math.max(
          body ? body.scrollHeight : 0,
          body ? body.getBoundingClientRect().height : 0,
          docEl ? docEl.scrollHeight : 0
        )) + 2;
        if (h > 0 && Math.abs(h - lastSentHeight) >= 2) {
          lastSentHeight = h;
          window.parent.postMessage({
            __showcardFrame: true,
            cardId: META.cardId,
            action: 'resize',
            payload: { height: h }
          }, '*');
        }
      } catch (_) {}
    };
    if (document.readyState === 'loading') {
      document.addEventListener('DOMContentLoaded', () => {
        reportEmbedHeight();
        requestAnimationFrame(reportEmbedHeight);
      });
    } else {
      reportEmbedHeight();
      requestAnimationFrame(reportEmbedHeight);
    }
    window.addEventListener('load', () => {
      reportEmbedHeight();
      requestAnimationFrame(reportEmbedHeight);
    });
    if (typeof ResizeObserver !== 'undefined') {
      const ro = new ResizeObserver(() => reportEmbedHeight());
      if (document.documentElement) ro.observe(document.documentElement);
      if (document.body) ro.observe(document.body);
      else document.addEventListener('DOMContentLoaded', () => {
        if (document.body) ro.observe(document.body);
      });
    }
  }
  if (!isEmbedded && API && typeof EventSource !== 'undefined') {
    const es = new EventSource(API + '/api/cards/' + encodeURIComponent(META.cardId) + '/events');
    es.addEventListener('state', (ev) => {
      try {
        const data = JSON.parse(ev.data);
        if (data.state) state = data.state;
        if (typeof data.stateRevision === 'number') rev = data.stateRevision;
        notify();
      } catch (_) {}
    });
    es.addEventListener('ui_action', (ev) => {
      try {
        const req = JSON.parse(ev.data);
        if (!req || !req.requestId) return;
        runUiAction(req).then((out) => {
          fetch(API + '/api/cards/' + encodeURIComponent(META.cardId) + '/actions/reply', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(Object.assign({ requestId: req.requestId }, out))
          }).catch(() => {});
        });
      } catch (_) {}
    });
  }
})();
</script>`
}

func previewBridgeScript(sampleState map[string]any) string {
	return `<script>
(function () {
  let state = ` + safeJSON(nonNilMap(sampleState)) + `;
  const listeners = new Set();
  window.card = {
    state: {
      async get(key) {
        if (key === undefined) return { ok: true, result: { state: Object.assign({}, state) } };
        return { ok: true, result: { value: state[key], state: Object.assign({}, state) } };
      },
      async set(k, v) {
        if (k && typeof k === 'object' && !Array.isArray(k)) state = Object.assign({}, k);
        else state = Object.assign({}, state, { [String(k)]: v });
        for (const fn of listeners) { try { fn(state); } catch (_) {} }
        return { ok: true, result: { state: Object.assign({}, state) } };
      },
      onChange(fn) { listeners.add(fn); return () => listeners.delete(fn); }
    },
    async invoke() { return { ok: false, code: 'CARD_HOST_TOOL_UNAVAILABLE', error: 'Preview sandbox', result: {} }; },
    async emit() { return { ok: false, code: 'CARD_HOST_CAPABILITY_NOT_SUPPORTED', error: 'Preview sandbox', result: {} }; },
    async capabilities() { return { ok: true, result: { environment: 'standalone', capabilities: { state: 'local_fallback', invoke: 'requires_host', emit: 'requires_host' } } }; }
  };
` + dataPersistBinderJS + `
  document.addEventListener('contextmenu', (ev) => {
    const t = ev.target;
    if (t && typeof t.closest === 'function' && t.closest('input, textarea, [contenteditable="true"], [contenteditable=""]')) return;
    ev.preventDefault();
  }, true);
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', () => bindDataPersist(document));
  } else {
    bindDataPersist(document);
  }
})();
</script>`
}

func standaloneL0Script() string {
	return `<script>
if (!window.card) {
  (function () {
    const key = 'showcard:l0:' + (location.pathname || 'local');
    let seed = {};
    try {
      const el = document.querySelector('script[data-card-state]');
      if (el) seed = JSON.parse(el.textContent || '{}') || {};
    } catch (_) {}
    function load() {
      try {
        const raw = localStorage.getItem(key);
        return raw ? Object.assign({}, seed, JSON.parse(raw)) : Object.assign({}, seed);
      } catch (_) { return Object.assign({}, seed); }
    }
    function save(obj) {
      try { localStorage.setItem(key, JSON.stringify(obj)); return true; } catch (_) { return false; }
    }
    window.card = {
      state: {
        async get(k) { const st = load(); return k === undefined ? { ok: true, result: { state: st } } : { ok: true, result: { value: st[k], state: st } }; },
        async set(k, v) { const st = (k && typeof k === 'object' && !Array.isArray(k)) ? Object.assign({}, k) : Object.assign(load(), { [String(k)]: v }); save(st); return { ok: true, result: { state: st } }; }
      },
      async invoke() { return { ok: false, code: 'CARD_HOST_TOOL_UNAVAILABLE', error: 'Standalone mode has no host tool gateway', result: {} }; },
      async emit() { return { ok: false, code: 'CARD_HOST_CAPABILITY_NOT_SUPPORTED', error: 'Standalone mode has no host session', result: {} }; },
      async capabilities() { return { ok: true, result: { environment: 'standalone', capabilities: { state: 'local_fallback', invoke: 'requires_host', emit: 'requires_host' } } }; },
      async request(cap, payload) {
        if (cap === 'state.get') return window.card.state.get(payload && payload.key);
        if (cap === 'state.set') return window.card.state.set(payload && payload.state ? payload.state : payload && payload.key, payload && payload.value);
        if (cap === 'capabilities') return window.card.capabilities();
        if (cap === 'emit') return window.card.emit();
        return { ok: false, code: 'CARD_HOST_TOOL_UNAVAILABLE', error: 'Standalone mode', result: {} };
      }
    };
` + dataPersistBinderJS + `
    if (document.readyState === 'loading') {
      document.addEventListener('DOMContentLoaded', () => bindDataPersist(document));
    } else {
      bindDataPersist(document);
    }
  })();
}
</script>`
}

// BuildDetachedCardHTML renders a Showcard in viewport sizing mode for embedded mygo ui.WebView windows.
// Native window chrome is drawn by mygo/ui, so this document renders pure warm-paper card content + SSE live sync.
func BuildDetachedCardHTML(card CardSnapshot, apiBase string) string {
	return buildHostedCardHTML(card, apiBase, "viewport")
}

// BuildInlineEmbedCardHTML renders a Showcard in content sizing mode for inline chat embeds (e.g. DSH toolview).
func BuildInlineEmbedCardHTML(card CardSnapshot, apiBase string) string {
	return buildHostedCardHTML(card, apiBase, "content")
}

func buildHostedCardHTML(card CardSnapshot, apiBase, sizing string) string {
	theme := card.Theme
	if theme != "dark" {
		theme = "light"
	}
	if sizing != "content" {
		sizing = "viewport"
	}
	meta := map[string]any{
		"cardId":        card.ID,
		"title":         card.Title,
		"state":         nonNilMap(card.State),
		"stateRevision": card.StateRevision,
		"pinned":        card.Pinned,
	}
	bridge := detachedBridgeScript(meta, apiBase)
	if isCompleteHTMLDocument(card.HTML) {
		extraCSS := HanaThemeVarsCSS + "\n" + UIActionCSS
		if sizing == "content" {
			extraCSS += "\nhtml[data-card-sizing=\"content\"], html[data-card-sizing=\"content\"] body { overflow: hidden; }"
		}
		extraHead := "<style>\n" + extraCSS + "\n</style>\n" + bridge
		return spliceCompleteDocument(card.HTML, theme, sizing, extraHead, card.State)
	}
	if sizing == "content" {
		return `<!DOCTYPE html>
<html lang="zh-CN" data-card-sizing="content" data-theme="` + theme + `">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>` + html.EscapeString(card.Title) + `</title>
<style>
` + HanaThemeCSS + `
html, body { margin: 0; padding: 0; overflow: hidden; background: var(--bg-card); color: var(--text); }
.sc-embed-body { padding: 24px 24px 26px 24px; }
</style>
` + bridge + `
</head>
<body>
  <div class="sc-embed-body">` + card.HTML + `</div>
</body>
</html>`
	}
	return `<!DOCTYPE html>
<html lang="zh-CN" data-card-sizing="viewport" data-theme="` + theme + `">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>` + html.EscapeString(card.Title) + `</title>
<style>
` + HanaThemeCSS + `
html, body { margin: 0; padding: 0; height: 100%; background: var(--bg-card); color: var(--text); }
body { display: flex; flex-direction: column; overflow: auto; }
.sc-viewport-body { flex: 1; min-height: 0; padding: 32px 24px 28px 24px; max-width: 780px; width: 100%; margin: 0 auto; }
</style>
` + bridge + `
</head>
<body>
  <div class="sc-viewport-body">` + card.HTML + `</div>
</body>
</html>`
}

// BuildRecipePreviewHTML renders a sandboxed interactive preview for the Recipe Store (memory-only state).
func BuildRecipePreviewHTML(title, templateHTML string, sampleState map[string]any, dark bool) string {
	theme := "light"
	if dark {
		theme = "dark"
	}
	bridge := previewBridgeScript(sampleState)
	if isCompleteHTMLDocument(templateHTML) {
		extraHead := "<style>\n" + HanaThemeVarsCSS + "\n</style>\n" + bridge
		return spliceCompleteDocument(templateHTML, theme, "viewport", extraHead, sampleState)
	}
	return `<!DOCTYPE html>
<html lang="zh-CN" data-card-sizing="viewport" data-theme="` + theme + `">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>` + html.EscapeString(title) + `</title>
<style>
` + HanaThemeCSS + `
html, body { margin: 0; padding: 0; height: 100%; background: var(--bg-card); color: var(--text); }
body { overflow: auto; }
.sc-preview-body { padding: 20px 22px 24px 22px; max-width: 720px; margin: 0 auto; }
</style>
` + bridge + `
</head>
<body>
  <div class="sc-preview-body">` + templateHTML + `</div>
</body>
</html>`
}

// BuildStandaloneExportHTML produces a Showcard 1.0 §6.4 self-contained HTML document
// with burned state snapshot, burned theme variables, and L0 standard fallback shim.
func BuildStandaloneExportHTML(card CardSnapshot) string {
	if isCompleteHTMLDocument(card.HTML) {
		extraHead := "<style>\n" + HanaThemeVarsCSS + "\n</style>\n" + standaloneL0Script()
		return spliceCompleteDocument(card.HTML, "light", "content", extraHead, card.State)
	}
	return `<!DOCTYPE html>
<html lang="zh-CN" data-theme="light">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>` + html.EscapeString(card.Title) + `</title>
<script type="application/json" data-card-state>
` + safeJSON(nonNilMap(card.State)) + `
</script>
` + standaloneL0Script() + `
<style>
` + HanaThemeCSS + `
html, body { margin: 0; padding: 24px; background: var(--bg); color: var(--text); }
.sc-export-card { max-width: 760px; margin: 0 auto; background: var(--bg-card); border: 1px solid var(--border); border-radius: var(--radius-chat-card); box-shadow: var(--card-shadow); padding: 24px; }
</style>
</head>
<body>
  <div class="sc-export-card">` + card.HTML + `</div>
</body>
</html>`
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// BuildVisualizeFragmentHTML builds a self-contained Hana warm-paper HTML fragment
// compatible with ChatGPT Work / Codex `visualize` inline rendering (no <!doctype>/<html>/<head>/<body>,
// no fetch/XHR/WebSocket, state backed by window.openai.widgetState / setWidgetState).
func BuildVisualizeFragmentHTML(card CardSnapshot) string {
	safeID := reNonIDChars.ReplaceAllString(card.ID, "-")
	if safeID == "" {
		safeID = "card"
	}
	rootID := "sc-viz-" + safeID
	selector := "#" + rootID

	var styles strings.Builder
	var bodyHTML string
	var scripts []string
	var manifestJSON string

	raw := card.HTML
	if isCompleteHTMLDocument(raw) {
		for _, m := range reStyleBlock.FindAllStringSubmatch(raw, -1) {
			styles.WriteString(scopeCSSForRoot(m[1], selector))
			styles.WriteByte('\n')
		}
		if bm := reBodyBlock.FindStringSubmatch(raw); len(bm) > 1 {
			bodyHTML = bm[1]
		} else {
			bodyHTML = raw
		}
		// Extract scripts from the entire document (keeping manifest JSON, dropping old data-card-state).
		bodyHTML = reStyleBlock.ReplaceAllString(bodyHTML, "")
		for _, m := range reScriptBlock.FindAllStringSubmatch(raw, -1) {
			attrs := strings.ToLower(m[1])
			code := strings.TrimSpace(m[2])
			if strings.Contains(attrs, "data-card-state") {
				continue
			}
			if strings.Contains(attrs, "data-card-manifest") {
				manifestJSON = code
				continue
			}
			if strings.Contains(attrs, "application/json") {
				continue
			}
			if code != "" {
				scripts = append(scripts, code)
			}
		}
		bodyHTML = reScriptBlock.ReplaceAllString(bodyHTML, "")
	} else {
		for _, m := range reStyleBlock.FindAllStringSubmatch(raw, -1) {
			styles.WriteString(scopeCSSForRoot(m[1], selector))
			styles.WriteByte('\n')
		}
		bodyHTML = reStyleBlock.ReplaceAllString(raw, "")
		for _, m := range reScriptBlock.FindAllStringSubmatch(bodyHTML, -1) {
			attrs := strings.ToLower(m[1])
			code := strings.TrimSpace(m[2])
			if strings.Contains(attrs, "data-card-state") || strings.Contains(attrs, "application/json") {
				continue
			}
			if code != "" {
				scripts = append(scripts, code)
			}
		}
		bodyHTML = reScriptBlock.ReplaceAllString(bodyHTML, "")
		bodyHTML = `<div class="sc-doc">` + bodyHTML + `</div>`
	}

	var out strings.Builder
	out.WriteString("<style>\n")
	out.WriteString(selector + ` {
  --bg: #F8F4ED;
  --bg-card: #FCFAF5;
  --sidebar-bg: #F4F0EA;
  --text: #3B3D3F;
  --text-light: rgba(59, 61, 63, 0.78);
  --text-muted: #6B6F73;
  --border: rgba(122, 96, 88, 0.18);
  --accent: #537D96;
  --accent-hover: #456A80;
  --accent-light: rgba(83, 125, 150, 0.10);
  --accent-rgb: 83, 125, 150;
  --green: #3F7D58;
  --danger: #8B3A3A;
  --overlay-subtle: rgba(59, 61, 63, 0.05);
  --radius-card: 8px;
  --control-radius: 8px;
  --radius-chat-card: 12px;
  --radius-chat-card-inner: 6px;
  --corner-radius-scale: 1;
  --space-xs: 4px;
  --space-sm: 8px;
  --space-md: 16px;
  --space-lg: 24px;
  --font-serif: 'EB Garamond', 'Noto Serif SC', 'Source Han Serif SC', 'Songti SC', 'STSong', Georgia, serif;
  --font-ui: -apple-system, BlinkMacSystemFont, 'SF Pro Text', 'PingFang SC', 'Hiragino Sans GB', system-ui, sans-serif;
  --font-mono: 'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, monospace;
  --card-shadow: 0 2px 10px rgba(59, 61, 63, 0.08), 0 1px 2px rgba(59, 61, 63, 0.04);
  --hana-bg: var(--bg);
  --hana-bg-card: var(--bg-card);
  --hana-sidebar-bg: var(--sidebar-bg);
  --hana-text: var(--text);
  --hana-text-light: var(--text-light);
  --hana-text-muted: var(--text-muted);
  --hana-border: var(--border);
  --hana-accent: var(--accent);
  --hana-accent-hover: var(--accent-hover);
  --hana-accent-light: var(--accent-light);
  --hana-accent-rgb: var(--accent-rgb);
  --hana-green: var(--green);
  --hana-danger: var(--danger);
  --hana-corner-radius-scale: var(--corner-radius-scale);
  --hana-font-ui: var(--font-ui);
  --hana-font-serif: var(--font-serif);
  --hana-font-mono: var(--font-mono);
  position: relative;
  background: var(--bg-card);
  color: var(--text);
  border: 1px solid var(--border);
  border-radius: var(--radius-chat-card);
  box-shadow: var(--card-shadow);
  font-family: var(--font-ui);
  overflow: hidden;
}
@media (prefers-color-scheme: dark) {
  ` + selector + ` {
    --bg: #383E43;
    --bg-card: #41484E;
    --sidebar-bg: #31363A;
    --text: #EBEEF0;
    --text-light: rgba(235, 238, 240, 0.82);
    --text-muted: #C5CACE;
    --border: rgba(225, 234, 240, 0.18);
    --accent: #93BCD8;
    --accent-hover: #A6C8DF;
    --accent-light: rgba(147, 188, 216, 0.14);
    --accent-rgb: 147, 188, 216;
    --green: #4F946B;
    --danger: #E0938E;
    --overlay-subtle: rgba(235, 238, 240, 0.08);
    --card-shadow: 0 4px 16px rgba(0, 0, 0, 0.34);
  }
}
` + selector + ` * { box-sizing: border-box; }
` + selector + ` .sc-viz-actions {
  position: absolute;
  top: 8px;
  right: 8px;
  z-index: 20;
  display: none;
  align-items: center;
  gap: 0;
  background-color: color-mix(in srgb, color-mix(in srgb, var(--bg-card) 96%, var(--bg) 4%) 88%, transparent);
  border: 1px solid color-mix(in srgb, var(--border) 72%, transparent);
  -webkit-backdrop-filter: blur(8px);
  backdrop-filter: blur(8px);
  border-radius: 10px;
  box-shadow: none;
  opacity: 0;
  pointer-events: none;
  transition: opacity 150ms cubic-bezier(0.16, 1, 0.3, 1);
}
` + selector + `:hover .sc-viz-actions,
` + selector + ` .sc-viz-actions:focus-within {
  opacity: 1;
  pointer-events: auto;
}
@media (hover: none) {
  ` + selector + ` .sc-viz-actions { opacity: 1; pointer-events: auto; }
}
` + selector + ` .sc-viz-btn {
  appearance: none;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  box-sizing: border-box;
  padding: 0;
  border: 3px solid transparent;
  border-radius: 8px;
  background-clip: padding-box;
  background-color: transparent;
  color: var(--text-muted);
  cursor: pointer;
  outline: none;
  transition: background-color 100ms ease-out, color 100ms ease-out;
}
` + selector + ` .sc-viz-btn:hover {
  color: var(--text);
  background-color: var(--overlay-subtle);
}
` + selector + ` .sc-viz-btn svg { display: block; flex: none; }
` + selector + ` .sc-doc { padding: 20px 22px; line-height: 1.65; font-size: 14px; }
` + selector + ` .sc-doc h1 { font-family: var(--font-serif); font-size: 24px; margin: 0 0 10px 0; }
` + selector + ` .sc-doc table { width: 100%; border-collapse: collapse; font-size: 13.5px; border: 1px solid var(--border); border-radius: 8px; overflow: hidden; }
` + selector + ` .sc-doc th { background: var(--sidebar-bg); padding: 10px 12px; text-align: left; border-bottom: 1px solid var(--border); }
` + selector + ` .sc-doc td { padding: 10px 12px; border-bottom: 1px solid var(--border); }
`)
	if styles.Len() > 0 {
		out.WriteString(styles.String())
	}
	out.WriteString("</style>\n")

	out.WriteString(`<div id="` + html.EscapeString(rootID) + `" class="sc-viz-root" data-card-sizing="content">`)
	out.WriteString(`<div class="sc-viz-actions" id="` + html.EscapeString(rootID) + `-actions">`)
	out.WriteString(`<button type="button" class="sc-viz-btn" id="` + html.EscapeString(rootID) + `-detach" title="弹出为独立窗口" aria-label="弹出为独立窗口"><svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 9V6a2 2 0 0 0-2-2H4a2 2 0 0 0-2 2v10c0 1.1.9 2 2 2h4"/><rect width="10" height="7" x="12" y="13" rx="2"/></svg></button>`)
	out.WriteString(`<button type="button" class="sc-viz-btn" id="` + html.EscapeString(rootID) + `-fork" title="收到黑板" aria-label="收到黑板"><svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect width="18" height="18" x="3" y="3" rx="2"/><path d="M3 9h18"/><path d="M9 21V9"/></svg></button>`)
	out.WriteString(`</div>`)
	if manifestJSON != "" {
		out.WriteString(`<script type="application/json" data-card-manifest>` + manifestJSON + `</script>`)
	}
	out.WriteString(`<script type="application/json" data-card-state>` + safeJSON(nonNilMap(card.State)) + `</script>`)
	out.WriteString(bodyHTML)
	out.WriteString("</div>\n")

	// Bridge script wired to window.openai.widgetState / setWidgetState (no fetch/XHR/WebSocket).
	out.WriteString("<script>\n(function () {\n")
	out.WriteString("  const ROOT_ID = " + safeJSON(rootID) + ";\n")
	out.WriteString("  const CARD_ID = " + safeJSON(card.ID) + ";\n")
	out.WriteString("  const SEED = " + safeJSON(nonNilMap(card.State)) + ";\n")
	out.WriteString(`  const root = document.getElementById(ROOT_ID);
  const actionsEl = document.getElementById(ROOT_ID + '-actions');
  const detachBtn = document.getElementById(ROOT_ID + '-detach');
  const forkBtn = document.getElementById(ROOT_ID + '-fork');
  let state = Object.assign({}, SEED);
  const listeners = new Set();
  function readSaved() {
    try {
      const ws = window.openai && window.openai.widgetState;
      const saved = ws && (ws.privateContent || ws.modelContent || ws);
      if (saved && typeof saved === 'object' && !Array.isArray(saved)) {
        state = Object.assign({}, SEED, saved);
      }
    } catch (_) {}
  }
  readSaved();
  function persist() {
    try {
      if (window.openai && typeof window.openai.setWidgetState === 'function') {
        window.openai.setWidgetState({ modelContent: state, privateContent: state }).catch(() => {});
      }
    } catch (_) {}
  }
  window.card = {
    state: {
      async get(key) {
        if (key === undefined) return { ok: true, result: { state: Object.assign({}, state) } };
        return { ok: true, result: { value: state[key], state: Object.assign({}, state) } };
      },
      async set(k, v) {
        if (k && typeof k === 'object' && !Array.isArray(k)) state = Object.assign({}, k);
        else state = Object.assign({}, state, { [String(k)]: v });
        persist();
        for (const fn of listeners) { try { fn(state); } catch (_) {} }
        return { ok: true, result: { state: Object.assign({}, state) } };
      },
      onChange(fn) { listeners.add(fn); return () => listeners.delete(fn); }
    },
    async invoke() { return { ok: false, code: 'CARD_HOST_TOOL_UNAVAILABLE', error: 'Inline preview mode', result: {} }; },
    async emit() { return { ok: false, code: 'CARD_HOST_CAPABILITY_NOT_SUPPORTED', error: 'Inline preview mode', result: {} }; },
    async capabilities() { return { ok: true, result: { environment: 'host', capabilities: { state: 'available', invoke: 'requires_host', emit: 'requires_host' } } }; }
  };
` + dataPersistBinderJS + `
  window.addEventListener('openai:set_globals', (ev) => {
    const ws = ev && ev.detail && ev.detail.globals && ev.detail.globals.widgetState;
    const saved = ws && (ws.privateContent || ws.modelContent || ws);
    if (saved && typeof saved === 'object' && !Array.isArray(saved)) {
      state = Object.assign({}, SEED, saved);
      for (const fn of listeners) { try { fn(state); } catch (_) {} }
    }
  });
  if (actionsEl && window.openai && typeof window.openai.sendFollowUpMessage === 'function') {
    actionsEl.style.display = 'inline-flex';
    if (detachBtn) {
      detachBtn.addEventListener('click', () => {
        window.openai.sendFollowUpMessage({
          prompt: '请调用 showcard 的 card_detach 工具将卡片 ' + CARD_ID + ' 弹出为独立桌面窗口',
          title: '弹出为独立窗口'
        }).catch(() => {});
      });
    }
    if (forkBtn) {
      forkBtn.addEventListener('click', () => {
        window.openai.sendFollowUpMessage({
          prompt: '请调用 showcard 的 card_fork_to_board 工具将卡片 ' + CARD_ID + ' Fork 一个独立实例放到黑板上',
          title: '收到黑板'
        }).catch(() => {});
      });
    }
  }
  if (root) bindDataPersist(root);
})();
</script>
`)
	for _, code := range scripts {
		out.WriteString("<script>\n")
		out.WriteString(code)
		out.WriteString("\n</script>\n")
	}
	return out.String()
}

func scopeCSSForRoot(css, rootSelector string) string {
	return reRootOrBodySel.ReplaceAllString(css, "${1}"+rootSelector+"${3}")
}
