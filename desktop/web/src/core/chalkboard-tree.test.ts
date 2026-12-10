import { describe, expect, test } from "bun:test";
import {
  addCardToBoard,
  collectTreeCardIds,
  dropIndicatorRect,
  findNodeParent,
  findSlotByCard,
  normalizeTree,
  placeCardOnCanvasEdge,
  placeCardOnTarget,
  removeCardFromTree,
  reorderContainerChild,
  resetSplitWeights,
  setSlotActiveCard,
  targetZoneAtPoint,
  updateSplitWeights,
  zoneForPointInRect,
  type LayoutNode,
  type LayoutRect,
} from "./chalkboard-tree";

describe("chalkboard-tree", () => {
  const rect: LayoutRect = { left: 100, top: 50, width: 400, height: 300 };

  test("zoneForPointInRect and targetZoneAtPoint classify 5 Hana drop zones accurately", () => {
    expect(zoneForPointInRect(rect, 300, 176)).toBe("center");
    expect(targetZoneAtPoint(rect, 300, 176)).toBe("center");
    expect(targetZoneAtPoint(rect, 115, 176)).toBe("left");
    expect(targetZoneAtPoint(rect, 485, 176)).toBe("right");
    expect(targetZoneAtPoint(rect, 300, 60)).toBe("top");
    expect(targetZoneAtPoint(rect, 300, 340)).toBe("bottom");
  });

  test("dropIndicatorRect matches Hana 28px split strips and 18px-inset center merge", () => {
    expect(dropIndicatorRect(rect, "left")).toEqual({ left: 108, top: 58, width: 28, height: 284 });
    expect(dropIndicatorRect(rect, "right")).toEqual({ left: 464, top: 58, width: 28, height: 284 });
    expect(dropIndicatorRect(rect, "top")).toEqual({ left: 108, top: 58, width: 384, height: 28 });
    expect(dropIndicatorRect(rect, "bottom")).toEqual({ left: 108, top: 314, width: 384, height: 28 });
    expect(dropIndicatorRect(rect, "center")).toEqual({ left: 118, top: 68, width: 364, height: 264 });
  });

  test("reorderContainerChild and placeCardOnCanvasEdge preserve weights and structure", () => {
    let tree: LayoutNode | null = addCardToBoard(addCardToBoard(addCardToBoard(null, "c1"), "c2"), "c3");
    expect(tree.kind).toBe("row");
    const slot1 = findSlotByCard(tree, "c1")!;
    const parentInfo = findNodeParent(tree, slot1.id)!;
    expect(parentInfo.parent.id).toBe(tree.id);
    expect(parentInfo.index).toBe(0);

    tree = reorderContainerChild(tree, tree.id, slot1.id, 2);
    expect(collectTreeCardIds(tree)).toEqual(["c2", "c3", "c1"]);

    tree = placeCardOnCanvasEdge(tree, "c1", "bottom");
    expect(tree?.kind).toBe("column");
    expect(collectTreeCardIds(tree)).toEqual(["c2", "c3", "c1"]);
  });

  test("placeCardOnTarget splits, flattens same-axis rows, merges tabs, and unmerges", () => {
    let tree: LayoutNode | null = addCardToBoard(null, "c1");
    expect(tree.kind).toBe("slot");
    const slot1Id = tree.id;

    tree = placeCardOnTarget(tree, "c2", slot1Id, "right");
    expect(tree?.kind).toBe("row");
    expect(collectTreeCardIds(tree)).toEqual(["c1", "c2"]);

    const slot2 = findSlotByCard(tree, "c2")!;
    tree = placeCardOnTarget(tree, "c3", slot2.id, "right");
    expect(tree?.kind).toBe("row");
    if (tree?.kind === "row") {
      expect(tree.children.length).toBe(3);
    }

    const slot1After = findSlotByCard(tree, "c1")!;
    tree = placeCardOnTarget(tree, "c3", slot1After.id, "center");
    const merged = findSlotByCard(tree, "c3")!;
    expect(merged.cardIds).toEqual(["c1", "c3"]);
    expect(merged.activeCardId).toBe("c3");

    tree = setSlotActiveCard(tree, merged.id, "c1");
    expect(findSlotByCard(tree, "c1")?.activeCardId).toBe("c1");

    const slot2After = findSlotByCard(tree, "c2")!;
    tree = placeCardOnTarget(tree, "c3", slot2After.id, "bottom");
    expect(findSlotByCard(tree, "c1")?.cardIds).toEqual(["c1"]);
    expect(collectTreeCardIds(tree)).toEqual(["c1", "c2", "c3"]);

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
