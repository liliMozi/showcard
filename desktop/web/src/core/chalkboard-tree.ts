// Pure immutable Chalkboard recursive tiling-tree engine (zero DOM dependencies).
// Drop-zone and split-indicator geometry for Infinity Chalkboard.

export type DropZone = "left" | "right" | "top" | "bottom" | "center";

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

const CENTER_FRACTION = 0.22;
const MAX_CENTER_HALF = 130;
const CENTER_VERTICAL_ANCHOR = 0.42;

let idSeq = 1;
export function nextNodeId(prefix: "slot" | "split"): string {
  return `${prefix}-${Date.now().toString(36)}-${(idSeq++).toString(36)}`;
}

function centerHalf(size: number): number {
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

export function dropIndicatorRect(rect: LayoutRect, zone: DropZone): LayoutRect {
  switch (zone) {
    case "left":
      return { left: rect.left, top: rect.top, width: rect.width * 0.5, height: rect.height };
    case "right":
      return { left: rect.left + rect.width * 0.5, top: rect.top, width: rect.width * 0.5, height: rect.height };
    case "top":
      return { left: rect.left, top: rect.top, width: rect.width, height: rect.height * 0.5 };
    case "bottom":
      return { left: rect.left, top: rect.top + rect.height * 0.5, width: rect.width, height: rect.height * 0.5 };
    case "center":
      return { left: rect.left + 4, top: rect.top + 4, width: Math.max(0, rect.width - 8), height: Math.max(0, rect.height - 8) };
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
      // Flatten nested same-axis split while preserving proportional weights.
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

  // Dropping the sole card of a slot onto its own slot is a no-op.
  if (targetBefore.cardIds.length === 1 && targetBefore.cardIds[0] === sourceCardId) {
    return normalizeTree(root);
  }
  // Dropping a tab from a multi-tab slot onto the center of the same slot just activates it.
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
