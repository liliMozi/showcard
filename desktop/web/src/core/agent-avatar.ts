// Canonical source-agent cameo silhouette avatar resolver for Showcard titlebars.

export type CanonicalAgentId = "hana" | "antigravity" | "codex" | "claude" | "dsh";

export interface SourceAgentMeta {
  id: CanonicalAgentId;
  label: string;
  avatarUrl: string;
}

export function normalizeSourceAgentId(raw?: string | null): CanonicalAgentId | null {
  const s = (raw ?? "").trim().toLowerCase();
  if (!s || s === "mcp") return null;
  if (s.includes("hana") || s.includes("小花")) return "hana";
  if (s.includes("antigravity") || s.includes("exa-")) return "antigravity";
  if (s.includes("codex") || s.includes("chatgpt") || s.includes("openai")) return "codex";
  if (s.includes("claude")) return "claude";
  if (s.includes("dsh") || s.includes("deepseek")) return "dsh";
  return null;
}

export function resolveSourceAgentMeta(
  raw?: string | null,
  isDark = document.documentElement.getAttribute("data-theme") === "midnight",
): SourceAgentMeta | null {
  const id = normalizeSourceAgentId(raw);
  if (!id) return null;
  switch (id) {
    case "hana":
      return { id, label: "小花", avatarUrl: "/ui/assets/agent_avatars/hana.png" };
    case "antigravity":
      return { id, label: "Antigravity", avatarUrl: "/ui/assets/agent_avatars/antigravity.png" };
    case "codex":
      return {
        id,
        label: "Codex",
        avatarUrl: isDark ? "/ui/assets/agent_avatars/codex-dark.png" : "/ui/assets/agent_avatars/codex-light.png",
      };
    case "claude":
      return { id, label: "Claude Code", avatarUrl: "/ui/assets/agent_avatars/claude.png" };
    case "dsh":
      return { id, label: "DeepSeek Harness", avatarUrl: "/ui/assets/agent_avatars/dsh.png" };
  }
}

export function createAgentAvatarImg(
  raw?: string | null,
  sizePx = 18,
  isDark?: boolean,
): HTMLImageElement | null {
  const meta = resolveSourceAgentMeta(raw, isDark);
  if (!meta) return null;
  const img = document.createElement("img");
  img.className = "agent-provenance-avatar";
  img.src = meta.avatarUrl;
  img.alt = meta.label;
  img.title = `来自 ${meta.label}`;
  img.width = sizePx;
  img.height = sizePx;
  img.style.width = `${sizePx}px`;
  img.style.height = `${sizePx}px`;
  img.draggable = false;
  return img;
}
