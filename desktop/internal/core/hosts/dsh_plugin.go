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
					"@deepseek-ai/dsh-client-ui-tool",
				},
				"platform": "web",
			},
		},
	}
	if err := writeJSON(filepath.Join(dir, "package.json"), pkg); err != nil {
		return "", err
	}

	patchYML := fmt.Sprintf(`- insert:
    - id: mcp-showcard
      name: '@deepseek-ai/dsh-mcp-client'
      config:
        serverName: showcard
        transport: stdio
        command: %q
        args:
          - "mcp"
      disabled: !!js "[...ctx.loader.entries()].some((e) => e.options.id === 'mcp-showcard' && !e.disabled)"
    - id: dsh-showcard
      name: 'dsh-showcard'
      disabled: !!js "[...ctx.loader.entries()].some((e) => e.options.name === 'dsh-showcard' && e.options.id !== 'dsh-showcard' && !e.disabled)"
`, env.ExePath)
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
  root.inject(['webServer'], (ctx) => {
    const webServer = ctx.webServer;
    if (!webServer || typeof webServer.registerRoute !== 'function') return;
    const disposers = [];

    disposers.push(webServer.registerRoute({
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
          const cardResp = await fetch(meta.viewUrl + '?embed=1&theme=' + theme);
          const html = await cardResp.text();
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

    disposers.push(webServer.registerRoute({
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
          if (!cardId || (action !== 'detach' && action !== 'fork')) {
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
          const suffix = action === 'detach' ? '/detach' : '/fork-to-board';
          const up = await fetch(daemon.base + '/api/cards/' + encodeURIComponent(cardId) + suffix, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: '{}',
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

    function extractText(block) {
      if (!block || !("kind" in block) || !Array.isArray(block.content)) return "";
      return block.content.map((c) => (c && c.type === "text" ? c.text : "")).join("\n");
    }

    function parseTitle(argsRaw) {
      try {
        const obj = JSON.parse(argsRaw || "{}");
        if (obj && typeof obj.title === "string" && obj.title.trim()) return obj.title.trim();
      } catch {}
      return "Showcard";
    }

    function parseCardId(block) {
      const text = extractText(block);
      const m1 = /\/cards\/(card-[a-zA-Z0-9_-]+)\/t\//.exec(text);
      if (m1) return m1[1];
      const m2 = /\((card-[a-zA-Z0-9_-]+)\)/.exec(text);
      if (m2) return m2[1];
      const m3 = /Updated Showcard (card-[a-zA-Z0-9_-]+)/.exec(text);
      if (m3) return m3[1];
      try {
        const argsRaw = ("kind" in block ? block.call && block.call.argsRaw : block.argsRaw) || "";
        const obj = JSON.parse(argsRaw);
        if (obj && typeof obj.cardId === "string") return obj.cardId;
      } catch {}
      return "";
    }

    function iconSvg(kind) {
      if (kind === "detach") {
        return h("svg", { width: 15, height: 15, viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", strokeWidth: 1.8, strokeLinecap: "round", strokeLinejoin: "round" },
          h("path", { d: "M21 9V6a2 2 0 0 0-2-2H4a2 2 0 0 0-2 2v10c0 1.1.9 2 2 2h4" }),
          h("rect", { width: 10, height: 7, x: 12, y: 13, rx: 2 })
        );
      }
      if (kind === "check") {
        return h("svg", { width: 15, height: 15, viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", strokeWidth: 2, strokeLinecap: "round", strokeLinejoin: "round" },
          h("path", { d: "M20 6 9 17l-5-5" })
        );
      }
      return h("svg", { width: 15, height: 15, viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", strokeWidth: 1.8, strokeLinecap: "round", strokeLinejoin: "round" },
        h("rect", { width: 18, height: 18, x: 3, y: 3, rx: 2 }),
        h("path", { d: "M3 9h18" }),
        h("path", { d: "M9 21V9" })
      );
    }

    function ShowcardToolRow(props) {
      const block = props && props.block;
      const settled = Boolean(block && "kind" in block);
      const argsRaw = (settled ? block.call && block.call.argsRaw : block && block.argsRaw) || "";
      const title = parseTitle(argsRaw);
      const cardId = settled ? parseCardId(block) : "";
      const [forked, setForked] = useState(false);
      const [busy, setBusy] = useState(false);
      const [isDark, setIsDark] = useState(false);

      useEffect(() => {
        try {
          const dark = document.documentElement.classList.contains("dark")
            || document.documentElement.getAttribute("data-theme") === "dark"
            || (window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches);
          setIsDark(Boolean(dark));
        } catch {}
      }, []);

      if (!settled) {
        return h("div", {
          style: {
            display: "inline-flex", alignItems: "center", gap: "8px",
            padding: "8px 12px", borderRadius: "10px",
            border: "1px solid rgba(122,96,88,0.18)",
            background: isDark ? "#41484E" : "#FCFAF5",
            color: isDark ? "#C5CACE" : "#6B6F73",
            fontSize: "13px",
          }
        }, "正在铸造卡片 · " + title);
      }

      if (!cardId || block.isError) {
        return h("div", {
          style: {
            padding: "8px 12px", borderRadius: "10px",
            border: "1px solid rgba(122,96,88,0.18)",
            background: isDark ? "#41484E" : "#FCFAF5",
            color: isDark ? "#EBEEF0" : "#3B3D3F",
            fontSize: "13px",
          }
        }, title + " · " + (extractText(block) || "Showcard"));
      }

      async function runAction(action) {
        if (busy) return;
        setBusy(true);
        try {
          const resp = await fetch("/dsh-showcard/action", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ action, cardId }),
          });
          if (resp.ok && action === "fork") {
            setForked(true);
            setTimeout(() => setForked(false), 1600);
          }
        } finally {
          setBusy(false);
        }
      }

      const btnStyle = {
        appearance: "none", display: "flex", alignItems: "center", justifyContent: "center",
        width: "28px", height: "28px", padding: 0, border: "3px solid transparent",
        borderRadius: "8px", background: "transparent", cursor: "pointer",
        color: isDark ? "#C5CACE" : "#6B6F73",
      };

      return h("div", {
        style: {
          position: "relative", margin: "6px 0", borderRadius: "12px", overflow: "hidden",
          border: isDark ? "1px solid rgba(225,234,240,0.18)" : "1px solid rgba(122,96,88,0.18)",
          background: isDark ? "#41484E" : "#FCFAF5",
          boxShadow: isDark ? "0 4px 16px rgba(0,0,0,0.28)" : "0 2px 10px rgba(59,61,63,0.08)",
        }
      },
        h("div", {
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
            type: "button", title: "弹出为独立窗口", "aria-label": "弹出为独立窗口",
            style: btnStyle, disabled: busy,
            onClick: () => { void runAction("detach"); }
          }, iconSvg("detach")),
          h("button", {
            type: "button", title: forked ? "已收到黑板" : "收到黑板", "aria-label": "收到黑板",
            style: Object.assign({}, btnStyle, forked ? { color: isDark ? "#93BCD8" : "#537D96" } : {}),
            disabled: busy,
            onClick: () => { void runAction("fork"); }
          }, iconSvg(forked ? "check" : "fork"))
        ),
        h("iframe", {
          src: "/dsh-showcard/view?cardId=" + encodeURIComponent(cardId) + "&theme=" + (isDark ? "dark" : "light"),
          title: title,
          sandbox: "allow-scripts allow-forms",
          style: {
            width: "100%", height: "340px", border: 0, display: "block",
            background: isDark ? "#41484E" : "#FCFAF5",
          }
        })
      );
    }

    const inject = ["slots"];
    function apply(ctx) {
      ctx.slots.inject("tool.call.toolview", () => {
        const d1 = ctx.slots.register({ name: "tool.call.toolview", key: "mcp__showcard__show_card" }, ShowcardToolRow);
        const d2 = ctx.slots.register({ name: "tool.call.toolview", key: "mcp__showcard__update_card" }, ShowcardToolRow);
        return () => {
          try { d1 && d1(); } catch {}
          try { d2 && d2(); } catch {}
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
