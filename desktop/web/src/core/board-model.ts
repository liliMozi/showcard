// Pure Showcard 2.0 + Chalkboard layout data model (zero DOM dependencies).
// Decoupled from HTTP details so alternate host transports can plug in cleanly.

export interface CardSummary {
  cardId: string;
  title: string;
  recipeId?: string;
  sourceClient: string;
  pinned: boolean;
  detached: boolean;
  stateRevision: number;
  preferredWidthPx: number;
  createdAt: string;
  updatedAt: string;
  viewUrl: string;
  embedUrl: string;
}

export interface BoardFolder {
  id: string;
  name: string;
  collapsed: boolean;
  cardIds: string[];
}

export interface BoardDocument {
  version: number;
  order: string[];
  folders: BoardFolder[];
}

export interface AppSettings {
  theme: "auto" | "warm-paper" | "midnight";
  alwaysOnTop: boolean;
  restorePinnedOnLaunch: boolean;
  autoOpenOnDetach: boolean;
}

export interface BoardSnapshot {
  cards: CardSummary[];
  board: BoardDocument;
  settings: AppSettings;
  systemDark: boolean;
}

export type BoardEntry =
  | { kind: "folder"; folder: BoardFolder; cards: CardSummary[] }
  | { kind: "card"; card: CardSummary };

export function indexCards(cards: readonly CardSummary[]): Map<string, CardSummary> {
  const map = new Map<string, CardSummary>();
  for (const c of cards) {
    map.set(c.cardId, c);
  }
  return map;
}

export function computeBoardEntries(doc: BoardDocument, cards: readonly CardSummary[]): BoardEntry[] {
  const byId = indexCards(cards);
  const seen = new Set<string>();
  const out: BoardEntry[] = [];

  for (const folder of doc.folders) {
    const own: CardSummary[] = [];
    for (const id of folder.cardIds) {
      const c = byId.get(id);
      if (c && !seen.has(id)) {
        seen.add(id);
        own.push(c);
      }
    }
    out.push({ kind: "folder", folder, cards: own });
  }

  for (const id of doc.order) {
    const c = byId.get(id);
    if (c && !seen.has(id)) {
      seen.add(id);
      out.push({ kind: "card", card: c });
    }
  }

  for (const c of cards) {
    if (!seen.has(c.cardId)) {
      seen.add(c.cardId);
      out.push({ kind: "card", card: c });
    }
  }

  return out;
}

export function findCardLocation(
  doc: BoardDocument,
  cardId: string,
): { folderId: string; index: number } | null {
  for (const f of doc.folders) {
    const idx = f.cardIds.indexOf(cardId);
    if (idx >= 0) return { folderId: f.id, index: idx };
  }
  const rootIdx = doc.order.indexOf(cardId);
  if (rootIdx >= 0) return { folderId: "", index: rootIdx };
  return null;
}

export function resolveEffectiveTheme(
  choice: AppSettings["theme"] | string,
  systemDark: boolean,
): "warm-paper" | "midnight" {
  if (choice === "midnight") return "midnight";
  if (choice === "warm-paper") return "warm-paper";
  return systemDark ? "midnight" : "warm-paper";
}
