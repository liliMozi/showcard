import { describe, expect, test } from "bun:test";
import {
  addCardToBoard,
  collectTreeCardIds,
  dropIndicatorRect,
  findSlotByCard,
  normalizeTree,
  placeCardOnTarget,
  removeCardFromTree,
  resetSplitWeights,
  setSlotActiveCard,
  updateSplitWeights,
  zoneForPointInRect,
  type LayoutNode,
  type LayoutRect,
} from "./chalkboard-tree";

describe("chalkboard-tree", () => {
  const rect: LayoutRect = { left: 100, top: 50, width: 400, height: 300 };

  test("zoneForPointInRect classifies 5 Hana drop zones accurately", () => {
    // Center anchor is (300, 50 + 300*0.42 = 176)
    expect(zoneForPointInRect(rect, 300, 176)).toBe("center");
    expect(zoneForPointInRect(rect, 115, 176)).toBe("left");
    expect(zoneForPointInRect(rect, 485, 176)).toBe("right");
    expect(zoneForPointInRect(rect, 300, 60)).toBe("top");
    expect(zoneForPointInRect(rect, 300, 340)).toBe("bottom");
  });

  test("dropIndicatorRect splits halves and insets center", () => {
    expect(dropIndicatorRect(rect, "left")).toEqual({ left: 100, top: 50, width: 200, height: 300 });
    expect(dropIndicatorRect(rect, "right")).toEqual({ left: 300, top: 50, width: 200, height: 300 });
    expect(dropIndicatorRect(rect, "top")).toEqual({ left: 100, top: 50, width: 400, height: 150 });
    expect(dropIndicatorRect(rect, "bottom")).toEqual({ left: 100, top: 200, width: 400, height: 150 });
    expect(dropIndicatorRect(rect, "center")).toEqual({ left: 104, top: 54, width: 392, height: 292 });
  });

  test("placeCardOnTarget splits, flattens same-axis rows, merges tabs, and unmerges", () => {
    let tree: LayoutNode | null = addCardToBoard(null, "c1");
    expect(tree.kind).toBe("slot");
    const slot1Id = tree.id;

    // Split right -> row [c1, c2]
    tree = placeCardOnTarget(tree, "c2", slot1Id, "right");
    expect(tree?.kind).toBe("row");
    expect(collectTreeCardIds(tree)).toEqual(["c1", "c2"]);

    // Split c2 right -> flattens into 3-child row [c1, c2, c3]
    const slot2 = findSlotByCard(tree, "c2")!;
    tree = placeCardOnTarget(tree, "c3", slot2.id, "right");
    expect(tree?.kind).toBe("row");
    if (tree?.kind === "row") {
      expect(tree.children.length).toBe(3);
    }

    // Merge c3 into c1 center -> tabbed slot [c1, c3], active = c3
    const slot1After = findSlotByCard(tree, "c1")!;
    tree = placeCardOnTarget(tree, "c3", slot1After.id, "center");
    const merged = findSlotByCard(tree, "c3")!;
    expect(merged.cardIds).toEqual(["c1", "c3"]);
    expect(merged.activeCardId).toBe("c3");

    // Switch tab to c1
    tree = setSlotActiveCard(tree, merged.id, "c1");
    expect(findSlotByCard(tree, "c1")?.activeCardId).toBe("c1");

    // Unmerge c3 onto bottom of c2 -> creates nested column
    const slot2After = findSlotByCard(tree, "c2")!;
    tree = placeCardOnTarget(tree, "c3", slot2After.id, "bottom");
    expect(findSlotByCard(tree, "c1")?.cardIds).toEqual(["c1"]);
    expect(collectTreeCardIds(tree)).toEqual(["c1", "c2", "c3"]);

    // Remove c2 & c3 -> unwraps back to single slot c1
    tree = removeCardFromTree(tree, "c2");
    tree = removeCardFromTree(tree, "c3");
    expect(tree?.kind).toBe("slot");
    expect(collectTreeCardIds(tree)).toEqual(["c1"]);
  });

  test("updateSplitWeights and resetSplitWeights clamp and restore equal proportions", () => {
    const tree = addCardToBoard(addCardToBoard(null, "c1"), "c2");
    expect(tree.kind).toBe("row");
    const resized = updateSplitWeights(tree, tree.id, [0.01, 2.4]);
    expect(resized?.kind).toBe("row");
    if (resized?.kind === "row") {
      expect(resized.weights).toEqual([0.15, 2.4]);
    }
    const reset = resetSplitWeights(resized, tree.id);
    if (reset?.kind === "row") {
      expect(reset.weights).toEqual([1, 1]);
    }
  });

  test("normalizeTree drops empty slots and deduplicates", () => {
    const dirty: LayoutNode = {
      kind: "row",
      id: "r1",
      children: [
        { kind: "slot", id: "s1", cardIds: [] },
        { kind: "slot", id: "s2", cardIds: ["a", "a", "b"], activeCardId: "missing" },
      ],
    };
    const clean = normalizeTree(dirty);
    expect(clean?.kind).toBe("slot");
    if (clean?.kind === "slot") {
      expect(clean.cardIds).toEqual(["a", "b"]);
      expect(clean.activeCardId).toBe("a");
    }
  });
});
