// Pure immutable Chalkboard recursive tiling-tree engine (zero DOM dependencies).
// Drop-zone and split-indicator geometry for Infinity Chalkboard.

export type DropEdge = "left" | "right" | "top" | "bottom";
export type DropZone = DropEdge | "center";

export interface LayoutRect {
  left: number;
  top: number;
  width: number;
  height: number;
}

export interface SlotNode {
  kind: "slot";
  id: string;
  cardIds: string[];
  activeCardId?: string;
}

export interface SplitNode {
  kind: "row" | "column";
  id: string;
  children: LayoutNode[];
  weights?: number[];
}

export type LayoutNode = SlotNode | SplitNode;

export const CENTER_FRACTION = 0.22;
export const MAX_CENTER_HALF = 130;
export const CENTER_VERTICAL_ANCHOR = 0.42;
export const DROP_INDICATOR_THICKNESS_PX = 28;
export const DROP_INDICATOR_INSET_PX = 8;
export const DROP_INDICATOR_MERGE_INSET_PX = DROP_INDICATOR_INSET_PX + 10;
export const LEAF_EDGE_BAND_PX = 40;
export const SURFACE_OUTER_EDGE_BAND_PX = 24;

let idSeq = 1;
export function nextNodeId(prefix: "slot" | "split"): string {
  return `${prefix}-${Date.now().toString(36)}-${(idSeq++).toString(36)}`;
}

export function centerHalf(size: number): number {
  return Math.min(size * CENTER_FRACTION, MAX_CENTER_HALF);
}

/**
 * Exact Hana 5-zone drop geometry:
 * - Inner box centered horizontally and anchored at 42% height -> "center" (merge into tabbed slot)
 * - Outer ring -> closest edge ("left" | "right" | "top" | "bottom")
 */
export function zoneForPointInRect(rect: LayoutRect, x: number, y: number): DropZone {
  const midX = rect.left + rect.width / 2;
  const anchorY = rect.top + rect.height * CENTER_VERTICAL_ANCHOR;
  if (Math.abs(x - midX) <= centerHalf(rect.width) && Math.abs(y - anchorY) <= centerHalf(rect.height)) {
    return "center";
  }

  const distLeft = x - rect.left;
  const distRight = rect.left + rect.width - x;
  const distTop = y - rect.top;
  const distBottom = rect.top + rect.height - y;

  const min = Math.min(distLeft, distRight, distTop, distBottom);
  if (min === distLeft) return "left";
  if (min === distRight) return "right";
  if (min === distTop) return "top";
  return "bottom";
}

/**
 * Exact Hana targetZoneAtPoint: returns "center" inside center box, or closest edge
 * when within LEAF_EDGE_BAND_PX + DROP_INDICATOR_INSET_PX (48px), else null.
 */
export function targetZoneAtPoint(rect: LayoutRect, x: number, y: number): DropZone | null {
  const midX = rect.left + rect.width / 2;
  const anchorY = rect.top + rect.height * CENTER_VERTICAL_ANCHOR;
  if (Math.abs(x - midX) <= centerHalf(rect.width) && Math.abs(y - anchorY) <= centerHalf(rect.height)) {
    return "center";
  }
  const candidates: Array<[DropEdge, number]> = [
    ["top", y - rect.top],
    ["bottom", rect.top + rect.height - y],
    ["left", x - rect.left],
    ["right", rect.left + rect.width - x],
  ];
  candidates.sort((a, b) => a[1] - b[1]);
  const [edge, dist] = candidates[0];
  return dist <= LEAF_EDGE_BAND_PX + DROP_INDICATOR_INSET_PX ? edge : null;
}

/**
 * Exact Hana surfaceOuterEdgeMatch: detects pointer in outer 24px band of canvas
 * perpendicular to root split axis (or any edge when root is a single slot).
 */
export function surfaceOuterEdgeMatch(
  rect: LayoutRect,
  x: number,
  y: number,
  rootKind: "row" | "column" | "slot" | null,
): DropEdge | null {
  const band = Math.min(SURFACE_OUTER_EDGE_BAND_PX, rect.width, rect.height);
  const right = rect.left + rect.width;
  const bottom = rect.top + rect.height;
  const candidates: Array<[DropEdge, number]> = [];
  if (x >= rect.left && x <= right) {
    const topD = y - rect.top;
    if (topD >= 0 && topD <= band) candidates.push(["top", topD]);
    const botD = bottom - y;
    if (botD >= 0 && botD <= band) candidates.push(["bottom", botD]);
  }
  if (y >= rect.top && y <= bottom) {
    const leftD = x - rect.left;
    if (leftD >= 0 && leftD <= band) candidates.push(["left", leftD]);
    const rightD = right - x;
    if (rightD >= 0 && rightD <= band) candidates.push(["right", rightD]);
  }
  if (candidates.length === 0) return null;
  candidates.sort((a, b) => a[1] - b[1]);
  const edge = candidates[0][0];
  if (rootKind === "row" && (edge === "left" || edge === "right")) return null;
  if (rootKind === "column" && (edge === "top" || edge === "bottom")) return null;
  return edge;
}

function insetRect(rect: LayoutRect, insetPx: number): LayoutRect {
  const inset = Math.min(insetPx, rect.width / 2, rect.height / 2);
  return {
    left: rect.left + inset,
    top: rect.top + inset,
    width: Math.max(0, rect.width - inset * 2),
    height: Math.max(0, rect.height - inset * 2),
  };
}

/**
 * Exact Hana DropIndicator geometry:
 * - left/right/top/bottom: 28px thick strip inset 8px from target rect
 * - center (merge): full rect inset 18px
 */
export function dropIndicatorRect(rect: LayoutRect, zone: DropZone): LayoutRect {
  if (zone === "center") {
    return insetRect(rect, DROP_INDICATOR_MERGE_INSET_PX);
  }
  const inner = insetRect(rect, DROP_INDICATOR_INSET_PX);
  const thickness = Math.min(DROP_INDICATOR_THICKNESS_PX, inner.width, inner.height);
  switch (zone) {
    case "left":
      return { left: inner.left, top: inner.top, width: thickness, height: inner.height };
    case "right":
      return { left: inner.left + inner.width - thickness, top: inner.top, width: thickness, height: inner.height };
    case "top":
      return { left: inner.left, top: inner.top, width: inner.width, height: thickness };
    case "bottom":
      return { left: inner.left, top: inner.top + inner.height - thickness, width: inner.width, height: thickness };
  }
}

export function normalizeTree(node: LayoutNode | null | undefined): LayoutNode | null {
  if (!node) return null;
  if (node.kind === "slot") {
    const seen = new Set<string>();
    const cardIds: string[] = [];
    for (const id of node.cardIds ?? []) {
      if (id && !seen.has(id)) {
        seen.add(id);
        cardIds.push(id);
      }
    }
    if (cardIds.length === 0) return null;
    const activeCardId = node.activeCardId && seen.has(node.activeCardId) ? node.activeCardId : cardIds[0];
    return {
      kind: "slot",
      id: node.id || nextNodeId("slot"),
      cardIds,
      activeCardId,
    };
  }

  const children: LayoutNode[] = [];
  const weights: number[] = [];
  const srcChildren = node.children ?? [];
  const srcWeights = node.weights ?? [];

  for (let i = 0; i < srcChildren.length; i++) {
    const child = normalizeTree(srcChildren[i]);
    if (!child) continue;
    const w = typeof srcWeights[i] === "number" && srcWeights[i] > 0 ? srcWeights[i] : 1;

    if (child.kind === node.kind) {
      const subWeights = child.children.map((_, idx) => {
        const sw = child.weights?.[idx];
        return typeof sw === "number" && sw > 0 ? sw : 1;
      });
      const subSum = subWeights.reduce((a, b) => a + b, 0) || 1;
      for (let j = 0; j < child.children.length; j++) {
        children.push(child.children[j]);
        weights.push((w * subWeights[j]) / subSum);
      }
    } else {
      children.push(child);
      weights.push(w);
    }
  }

  if (children.length === 0) return null;
  if (children.length === 1) return children[0];
  return {
    kind: node.kind,
    id: node.id || nextNodeId("split"),
    children,
    weights,
  };
}

export function collectTreeCardIds(node: LayoutNode | null | undefined): string[] {
  if (!node) return [];
  if (node.kind === "slot") return [...node.cardIds];
  const out: string[] = [];
  for (const child of node.children) {
    out.push(...collectTreeCardIds(child));
  }
  return out;
}

export function findSlotByCard(node: LayoutNode | null | undefined, cardId: string): SlotNode | null {
  if (!node) return null;
  if (node.kind === "slot") {
    return node.cardIds.includes(cardId) ? node : null;
  }
  for (const child of node.children) {
    const found = findSlotByCard(child, cardId);
    if (found) return found;
  }
  return null;
}

export function findSlotById(node: LayoutNode | null | undefined, slotId: string): SlotNode | null {
  if (!node) return null;
  if (node.kind === "slot") {
    return node.id === slotId ? node : null;
  }
  for (const child of node.children) {
    const found = findSlotById(child, slotId);
    if (found) return found;
  }
  return null;
}

export function findNodeParent(
  root: LayoutNode | null | undefined,
  childId: string,
): { parent: SplitNode; index: number } | null {
  if (!root || root.kind === "slot") return null;
  for (let i = 0; i < root.children.length; i++) {
    if (root.children[i].id === childId) {
      return { parent: root, index: i };
    }
    const nested = findNodeParent(root.children[i], childId);
    if (nested) return nested;
  }
  return null;
}

export function reorderContainerChild(
  root: LayoutNode | null | undefined,
  splitId: string,
  childId: string,
  toIndex: number,
): LayoutNode | null {
  if (!root || root.kind === "slot") return root ?? null;
  if (root.id === splitId) {
    const fromIndex = root.children.findIndex((c) => c.id === childId);
    if (fromIndex < 0) return root;
    const clampedTo = Math.max(0, Math.min(root.children.length - 1, toIndex));
    if (fromIndex === clampedTo) return root;
    const nextChildren = [...root.children];
    const [moved] = nextChildren.splice(fromIndex, 1);
    nextChildren.splice(clampedTo, 0, moved);

    const srcWeights = root.children.map((_, i) => {
      const w = root.weights?.[i];
      return typeof w === "number" && w > 0 ? w : 1;
    });
    const [movedW] = srcWeights.splice(fromIndex, 1);
    srcWeights.splice(clampedTo, 0, movedW);
    return normalizeTree({ ...root, children: nextChildren, weights: srcWeights });
  }
  let changed = false;
  const nextChildren = root.children.map((ch) => {
    const updated = reorderContainerChild(ch, splitId, childId, toIndex);
    if (updated && updated !== ch) changed = true;
    return updated ?? ch;
  });
  return changed ? normalizeTree({ ...root, children: nextChildren }) : root;
}

export function removeCardFromTree(node: LayoutNode | null | undefined, cardId: string): LayoutNode | null {
  if (!node) return null;
  if (node.kind === "slot") {
    if (!node.cardIds.includes(cardId)) return node;
    const remaining = node.cardIds.filter((id) => id !== cardId);
    if (remaining.length === 0) return null;
    const activeCardId = node.activeCardId === cardId ? remaining[0] : node.activeCardId;
    return { ...node, cardIds: remaining, activeCardId };
  }
  const nextChildren: LayoutNode[] = [];
  const nextWeights: number[] = [];
  for (let i = 0; i < node.children.length; i++) {
    const updated = removeCardFromTree(node.children[i], cardId);
    if (updated) {
      nextChildren.push(updated);
      const w = node.weights?.[i];
      nextWeights.push(typeof w === "number" && w > 0 ? w : 1);
    }
  }
  return normalizeTree({ ...node, children: nextChildren, weights: nextWeights });
}

function replaceSlot(
  node: LayoutNode,
  targetSlotId: string,
  replacer: (slot: SlotNode) => LayoutNode,
): LayoutNode {
  if (node.kind === "slot") {
    return node.id === targetSlotId ? replacer(node) : node;
  }
  let changed = false;
  const nextChildren = node.children.map((child) => {
    const next = replaceSlot(child, targetSlotId, replacer);
    if (next !== child) changed = true;
    return next;
  });
  return changed ? { ...node, children: nextChildren } : node;
}

export function placeCardOnCanvasEdge(
  root: LayoutNode | null | undefined,
  sourceCardId: string,
  edge: DropEdge,
): LayoutNode | null {
  if (!sourceCardId) return normalizeTree(root);
  const withoutSource = removeCardFromTree(root, sourceCardId);
  const newSlot: SlotNode = {
    kind: "slot",
    id: nextNodeId("slot"),
    cardIds: [sourceCardId],
    activeCardId: sourceCardId,
  };
  if (!withoutSource) return newSlot;
  const axis: "row" | "column" = edge === "left" || edge === "right" ? "row" : "column";
  const before = edge === "left" || edge === "top";
  return normalizeTree({
    kind: axis,
    id: nextNodeId("split"),
    children: before ? [newSlot, withoutSource] : [withoutSource, newSlot],
    weights: [1, 1],
  });
}

export function placeCardOnTarget(
  root: LayoutNode | null | undefined,
  sourceCardId: string,
  targetSlotId: string,
  zone: DropZone,
): LayoutNode | null {
  if (!sourceCardId) return normalizeTree(root);
  if (!root) {
    return { kind: "slot", id: nextNodeId("slot"), cardIds: [sourceCardId], activeCardId: sourceCardId };
  }

  const targetBefore = findSlotById(root, targetSlotId);
  if (!targetBefore) return normalizeTree(root);

  if (targetBefore.cardIds.length === 1 && targetBefore.cardIds[0] === sourceCardId) {
    return normalizeTree(root);
  }
  if (zone === "center" && targetBefore.cardIds.includes(sourceCardId)) {
    return setSlotActiveCard(root, targetSlotId, sourceCardId);
  }

  const withoutSource = removeCardFromTree(root, sourceCardId);
  if (!withoutSource) {
    return { kind: "slot", id: nextNodeId("slot"), cardIds: [sourceCardId], activeCardId: sourceCardId };
  }

  const targetAfter = findSlotById(withoutSource, targetSlotId);
  if (!targetAfter) {
    return addCardToBoard(withoutSource, sourceCardId);
  }

  const updated = replaceSlot(withoutSource, targetSlotId, (slot) => {
    if (zone === "center") {
      return {
        ...slot,
        cardIds: [...slot.cardIds, sourceCardId],
        activeCardId: sourceCardId,
      };
    }
    const newSlot: SlotNode = {
      kind: "slot",
      id: nextNodeId("slot"),
      cardIds: [sourceCardId],
      activeCardId: sourceCardId,
    };
    const axis: "row" | "column" = zone === "left" || zone === "right" ? "row" : "column";
    const before = zone === "left" || zone === "top";
    return {
      kind: axis,
      id: nextNodeId("split"),
      children: before ? [newSlot, slot] : [slot, newSlot],
      weights: [1, 1],
    };
  });

  return normalizeTree(updated);
}

export function addCardToBoard(root: LayoutNode | null | undefined, cardId: string): LayoutNode {
  const newSlot: SlotNode = {
    kind: "slot",
    id: nextNodeId("slot"),
    cardIds: [cardId],
    activeCardId: cardId,
  };
  if (!root) return newSlot;
  const existing = findSlotByCard(root, cardId);
  if (existing) {
    return setSlotActiveCard(root, existing.id, cardId) ?? root;
  }
  if (root.kind === "row") {
    const weights = root.children.map((_, i) => {
      const w = root.weights?.[i];
      return typeof w === "number" && w > 0 ? w : 1;
    });
    return normalizeTree({
      ...root,
      children: [...root.children, newSlot],
      weights: [...weights, 1],
    })!;
  }
  return normalizeTree({
    kind: "row",
    id: nextNodeId("split"),
    children: [root, newSlot],
    weights: [1, 1],
  })!;
}

export function setSlotActiveCard(
  root: LayoutNode | null | undefined,
  slotId: string,
  cardId: string,
): LayoutNode | null {
  if (!root) return null;
  return replaceSlot(root, slotId, (slot) => {
    if (!slot.cardIds.includes(cardId)) return slot;
    return { ...slot, activeCardId: cardId };
  });
}

export function updateSplitWeights(
  root: LayoutNode | null | undefined,
  splitId: string,
  weights: number[],
): LayoutNode | null {
  if (!root) return null;
  if (root.kind === "slot") return root;
  if (root.id === splitId && weights.length === root.children.length) {
    return {
      ...root,
      weights: weights.map((w) => Math.max(0.15, Number.isFinite(w) ? w : 1)),
    };
  }
  let changed = false;
  const nextChildren = root.children.map((child) => {
    const next = updateSplitWeights(child, splitId, weights);
    if (next && next !== child) changed = true;
    return next ?? child;
  });
  return changed ? { ...root, children: nextChildren } : root;
}

export function resetSplitWeights(root: LayoutNode | null | undefined, splitId: string): LayoutNode | null {
  if (!root || root.kind === "slot") return root ?? null;
  if (root.id === splitId) {
    return { ...root, weights: root.children.map(() => 1) };
  }
  let changed = false;
  const nextChildren = root.children.map((child) => {
    const next = resetSplitWeights(child, splitId);
    if (next && next !== child) changed = true;
    return next ?? child;
  });
  return changed ? { ...root, children: nextChildren } : root;
}
