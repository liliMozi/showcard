package hosts

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	dshPluginName    = "dsh-showcard"
	dshPatchStartTag = "# BEGIN SHOWCARD MCP"
	dshPatchEndTag   = "# END SHOWCARD MCP"
)

func dshPluginDir(dataDir string) string {
	return filepath.Join(dataDir, "dsh-plugin")
}

func writeDSHPluginFiles(env Env) (string, error) {
	dir := dshPluginDir(env.DataDir)
	libDir := filepath.Join(dir, "lib")
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		return "", err
	}

	pkg := map[string]any{
		"name":        dshPluginName,
		"version":     "0.1.0",
		"description": "Showcard MCP & inline warm-paper card renderer for DeepSeek Harness",
		"type":        "module",
		"main":        "lib/index.js",
		"exports": map[string]any{
			".":              "./lib/index.js",
			"./client":       "./lib/client.js",
			"./package.json": "./package.json",
		},
		"dsh": map[string]any{
			"manifestVersion": 1,
			"bundle": map[string]any{
				"patch": "./cordis.patch.yml",
			},
			"client": map[string]any{
				"inject": []string{
					"@deepseek-ai/dsh-client-locale",
					"@deepseek-ai/dsh-client-ui-slots",
					"@deepseek-ai/dsh-client-ui-conversation",
					"@deepseek-ai/dsh-client-ui-chat",
					"@deepseek-ai/dsh-client-ui-tool",
				},
				"platform": "web",
			},
		},
	}
	if err := writeJSON(filepath.Join(dir, "package.json"), pkg); err != nil {
		return "", err
	}

	patchYML := `- insert:
    - id: dsh-showcard
      name: 'dsh-showcard'
      disabled: !!js "[...ctx.loader.entries()].some((e) => e.options.name === 'dsh-showcard' && e.options.id !== 'dsh-showcard' && !e.disabled)"
`
	if err := os.WriteFile(filepath.Join(dir, "cordis.patch.yml"), []byte(patchYML), 0o644); err != nil {
		return "", err
	}

	hostJS := buildDSHHostJS(env.DataDir, env.ExePath)
	if err := os.WriteFile(filepath.Join(libDir, "index.js"), []byte(hostJS), 0o644); err != nil {
		return "", err
	}

	clientJS := buildDSHClientJS()
	if err := os.WriteFile(filepath.Join(libDir, "client.js"), []byte(clientJS), 0o644); err != nil {
		return "", err
	}

	return dir, nil
}

func buildDSHHostJS(dataDir, exePath string) string {
	dataDirJSON, _ := json.Marshal(dataDir)
	exePathJSON, _ := json.Marshal(exePath)
	return `import fs from 'node:fs';
import path from 'node:path';
import { spawn } from 'node:child_process';

const DATA_DIR = ` + string(dataDirJSON) + `;
const EXE_PATH = ` + string(exePathJSON) + `;
const JSON_HEADERS = { 'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': 'no-store' };

function isLoopbackReq(req) {
  const remote = String((req && req.socket && req.socket.remoteAddress) || '').toLowerCase();
  if (remote === '127.0.0.1' || remote === '::1' || remote === '::ffff:127.0.0.1') return true;
  const host = String((req && req.headers && req.headers.host) || '').toLowerCase();
  return host.startsWith('127.0.0.1') || host.startsWith('localhost') || host.startsWith('[::1]');
}

async function readLiveDaemon() {
  const infoPath = path.join(DATA_DIR, 'daemon.json');
  try {
    const info = JSON.parse(fs.readFileSync(infoPath, 'utf8'));
    if (info && info.port) {
      const base = 'http://127.0.0.1:' + info.port;
      const resp = await fetch(base + '/api/health', { signal: AbortSignal.timeout(800) });
      if (resp.ok) return { base, info };
    }
  } catch {}
  return null;
}

async function ensureDaemon() {
  const live = await readLiveDaemon();
  if (live) return live;
  if (EXE_PATH && fs.existsSync(EXE_PATH)) {
    try {
      const child = spawn(EXE_PATH, ['ctl', 'serve'], {
        detached: true,
        stdio: 'ignore',
        env: Object.assign({}, process.env, { SHOWCARD_DATA_DIR: DATA_DIR }),
      });
      child.unref();
    } catch {}
    for (let i = 0; i < 25; i++) {
      await new Promise((r) => setTimeout(r, 100));
      const next = await readLiveDaemon();
      if (next) return next;
    }
  }
  return null;
}

async function readBody(req) {
  const chunks = [];
  let total = 0;
  for await (const chunk of req) {
    total += chunk.length;
    if (total > 262144) throw new Error('body too large');
    chunks.push(chunk);
  }
  return Buffer.concat(chunks).toString('utf8');
}

export const name = 'dsh-showcard';

export function apply(root) {
  root.inject(['mcpManager'], (ctx) => {
    const mgr = ctx.mcpManager;
    if (!mgr || typeof mgr.register !== 'function' || !EXE_PATH) return;
    try {
      const dispose = mgr.register('showcard', {
        transport: 'stdio',
        command: EXE_PATH,
        args: ['mcp'],
        env: { SHOWCARD_HOST_ID: 'dsh' },
      });
      ctx.effect(() => () => {
        try { if (typeof dispose === 'function') dispose(); } catch {}
      });
    } catch (err) {
      if (ctx.logger && typeof ctx.logger.warn === 'function') {
        ctx.logger.warn('dsh-showcard: mcpManager.register skipped: ' + String(err && err.message || err));
      }
    }
  });

  root.inject(['webServer'], (ctx) => {
    const webServer = ctx.webServer;
    const registerRoute = webServer && (typeof webServer.register === 'function'
      ? webServer.register.bind(webServer)
      : typeof webServer.registerRoute === 'function'
        ? webServer.registerRoute.bind(webServer)
        : null);
    if (!registerRoute) return;
    const disposers = [];

    disposers.push(registerRoute({
      kind: 'exact',
      path: '/dsh-showcard/view',
      handler: async (req, res) => {
        if (!isLoopbackReq(req)) {
          res.writeHead(403, JSON_HEADERS);
          res.end(JSON.stringify({ ok: false, error: 'loopback only' }));
          return;
        }
        try {
          const u = new URL(req.url || '/', 'http://127.0.0.1');
          const cardId = (u.searchParams.get('cardId') || '').trim();
          const theme = u.searchParams.get('theme') === 'dark' ? 'dark' : 'light';
          const format = (u.searchParams.get('format') || '').trim().toLowerCase();
          if (!cardId) {
            res.writeHead(400, JSON_HEADERS);
            res.end(JSON.stringify({ ok: false, error: 'missing cardId' }));
            return;
          }
          const daemon = await ensureDaemon();
          if (!daemon) {
            res.writeHead(503, JSON_HEADERS);
            res.end(JSON.stringify({ ok: false, error: 'showcard daemon unavailable' }));
            return;
          }
          const metaResp = await fetch(daemon.base + '/api/cards/' + encodeURIComponent(cardId));
          const meta = await metaResp.json();
          if (!metaResp.ok || !meta || !meta.viewUrl) {
            res.writeHead(404, JSON_HEADERS);
            res.end(JSON.stringify({ ok: false, error: 'card not found' }));
            return;
          }
          const cardResp = await fetch(meta.viewUrl + '?embed=1&sizing=content&theme=' + theme);
          const html = await cardResp.text();
          if (format === 'json') {
            const cardObj = (meta && meta.card) || {};
            res.writeHead(200, JSON_HEADERS);
            res.end(JSON.stringify({
              ok: true,
              cardId,
              title: cardObj.title || 'Showcard',
              detached: Boolean(cardObj.detached),
              stateRevision: typeof cardObj.stateRevision === 'number' ? cardObj.stateRevision : 0,
              html,
            }));
            return;
          }
          res.writeHead(200, {
            'Content-Type': 'text/html; charset=utf-8',
            'Cache-Control': 'no-store',
          });
          res.end(html);
        } catch (err) {
          res.writeHead(500, JSON_HEADERS);
          res.end(JSON.stringify({ ok: false, error: String(err && err.message || err) }));
        }
      },
    }));

    disposers.push(registerRoute({
      kind: 'exact',
      path: '/dsh-showcard/action',
      handler: async (req, res) => {
        if (!isLoopbackReq(req)) {
          res.writeHead(403, JSON_HEADERS);
          res.end(JSON.stringify({ ok: false, error: 'loopback only' }));
          return;
        }
        if (req.method !== 'POST') {
          res.writeHead(405, JSON_HEADERS);
          res.end(JSON.stringify({ ok: false, error: 'method not allowed' }));
          return;
        }
        try {
          const payload = JSON.parse(await readBody(req) || '{}');
          const cardId = String(payload.cardId || '').trim();
          const action = String(payload.action || '').trim();
          if (!cardId || (action !== 'detach' && action !== 'fork' && action !== 'state' && action !== 'poll_ui_action' && action !== 'reply_ui_action')) {
            res.writeHead(400, JSON_HEADERS);
            res.end(JSON.stringify({ ok: false, error: 'invalid action or cardId' }));
            return;
          }
          const daemon = await ensureDaemon();
          if (!daemon) {
            res.writeHead(503, JSON_HEADERS);
            res.end(JSON.stringify({ ok: false, error: 'showcard daemon unavailable' }));
            return;
          }
          if (action === 'poll_ui_action') {
            const clientId = String(payload.clientId || 'dsh').trim();
            const waitMs = Math.max(100, Math.min(3000, Number(payload.waitMs) || 2400));
            const up = await fetch(
              daemon.base + '/api/cards/' + encodeURIComponent(cardId) + '/actions/poll?clientId=' + encodeURIComponent(clientId) + '&waitMs=' + waitMs
            );
            const body = await up.text();
            res.writeHead(up.status, JSON_HEADERS);
            res.end(body);
            return;
          }
          if (action === 'reply_ui_action') {
            const up = await fetch(daemon.base + '/api/cards/' + encodeURIComponent(cardId) + '/actions/reply', {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify(payload.replyPayload || {}),
            });
            const body = await up.text();
            res.writeHead(up.status, JSON_HEADERS);
            res.end(body);
            return;
          }
          const suffix = action === 'detach' ? '/detach' : action === 'fork' ? '/fork-to-board' : '/state';
          const reqBody = action === 'state' ? JSON.stringify(payload.statePayload || {}) : '{}';
          const up = await fetch(daemon.base + '/api/cards/' + encodeURIComponent(cardId) + suffix, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: reqBody,
          });
          const body = await up.text();
          res.writeHead(up.status, JSON_HEADERS);
          res.end(body);
        } catch (err) {
          res.writeHead(500, JSON_HEADERS);
          res.end(JSON.stringify({ ok: false, error: String(err && err.message || err) }));
        }
      },
    }));

    ctx.effect(() => () => {
      for (const d of disposers) {
        try { d(); } catch {}
      }
    });
  });
}

export default { name, apply };
`
}

func buildDSHClientJS() string {
	return `window.__ModuleLoader__.load({
  id: "dsh-showcard",
  factory: (require) => {
    const react = require("react");
    const h = react.createElement;
    const useState = react.useState;
    const useEffect = react.useEffect;
    const useRef = react.useRef;

    const FOLD_THRESHOLD = 880;
    const SHOWCARD_CARD_TOOLS = {
      mcp__showcard__show_card: true,
      mcp__showcard__update_card: true,
    };

    function isShowcardTool(name) {
      return Boolean(name && SHOWCARD_CARD_TOOLS[name]);
    }

    function contentToText(content) {
      if (!Array.isArray(content)) return "";
      return content.map((c) => (c && c.type === "text" ? c.text : "")).join("\n");
    }

    function extractBlockText(block) {
      if (!block || !("kind" in block)) return "";
      return contentToText(block.content);
    }

    function parseTitle(argsRaw) {
      try {
        const obj = JSON.parse(argsRaw || "{}");
        if (obj && typeof obj.title === "string" && obj.title.trim()) return obj.title.trim();
      } catch {}
      return "Showcard";
    }

    function parseCardIdFromTextAndArgs(text, argsRaw) {
      const s = String(text || "");
      const m1 = /\/cards\/(card-[a-zA-Z0-9_-]+)\/t\//.exec(s);
      if (m1) return m1[1];
      const m2 = /\((card-[a-zA-Z0-9_-]+)\)/.exec(s);
      if (m2) return m2[1];
      const m3 = /Updated Showcard (card-[a-zA-Z0-9_-]+)/.exec(s);
      if (m3) return m3[1];
      const m4 = /"cardId"\s*:\s*"(card-[a-zA-Z0-9_-]+)"/.exec(s);
      if (m4) return m4[1];
      try {
        const obj = JSON.parse(argsRaw || "{}");
        if (obj && typeof obj.cardId === "string" && obj.cardId.trim()) return obj.cardId.trim();
      } catch {}
      return "";
    }

    function iconSvg(kind) {
      if (kind === "detach") {
        return h("svg", { width: 15, height: 15, viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", strokeWidth: 1.8, strokeLinecap: "round", strokeLinejoin: "round", "aria-hidden": "true" },
          h("path", { d: "M21 9V6a2 2 0 0 0-2-2H4a2 2 0 0 0-2 2v10c0 1.1.9 2 2 2h4" }),
          h("rect", { width: 10, height: 7, x: 12, y: 13, rx: 2 })
        );
      }
      if (kind === "check") {
        return h("svg", { width: 15, height: 15, viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", strokeWidth: 2, strokeLinecap: "round", strokeLinejoin: "round", "aria-hidden": "true" },
          h("path", { d: "M20 6 9 17l-5-5" })
        );
      }
      if (kind === "chevron") {
        return h("svg", { width: 16, height: 16, viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", strokeWidth: 1.8, strokeLinecap: "round", strokeLinejoin: "round", "aria-hidden": "true" },
          h("path", { d: "m6 9 6 6 6-6" })
        );
      }
      return h("svg", { width: 15, height: 15, viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", strokeWidth: 1.8, strokeLinecap: "round", strokeLinejoin: "round", "aria-hidden": "true" },
        h("rect", { width: 18, height: 18, x: 3, y: 3, rx: 2 }),
        h("path", { d: "M3 9h18" }),
        h("path", { d: "M9 21V9" })
      );
    }

    function ShowcardCardFrame(props) {
      const cardId = props.cardId || "";
      const title = props.title || "Showcard";
      const settled = Boolean(props.settled);
      const isError = Boolean(props.isError);
      const resultSig = props.resultSig || "";
      const fallbackText = props.fallbackText || "";

      const iframeRef = useRef(null);
      const clientIdRef = useRef("dsh-" + Math.random().toString(36).slice(2, 10));
      const [forked, setForked] = useState(false);
      const [detached, setDetached] = useState(false);
      const [busy, setBusy] = useState(false);
      const [isDark, setIsDark] = useState(false);
      const [cardHtml, setCardHtml] = useState("");
      const [loadErr, setLoadErr] = useState("");
      const [frameHeight, setFrameHeight] = useState(280);
      const [expanded, setExpanded] = useState(false);

      useEffect(() => {
        const readDark = () => {
          try {
            const dark = document.documentElement.classList.contains("dark")
              || document.documentElement.getAttribute("data-theme") === "dark"
              || (window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches);
            setIsDark(Boolean(dark));
          } catch {}
        };
        readDark();
        if (typeof MutationObserver === "undefined") return;
        const mo = new MutationObserver(readDark);
        mo.observe(document.documentElement, { attributes: true, attributeFilter: ["class", "data-theme"] });
        return () => mo.disconnect();
      }, []);

      useEffect(() => {
        if (!settled || !cardId || isError) return;
        let cancelled = false;
        setLoadErr("");
        const theme = isDark ? "dark" : "light";
        fetch("/dsh-showcard/view?cardId=" + encodeURIComponent(cardId) + "&theme=" + theme + "&format=json", {
          credentials: "same-origin",
        })
          .then((r) => r.json().then((data) => ({ ok: r.ok, data })))
          .then(({ ok, data }) => {
            if (cancelled) return;
            if (!ok || !data || !data.ok || typeof data.html !== "string") {
              setLoadErr((data && data.error) || "无法加载卡片");
              return;
            }
            setDetached(Boolean(data.detached));
            setCardHtml(data.html);
          })
          .catch((err) => {
            if (!cancelled) setLoadErr(String((err && err.message) || err));
          });
        return () => { cancelled = true; };
      }, [settled, cardId, isError, resultSig, isDark]);

      async function runAction(action) {
        if (busy || !cardId) return false;
        setBusy(true);
        try {
          const resp = await fetch("/dsh-showcard/action", {
            method: "POST",
            credentials: "same-origin",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ action, cardId }),
          });
          if (resp.ok) {
            if (action === "detach") setDetached(true);
            if (action === "fork") {
              setForked(true);
              setTimeout(() => setForked(false), 1600);
            }
            return true;
          }
          return false;
        } finally {
          setBusy(false);
        }
      }

      useEffect(() => {
        if (!cardId) return;
        function onMsg(event) {
          if (!iframeRef.current || event.source !== iframeRef.current.contentWindow) return;
          const msg = event.data;
          if (!msg || typeof msg !== "object" || !msg.__showcardFrame) return;
          if (msg.action === "resize" && msg.payload && typeof msg.payload.height === "number") {
            const nextH = Math.max(150, Math.min(2400, Math.ceil(msg.payload.height)));
            setFrameHeight(nextH);
            return;
          }
          if (msg.action === "ui_action_result" && msg.requestId) {
            fetch("/dsh-showcard/action", {
              method: "POST",
              credentials: "same-origin",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({
                action: "reply_ui_action",
                cardId,
                replyPayload: Object.assign({ requestId: msg.requestId }, msg.response || {}),
              }),
            }).catch(() => {});
            return;
          }
          if (msg.action === "state.set") {
            fetch("/dsh-showcard/action", {
              method: "POST",
              credentials: "same-origin",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({ action: "state", cardId, statePayload: msg.payload || {} }),
            })
              .then((r) => r.json())
              .then((res) => {
                if (!iframeRef.current || !iframeRef.current.contentWindow) return;
                iframeRef.current.contentWindow.postMessage({
                  __showcardHost: true,
                  reqId: msg.reqId,
                  response: res && res.ok
                    ? { ok: true, result: { state: res.state, revision: res.stateRevision } }
                    : { ok: false, error: (res && res.error) || "state failed", result: {} },
                }, "*");
              })
              .catch((err) => {
                if (!iframeRef.current || !iframeRef.current.contentWindow) return;
                iframeRef.current.contentWindow.postMessage({
                  __showcardHost: true,
                  reqId: msg.reqId,
                  response: { ok: false, error: String((err && err.message) || err), result: {} },
                }, "*");
              });
            return;
          }
          if (msg.action === "detach") {
            runAction("detach").then((ok) => {
              if (!iframeRef.current || !iframeRef.current.contentWindow) return;
              iframeRef.current.contentWindow.postMessage({
                __showcardHost: true,
                reqId: msg.reqId,
                response: { ok: Boolean(ok), result: { detached: Boolean(ok) } },
              }, "*");
            });
          }
        }
        window.addEventListener("message", onMsg);
        return () => window.removeEventListener("message", onMsg);
      }, [cardId]);

      useEffect(() => {
        if (!cardId || !cardHtml || isError) return;
        let stopped = false;
        const cid = clientIdRef.current;
        async function pollLoop() {
          while (!stopped) {
            if (document.visibilityState === "hidden" || !iframeRef.current || !iframeRef.current.contentWindow) {
              await new Promise((r) => setTimeout(r, 400));
              continue;
            }
            try {
              const resp = await fetch("/dsh-showcard/action", {
                method: "POST",
                credentials: "same-origin",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ action: "poll_ui_action", cardId, clientId: cid, waitMs: 2400 }),
              });
              if (stopped) break;
              if (resp.ok) {
                const data = await resp.json();
                if (data && data.pending && data.request && iframeRef.current && iframeRef.current.contentWindow) {
                  iframeRef.current.contentWindow.postMessage({
                    __showcardHost: true,
                    type: "ui_action",
                    requestId: data.request.requestId,
                    payload: data.request,
                  }, "*");
                  continue;
                }
              } else {
                await new Promise((r) => setTimeout(r, 2000));
              }
            } catch {
              await new Promise((r) => setTimeout(r, 2000));
            }
            await new Promise((r) => setTimeout(r, 40));
          }
        }
        void pollLoop();
        return () => { stopped = true; };
      }, [cardId, cardHtml, isError]);

      if (!settled) {
        return h("div", {
          style: {
            display: "inline-flex", alignItems: "center", gap: "8px",
            margin: "6px 0", padding: "8px 12px", borderRadius: "10px",
            border: "1px solid rgba(122,96,88,0.18)",
            background: isDark ? "#41484E" : "#FCFAF5",
            color: isDark ? "#C5CACE" : "#6B6F73",
            fontSize: "13px",
          }
        }, "正在铸造卡片 · " + title);
      }

      if (!cardId || isError) {
        return h("div", {
          style: {
            margin: "6px 0", padding: "8px 12px", borderRadius: "10px",
            border: "1px solid rgba(122,96,88,0.18)",
            background: isDark ? "#41484E" : "#FCFAF5",
            color: isDark ? "#EBEEF0" : "#3B3D3F",
            fontSize: "13px",
          }
        }, title + " · " + (fallbackText || "Showcard"));
      }

      const btnStyle = {
        appearance: "none", display: "flex", alignItems: "center", justifyContent: "center",
        width: "28px", height: "28px", padding: 0, border: "3px solid transparent",
        borderRadius: "8px", background: "transparent", cursor: "pointer",
        color: isDark ? "#C5CACE" : "#6B6F73",
      };

      const hasOverflow = frameHeight > FOLD_THRESHOLD;
      const visibleHeight = hasOverflow && !expanded ? FOLD_THRESHOLD : frameHeight;

      return h("div", {
        "data-showcard-id": cardId,
        style: {
          position: "relative", margin: "8px 0", borderRadius: "12px", overflow: "hidden",
          border: isDark ? "1px solid rgba(225,234,240,0.18)" : "1px solid rgba(122,96,88,0.18)",
          background: isDark ? "#41484E" : "#FCFAF5",
          boxShadow: isDark ? "0 4px 16px rgba(0,0,0,0.28)" : "0 2px 10px rgba(59,61,63,0.08)",
        }
      },
        h("div", {
          "data-showcard-toolbar": "true",
          style: {
            position: "absolute", top: "8px", right: "8px", zIndex: 10,
            display: "inline-flex", alignItems: "center", gap: 0,
            borderRadius: "10px",
            border: isDark ? "1px solid rgba(225,234,240,0.18)" : "1px solid rgba(122,96,88,0.16)",
            background: isDark ? "rgba(65,72,78,0.88)" : "rgba(252,250,245,0.90)",
            backdropFilter: "blur(8px)", WebkitBackdropFilter: "blur(8px)",
          }
        },
          h("button", {
            type: "button",
            title: detached ? "聚焦独立窗口" : "弹出为独立窗口",
            "aria-label": detached ? "聚焦独立窗口" : "弹出为独立窗口",
            style: Object.assign({}, btnStyle, detached ? { color: isDark ? "#93BCD8" : "#537D96" } : {}),
            disabled: busy,
            onClick: () => { void runAction("detach"); }
          }, iconSvg("detach")),
          h("button", {
            type: "button",
            title: forked ? "已收到黑板" : "收到黑板",
            "aria-label": forked ? "已收到黑板" : "收到黑板",
            style: Object.assign({}, btnStyle, forked ? { color: isDark ? "#93BCD8" : "#537D96" } : {}),
            disabled: busy,
            onClick: () => { void runAction("fork"); }
          }, iconSvg(forked ? "check" : "fork"))
        ),
        loadErr
          ? h("div", {
              style: {
                padding: "16px 20px", fontSize: "13px",
                color: isDark ? "#C5CACE" : "#6B6F73",
              }
            }, title + " · " + loadErr)
          : cardHtml
            ? h("iframe", {
                ref: iframeRef,
                srcDoc: cardHtml,
                title: title,
                scrolling: "no",
                sandbox: "allow-scripts allow-forms",
                style: {
                  width: "100%", height: visibleHeight + "px", border: 0, display: "block",
                  overflow: "hidden",
                  background: isDark ? "#41484E" : "#FCFAF5",
                  transition: "height 160ms ease",
                }
              })
            : h("div", {
                style: {
                  padding: "20px 24px", fontSize: "13px",
                  color: isDark ? "#C5CACE" : "#6B6F73",
                }
              }, "正在加载卡片…"),
        hasOverflow && !expanded
          ? h("div", {
              "aria-hidden": "true",
              style: {
                position: "absolute", left: 0, right: 0, bottom: 0, height: "72px",
                pointerEvents: "none", zIndex: 8,
                background: isDark
                  ? "linear-gradient(to bottom, rgba(65,72,78,0), #41484E 78%)"
                  : "linear-gradient(to bottom, rgba(252,250,245,0), #FCFAF5 78%)",
              }
            })
          : null,
        hasOverflow
          ? h("button", {
              type: "button",
              title: expanded ? "收起卡片" : "展开卡片",
              "aria-label": expanded ? "收起卡片" : "展开卡片",
              onClick: () => setExpanded((v) => !v),
              style: {
                position: "absolute", left: "50%", bottom: "8px", transform: "translateX(-50%)",
                zIndex: 12, width: "30px", height: "30px", borderRadius: "999px",
                border: isDark ? "1px solid rgba(225,234,240,0.22)" : "1px solid rgba(122,96,88,0.20)",
                background: isDark ? "#41484E" : "#FCFAF5",
                color: isDark ? "#C5CACE" : "#6B6F73",
                boxShadow: "0 2px 6px rgba(59,61,63,0.10)",
                cursor: "pointer", display: "inline-flex", alignItems: "center", justifyContent: "center",
                padding: 0,
              }
            }, h("span", {
              style: {
                display: "inline-flex",
                transform: expanded ? "rotate(180deg)" : "none",
                transition: "transform 180ms cubic-bezier(0.16, 1, 0.3, 1)",
              }
            }, iconSvg("chevron")))
          : null
      );
    }

    function ShowcardChatNodeView(props) {
      const data = props && props.node && props.node.data;
      if (!data) return null;
      return h(ShowcardCardFrame, {
        cardId: data.cardId || "",
        title: data.title || "Showcard",
        settled: data.phase === "result",
        isError: Boolean(data.isError),
        resultSig: data.resultSig || "",
        fallbackText: data.resultText || "",
      });
    }

    function ShowcardProcessReceiptRow(props) {
      const block = props && props.block;
      const toolName = (props && props.toolName) || "";
      const settled = Boolean(block && "kind" in block);
      const argsRaw = (settled ? block.call && block.call.argsRaw : block && block.argsRaw) || "";
      let label = parseTitle(argsRaw);
      if (toolName === "mcp__showcard__card_action") {
        try {
          const obj = JSON.parse(argsRaw || "{}");
          label = (obj && obj.action) ? ("卡片操作 · " + obj.action) : "卡片操作";
        } catch {
          label = "卡片操作";
        }
      }
      const statusText = !settled
        ? (toolName === "mcp__showcard__card_action" ? "正在执行 " + label : "正在铸造卡片 · " + label)
        : (block.isError ? "操作失败 · " + label : (toolName === "mcp__showcard__card_action" ? "已完成 " + label : "已展示卡片 · " + label));
      return h("div", {
        style: {
          display: "inline-flex", alignItems: "center", gap: "6px",
          padding: "2px 0", fontSize: "12.5px", opacity: 0.78,
        }
      }, "✦ " + statusText);
    }

    function ShowcardFallbackToolRow(props) {
      const block = props && props.block;
      const settled = Boolean(block && "kind" in block);
      const argsRaw = (settled ? block.call && block.call.argsRaw : block && block.argsRaw) || "";
      const text = settled ? extractBlockText(block) : "";
      const cardId = settled ? parseCardIdFromTextAndArgs(text, argsRaw) : "";
      return h(ShowcardCardFrame, {
        cardId,
        title: parseTitle(argsRaw),
        settled,
        isError: Boolean(settled && block.isError),
        resultSig: cardId + ":" + text.length,
        fallbackText: text,
      });
    }

    function matchShowcardEvent(event) {
      if (!event || !event.data) return null;
      if (event.type === "tool/call") {
        if (!isShowcardTool(event.data.name)) return null;
        return { id: String(event.data.callId), role: "start" };
      }
      if (event.type === "tool/result") {
        if (event.surfaceOp && event.surfaceOp !== "append") return null;
        const msg = event.data.message;
        const cid = msg && msg.source && msg.source.callId;
        if (!cid) return null;
        const text = contentToText(msg.content);
        const looksLikeShowcard = /\/cards\/card-[a-zA-Z0-9_-]+\/t\/|Updated Showcard card-[a-zA-Z0-9_-]+/.test(text);
        return { id: String(cid), role: looksLikeShowcard ? "start" : "update" };
      }
      if (event.type === "tool/ptc-dispatch-start" || event.type === "tool/ptc-dispatch") {
        if (!isShowcardTool(event.data.name)) return null;
        return {
          id: "ptc:" + String(event.data.subCallId),
          role: event.type === "tool/ptc-dispatch-start" ? "start" : "update",
        };
      }
      return null;
    }

    function makeShowcardNodeDefinition() {
      return {
        kind: "showcard-card",
        target: "chat",
        match: {
          "tool/call": matchShowcardEvent,
          "tool/result": matchShowcardEvent,
          "tool/ptc-dispatch-start": matchShowcardEvent,
          "tool/ptc-dispatch": matchShowcardEvent,
        },
        start: (_context, match) => {
          const ev = match.event;
          if (ev.type === "tool/call") {
            const argsRaw = String(ev.data.arguments || "");
            return {
              callId: String(ev.data.callId),
              toolName: String(ev.data.name || ""),
              argsRaw,
              title: parseTitle(argsRaw),
              cardId: parseCardIdFromTextAndArgs("", argsRaw),
              phase: "running",
              seq: ev.seq,
              resultSeq: 0,
              isError: false,
              resultText: "",
              resultSig: "",
            };
          }
          if (ev.type === "tool/result") {
            const msg = ev.data.message || {};
            const text = contentToText(msg.content);
            const cardId = parseCardIdFromTextAndArgs(text, "");
            return {
              callId: String((msg.source && msg.source.callId) || ""),
              toolName: "mcp__showcard__show_card",
              argsRaw: "",
              title: "Showcard",
              cardId,
              phase: "result",
              seq: ev.seq,
              resultSeq: ev.seq,
              isError: Boolean(msg.isError),
              resultText: text,
              resultSig: cardId + ":" + text.length,
            };
          }
          const argsRaw = typeof ev.data.arguments === "string" ? ev.data.arguments : JSON.stringify(ev.data.arguments || {});
          const text = ev.type === "tool/ptc-dispatch" ? contentToText(ev.data.content) : "";
          const cardId = parseCardIdFromTextAndArgs(text, argsRaw);
          return {
            callId: String(ev.data.subCallId || ""),
            toolName: String(ev.data.name || ""),
            argsRaw,
            title: parseTitle(argsRaw),
            cardId,
            phase: ev.type === "tool/ptc-dispatch" ? "result" : "running",
            seq: ev.seq,
            resultSeq: ev.type === "tool/ptc-dispatch" ? ev.seq : 0,
            isError: Boolean(ev.data.isError),
            resultText: text,
            resultSig: cardId + ":" + text.length,
          };
        },
        update: (context, match) => {
          const prev = context.state;
          const ev = match.event;
          if (ev.type === "tool/call") {
            const argsRaw = String(ev.data.arguments || prev.argsRaw || "");
            return Object.assign({}, prev, {
              toolName: String(ev.data.name || prev.toolName || ""),
              argsRaw,
              title: parseTitle(argsRaw),
              seq: prev.seq || ev.seq,
            });
          }
          if (ev.type === "tool/result") {
            const msg = ev.data.message || {};
            const text = contentToText(msg.content);
            const cardId = parseCardIdFromTextAndArgs(text, prev.argsRaw) || prev.cardId;
            return Object.assign({}, prev, {
              phase: "result",
              resultSeq: ev.seq,
              cardId,
              isError: Boolean(msg.isError),
              resultText: text,
              resultSig: cardId + ":" + text.length,
            });
          }
          if (ev.type === "tool/ptc-dispatch") {
            const text = contentToText(ev.data.content);
            const cardId = parseCardIdFromTextAndArgs(text, prev.argsRaw) || prev.cardId;
            return Object.assign({}, prev, {
              phase: "result",
              resultSeq: ev.seq,
              cardId,
              isError: Boolean(ev.data.isError),
              resultText: text,
              resultSig: cardId + ":" + text.length,
            });
          }
          return prev;
        },
        publication: () => "immediate",
        buildViewNode: (context) => {
          const st = context.state;
          if (!st || (!isShowcardTool(st.toolName) && !st.cardId)) return null;
          const location = (context.start && context.start.location)
            || (context.matches && context.matches[0] && context.matches[0].location)
            || { kind: "unresolved" };
          const baseSeq = st.resultSeq || st.seq || (context.start && context.start.event && context.start.event.seq) || 0;
          return {
            key: context.key,
            kind: "showcard-card",
            id: context.id,
            target: "chat",
            anchorSeq: baseSeq + 0.02,
            location,
            visibility: "visible",
            groupTree: "turn",
            data: st,
          };
        },
      };
    }

    const inject = ["slots", "uiConversation"];
    function apply(ctx) {
      const hasOuterNode = Boolean(ctx.uiConversation && ctx.uiConversation.events && typeof ctx.uiConversation.events.register === "function");
      if (hasOuterNode) {
        const disposeDef = ctx.uiConversation.events.register(makeShowcardNodeDefinition());
        if (typeof ctx.effect === "function") {
          ctx.effect(() => () => { try { disposeDef && disposeDef(); } catch {} });
        }
        ctx.slots.inject("conversation.chat.node", () => {
          const d = ctx.slots.register({ name: "conversation.chat.node", key: "showcard-card" }, ShowcardChatNodeView);
          return () => { try { d && d(); } catch {} };
        });
      }
      ctx.slots.inject("tool.call.toolview", () => {
        const Row = hasOuterNode ? ShowcardProcessReceiptRow : ShowcardFallbackToolRow;
        const d1 = ctx.slots.register({ name: "tool.call.toolview", key: "mcp__showcard__show_card" }, Row);
        const d2 = ctx.slots.register({ name: "tool.call.toolview", key: "mcp__showcard__update_card" }, Row);
        const d3 = ctx.slots.register({ name: "tool.call.toolview", key: "mcp__showcard__card_action" }, ShowcardProcessReceiptRow);
        return () => {
          try { d1 && d1(); } catch {}
          try { d2 && d2(); } catch {}
          try { d3 && d3(); } catch {}
        };
      });
    }

    return { inject, apply };
  }
});
`
}

func mountDSHIntoProfiles(env Env, pluginDir string) error {
	profilesRoot := filepath.Join(env.HomeDir, ".dsh", "profiles")
	for _, profile := range []string{"desktop", "web"} {
		profDir := filepath.Join(profilesRoot, profile)
		pkgPath := filepath.Join(profDir, "package.json")
		if !fileExists(pkgPath) {
			continue
		}
		nmDir := filepath.Join(profDir, "node_modules")
		if err := os.MkdirAll(nmDir, 0o755); err != nil {
			return err
		}
		linkPath := filepath.Join(nmDir, dshPluginName)
		_ = os.RemoveAll(linkPath)
		if err := os.Symlink(pluginDir, linkPath); err != nil {
			return fmt.Errorf("symlink %s: %w", linkPath, err)
		}
		if err := upsertDSHProfileBundle(pkgPath, dshPluginName, true); err != nil {
			return err
		}
	}

	// Also wire headless profile cordis.patch.yml so `dsh run --profile headless` sees showcard MCP out of the box.
	headlessPatch := filepath.Join(profilesRoot, "headless", "cordis.patch.yml")
	if fileExists(headlessPatch) {
		if err := upsertDSHHeadlessPatch(headlessPatch, env.ExePath, true); err != nil {
			return err
		}
	}

	// Install cross-agent trigger skill under ~/.agents/skills/showcard/SKILL.md.
	skillDir := filepath.Join(env.HomeDir, ".agents", "skills", "showcard")
	if err := os.MkdirAll(skillDir, 0o755); err == nil {
		_ = os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(triggerSkillMD), 0o644)
	}
	return nil
}

func unmountDSHFromProfiles(env Env) error {
	profilesRoot := filepath.Join(env.HomeDir, ".dsh", "profiles")
	for _, profile := range []string{"desktop", "web"} {
		profDir := filepath.Join(profilesRoot, profile)
		pkgPath := filepath.Join(profDir, "package.json")
		_ = os.Remove(filepath.Join(profDir, "node_modules", dshPluginName))
		if fileExists(pkgPath) {
			_ = upsertDSHProfileBundle(pkgPath, dshPluginName, false)
		}
	}
	headlessPatch := filepath.Join(profilesRoot, "headless", "cordis.patch.yml")
	if fileExists(headlessPatch) {
		_ = upsertDSHHeadlessPatch(headlessPatch, env.ExePath, false)
	}
	_ = os.RemoveAll(dshPluginDir(env.DataDir))
	return nil
}

func upsertDSHProfileBundle(pkgPath, bundleName string, add bool) error {
	raw, err := os.ReadFile(pkgPath)
	if err != nil {
		return err
	}
	bakPath := pkgPath + ".showcard.bak"
	if !fileExists(bakPath) {
		_ = os.WriteFile(bakPath, raw, 0o600)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	dshObj, _ := doc["dsh"].(map[string]any)
	if dshObj == nil {
		if !add {
			return nil
		}
		dshObj = map[string]any{}
		doc["dsh"] = dshObj
	}
	profObj, _ := dshObj["profile"].(map[string]any)
	if profObj == nil {
		if !add {
			return nil
		}
		profObj = map[string]any{}
		dshObj["profile"] = profObj
	}
	rawBundles, _ := profObj["bundles"].([]any)
	next := make([]string, 0, len(rawBundles)+1)
	found := false
	for _, b := range rawBundles {
		s, ok := b.(string)
		if !ok {
			continue
		}
		if s == bundleName {
			found = true
			if !add {
				continue
			}
		}
		next = append(next, s)
	}
	if add && !found {
		next = append(next, bundleName)
	}
	profObj["bundles"] = next

	depsObj, _ := doc["dependencies"].(map[string]any)
	if add {
		if depsObj == nil {
			depsObj = map[string]any{}
			doc["dependencies"] = depsObj
		}
		depsObj[bundleName] = "0.1.0"
	} else if depsObj != nil {
		if v, ok := depsObj[bundleName].(string); ok && v == "0.1.0" {
			delete(depsObj, bundleName)
		}
	}

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(pkgPath, append(out, '\n'), 0o600)
}

func upsertDSHHeadlessPatch(patchPath, exePath string, add bool) error {
	raw, err := os.ReadFile(patchPath)
	if err != nil {
		return err
	}
	bakPath := patchPath + ".showcard.bak"
	if !fileExists(bakPath) {
		_ = os.WriteFile(bakPath, raw, 0o600)
	}
	src := string(raw)
	if !add {
		cleaned := strings.TrimSpace(removeMarkedBlock(src, dshPatchStartTag, dshPatchEndTag))
		if cleaned == "" || strings.HasSuffix(cleaned, "# overrides, disables, and insert lists; `!!js` expressions allowed).") {
			cleaned = strings.TrimRight(cleaned, "\n") + "\n[]\n"
		} else {
			cleaned += "\n"
		}
		return os.WriteFile(patchPath, []byte(cleaned), 0o644)
	}

	// Replace empty YAML array "[]" before appending our YAML list entry.
	lines := strings.Split(removeMarkedBlock(src, dshPatchStartTag, dshPatchEndTag), "\n")
	kept := make([]string, 0, len(lines))
	for _, l := range lines {
		if strings.TrimSpace(l) == "[]" {
			continue
		}
		kept = append(kept, l)
	}
	base := strings.TrimRight(strings.Join(kept, "\n"), "\n")
	indented := "- insert:\n"
	for _, line := range strings.Split(dshSnippet(exePath), "\n") {
		indented += "    " + line + "\n"
	}
	block := fmt.Sprintf("%s\n%s%s\n", dshPatchStartTag, indented, dshPatchEndTag)
	if base != "" {
		base += "\n"
	}
	return os.WriteFile(patchPath, []byte(base+block), 0o644)
}
