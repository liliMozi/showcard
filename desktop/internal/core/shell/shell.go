package shell

import (
	"encoding/json"
	"html"
	"strings"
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
const HouseStyleGuide = `# Showcard House Style & Authoring Guide

When creating a Showcard via show_card, follow these guidelines so the card matches the warm-paper editorial aesthetic in both inline chat streams and detached desktop windows.

## 1. Host-injected CSS variables (always use variables instead of hardcoded light/dark colors)
- Paper & surface: --bg (#F8F4ED / #383E43), --bg-card (#FCFAF5 / #41484E), --sidebar-bg (#F4F0EA / #31363A)
- Ink: --text (#3B3D3F / #EBEEF0), --text-light, --text-muted (#6B6F73 / #C5CACE)
- Structure & accent: --border, --accent (#537D96 / #93BCD8), --accent-hover, --accent-light, --green, --danger
- Typography & spacing: --font-serif, --font-ui, --font-mono, --radius-chat-card, --space-xs, --space-sm, --space-md, --space-lg

## 2. Editorial layout pattern
- Start with an optional small eyebrow line (.sc-eyebrow in var(--accent)), followed by a bold serif headline (.sc-title, var(--font-serif)) and a concise muted subtitle (.sc-sub).
- Use restrained tables (.sc-table) with var(--sidebar-bg) headers and hairline var(--border) dividers.
- Never declare height: 100vh unconditionally; put full-height flex rules strictly behind html[data-card-sizing="viewport"].
- Never embed external CDN scripts, external fonts, or secrets/tokens.

## 3. Persistent interactive state (window.card.state)
- Read state: const res = await window.card.state.get(); const st = res.ok ? res.result.state : {};
- Persist updates: await window.card.state.set(key, value) or await window.card.state.set(fullObject).
- State stays synced between inline chat cards and detached desktop windows automatically.
`

// HanaThemeCSS provides the Evergarden/Hana warm-paper and midnight CSS token system + editorial defaults.
const HanaThemeCSS = `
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
  --card-shadow: 0 4px 16px rgba(0, 0, 0, 0.34);
}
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
`

func safeJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return strings.ReplaceAll(string(b), "<", `\u003c`)
}

// BuildMCPAppShellHTML returns the self-contained HTML served as ui://showcard/card.html.
func BuildMCPAppShellHTML() string {
	return `<!DOCTYPE html>
<html lang="zh-CN" data-card-sizing="content" data-theme="light">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>Showcard</title>
<style>
` + HanaThemeCSS + `
html, body { margin: 0; padding: 0; background: transparent; }
body { padding: 4px 2px 12px 2px; }
.sc-shell {
  position: relative;
  background: var(--bg-card);
  border: 1px solid var(--border);
  border-radius: var(--radius-chat-card);
  box-shadow: var(--card-shadow);
  overflow: hidden;
  transition: max-height 180ms ease;
}
.sc-shell.is-folded { max-height: 380px; }
.sc-toolbar {
  position: absolute;
  top: 10px; right: 12px;
  z-index: 20;
  display: flex; align-items: center; gap: 6px;
  opacity: 0.72;
  transition: opacity 140ms ease;
}
.sc-shell:hover .sc-toolbar,
.sc-toolbar:focus-within,
.sc-toolbar.is-detached { opacity: 1; }
.sc-pill {
  appearance: none;
  border: 1px solid var(--border);
  background: var(--bg-card);
  color: var(--text-muted);
  border-radius: 999px;
  padding: 4px 10px;
  font-size: 11.5px;
  font-family: var(--font-ui);
  line-height: 1.2;
  cursor: pointer;
  box-shadow: 0 1px 3px rgba(0,0,0,0.05);
}
.sc-pill:hover { border-color: var(--accent); color: var(--accent); }
.sc-pill-status {
  color: var(--accent);
  background: var(--accent-light);
  border-color: rgba(var(--accent-rgb), 0.25);
  cursor: default;
}
.sc-body { padding: 24px 24px 26px 24px; }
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
  box-shadow: 0 2px 6px rgba(59,61,63,0.12);
  cursor: pointer; align-items: center; justify-content: center;
  font-size: 13px; padding: 0;
}
.sc-shell.has-overflow .sc-fold-btn { display: inline-flex; }
.sc-fold-btn:hover { border-color: var(--accent); color: var(--accent); }
</style>
</head>
<body>
<div id="sc-shell" class="sc-shell">
  <div id="sc-toolbar" class="sc-toolbar">
    <span id="sc-detached-badge" class="sc-pill sc-pill-status" style="display:none">已拆出独立窗口</span>
    <button id="sc-detach-btn" type="button" class="sc-pill" title="同体拆出独立窗口">拆出窗口</button>
  </div>
  <div id="sc-mount" class="sc-body"><div class="sc-empty">正在加载卡片…</div></div>
  <div class="sc-fold-fade" aria-hidden="true"></div>
  <button id="sc-fold-btn" type="button" class="sc-fold-btn" aria-label="展开或收起卡片">⌄</button>
</div>
<script>
(function () {
  const FOLD_THRESHOLD = 380;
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
  const detachedBadge = document.getElementById('sc-detached-badge');
  const foldBtn = document.getElementById('sc-fold-btn');

  function postToParent(msg) {
    try {
      if (window.parent && window.parent !== window) window.parent.postMessage(msg, '*');
    } catch (_) {}
  }
  function sendRequest(method, params) {
    return new Promise((resolve) => {
      const id = nextRpcId++;
      const timer = setTimeout(() => {
        pendingRpc.delete(id);
        resolve({ ok: false, code: 'CARD_HOST_TIMEOUT', error: 'Host request timed out', result: {} });
      }, 5000);
      pendingRpc.set(id, { resolve, timer });
      postToParent({ jsonrpc: '2.0', id, method, params: params || {} });
    });
  }
  function sendNotification(method, params) {
    postToParent({ jsonrpc: '2.0', method, params: params || {} });
  }
  async function callServerTool(name, args) {
    const resp = await sendRequest('tools/call', { name, arguments: args || {} });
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
  function reportSize() {
    const rect = shellEl.getBoundingClientRect();
    sendNotification('ui/notifications/size-changed', {
      width: Math.ceil(rect.width + 4),
      height: Math.ceil(rect.height + 16)
    });
  }
  function updateFoldState() {
    const hasOverflow = (mountEl.scrollHeight + 4) > FOLD_THRESHOLD;
    shellEl.classList.toggle('has-overflow', hasOverflow);
    shellEl.classList.toggle('is-folded', hasOverflow && !userExpanded);
    foldBtn.textContent = userExpanded ? '⌃' : '⌄';
    reportSize();
  }
  function updateDetachedUi(isDetached) {
    detachedBadge.style.display = isDetached ? 'inline-block' : 'none';
    toolbarEl.classList.toggle('is-detached', Boolean(isDetached));
    detachBtn.textContent = isDetached ? '聚焦窗口' : '拆出窗口';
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
  function extractBodyAndStyles(rawHtml) {
    const doc = new DOMParser().parseFromString(String(rawHtml || ''), 'text/html');
    const styles = Array.from(doc.querySelectorAll('style')).map((s) => s.textContent || '').join('\n');
    const bodyHtml = doc.body ? doc.body.innerHTML : String(rawHtml || '');
    return { styles, bodyHtml };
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
    const { styles, bodyHtml } = extractBodyAndStyles(currentCard.html || '');
    mountEl.innerHTML = '';
    if (styles) {
      const styleTag = document.createElement('style');
      styleTag.textContent = styles;
      mountEl.appendChild(styleTag);
    }
    const contentWrap = document.createElement('div');
    contentWrap.className = 'sc-author-root';
    contentWrap.innerHTML = bodyHtml;
    const scripts = Array.from(contentWrap.querySelectorAll('script'));
    for (const oldScript of scripts) {
      if (oldScript.type && oldScript.type !== 'text/javascript') continue;
      oldScript.parentNode.removeChild(oldScript);
    }
    mountEl.appendChild(contentWrap);
    for (const oldScript of scripts) {
      if (oldScript.type && oldScript.type !== 'text/javascript') continue;
      const s = document.createElement('script');
      s.textContent = oldScript.textContent || '';
      mountEl.appendChild(s);
    }
    requestAnimationFrame(updateFoldState);
  }
  async function hydrateFromDaemon() {
    if (!currentCard || !currentCard.cardId) return;
    const res = await callServerTool('card_hydrate', { cardId: currentCard.cardId });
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
    if (msg.method === 'ui/notifications/host-context-changed') { applyTheme(msg.params); return; }
    if (msg.method === 'ui/notifications/tool-result') {
      const payload = (msg.params && msg.params.structuredContent) || msg.params;
      if (payload && (payload.html || payload.cardId)) { renderCard(payload); hydrateFromDaemon(); }
    }
  });
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') hydrateFromDaemon(); });
  window.addEventListener('focus', () => { hydrateFromDaemon(); });
  window.addEventListener('openai:set_globals', (ev) => {
    const g = ev && ev.detail && ev.detail.globals;
    if (g && g.theme) applyTheme({ theme: g.theme });
    if (g && g.toolOutput && (g.toolOutput.html || g.toolOutput.cardId)) { renderCard(g.toolOutput); hydrateFromDaemon(); }
  });
  installCardApi();
  if (typeof ResizeObserver !== 'undefined') { new ResizeObserver(() => reportSize()).observe(shellEl); }
  sendRequest('ui/initialize', {
    protocolVersion: '2026-01-26',
    appInfo: { name: 'showcard-desktop', version: '0.1.0' },
    appCapabilities: {}
  }).then((res) => {
    if (res && res.hostContext) applyTheme(res.hostContext);
    if (res && res.hostCapabilities) hostCapabilities = res.hostCapabilities;
    sendNotification('ui/notifications/initialized', {});
    reportSize();
    if (window.openai && window.openai.toolOutput) { renderCard(window.openai.toolOutput); hydrateFromDaemon(); }
  });
})();
</script>
</body>
</html>`
}

// BuildDetachedCardHTML renders a Showcard in viewport sizing mode for embedded mygo ui.WebView windows.
// Native window chrome is drawn by mygo/ui, so this document renders pure warm-paper card content + SSE live sync.
func BuildDetachedCardHTML(card CardSnapshot, apiBase string) string {
	theme := card.Theme
	if theme != "dark" {
		theme = "light"
	}
	meta := map[string]any{
		"cardId":        card.ID,
		"title":         card.Title,
		"state":         nonNilMap(card.State),
		"stateRevision": card.StateRevision,
		"pinned":        card.Pinned,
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
.sc-viewport-body { flex: 1; min-height: 0; padding: 22px 24px 28px 24px; max-width: 780px; width: 100%; margin: 0 auto; }
</style>
<script>
(function () {
  const META = ` + safeJSON(meta) + `;
  const API = ` + safeJSON(apiBase) + `;
  let state = Object.assign({}, META.state);
  let rev = META.stateRevision;
  const listeners = new Set();

  window.card = {
    state: {
      async get(key) {
        if (key === undefined) return { ok: true, result: { state: Object.assign({}, state), revision: rev } };
        return { ok: true, result: { value: state[key], state: Object.assign({}, state), revision: rev } };
      },
      async set(keyOrObj, value) {
        const isObj = keyOrObj && typeof keyOrObj === 'object' && !Array.isArray(keyOrObj);
        const body = isObj ? { state: keyOrObj, replace: true } : { key: String(keyOrObj), value };
        const res = await fetch(API + '/api/cards/' + encodeURIComponent(META.cardId) + '/state', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body)
        }).then((r) => r.json());
        if (res && res.ok) {
          state = res.state || state;
          rev = res.stateRevision || rev;
          for (const fn of listeners) { try { fn(state, rev); } catch (_) {} }
          return { ok: true, result: { state, revision: rev } };
        }
        return { ok: false, code: (res && res.code) || 'CARD_HOST_STORAGE_FAILED', error: (res && res.error) || 'State update failed', result: {} };
      },
      onChange(fn) { listeners.add(fn); return () => listeners.delete(fn); }
    },
    async invoke() { return { ok: false, code: 'CARD_HOST_TOOL_UNAVAILABLE', error: 'No tool bindings configured', result: {} }; },
    async emit() { return { ok: false, code: 'CARD_HOST_CAPABILITY_NOT_SUPPORTED', error: 'Detached window has no direct chat route', result: {} }; },
    async capabilities() {
      return { ok: true, result: { environment: 'host', capabilities: { state: 'available', invoke: 'requires_host', emit: 'requires_host' } } };
    }
  };

  if (API && typeof EventSource !== 'undefined') {
    const es = new EventSource(API + '/api/cards/' + encodeURIComponent(META.cardId) + '/events');
    es.addEventListener('state', (ev) => {
      try {
        const data = JSON.parse(ev.data);
        if (data.state) state = data.state;
        if (typeof data.stateRevision === 'number') rev = data.stateRevision;
        for (const fn of listeners) { try { fn(state, rev); } catch (_) {} }
      } catch (_) {}
    });
  }
})();
</script>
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
<script>
(function () {
  let state = ` + safeJSON(nonNilMap(sampleState)) + `;
  window.card = {
    state: {
      async get(key) {
        if (key === undefined) return { ok: true, result: { state: Object.assign({}, state) } };
        return { ok: true, result: { value: state[key], state: Object.assign({}, state) } };
      },
      async set(k, v) {
        if (k && typeof k === 'object' && !Array.isArray(k)) state = Object.assign({}, k);
        else state = Object.assign({}, state, { [String(k)]: v });
        return { ok: true, result: { state: Object.assign({}, state) } };
      }
    },
    async invoke() { return { ok: false, code: 'CARD_HOST_TOOL_UNAVAILABLE', error: 'Preview sandbox', result: {} }; },
    async emit() { return { ok: false, code: 'CARD_HOST_CAPABILITY_NOT_SUPPORTED', error: 'Preview sandbox', result: {} }; },
    async capabilities() { return { ok: true, result: { environment: 'standalone', capabilities: { state: 'local_fallback', invoke: 'requires_host', emit: 'requires_host' } } }; }
  };
})();
</script>
</head>
<body>
  <div class="sc-preview-body">` + templateHTML + `</div>
</body>
</html>`
}

// BuildStandaloneExportHTML produces a Showcard 1.0 §6.4 self-contained HTML document
// with burned state snapshot, burned theme variables, and L0 standard fallback shim.
func BuildStandaloneExportHTML(card CardSnapshot) string {
	return `<!DOCTYPE html>
<html lang="zh-CN" data-theme="light">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>` + html.EscapeString(card.Title) + `</title>
<script type="application/json" data-card-state>
` + safeJSON(nonNilMap(card.State)) + `
</script>
<script>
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
  })();
}
</script>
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
