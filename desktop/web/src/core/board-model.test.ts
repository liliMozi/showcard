import { describe, expect, test } from "bun:test";
import {
  computeBoardEntries,
  findCardLocation,
  resolveEffectiveTheme,
  type BoardDocument,
  type CardSummary,
} from "./board-model";

function makeCard(id: string, title = id): CardSummary {
  return {
    cardId: id,
    title,
    sourceClient: "codex",
    pinned: false,
    detached: false,
    stateRevision: 1,
    preferredWidthPx: 640,
    createdAt: "2026-12-10T00:00:00Z",
    updatedAt: "2026-12-10T00:00:00Z",
    viewUrl: `http://127.0.0.1:9999/cards/${id}/t/tok/index.html`,
    embedUrl: `http://127.0.0.1:9999/cards/${id}/t/tok/index.html?embed=1`,
  };
}

describe("board-model", () => {
  test("computes folders then root cards and deduplicates cleanly", () => {
    const cards = [makeCard("c1"), makeCard("c2"), makeCard("c3"), makeCard("c4")];
    const doc: BoardDocument = {
      version: 1,
      folders: [{ id: "f1", name: "精选", collapsed: true, cardIds: ["c1", "c2", "missing"] }],
      order: ["c3", "c1"],
    };
    const entries = computeBoardEntries(doc, cards);
    expect(entries.length).toBe(3);
    expect(entries[0].kind).toBe("folder");
    if (entries[0].kind === "folder") {
      expect(entries[0].cards.map((c) => c.cardId)).toEqual(["c1", "c2"]);
    }
    expect(entries[1].kind === "card" && entries[1].card.cardId).toBe("c3");
    expect(entries[2].kind === "card" && entries[2].card.cardId).toBe("c4");
  });

  test("finds card locations across folders and root", () => {
    const doc: BoardDocument = {
      version: 1,
      folders: [{ id: "f1", name: "组", collapsed: false, cardIds: ["c2"] }],
      order: ["c1", "c3"],
    };
    expect(findCardLocation(doc, "c2")).toEqual({ folderId: "f1", index: 0 });
    expect(findCardLocation(doc, "c3")).toEqual({ folderId: "", index: 1 });
    expect(findCardLocation(doc, "none")).toBeNull();
  });

  test("resolves theme choice cleanly", () => {
    expect(resolveEffectiveTheme("warm-paper", true)).toBe("warm-paper");
    expect(resolveEffectiveTheme("midnight", false)).toBe("midnight");
    expect(resolveEffectiveTheme("auto", true)).toBe("midnight");
    expect(resolveEffectiveTheme("auto", false)).toBe("warm-paper");
  });
});
