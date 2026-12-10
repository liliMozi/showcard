import {
  LoopbackAdapter,
  applyThemeToDocument,
  bindCardIframeBridge,
  installAppChromeGuards,
  type ShowcardAdapter,
} from "../core/api";
import { createAgentAvatarImg, resolveSourceAgentMeta } from "../core/agent-avatar";
import { openHanaContextMenu, openHanaInlinePrompt, type HanaMenuEntry } from "../core/context-menu";
import {
  computeCollectionEntries,
  findCardLocation,
  getActivePage,
  indexCards,
  type BoardDocument,
  type BoardFolder,
  type BoardPage,
  type BoardSnapshot,
  type CardSummary,
} from "../core/board-model";
import {
  chalkboardFlipDurationForDistance,
  chalkboardLiftReturnDurationForDistance,
  chalkboardReorderDurationForDistance,
  readChalkboardMotionTokens,
} from "../core/chalkboard-motion";
import {
  CENTER_VERTICAL_ANCHOR,
  centerHalf,
  dropIndicatorRect,
  findNodeParent,
  placeCardOnCanvasEdge,
  placeCardOnTarget,
  reorderContainerChild,
  resetSplitWeights,
  setSlotActiveCard,
  surfaceOuterEdgeMatch,
  targetZoneAtPoint,
  updateSplitWeights,
  type DropEdge,
  type DropZone,
  type LayoutNode,
  type LayoutRect,
  type SlotNode,
  type SplitNode,
} from "../core/chalkboard-tree";
import {
  createDragPointerSmoother,
  formatDragPx,
  type DragPointerSmoother,
} from "../core/drag-pointer-smoother";
import {
  boardAddIcon,
  chevronDownIcon,
  closeIcon,
  collectionIcon,
  layersEmptyIcon,
  moreEllipsisIcon,
  pageShapeIcon,
  pictureInPicture2Icon,
  plusIcon,
  putAwayIcon,
  starCheckIcon,
  starIcon,
  storeIcon,
  trashIcon,
  ungroupIcon,
} from "../core/icons";
import {
  animateSpringFlip,
  captureRects,
  MESSY_STACK_VISIBLE,
  messyStackPose,
  poseToTransform,
} from "../core/messy-stack";

type ViewMode = "chalkboard" | "collection";

installAppChromeGuards();
const adapter: ShowcardAdapter = new LoopbackAdapter();

const pageNavEl = document.getElementById("page-nav") as HTMLElement;
const mainStageEl = document.getElementById("main-stage") as HTMLElement;
const btnCollection = document.getElementById("btn-collection") as HTMLButtonElement;
const btnOpenStore = document.getElementById("btn-open-store") as HTMLButtonElement;
const focusSlot = document.getElementById("focus-slot") as HTMLElement;
const dropIndicatorEl = document.getElementById("drop-indicator") as HTMLElement;
const toastEl = document.getElementById("toast") as HTMLElement;

btnCollection.innerHTML = collectionIcon();
btnOpenStore.innerHTML = storeIcon();

const LIFT_THRESHOLD_PX = 4;
const PAGE_PALETTE_PROXIMITY_PX = 88;
const STICKY_YIELD_MARGIN_PX = 400;
const PAGE_CREATE_TARGET_ID = "__page-create__";
const LIFTED_CARD_SHADOW =
  "var(--chalkboard-lifted-card-shadow, 0 14px 36px rgba(0, 0, 0, 0.12), 0 3px 10px rgba(0, 0, 0, 0.055))";

const initialParams = new URLSearchParams(location.search);
let snapshot: BoardSnapshot | null = null;
let viewMode: ViewMode = initialParams.get("view") === "collection" ? "collection" : "chalkboard";
let focusCardId: string | null = null;
let focusCleanup: (() => void) | null = null;
let toastTimer = 0;

let pageGridOpen = false;
let pageGridEditMode = false;
let pageGridRenamingId: string | null = null;
let pageDropPaletteExpanded = false;
let pageDropHoverId: string | null = null;

let isInteracting = false;
let pendingRefresh = false;
let suppressSSERefreshUntil = 0;
let chalkboardCleanups: Array<() => void> = [];
const returnAnimations = new WeakMap<HTMLElement, Animation>();
let activePointerDragCancel: (() => void) | null = null;

function cancelElementAnimations(el: HTMLElement): void {
  const tracked = returnAnimations.get(el);
  if (tracked) {
    returnAnimations.delete(el);
    tracked.onfinish = null;
    tracked.oncancel = null;
    try {
      tracked.cancel();
    } catch {
      // ignore
    }
  }
  if (typeof el.getAnimations === "function") {
    for (const anim of el.getAnimations()) {
      anim.onfinish = null;
      anim.oncancel = null;
      try {
        anim.cancel();
      } catch {
        // ignore
      }
    }
  }
}

function showToast(msg: string): void {
  toastEl.textContent = msg;
  toastEl.setAttribute("data-open", "true");
  if (toastTimer) window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => {
    toastEl.removeAttribute("data-open");
  }, 1900);
}

function prefersReducedMotion(): boolean {
  return typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

function setInteracting(active: boolean): void {
  isInteracting = active;
  document.body.classList.toggle("is-board-interacting", active);
  if (!active && pendingRefresh) {
    pendingRefresh = false;
    void refresh();
  }
}

function clearChalkboardCleanups(): void {
  for (const fn of chalkboardCleanups) {
    try {
      fn();
    } catch {
      // ignore cleanup errors
    }
  }
  chalkboardCleanups = [];
}

function updateTopChrome(): void {
  btnCollection.setAttribute("aria-pressed", viewMode === "collection" ? "true" : "false");
  btnCollection.title = viewMode === "collection" ? "返回黑板" : "收藏陈列";
}

function renderAll(): void {
  updateTopChrome();
  renderPageNav();
  if (viewMode === "collection") {
    clearChalkboardCleanups();
    renderCollectionView();
  } else {
    renderChalkboardView();
  }
}

/* ─── Exact Hana PageNavigator (PageNavigator.tsx + NavigationMotion) ──────── */

interface NavFlipSnapshot {
  rects: Map<string, DOMRect>;
  widths: Map<string, number>;
  prevActiveId: string;
}

function capturePageNavSnapshot(): NavFlipSnapshot | null {
  if (pageDropPaletteExpanded || prefersReducedMotion() || !snapshot) return null;
  const rects = new Map<string, DOMRect>();
  const widths = new Map<string, number>();
  pageNavEl.querySelectorAll<HTMLElement>("[data-page-nav-flip]").forEach((el) => {
    const key = el.dataset.pageNavFlip;
    if (key) rects.set(key, el.getBoundingClientRect());
  });
  pageNavEl.querySelectorAll<HTMLElement>("[data-page-dot]").forEach((el) => {
    const id = el.dataset.pageDot;
    if (id) widths.set(id, el.getBoundingClientRect().width);
  });
  return { rects, widths, prevActiveId: snapshot.board.activePageId };
}

function playPageNavMotion(prev: NavFlipSnapshot | null, nextActiveId: string): void {
  if (!prev || prev.prevActiveId === nextActiveId || pageDropPaletteExpanded || prefersReducedMotion()) return;
  const duration = 150;
  const easing = "cubic-bezier(0.16, 1, 0.3, 1)";

  pageNavEl.querySelectorAll<HTMLElement>("[data-page-nav-flip]").forEach((el) => {
    const key = el.dataset.pageNavFlip;
    if (!key) return;
    const oldRect = prev.rects.get(key);
    if (!oldRect) return;
    const nextRect = el.getBoundingClientRect();
    const dx = oldRect.left - nextRect.left;
    if (Math.abs(dx) < 0.5 || typeof el.animate !== "function") return;
    el.animate([{ transform: `translateX(${dx}px)` }, { transform: "translateX(0)" }], { duration, easing });
  });

  pageNavEl.querySelectorAll<HTMLElement>("[data-page-dot]").forEach((btn) => {
    const id = btn.dataset.pageDot;
    if (!id) return;
    const oldW = prev.widths.get(id);
    const pill = btn.querySelector<HTMLElement>("[data-page-dot-pill]");
    const label = btn.querySelector<HTMLElement>("[data-page-dot-label]");
    const newW = btn.getBoundingClientRect().width;
    if (oldW !== undefined && pill && Math.abs(oldW - newW) > 0.5 && typeof pill.animate === "function") {
      const maxW = Math.max(oldW, newW);
      pill.style.width = `${maxW}px`;
      pill.style.right = "auto";
      const anim = pill.animate(
        [
          { clipPath: `inset(0 ${maxW - oldW}px 0 0 round 7px)` },
          { clipPath: `inset(0 ${maxW - newW}px 0 0 round 7px)` },
        ],
        { duration, easing },
      );
      anim.onfinish = anim.oncancel = () => {
        pill.style.removeProperty("width");
        pill.style.removeProperty("right");
      };
    }
    if (label && id === nextActiveId && prev.widths.has(id) && typeof label.animate === "function") {
      label.animate(
        [
          { clipPath: "inset(0 100% 0 0)", opacity: 0, transform: "translateX(-5px)" },
          { clipPath: "inset(0 0 0 0)", opacity: 1, transform: "translateX(0)" },
        ],
        { duration, easing },
      );
    }
  });
}

function setPageDropPaletteUI(expanded: boolean, hoverId: string | null): void {
  const changed = pageDropPaletteExpanded !== expanded || pageDropHoverId !== hoverId;
  pageDropPaletteExpanded = expanded;
  pageDropHoverId = hoverId;
  if (!changed) return;

  if (expanded) {
    pageNavEl.setAttribute("data-page-drop-palette", "");
  } else {
    pageNavEl.removeAttribute("data-page-drop-palette");
  }

  // Ensure create-target (+) dot exists iff expanded
  const itemsEl = pageNavEl.querySelector<HTMLElement>(".page-nav-items");
  if (itemsEl) {
    let createBtn = itemsEl.querySelector<HTMLElement>("[data-layout-page-create-target]");
    if (expanded && !createBtn) {
      createBtn = document.createElement("button");
      createBtn.type = "button";
      createBtn.className = "page-dot";
      createBtn.setAttribute("data-layout-page-create-target", "");
      createBtn.setAttribute("aria-label", "新建页面并放入卡片");
      createBtn.innerHTML = plusIcon();
      itemsEl.appendChild(createBtn);
    } else if (!expanded && createBtn) {
      createBtn.remove();
    }
  }

  pageNavEl.querySelectorAll<HTMLElement>("[data-layout-page-drop-target]").forEach((el) => {
    const pid = el.dataset.layoutPageDropTarget;
    if (pid && pid === hoverId) el.setAttribute("data-page-drop-hover", "");
    else el.removeAttribute("data-page-drop-hover");
  });
  const createEl = pageNavEl.querySelector<HTMLElement>("[data-layout-page-create-target]");
  if (createEl) {
    if (hoverId === PAGE_CREATE_TARGET_ID) createEl.setAttribute("data-page-drop-hover", "");
    else createEl.removeAttribute("data-page-drop-hover");
  }
}

function renderPageNav(): void {
  pageNavEl.innerHTML = "";
  if (!snapshot) return;

  if (pageDropPaletteExpanded) pageNavEl.setAttribute("data-page-drop-palette", "");
  else pageNavEl.removeAttribute("data-page-drop-palette");

  const { pages, activePageId } = snapshot.board;

  const track = document.createElement("div");
  track.className = "page-nav-track";
  track.setAttribute("data-page-navigation-track", "");

  const items = document.createElement("div");
  items.className = "page-nav-items";

  for (const page of pages) {
    const isActive = viewMode === "chalkboard" && page.id === activePageId;
    const shape = page.shape || (page.id === "home" ? "home" : "circle");

    const dot = document.createElement("button");
    dot.type = "button";
    dot.className = `page-dot${isActive ? " page-dot--active" : ""}`;
    dot.setAttribute("data-page-dot", page.id);
    dot.setAttribute("data-page-nav-flip", `page:${page.id}`);
    dot.setAttribute("data-layout-page-drop-target", page.id);
    if (isActive) dot.setAttribute("data-active", "");
    if (pageDropHoverId === page.id) dot.setAttribute("data-page-drop-hover", "");
    dot.title = page.name;
    dot.setAttribute("aria-label", page.name);

    const pill = document.createElement("span");
    pill.className = "page-dot-pill";
    pill.setAttribute("data-page-dot-pill", "");
    pill.setAttribute("aria-hidden", "true");

    const iconHost = document.createElement("span");
    iconHost.style.display = "inline-flex";
    iconHost.style.position = "relative";
    iconHost.innerHTML = pageShapeIcon(shape, 17);

    const label = document.createElement("span");
    label.className = "page-dot-label";
    label.setAttribute("data-page-dot-label", "");
    label.textContent = page.name;

    dot.append(pill, iconHost, label);

    dot.addEventListener("click", async () => {
      const navSnap = capturePageNavSnapshot();
      viewMode = "chalkboard";
      pageGridOpen = false;
      if (snapshot && snapshot.board.activePageId === page.id) {
        renderAll();
        return;
      }
      if (snapshot) snapshot.board.activePageId = page.id;
      renderAll();
      playPageNavMotion(navSnap, page.id);
      try {
        suppressSSERefreshUntil = Date.now() + 350;
        const board = await adapter.setActivePage(page.id);
        if (snapshot) snapshot.board = board;
      } catch (err) {
        showToast(String(err));
      }
    });

    dot.addEventListener("contextmenu", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      openPageDotMenu(ev.clientX, ev.clientY, page);
    });

    items.appendChild(dot);
  }

  if (pageDropPaletteExpanded) {
    const createDot = document.createElement("button");
    createDot.type = "button";
    createDot.className = "page-dot";
    createDot.setAttribute("data-layout-page-create-target", "");
    if (pageDropHoverId === PAGE_CREATE_TARGET_ID) createDot.setAttribute("data-page-drop-hover", "");
    createDot.setAttribute("aria-label", "新建页面并放入卡片");
    createDot.innerHTML = plusIcon();
    items.appendChild(createDot);
  }

  track.appendChild(items);
  pageNavEl.appendChild(track);

  // Trailing ... (MoreMenuIcon) opening exact Hana PageGrid popover
  const moreBtn = document.createElement("button");
  moreBtn.type = "button";
  moreBtn.className = "page-more";
  moreBtn.title = "页面管理";
  moreBtn.setAttribute("aria-label", "页面管理");
  moreBtn.setAttribute("aria-expanded", pageGridOpen ? "true" : "false");
  moreBtn.setAttribute("data-page-manager-trigger", "");
  moreBtn.setAttribute("data-page-nav-flip", "manager");
  moreBtn.innerHTML = moreEllipsisIcon(16);
  moreBtn.addEventListener("click", (e) => {
    e.stopPropagation();
    pageGridOpen = !pageGridOpen;
    if (!pageGridOpen) {
      pageGridEditMode = false;
      pageGridRenamingId = null;
    }
    renderPageNav();
  });
  pageNavEl.appendChild(moreBtn);

  if (pageGridOpen) {
    pageNavEl.appendChild(renderPageGridPopover(pages, activePageId));
  }
}

function renderPageGridPopover(pages: readonly BoardPage[], activePageId: string): HTMLElement {
  const grid = document.createElement("div");
  grid.className = "page-grid";
  grid.setAttribute("data-page-grid", "");
  if (pageGridEditMode) grid.setAttribute("data-edit-mode", "");

  const cells = document.createElement("div");
  cells.className = "page-grid-cells";

  const canRemove = (p: BoardPage) => pages.length > 1 && p.id !== "home";

  for (const page of pages) {
    const shape = page.shape || (page.id === "home" ? "home" : "circle");
    const cell = document.createElement("div");
    cell.className = "page-cell";
    cell.setAttribute("role", "button");
    cell.tabIndex = 0;
    cell.setAttribute("data-page-cell", page.id);
    if (page.id === activePageId) cell.setAttribute("data-active", "");
    cell.title = page.name;

    const iconWrap = document.createElement("span");
    iconWrap.style.display = "inline-flex";
    iconWrap.innerHTML = pageShapeIcon(shape, 14);
    cell.appendChild(iconWrap);

    if (pageGridRenamingId === page.id) {
      const input = document.createElement("input");
      input.type = "text";
      input.className = "page-cell-input";
      input.value = page.name;
      let done = false;
      const commit = async (save: boolean) => {
        if (done) return;
        done = true;
        const nextName = input.value.trim();
        pageGridRenamingId = null;
        if (save && nextName && nextName !== page.name) {
          try {
            const board = await adapter.renamePage(page.id, nextName);
            if (snapshot) snapshot.board = board;
          } catch (err) {
            showToast(String(err));
          }
        }
        renderPageNav();
      };
      input.addEventListener("blur", () => void commit(true));
      input.addEventListener("click", (e) => e.stopPropagation());
      input.addEventListener("dblclick", (e) => e.stopPropagation());
      input.addEventListener("keydown", (e) => {
        if (e.key === "Enter") {
          e.preventDefault();
          void commit(true);
        } else if (e.key === "Escape") {
          e.stopPropagation();
          void commit(false);
        }
      });
      cell.appendChild(input);
      requestAnimationFrame(() => {
        input.focus();
        input.select();
      });
    } else {
      const label = document.createElement("span");
      label.className = "page-cell-label";
      label.textContent = page.name;
      cell.appendChild(label);
    }

    if (pageGridEditMode && canRemove(page)) {
      const rem = document.createElement("button");
      rem.type = "button";
      rem.className = "page-cell-remove";
      rem.setAttribute("data-page-remove", "");
      rem.title = "删除页面";
      rem.setAttribute("aria-label", "删除页面");
      rem.innerHTML = closeIcon();
      rem.addEventListener("click", async (e) => {
        e.stopPropagation();
        try {
          const board = await adapter.deletePage(page.id);
          if (snapshot) snapshot.board = board;
          renderAll();
        } catch (err) {
          showToast(String(err));
        }
      });
      cell.appendChild(rem);
    }

    // Pointer-drag cell reorder inside PageGrid (matching PageNavigator.tsx onCellPointerDown)
    let didDrag = false;
    cell.addEventListener("pointerdown", (down) => {
      if (down.button !== 0) return;
      const target = down.target as HTMLElement | null;
      if (target?.closest("[data-page-remove], input")) return;
      down.preventDefault();
      window.getSelection()?.removeAllRanges();
      try {
        cell.setPointerCapture(down.pointerId);
      } catch {
        // synthetic pointer events may not have active capture
      }
      didDrag = false;
      const startX = down.clientX;
      const startY = down.clientY;
      let active = false;

      const onMove = async (move: PointerEvent) => {
        if (!active) {
          if (Math.hypot(move.clientX - startX, move.clientY - startY) <= 4) return;
          active = true;
          didDrag = true;
          cell.setAttribute("data-dragging", "");
        }
        const cellEls = Array.from(cells.querySelectorAll<HTMLElement>("[data-page-cell]"));
        const targetEl = cellEls.find((el) => {
          const r = el.getBoundingClientRect();
          return move.clientX >= r.left && move.clientX <= r.right && move.clientY >= r.top && move.clientY <= r.bottom;
        });
        if (!targetEl || !snapshot) return;
        const targetId = targetEl.dataset.pageCell;
        if (!targetId || targetId === page.id) return;
        const fromIdx = snapshot.board.pages.findIndex((p) => p.id === page.id);
        const toIdx = snapshot.board.pages.findIndex((p) => p.id === targetId);
        if (fromIdx >= 0 && toIdx >= 0 && fromIdx !== toIdx) {
          try {
            const board = await adapter.reorderPages(fromIdx, toIdx);
            if (snapshot) snapshot.board = board;
            renderPageNav();
          } catch {
            // ignore concurrent reorder
          }
        }
      };
      const onUp = () => {
        window.removeEventListener("pointermove", onMove);
        window.removeEventListener("pointerup", onUp);
        window.removeEventListener("pointercancel", onUp);
        try {
          if (cell.hasPointerCapture(down.pointerId)) cell.releasePointerCapture(down.pointerId);
        } catch {
          // ignore
        }
        cell.removeAttribute("data-dragging");
        setTimeout(() => {
          didDrag = false;
        }, 0);
      };
      window.addEventListener("pointermove", onMove);
      window.addEventListener("pointerup", onUp);
      window.addEventListener("pointercancel", onUp);
    });

    cell.addEventListener("click", async () => {
      if (didDrag || pageGridEditMode || pageGridRenamingId === page.id) return;
      const navSnap = capturePageNavSnapshot();
      viewMode = "chalkboard";
      if (snapshot) snapshot.board.activePageId = page.id;
      pageGridOpen = false;
      renderAll();
      playPageNavMotion(navSnap, page.id);
      try {
        suppressSSERefreshUntil = Date.now() + 350;
        const board = await adapter.setActivePage(page.id);
        if (snapshot) snapshot.board = board;
      } catch (err) {
        showToast(String(err));
      }
    });

    cell.addEventListener("dblclick", (e) => {
      e.stopPropagation();
      if (didDrag) return;
      pageGridRenamingId = page.id;
      renderPageNav();
    });

    cells.appendChild(cell);
  }

  const bar = document.createElement("div");
  bar.className = "page-grid-bar";
  bar.setAttribute("data-page-grid-actions", "");

  const addBtn = document.createElement("button");
  addBtn.type = "button";
  addBtn.className = "page-grid-action";
  addBtn.setAttribute("data-page-grid-add", "");
  addBtn.innerHTML = `${plusIcon()}<span>新建页面</span>`;
  addBtn.addEventListener("click", async () => {
    try {
      const nextNum = (snapshot?.board.pages.length ?? 1) + 1;
      const res = await adapter.createPage(`页面 ${nextNum}`);
      viewMode = "chalkboard";
      if (snapshot) snapshot.board = res.board;
      renderAll();
    } catch (err) {
      showToast(String(err));
    }
  });

  const editBtn = document.createElement("button");
  editBtn.type = "button";
  editBtn.className = "page-grid-action";
  editBtn.setAttribute("data-page-grid-edit", "");
  editBtn.setAttribute("aria-pressed", pageGridEditMode ? "true" : "false");
  editBtn.textContent = pageGridEditMode ? "完成" : "编辑";
  editBtn.addEventListener("click", () => {
    pageGridEditMode = !pageGridEditMode;
    renderPageNav();
  });

  bar.append(addBtn, editBtn);
  grid.append(cells, bar);
  return grid;
}

/* ─── Exact Hana Chalkboard Avoidance, Lift & FLIP Engine ──────────────────── */

interface FrozenSlot {
  el: HTMLElement;
  childId: string;
  start: number;
  size: number;
  crossStart: number;
  crossSize: number;
}

interface FrozenContainer {
  nodeId: string;
  horizontal: boolean;
  slots: FrozenSlot[];
}

function captureFrozenContainer(splitId: string, childOrder: readonly string[]): FrozenContainer | null {
  const group = mainStageEl.querySelector<HTMLElement>(`[data-layout-node-id="${CSS.escape(splitId)}"]`);
  if (!group) return null;
  const horizontal = group.dataset.layoutOrientation !== "column";
  const slots: FrozenSlot[] = [];
  for (const childId of childOrder) {
    const el = mainStageEl.querySelector<HTMLElement>(
      `[data-layout-panel-node-id="${CSS.escape(splitId)}"][data-layout-panel-child-id="${CSS.escape(childId)}"]`,
    );
    if (!el) return null;
    const rect = el.getBoundingClientRect();
    slots.push({
      el,
      childId,
      start: horizontal ? rect.left : rect.top,
      size: horizontal ? rect.width : rect.height,
      crossStart: horizontal ? rect.top : rect.left,
      crossSize: horizontal ? rect.height : rect.width,
    });
  }
  return slots.length > 0 ? { nodeId: splitId, horizontal, slots } : null;
}

function frozenInsertionIndex(fc: FrozenContainer, fromIndex: number, x: number, y: number): number | null {
  const p = fc.horizontal ? x : y;
  let raw = fc.slots.length;
  for (let i = 0; i < fc.slots.length; i++) {
    const s = fc.slots[i];
    if (p < s.start + s.size / 2) {
      raw = i;
      break;
    }
  }
  if (raw === fromIndex || raw === fromIndex + 1) return null;
  return raw > fromIndex ? raw - 1 : raw;
}

function frozenCenterSlotIndex(fc: FrozenContainer, x: number, y: number): number {
  for (let i = 0; i < fc.slots.length; i++) {
    const s = fc.slots[i];
    const rect = fc.horizontal
      ? { left: s.start, top: s.crossStart, width: s.size, height: s.crossSize }
      : { left: s.crossStart, top: s.start, width: s.crossSize, height: s.size };
    if (
      Math.abs(x - (rect.left + rect.width / 2)) <= centerHalf(rect.width) &&
      Math.abs(y - (rect.top + rect.height * CENTER_VERTICAL_ANCHOR)) <= centerHalf(rect.height)
    ) {
      return i;
    }
  }
  return -1;
}

function frozenCrossEdgeSlotIndex(fc: FrozenContainer, x: number, y: number): number {
  const main = fc.horizontal ? x : y;
  const cross = fc.horizontal ? y : x;
  for (let i = 0; i < fc.slots.length; i++) {
    const s = fc.slots[i];
    if (main < s.start || main > s.start + s.size) continue;
    if (cross < s.crossStart || cross > s.crossStart + s.crossSize) continue;
    const crossInset = Math.min(s.crossSize * 0.3, 48);
    if (cross < s.crossStart + crossInset || cross > s.crossStart + s.crossSize - crossInset) {
      return i;
    }
  }
  return -1;
}

function frozenCrossEdgeZone(fc: FrozenContainer, slotIndex: number, x: number, y: number): DropEdge {
  const s = fc.slots[slotIndex];
  const cross = fc.horizontal ? y : x;
  const nearStart = cross < s.crossStart + s.crossSize / 2;
  if (fc.horizontal) return nearStart ? "top" : "bottom";
  return nearStart ? "left" : "right";
}

function frozenPhysicalRect(fc: FrozenContainer, slotIndex: number): LayoutRect {
  const s = fc.slots[slotIndex];
  return fc.horizontal
    ? { left: s.start, top: s.crossStart, width: s.size, height: s.crossSize }
    : { left: s.crossStart, top: s.start, width: s.crossSize, height: s.size };
}

function captureCardFlipRects(): Map<string, DOMRect> {
  const rects = new Map<string, DOMRect>();
  mainStageEl.querySelectorAll<HTMLElement>(".cb-card-shell[data-card-id]").forEach((el) => {
    const id = el.dataset.cardId;
    if (!id) return;
    const r = el.getBoundingClientRect();
    if (r.width > 0 && r.height > 0) rects.set(id, r);
  });
  return rects;
}

function playCardFlipTransitions(oldRects: Map<string, DOMRect>): void {
  if (prefersReducedMotion() || oldRects.size === 0) return;
  const motion = readChalkboardMotionTokens();
  mainStageEl.querySelectorAll<HTMLElement>(".cb-card-shell[data-card-id]").forEach((el) => {
    const id = el.dataset.cardId;
    if (!id || typeof el.animate !== "function") return;
    const oldRect = oldRects.get(id);
    if (!oldRect) return;
    const next = el.getBoundingClientRect();
    if (next.width === 0 || next.height === 0) return;
    const dx = oldRect.left - next.left;
    const dy = oldRect.top - next.top;
    const sx = oldRect.width / next.width;
    const sy = oldRect.height / next.height;
    const moved = Math.abs(dx) > 0.5 || Math.abs(dy) > 0.5;
    const resized = Math.abs(sx - 1) > 0.005 || Math.abs(sy - 1) > 0.005;
    if (!moved && !resized) return;
    const dist = Math.max(
      Math.hypot(dx, dy),
      Math.hypot(oldRect.left + oldRect.width / 2 - (next.left + next.width / 2), oldRect.top + oldRect.height / 2 - (next.top + next.height / 2)),
    );
    const duration = moved ? chalkboardFlipDurationForDistance(dist, motion) : motion.flipResizeMs;
    el.animate(
      [
        { transformOrigin: "top left", transform: `translate(${dx}px, ${dy}px) scale(${sx}, ${sy})` },
        { transformOrigin: "top left", transform: "none" },
      ],
      { duration, easing: motion.returnEaseCss },
    );
  });
}

function showDropIndicator(rect: LayoutRect, zone: DropZone, mode: "split" | "merge" | "surface"): void {
  dropIndicatorEl.style.left = `${rect.left}px`;
  dropIndicatorEl.style.top = `${rect.top}px`;
  dropIndicatorEl.style.width = `${rect.width}px`;
  dropIndicatorEl.style.height = `${rect.height}px`;
  dropIndicatorEl.setAttribute("data-edge", zone);
  dropIndicatorEl.setAttribute("data-drop-mode", mode);
  dropIndicatorEl.setAttribute("data-drop-state", "allowed");
  dropIndicatorEl.hidden = false;
}

function hideDropIndicator(): void {
  dropIndicatorEl.hidden = true;
}

function clearLiftStyles(shellEl: HTMLElement): void {
  cancelElementAnimations(shellEl);
  const s = shellEl.style;
  s.position = "";
  s.left = "";
  s.top = "";
  s.width = "";
  s.height = "";
  s.margin = "";
  s.zIndex = "";
  s.pointerEvents = "";
  s.willChange = "";
  s.transition = "";
  s.boxShadow = "";
  s.transform = "";
  shellEl.removeAttribute("data-lifted");
  shellEl.removeAttribute("data-lift-intro");
  document.body.style.cursor = "";
}

function returnLiftToOrigin(shellEl: HTMLElement, offset: { x: number; y: number }): void {
  shellEl.removeAttribute("data-lift-intro");
  document.body.style.cursor = "";
  const transform = shellEl.style.transform || "none";
  const boxShadow = shellEl.style.boxShadow || LIFTED_CARD_SHADOW;
  cancelElementAnimations(shellEl);
  if (transform === "none" || typeof shellEl.animate !== "function" || prefersReducedMotion()) {
    clearLiftStyles(shellEl);
    return;
  }
  const motion = readChalkboardMotionTokens();
  const duration = chalkboardLiftReturnDurationForDistance(Math.hypot(offset.x, offset.y), motion);
  const anim = shellEl.animate(
    [
      { transform, boxShadow },
      { transform: "none", boxShadow: "0 0 0 rgba(0, 0, 0, 0)" },
    ],
    { duration, easing: motion.returnEaseCss, fill: "forwards" },
  );
  returnAnimations.set(shellEl, anim);
  const done = () => {
    if (returnAnimations.get(shellEl) !== anim) return;
    returnAnimations.delete(shellEl);
    anim.onfinish = null;
    anim.oncancel = null;
    try {
      anim.cancel();
    } catch {
      // ignore
    }
    clearLiftStyles(shellEl);
  };
  anim.onfinish = done;
  anim.oncancel = done;
}

/* ─── Mode A: Multi-Page Live Infinity Chalkboard ──────────────────────────── */

function renderChalkboardView(): void {
  clearChalkboardCleanups();
  mainStageEl.innerHTML = "";
  if (!snapshot) return;

  const activePage = getActivePage(snapshot.board);
  if (!activePage) return;

  const byId = indexCards(snapshot.cards);

  if (!activePage.root) {
    const wrap = document.createElement("div");
    wrap.className = "sheet-wrap";
    const sheet = document.createElement("div");
    sheet.className = "sheet";
    const empty = document.createElement("div");
    empty.className = "board-empty";
    empty.innerHTML = `
      <div class="board-empty-icon">${layersEmptyIcon()}</div>
      <p class="board-empty-text">当前黑板页还没有卡片</p>
      <div class="board-empty-actions">
        <button class="hana-btn" id="btn-empty-collection" type="button">从收藏添加卡片</button>
        <button class="hana-btn hana-btn--primary" id="btn-empty-sample" type="button">铸一张示例卡片</button>
      </div>
    `;
    empty.querySelector("#btn-empty-collection")?.addEventListener("click", () => {
      viewMode = "collection";
      renderAll();
    });
    empty.querySelector("#btn-empty-sample")?.addEventListener("click", async () => {
      try {
        await adapter.mintSampleCard(activePage.id);
        showToast("已铸造示例卡片");
        await refresh();
      } catch (err) {
        showToast(String(err));
      }
    });
    sheet.appendChild(empty);
    wrap.appendChild(sheet);
    mainStageEl.appendChild(wrap);
    return;
  }

  const stage = document.createElement("div");
  stage.className = "cb-stage";
  stage.setAttribute("data-chalkboard-canvas", "");
  stage.appendChild(renderLayoutNode(activePage, activePage.root, byId));
  mainStageEl.appendChild(stage);
}

function renderLayoutNode(
  page: BoardPage,
  node: LayoutNode,
  byId: Map<string, CardSummary>,
): HTMLElement {
  if (node.kind === "slot") {
    return renderSlotNode(page, node, byId);
  }
  return renderSplitNode(page, node, byId);
}

function renderSplitNode(
  page: BoardPage,
  split: SplitNode,
  byId: Map<string, CardSummary>,
): HTMLElement {
  const isRow = split.kind === "row";
  const el = document.createElement("div");
  el.className = `cb-split ${isRow ? "cb-split--row" : "cb-split--column"}`;
  el.dataset.splitId = split.id;
  el.setAttribute("data-layout-node-id", split.id);
  el.setAttribute("data-layout-orientation", split.kind);

  const weights = split.children.map((_, idx) => {
    const w = split.weights?.[idx];
    return typeof w === "number" && w > 0 ? w : 1;
  });

  const childEls: HTMLElement[] = [];

  for (let i = 0; i < split.children.length; i++) {
    const childNode = split.children[i];
    const childWrap = document.createElement("div");
    childWrap.className = "cb-child";
    childWrap.style.flexGrow = String(weights[i]);
    childWrap.setAttribute("data-layout-panel-node-id", split.id);
    childWrap.setAttribute("data-layout-panel-child-id", childNode.id);
    childWrap.appendChild(renderLayoutNode(page, childNode, byId));
    childEls.push(childWrap);
    el.appendChild(childWrap);

    if (i < split.children.length - 1) {
      const sep = document.createElement("div");
      sep.className = `cb-sep ${isRow ? "cb-sep--row" : "cb-sep--column"}`;
      sep.title = "拖动调整比例，双击均分";
      bindSeparatorResize(sep, page, split, i, childEls, weights);
      el.appendChild(sep);
    }
  }

  return el;
}

function bindSeparatorResize(
  sep: HTMLElement,
  page: BoardPage,
  split: SplitNode,
  sepIndex: number,
  childEls: HTMLElement[],
  initialWeights: number[],
): void {
  const isRow = split.kind === "row";

  sep.addEventListener("dblclick", async (e) => {
    e.preventDefault();
    e.stopPropagation();
    const nextRoot = resetSplitWeights(page.root, split.id);
    try {
      const board = await adapter.savePageLayout(page.id, nextRoot);
      if (snapshot) snapshot.board = board;
      renderAll();
    } catch (err) {
      showToast(String(err));
    }
  });

  sep.addEventListener("pointerdown", (e) => {
    if (e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();

    const elA = childEls[sepIndex];
    const elB = childEls[sepIndex + 1];
    if (!elA || !elB) return;

    const rectA = elA.getBoundingClientRect();
    const rectB = elB.getBoundingClientRect();
    const startPos = isRow ? e.clientX : e.clientY;
    const sizeA = isRow ? rectA.width : rectA.height;
    const sizeB = isRow ? rectB.width : rectB.height;
    const combinedPx = sizeA + sizeB;
    if (combinedPx <= 20) return;

    const currentWeights = childEls.map((c, idx) => {
      const parsed = Number.parseFloat(c.style.flexGrow);
      return Number.isFinite(parsed) && parsed > 0 ? parsed : initialWeights[idx] ?? 1;
    });
    const wA = currentWeights[sepIndex];
    const wB = currentWeights[sepIndex + 1];
    const sumW = wA + wB;
    const minW = Math.max(0.15, sumW * (120 / combinedPx));

    try {
      sep.setPointerCapture(e.pointerId);
    } catch {
      // synthetic events may not have active pointer id
    }
    sep.classList.add("is-active");
    setInteracting(true);

    let latestA = wA;
    let latestB = wB;

    const onMove = (ev: PointerEvent) => {
      const delta = (isRow ? ev.clientX : ev.clientY) - startPos;
      const fracA = (sizeA + delta) / combinedPx;
      latestA = Math.min(sumW - minW, Math.max(minW, fracA * sumW));
      latestB = sumW - latestA;
      elA.style.flexGrow = String(latestA);
      elB.style.flexGrow = String(latestB);
    };

    const onUp = async () => {
      sep.removeEventListener("pointermove", onMove);
      sep.removeEventListener("pointerup", onUp);
      sep.removeEventListener("pointercancel", onUp);
      sep.classList.remove("is-active");

      const nextWeights = [...currentWeights];
      nextWeights[sepIndex] = latestA;
      nextWeights[sepIndex + 1] = latestB;

      const nextRoot = updateSplitWeights(page.root, split.id, nextWeights);
      if (snapshot) {
        const p = snapshot.board.pages.find((pg) => pg.id === page.id);
        if (p) p.root = nextRoot;
      }
      suppressSSERefreshUntil = Date.now() + 450;
      setInteracting(false);
      try {
        const board = await adapter.savePageLayout(page.id, nextRoot);
        if (snapshot) snapshot.board = board;
      } catch (err) {
        showToast(String(err));
      }
    };

    sep.addEventListener("pointermove", onMove);
    sep.addEventListener("pointerup", onUp);
    sep.addEventListener("pointercancel", onUp);
  });
}

function openPageDotMenu(x: number, y: number, page: BoardPage): void {
  if (!snapshot) return;
  const canDelete = snapshot.board.pages.length > 1 && page.id !== "home";
  openHanaContextMenu(x, y, [
    {
      label: "重命名页面…",
      onSelect: async () => {
        const nextName = await openHanaInlinePrompt({
          x,
          y,
          title: "重命名黑板页面",
          initialValue: page.name,
          placeholder: "输入页面名称",
        });
        if (!nextName || nextName === page.name) return;
        try {
          const board = await adapter.renamePage(page.id, nextName);
          if (snapshot) snapshot.board = board;
          renderAll();
        } catch (err) {
          showToast(String(err));
        }
      },
    },
    {
      label: "新建黑板页面",
      icon: plusIcon(),
      onSelect: async () => {
        try {
          const res = await adapter.createPage("");
          if (snapshot) snapshot.board = res.board;
          viewMode = "chalkboard";
          renderAll();
        } catch (err) {
          showToast(String(err));
        }
      },
    },
    { kind: "sep" },
    {
      label: "删除此页",
      icon: closeIcon(),
      danger: true,
      disabled: !canDelete,
      onSelect: async () => {
        if (!canDelete) return;
        try {
          const board = await adapter.deletePage(page.id);
          if (snapshot) snapshot.board = board;
          renderAll();
        } catch (err) {
          showToast(String(err));
        }
      },
    },
  ]);
}

function openStageBackgroundMenu(x: number, y: number): void {
  const activePage = snapshot ? getActivePage(snapshot.board) : null;
  openHanaContextMenu(x, y, [
    {
      label: "新建黑板页面",
      icon: plusIcon(),
      onSelect: async () => {
        try {
          const res = await adapter.createPage("");
          if (snapshot) snapshot.board = res.board;
          viewMode = "chalkboard";
          renderAll();
        } catch (err) {
          showToast(String(err));
        }
      },
    },
    {
      label: viewMode === "chalkboard" ? "打开收藏陈列" : "返回黑板桌面",
      icon: collectionIcon(),
      onSelect: () => {
        viewMode = viewMode === "chalkboard" ? "collection" : "chalkboard";
        renderAll();
      },
    },
    {
      label: "铸一张示例卡片",
      icon: boardAddIcon(),
      onSelect: async () => {
        try {
          await adapter.mintSampleCard(activePage?.id);
          showToast("已铸造示例卡片");
          await refresh();
        } catch (err) {
          showToast(String(err));
        }
      },
    },
    { kind: "sep" },
    {
      label: "打开配方商店",
      onSelect: () => {
        void adapter.openStore("recipes");
      },
    },
  ]);
}

function openChalkboardCardMenu(x: number, y: number, page: BoardPage, card: CardSummary): void {
  if (!snapshot) return;
  const otherPages = snapshot.board.pages.filter((p) => p.id !== page.id);
  const items: HanaMenuEntry[] = [
    {
      label: "弹出为独立窗口",
      icon: pictureInPicture2Icon(14),
      onSelect: async () => {
        try {
          await adapter.detachCard(card.cardId);
          showToast("已弹出独立窗口");
        } catch (err) {
          showToast(String(err));
        }
      },
    },
    {
      label: card.pinned ? "取消收藏" : "收藏",
      icon: card.pinned ? starCheckIcon() : starIcon(),
      checked: card.pinned,
      onSelect: async () => {
        try {
          await adapter.setCardKept(card.cardId, !card.pinned);
          await refresh();
        } catch (err) {
          showToast(String(err));
        }
      },
    },
    { kind: "sep" },
  ];

  if (otherPages.length > 0) {
    items.push({ kind: "label", text: "移至其他页面" });
    for (const target of otherPages.slice(0, 5)) {
      items.push({
        label: `移至「${target.name}」`,
        onSelect: async () => {
          try {
            const board = await adapter.moveCardToPage(card.cardId, page.id, target.id);
            if (snapshot) snapshot.board = board;
            renderAll();
            showToast(`已移至「${target.name}」`);
          } catch (err) {
            showToast(String(err));
          }
        },
      });
    }
  }
  items.push({
    label: "移至新建页面",
    icon: plusIcon(),
    onSelect: async () => {
      try {
        const res = await adapter.createPageWithCard(card.cardId, page.id, "");
        if (snapshot) snapshot.board = res.board;
        renderAll();
        showToast(`已移至「${res.page.name}」`);
      } catch (err) {
        showToast(String(err));
      }
    },
  });

  items.push(
    { kind: "sep" },
    {
      label: "收起至收藏陈列",
      icon: putAwayIcon(),
      onSelect: async () => {
        const flipBefore = captureCardFlipRects();
        try {
          const board = await adapter.removeCardFromPage(page.id, card.cardId);
          if (snapshot) snapshot.board = board;
          renderAll();
          playCardFlipTransitions(flipBefore);
          showToast("已收起至收藏陈列");
        } catch (err) {
          showToast(String(err));
        }
      },
    },
    {
      label: "删除卡片",
      icon: closeIcon(),
      danger: true,
      onSelect: async () => {
        const flipBefore = captureCardFlipRects();
        try {
          await adapter.deleteCard(card.cardId);
          await refresh();
          playCardFlipTransitions(flipBefore);
        } catch (err) {
          showToast(String(err));
        }
      },
    },
  );

  openHanaContextMenu(x, y, items);
}

function openCollectionTileMenu(x: number, y: number, card: CardSummary, folderId: string): void {
  const items: HanaMenuEntry[] = [
    {
      label: "放到当前黑板页",
      icon: boardAddIcon(),
      onSelect: () => sendCardToActiveChalkboard(card.cardId),
    },
    {
      label: "弹出为独立窗口",
      icon: pictureInPicture2Icon(14),
      onSelect: async () => {
        try {
          await adapter.detachCard(card.cardId);
          showToast("已弹出独立窗口");
        } catch (err) {
          showToast(String(err));
        }
      },
    },
    {
      label: card.pinned ? "取消收藏" : "收藏",
      icon: card.pinned ? starCheckIcon() : starIcon(),
      checked: card.pinned,
      onSelect: async () => {
        try {
          await adapter.setCardKept(card.cardId, !card.pinned);
          await refresh();
        } catch (err) {
          showToast(String(err));
        }
      },
    },
  ];
  if (folderId) {
    items.push({
      label: "移出堆叠",
      onSelect: async () => {
        try {
          const board = await adapter.moveCard(card.cardId, "", 0);
          if (snapshot) snapshot.board = board;
          renderAll();
          showToast("已移出堆叠");
        } catch (err) {
          showToast(String(err));
        }
      },
    });
  }
  items.push(
    { kind: "sep" },
    {
      label: "删除卡片",
      icon: closeIcon(),
      danger: true,
      onSelect: async () => {
        try {
          await adapter.deleteCard(card.cardId);
          await refresh();
        } catch (err) {
          showToast(String(err));
        }
      },
    },
  );
  openHanaContextMenu(x, y, items);
}

function openFolderPileMenu(x: number, y: number, folder: BoardFolder): void {
  openHanaContextMenu(x, y, [
    {
      label: folder.collapsed ? "展开堆叠" : "收起为堆叠",
      onSelect: async () => {
        const before = captureRects(mainStageEl, "[data-card-id]", "data-card-id");
        try {
          const board = await adapter.setFolderCollapsed(folder.id, !folder.collapsed);
          if (snapshot) snapshot.board = board;
          renderAll();
          animateSpringFlip(mainStageEl, "[data-card-id]", "data-card-id", before);
        } catch (err) {
          showToast(String(err));
        }
      },
    },
    {
      label: "重命名堆叠…",
      onSelect: async () => {
        const nextName = await openHanaInlinePrompt({
          x,
          y,
          title: "重命名堆叠",
          initialValue: folder.name,
          placeholder: "输入堆叠名称",
        });
        if (!nextName || nextName === folder.name) return;
        try {
          const board = await adapter.renameFolder(folder.id, nextName);
          if (snapshot) snapshot.board = board;
          renderAll();
        } catch (err) {
          showToast(String(err));
        }
      },
    },
    { kind: "sep" },
    {
      label: "解散堆叠",
      icon: closeIcon(),
      danger: true,
      onSelect: async () => {
        try {
          const board = await adapter.deleteFolder(folder.id);
          if (snapshot) snapshot.board = board;
          renderAll();
          showToast("已解散堆叠");
        } catch (err) {
          showToast(String(err));
        }
      },
    },
  ]);
}

document.addEventListener("contextmenu", (ev) => {
  const target = ev.target as HTMLElement | null;
  if (target?.closest('input, textarea, [contenteditable="true"]')) return;
  if (target?.closest(".hana-menu, .cb-card-shell, .page-dot, .card-tile-wrap, .pile-wrap, .folder-expanded")) return;
  ev.preventDefault();
  openStageBackgroundMenu(ev.clientX, ev.clientY);
});

function renderSlotNode(
  page: BoardPage,
  slot: SlotNode,
  byId: Map<string, CardSummary>,
): HTMLElement {
  const slotWrap = document.createElement("div");
  slotWrap.className = "cb-slot";
  slotWrap.dataset.slotId = slot.id;

  const cards = slot.cardIds.map((id) => byId.get(id)).filter((c): c is CardSummary => Boolean(c));
  const activeCard = cards.find((c) => c.cardId === slot.activeCardId) ?? cards[0] ?? null;

  const shell = document.createElement("section");
  shell.className = "cb-card-shell";
  shell.dataset.slotId = slot.id;

  if (!activeCard) {
    slotWrap.appendChild(shell);
    return slotWrap;
  }

  shell.dataset.cardId = activeCard.cardId;
  shell.addEventListener("contextmenu", (ev) => {
    ev.preventDefault();
    ev.stopPropagation();
    openChalkboardCardMenu(ev.clientX, ev.clientY, page, activeCard);
  });

  const head = document.createElement("header");
  head.className = "cb-card-head";

  const grabberHit = document.createElement("div");
  grabberHit.className = "cb-grabber-hit";
  grabberHit.title = `${activeCard.title || "卡片"} · 拖动排列或右键菜单`;
  const grabber = document.createElement("div");
  grabber.className = "cb-grabber";
  grabber.setAttribute("aria-hidden", "true");
  grabberHit.appendChild(grabber);
  head.appendChild(grabberHit);

  if (cards.length > 1) {
    const tabs = document.createElement("div");
    tabs.className = "cb-slot-tabs";
    for (const c of cards) {
      const tabBtn = document.createElement("button");
      tabBtn.type = "button";
      tabBtn.className = `cb-slot-tab${c.cardId === activeCard.cardId ? " cb-slot-tab--active" : ""}`;
      const tabAvatar = createAgentAvatarImg(c.sourceClient, 15);
      if (tabAvatar) tabBtn.appendChild(tabAvatar);
      const tabText = document.createElement("span");
      tabText.className = "cb-slot-tab-label";
      tabText.textContent = c.title || "未命名卡片";
      tabBtn.appendChild(tabText);
      const meta = resolveSourceAgentMeta(c.sourceClient);
      tabBtn.title = meta ? `来自 ${meta.label} · 点击切换；拖动可拆出拼贴` : "点击切换；拖动可拆出拼贴";
      bindHanaCardDrag(tabBtn, shell, page, slot, c, async () => {
        if (c.cardId === activeCard.cardId) return;
        const nextRoot = setSlotActiveCard(page.root, slot.id, c.cardId);
        try {
          const board = await adapter.savePageLayout(page.id, nextRoot);
          if (snapshot) snapshot.board = board;
          renderAll();
        } catch (err) {
          showToast(String(err));
        }
      });
      tabs.appendChild(tabBtn);
    }
    head.appendChild(tabs);
  } else {
    const meta = resolveSourceAgentMeta(activeCard.sourceClient);
    if (meta) {
      const badge = document.createElement("span");
      badge.className = "cb-card-provenance";
      badge.title = `来自 ${meta.label} · ${activeCard.title || "卡片"}`;
      const img = createAgentAvatarImg(activeCard.sourceClient, 18);
      if (img) badge.appendChild(img);
      head.appendChild(badge);
    }
  }

  bindHanaCardDrag(grabberHit, shell, page, slot, activeCard);

  const actions = document.createElement("div");
  actions.className = "cb-card-actions";
  actions.addEventListener("pointerdown", (e) => e.stopPropagation());

  const detachBtn = document.createElement("button");
  detachBtn.type = "button";
  detachBtn.className = "chrome-btn";
  detachBtn.title = "弹出为独立窗口";
  detachBtn.setAttribute("aria-label", "弹出为独立窗口");
  detachBtn.innerHTML = pictureInPicture2Icon(14);
  detachBtn.addEventListener("click", async (e) => {
    e.stopPropagation();
    try {
      await adapter.detachCard(activeCard.cardId);
      showToast("已弹出独立窗口");
    } catch (err) {
      showToast(String(err));
    }
  });

  const keepBtn = document.createElement("button");
  keepBtn.type = "button";
  keepBtn.className = "chrome-btn";
  keepBtn.setAttribute("aria-pressed", activeCard.pinned ? "true" : "false");
  keepBtn.title = activeCard.pinned ? "取消收藏" : "收藏";
  keepBtn.setAttribute("aria-label", keepBtn.title);
  keepBtn.innerHTML = activeCard.pinned ? starCheckIcon() : starIcon();
  keepBtn.addEventListener("click", async (e) => {
    e.stopPropagation();
    try {
      await adapter.setCardKept(activeCard.cardId, !activeCard.pinned);
      await refresh();
    } catch (err) {
      showToast(String(err));
    }
  });

  const putAwayBtn = document.createElement("button");
  putAwayBtn.type = "button";
  putAwayBtn.className = "chrome-btn";
  putAwayBtn.title = "收起（保留在收藏陈列）";
  putAwayBtn.setAttribute("aria-label", "收起");
  putAwayBtn.innerHTML = putAwayIcon();
  putAwayBtn.addEventListener("click", async (e) => {
    e.stopPropagation();
    const flipBefore = captureCardFlipRects();
    try {
      const board = await adapter.removeCardFromPage(page.id, activeCard.cardId);
      if (snapshot) snapshot.board = board;
      renderAll();
      playCardFlipTransitions(flipBefore);
      showToast("已收起至收藏陈列");
    } catch (err) {
      showToast(String(err));
    }
  });

  const delBtn = document.createElement("button");
  delBtn.type = "button";
  delBtn.className = "chrome-btn chrome-btn--danger";
  delBtn.title = "删除卡片";
  delBtn.setAttribute("aria-label", "删除卡片");
  delBtn.innerHTML = closeIcon();
  delBtn.addEventListener("click", async (e) => {
    e.stopPropagation();
    const flipBefore = captureCardFlipRects();
    try {
      await adapter.deleteCard(activeCard.cardId);
      await refresh();
      playCardFlipTransitions(flipBefore);
    } catch (err) {
      showToast(String(err));
    }
  });

  actions.append(detachBtn, keepBtn, putAwayBtn, delBtn);
  head.appendChild(actions);

  const body = document.createElement("div");
  body.className = "cb-card-body";

  const iframe = document.createElement("iframe");
  iframe.className = "cb-card-frame";
  iframe.setAttribute("sandbox", "allow-scripts allow-forms");
  iframe.src = activeCard.embedUrl;
  body.appendChild(iframe);
  chalkboardCleanups.push(
    bindCardIframeBridge(iframe, activeCard.cardId, adapter, {
      onContextMenu: (pos) => openChalkboardCardMenu(pos.clientX, pos.clientY, page, activeCard),
    }),
  );

  shell.append(body, head);
  slotWrap.appendChild(shell);
  return slotWrap;
}

type DragOutcome =
  | { kind: "none" }
  | { kind: "reorder"; splitId: string; childId: string; toIndex: number }
  | { kind: "drop"; targetSlotId: string; zone: DropZone }
  | { kind: "surface-edge"; edge: DropEdge }
  | { kind: "page-target"; pageId: string }
  | { kind: "page-create" };

function bindHanaCardDrag(
  handleEl: HTMLElement,
  shellEl: HTMLElement,
  page: BoardPage,
  sourceSlot: SlotNode,
  card: CardSummary,
  onClickWithoutDrag?: () => void,
): void {
  handleEl.addEventListener("pointerdown", (down) => {
    if (down.button !== 0) return;
    if (handleEl.classList.contains("cb-card-head")) {
      const target = down.target as HTMLElement | null;
      if (target?.closest(".cb-slot-tab, .cb-card-actions, button")) return;
    }
    down.preventDefault();
    down.stopPropagation();
    window.getSelection()?.removeAllRanges();
    if (activePointerDragCancel) {
      activePointerDragCancel();
    }
    if (returnAnimations.has(shellEl) || shellEl.hasAttribute("data-lifted")) {
      clearLiftStyles(shellEl);
    }
    try {
      handleEl.setPointerCapture(down.pointerId);
    } catch {
      // Synthetic pointer events may not support capture.
    }
    setInteracting(true);

    const startX = down.clientX;
    const startY = down.clientY;
    let lifted = false;
    let hasAppliedInitialMove = false;
    let finished = false;
    let originRect: DOMRect | null = null;
    let grabDX = 0;
    let grabDY = 0;
    let smoother: DragPointerSmoother | null = null;
    let visualOffset = { x: 0, y: 0 };
    let frozen: FrozenContainer | null = null;
    let fromIndex = -1;
    let movedEls: HTMLElement[] = [];
    let activeReorderKey: string | null = null;
    let outcome: DragOutcome = { kind: "none" };
    let targetSlots: Array<{ slotId: string; rect: LayoutRect }> = [];
    let canvasRect: LayoutRect | null = null;

    const applyAvoidance = (toIndex: number) => {
      if (!frozen || prefersReducedMotion()) return;
      const key = `${frozen.nodeId}:${fromIndex}:${toIndex}`;
      if (activeReorderKey === key) return;
      const order = frozen.slots.map((_, i) => i);
      const reordered = [...order];
      const [item] = reordered.splice(fromIndex, 1);
      reordered.splice(toIndex, 0, item);

      const motion = readChalkboardMotionTokens();
      const nextMoved: HTMLElement[] = [];
      reordered.forEach((memberIndex, slotIndex) => {
        if (memberIndex === fromIndex) return;
        const member = frozen!.slots[memberIndex];
        let start = frozen!.slots[0].start;
        for (let i = 0; i < slotIndex; i++) {
          const occ = frozen!.slots[reordered[i]];
          const gap =
            i + 1 < frozen!.slots.length
              ? frozen!.slots[i + 1].start - (frozen!.slots[i].start + frozen!.slots[i].size)
              : 0;
          start += occ.size + gap;
        }
        const delta = start - member.start;
        if (Math.abs(delta) < 0.5) {
          member.el.style.transform = "";
          return;
        }
        const duration = chalkboardReorderDurationForDistance(Math.abs(delta), motion);
        member.el.style.transition = `transform ${duration}ms var(--chalkboard-motion-ease-return, ${motion.returnEaseCss})`;
        member.el.style.transform = frozen!.horizontal ? `translateX(${delta}px)` : `translateY(${delta}px)`;
        nextMoved.push(member.el);
      });
      for (const el of movedEls) {
        if (!nextMoved.includes(el)) el.style.transform = "";
      }
      movedEls = nextMoved;
      activeReorderKey = key;
    };

    const clearAvoidanceSmooth = () => {
      for (const el of movedEls) el.style.transform = "";
      movedEls = [];
      activeReorderKey = null;
    };

    const clearAvoidanceInstant = () => {
      for (const el of movedEls) {
        el.style.transition = "";
        el.style.transform = "";
      }
      movedEls = [];
      activeReorderKey = null;
    };

    const pickPageDrop = (px: number, py: number): boolean => {
      const navRect = pageNavEl.getBoundingClientRect();
      const near =
        px >= navRect.left - PAGE_PALETTE_PROXIMITY_PX &&
        px <= navRect.right + PAGE_PALETTE_PROXIMITY_PX &&
        py >= navRect.top - PAGE_PALETTE_PROXIMITY_PX &&
        py <= navRect.bottom + PAGE_PALETTE_PROXIMITY_PX;
      if (!near) {
        setPageDropPaletteUI(false, null);
        return false;
      }
      setPageDropPaletteUI(true, pageDropHoverId);
      const rNow = pageNavEl.getBoundingClientRect();
      const inside = px >= rNow.left && px <= rNow.right && py >= rNow.top && py <= rNow.bottom;

      const targets: Array<{ id: string; rect: DOMRect }> = [];
      pageNavEl.querySelectorAll<HTMLElement>("[data-layout-page-drop-target]").forEach((el) => {
        const id = el.dataset.layoutPageDropTarget;
        if (id) targets.push({ id, rect: el.getBoundingClientRect() });
      });
      const createEl = pageNavEl.querySelector<HTMLElement>("[data-layout-page-create-target]");
      if (createEl) targets.push({ id: PAGE_CREATE_TARGET_ID, rect: createEl.getBoundingClientRect() });

      let hit: string | null = null;
      for (const t of targets) {
        if (px >= t.rect.left && px <= t.rect.right && py >= t.rect.top && py <= t.rect.bottom) {
          hit = t.id;
          break;
        }
      }
      if (!hit && inside && targets.length > 0) {
        let bestDist = Infinity;
        for (const t of targets) {
          const cx = (t.rect.left + t.rect.right) / 2;
          const cy = (t.rect.top + t.rect.bottom) / 2;
          const d = (px - cx) ** 2 + (py - cy) ** 2;
          if (d < bestDist) {
            bestDist = d;
            hit = t.id;
          }
        }
      }
      if (!hit) {
        setPageDropPaletteUI(true, null);
        if (inside) {
          clearAvoidanceSmooth();
          hideDropIndicator();
          outcome = { kind: "none" };
          return true;
        }
        return false;
      }

      clearAvoidanceSmooth();
      hideDropIndicator();
      setPageDropPaletteUI(true, hit);
      if (hit === PAGE_CREATE_TARGET_ID) {
        outcome = { kind: "page-create" };
      } else if (hit === page.id) {
        outcome = { kind: "none" };
      } else {
        outcome = { kind: "page-target", pageId: hit };
      }
      return true;
    };

    const startLift = () => {
      lifted = true;
      setInteracting(true);
      pageGridOpen = false;
      originRect = shellEl.getBoundingClientRect();
      grabDX = startX - originRect.left;
      grabDY = startY - originRect.top;

      // Capture target slot rects before lifting
      targetSlots = [];
      mainStageEl.querySelectorAll<HTMLElement>(".cb-slot[data-slot-id]").forEach((el) => {
        const sid = el.dataset.slotId;
        if (!sid || (sid === sourceSlot.id && sourceSlot.cardIds.length === 1)) return;
        const r = el.getBoundingClientRect();
        targetSlots.push({ slotId: sid, rect: { left: r.left, top: r.top, width: r.width, height: r.height } });
      });

      const stageEl = mainStageEl.querySelector<HTMLElement>("[data-chalkboard-canvas]");
      if (stageEl) {
        const cr = stageEl.getBoundingClientRect();
        canvasRect = { left: cr.left, top: cr.top, width: cr.width, height: cr.height };
      }

      // Freeze parent container slots for live sibling avoidance
      if (sourceSlot.cardIds.length === 1) {
        const parentInfo = findNodeParent(page.root, sourceSlot.id);
        if (parentInfo && (parentInfo.parent.kind === "row" || parentInfo.parent.kind === "column")) {
          frozen = captureFrozenContainer(
            parentInfo.parent.id,
            parentInfo.parent.children.map((c) => c.id),
          );
          if (frozen) {
            fromIndex = frozen.slots.findIndex((s) => s.childId === sourceSlot.id);
          }
        }
      }

      // Lift the ACTUAL card shell (exact Hana layout-card-drag.ts lift())
      cancelElementAnimations(shellEl);
      const s = shellEl.style;
      s.position = "fixed";
      s.left = `${originRect.left}px`;
      s.top = `${originRect.top}px`;
      s.width = `${originRect.width}px`;
      s.height = `${originRect.height}px`;
      s.margin = "0";
      s.zIndex = "70";
      s.pointerEvents = "none";
      s.willChange = "transform";
      s.boxShadow = LIFTED_CARD_SHADOW;
      shellEl.setAttribute("data-lifted", "true");
      document.body.style.cursor = "grabbing";

      smoother = createDragPointerSmoother({
        onUpdate: (x, y) => {
          visualOffset = { x, y };
          shellEl.style.transform = `translate3d(${formatDragPx(x)}px, ${formatDragPx(y)}px, 0)`;
        },
      });
    };

    const onMove = (ev: PointerEvent) => {
      if (ev.pointerType === "mouse" && ev.buttons === 0) {
        void finish(false);
        return;
      }
      if (!lifted) {
        if (Math.hypot(ev.clientX - startX, ev.clientY - startY) < LIFT_THRESHOLD_PX) return;
        startLift();
      }
      if (!originRect || !smoother) return;

      const dx = ev.clientX - grabDX - originRect.left;
      const dy = ev.clientY - grabDY - originRect.top;
      if (!hasAppliedInitialMove || prefersReducedMotion()) {
        hasAppliedInitialMove = true;
        smoother.snap(dx, dy);
      } else {
        smoother.setTarget(dx, dy);
      }

      // 1. PageNavigator drop palette
      if (pickPageDrop(ev.clientX, ev.clientY)) return;

      // 2. Canvas outer edge (perpendicular to root axis)
      if (canvasRect && page.root) {
        const outerEdge = surfaceOuterEdgeMatch(canvasRect, ev.clientX, ev.clientY, page.root.kind);
        if (outerEdge) {
          clearAvoidanceSmooth();
          outcome = { kind: "surface-edge", edge: outerEdge };
          showDropIndicator(dropIndicatorRect(canvasRect, outerEdge), outerEdge, "surface");
          return;
        }
      }

      // 3. Same-container center merge OR cross-axis edge split
      if (frozen && fromIndex >= 0) {
        const centerIdx = frozenCenterSlotIndex(frozen, ev.clientX, ev.clientY);
        if (centerIdx >= 0 && centerIdx !== fromIndex) {
          const targetId = frozen.slots[centerIdx].childId;
          const targetSlot = targetSlots.find((t) => t.slotId === targetId);
          if (targetSlot) {
            clearAvoidanceSmooth();
            outcome = { kind: "drop", targetSlotId: targetSlot.slotId, zone: "center" };
            showDropIndicator(dropIndicatorRect(targetSlot.rect, "center"), "center", "merge");
            return;
          }
        }
        const crossIdx = frozenCrossEdgeSlotIndex(frozen, ev.clientX, ev.clientY);
        if (crossIdx >= 0 && crossIdx !== fromIndex) {
          const targetId = frozen.slots[crossIdx].childId;
          const targetSlot = targetSlots.find((t) => t.slotId === targetId);
          if (targetSlot) {
            clearAvoidanceSmooth();
            const edge = frozenCrossEdgeZone(frozen, crossIdx, ev.clientX, ev.clientY);
            outcome = { kind: "drop", targetSlotId: targetSlot.slotId, zone: edge };
            showDropIndicator(dropIndicatorRect(frozenPhysicalRect(frozen, crossIdx), edge), edge, "split");
            return;
          }
        }

        // 4. Same-container same-axis live reorder with sibling avoidance animation!
        const first = frozen.slots[0];
        const last = frozen.slots[frozen.slots.length - 1];
        const main = frozen.horizontal ? ev.clientX : ev.clientY;
        const cross = frozen.horizontal ? ev.clientY : ev.clientX;
        const outBy = Math.max(
          first.start - main,
          main - (last.start + last.size),
          first.crossStart - cross,
          cross - (last.crossStart + last.crossSize),
          0,
        );
        if (outBy <= STICKY_YIELD_MARGIN_PX) {
          const clampedMain = Math.min(Math.max(main, first.start), last.start + last.size - 1);
          const clampedCross = Math.min(Math.max(cross, first.crossStart), last.crossStart + last.crossSize - 1);
          const cx = frozen.horizontal ? clampedMain : clampedCross;
          const cy = frozen.horizontal ? clampedCross : clampedMain;
          const toIdx = frozenInsertionIndex(frozen, fromIndex, cx, cy);
          hideDropIndicator();
          if (toIdx === null) {
            clearAvoidanceSmooth();
            outcome = { kind: "none" };
          } else {
            applyAvoidance(toIdx);
            outcome = { kind: "reorder", splitId: frozen.nodeId, childId: sourceSlot.id, toIndex: toIdx };
          }
          return;
        }
      }

      // 5. Any other target slot on canvas (nested split or multi-tab tear-out)
      clearAvoidanceSmooth();
      for (const ts of targetSlots) {
        const r = ts.rect;
        if (ev.clientX >= r.left && ev.clientX <= r.left + r.width && ev.clientY >= r.top && ev.clientY <= r.top + r.height) {
          const zone = targetZoneAtPoint(r, ev.clientX, ev.clientY);
          if (zone) {
            outcome = { kind: "drop", targetSlotId: ts.slotId, zone };
            showDropIndicator(dropIndicatorRect(r, zone), zone, zone === "center" ? "merge" : "split");
            return;
          }
        }
      }

      hideDropIndicator();
      outcome = { kind: "none" };
    };

    const finish = async (commit: boolean) => {
      if (finished) return;
      finished = true;
      if (activePointerDragCancel === cancelThisDrag) {
        activePointerDragCancel = null;
      }
      window.removeEventListener("pointermove", onMove, true);
      window.removeEventListener("pointerup", onUp, true);
      window.removeEventListener("pointercancel", onCancel, true);
      window.removeEventListener("keydown", onKey, true);
      window.removeEventListener("blur", onBlur);
      try {
        if (handleEl.hasPointerCapture(down.pointerId)) handleEl.releasePointerCapture(down.pointerId);
      } catch {
        // Already released.
      }

      if (!lifted) {
        setInteracting(false);
        onClickWithoutDrag?.();
        return;
      }

      smoother?.stop();
      hideDropIndicator();
      setPageDropPaletteUI(false, null);

      const finalOutcome: DragOutcome = commit ? outcome : { kind: "none" };

      if (finalOutcome.kind === "none") {
        clearAvoidanceSmooth();
        returnLiftToOrigin(shellEl, visualOffset);
        setInteracting(false);
        return;
      }

      const flipBefore = captureCardFlipRects();
      clearAvoidanceInstant();
      clearLiftStyles(shellEl);
      setInteracting(false);

      try {
        if (finalOutcome.kind === "page-target") {
          const board = await adapter.moveCardToPage(card.cardId, page.id, finalOutcome.pageId);
          if (snapshot) snapshot.board = board;
          renderAll();
          showToast("已移动到目标页面");
          return;
        }
        if (finalOutcome.kind === "page-create") {
          const res = await adapter.createPageWithCard(card.cardId, page.id);
          if (snapshot) snapshot.board = res.board;
          renderAll();
          showToast(`已放入新建页面「${res.page.name}」`);
          return;
        }

        let nextRoot: LayoutNode | null = page.root;
        if (finalOutcome.kind === "reorder") {
          nextRoot = reorderContainerChild(page.root, finalOutcome.splitId, finalOutcome.childId, finalOutcome.toIndex);
        } else if (finalOutcome.kind === "drop") {
          nextRoot = placeCardOnTarget(page.root, card.cardId, finalOutcome.targetSlotId, finalOutcome.zone);
        } else if (finalOutcome.kind === "surface-edge") {
          nextRoot = placeCardOnCanvasEdge(page.root, card.cardId, finalOutcome.edge);
        }

        if (snapshot) {
          const p = snapshot.board.pages.find((pg) => pg.id === page.id);
          if (p) p.root = nextRoot;
        }
        suppressSSERefreshUntil = Date.now() + 450;
        renderAll();
        playCardFlipTransitions(flipBefore);

        const board = await adapter.savePageLayout(page.id, nextRoot);
        if (snapshot) snapshot.board = board;
      } catch (err) {
        showToast(String(err));
        void refresh();
      }
    };

    const onUp = () => void finish(true);
    const onCancel = () => void finish(false);
    const onBlur = () => void finish(false);
    const cancelThisDrag = () => void finish(false);
    activePointerDragCancel = cancelThisDrag;
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === "Escape") {
        ev.stopPropagation();
        void finish(false);
      }
    };

    window.addEventListener("pointermove", onMove, true);
    window.addEventListener("pointerup", onUp, true);
    window.addEventListener("pointercancel", onCancel, true);
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("blur", onBlur);
  });
}

/* ─── Mode B: Full-Window Evergarden Collection Page ───────────────────────── */

function renderCollectionView(): void {
  mainStageEl.innerHTML = "";
  if (!snapshot) return;

  const wrap = document.createElement("div");
  wrap.className = "sheet-wrap";
  const sheet = document.createElement("div");
  sheet.className = "sheet";
  const scroll = document.createElement("div");
  scroll.className = "sheet-scroll";

  const entries = computeCollectionEntries(snapshot.board, snapshot.cards);
  if (entries.length === 0) {
    const empty = document.createElement("div");
    empty.className = "board-empty";
    empty.innerHTML = `
      <div class="board-empty-icon">${layersEmptyIcon()}</div>
      <p class="board-empty-text">还没有卡片。在 Codex、Antigravity、Claude Code 或 DSH 里生成卡片，或先铸一张示例。</p>
      <button class="hana-btn hana-btn--primary" id="btn-col-sample" type="button">铸一张示例卡片</button>
    `;
    empty.querySelector("#btn-col-sample")?.addEventListener("click", async () => {
      try {
        await adapter.mintSampleCard(snapshot?.board.activePageId);
        showToast("已铸造示例卡片");
        await refresh();
      } catch (err) {
        showToast(String(err));
      }
    });
    scroll.appendChild(empty);
  } else {
    const grid = document.createElement("div");
    grid.className = "board-grid";

    for (const entry of entries) {
      if (entry.kind === "folder") {
        if (entry.folder.collapsed) {
          grid.appendChild(renderCollapsedPile(entry.folder, entry.cards));
        } else {
          grid.appendChild(renderExpandedFolder(entry.folder, entry.cards));
        }
      } else {
        grid.appendChild(renderCollectionCardTile(entry.card, ""));
      }
    }
    scroll.appendChild(grid);
    requestAnimationFrame(() => updateThumbnailScales(scroll));
  }

  sheet.appendChild(scroll);
  wrap.appendChild(sheet);
  mainStageEl.appendChild(wrap);
}

function renderCollectionCardTile(card: CardSummary, folderId: string): HTMLElement {
  const wrap = document.createElement("div");
  wrap.className = "card-tile-wrap";
  wrap.dataset.cardId = card.cardId;
  wrap.dataset.folderId = folderId;

  const tile = document.createElement("div");
  tile.className = "card-tile";
  tile.title = "单击预览，双击放到黑板，拖到另一张卡片上合并成堆";

  const viewport = document.createElement("div");
  viewport.className = "card-preview-viewport";
  const iframe = document.createElement("iframe");
  iframe.className = "card-preview-frame";
  iframe.setAttribute("sandbox", "allow-scripts");
  iframe.setAttribute("loading", "lazy");
  iframe.setAttribute("tabindex", "-1");
  iframe.src = card.embedUrl;
  viewport.appendChild(iframe);
  tile.appendChild(viewport);

  const actions = document.createElement("div");
  actions.className = "card-tile-actions";

  const toBoardBtn = document.createElement("button");
  toBoardBtn.type = "button";
  toBoardBtn.className = "chrome-btn";
  toBoardBtn.title = "放到当前黑板页";
  toBoardBtn.innerHTML = boardAddIcon();
  toBoardBtn.addEventListener("click", async (e) => {
    e.stopPropagation();
    await sendCardToActiveChalkboard(card.cardId);
  });

  const detachBtn = document.createElement("button");
  detachBtn.type = "button";
  detachBtn.className = "chrome-btn";
  detachBtn.title = "弹出为独立窗口";
  detachBtn.innerHTML = pictureInPicture2Icon(14);
  detachBtn.addEventListener("click", async (e) => {
    e.stopPropagation();
    try {
      await adapter.detachCard(card.cardId);
      showToast("已弹出独立窗口");
    } catch (err) {
      showToast(String(err));
    }
  });

  const keepBtn = document.createElement("button");
  keepBtn.type = "button";
  keepBtn.className = "chrome-btn";
  keepBtn.setAttribute("aria-pressed", card.pinned ? "true" : "false");
  keepBtn.title = card.pinned ? "取消收藏" : "收藏";
  keepBtn.innerHTML = card.pinned ? starCheckIcon() : starIcon();
  keepBtn.addEventListener("click", async (e) => {
    e.stopPropagation();
    try {
      await adapter.setCardKept(card.cardId, !card.pinned);
      await refresh();
    } catch (err) {
      showToast(String(err));
    }
  });

  const delBtn = document.createElement("button");
  delBtn.type = "button";
  delBtn.className = "chrome-btn chrome-btn--danger";
  delBtn.title = "删除卡片";
  delBtn.innerHTML = trashIcon();
  delBtn.addEventListener("click", async (e) => {
    e.stopPropagation();
    try {
      await adapter.deleteCard(card.cardId);
      await refresh();
    } catch (err) {
      showToast(String(err));
    }
  });

  actions.append(toBoardBtn, detachBtn, keepBtn, delBtn);
  tile.appendChild(actions);

  let suppressNextClick = false;
  tile.addEventListener("click", () => {
    if (suppressNextClick) {
      suppressNextClick = false;
      return;
    }
    openFocusOverlay(card);
  });
  tile.addEventListener("dblclick", (e) => {
    e.stopPropagation();
    void sendCardToActiveChalkboard(card.cardId);
  });

  const title = document.createElement("div");
  title.className = "card-tile-title";
  const tileAvatar = createAgentAvatarImg(card.sourceClient, 16);
  if (tileAvatar) title.appendChild(tileAvatar);
  const titleSpan = document.createElement("span");
  titleSpan.className = "card-tile-title-text";
  titleSpan.textContent = card.title || "未命名卡片";
  title.appendChild(titleSpan);

  wrap.append(tile, title);
  wrap.addEventListener("contextmenu", (ev) => {
    ev.preventDefault();
    ev.stopPropagation();
    openCollectionTileMenu(ev.clientX, ev.clientY, card, folderId);
  });

  // Real pointer-drag lifting (no HTML5 DnD ghost glitches in WKWebView)
  type CollectionDropTarget =
    | { kind: "none" }
    | { kind: "card"; targetCardId: string; targetFolderId: string; el: HTMLElement }
    | { kind: "folder"; folderId: string; folderName: string; el: HTMLElement }
    | { kind: "ungroup" };

  wrap.addEventListener("pointerdown", (down) => {
    if (down.button !== 0) return;
    const t = down.target as HTMLElement | null;
    if (t?.closest(".card-tile-actions, button, input")) return;

    down.preventDefault();
    window.getSelection()?.removeAllRanges();
    if (activePointerDragCancel) {
      activePointerDragCancel();
    }
    if (returnAnimations.has(tile) || tile.hasAttribute("data-collection-lifted")) {
      cancelElementAnimations(tile);
      wrap.querySelector(".card-tile-spacer")?.remove();
      tile.removeAttribute("data-collection-lifted");
      tile.style.position = "";
      tile.style.left = "";
      tile.style.top = "";
      tile.style.width = "";
      tile.style.height = "";
      tile.style.margin = "";
      tile.style.zIndex = "";
      tile.style.transform = "";
      wrap.classList.remove("is-drag-source");
      document.body.style.cursor = "";
    }
    try {
      wrap.setPointerCapture(down.pointerId);
    } catch {
      // synthetic events
    }
    setInteracting(true);

    const startX = down.clientX;
    const startY = down.clientY;
    let lifted = false;
    let finished = false;
    let originRect: DOMRect | null = null;
    let spacer: HTMLElement | null = null;
    let activeTarget: CollectionDropTarget = { kind: "none" };
    let highlightedEl: HTMLElement | null = null;
    let lastDX = 0;
    let lastDY = 0;

    const setHighlight = (el: HTMLElement | null) => {
      if (highlightedEl === el) return;
      highlightedEl?.classList.remove("is-drop-target");
      highlightedEl = el;
      highlightedEl?.classList.add("is-drop-target");
    };

    const hitTestTarget = (px: number, py: number): CollectionDropTarget => {
      const cardWraps = Array.from(mainStageEl.querySelectorAll<HTMLElement>(".card-tile-wrap[data-card-id]"));
      for (const cw of cardWraps) {
        const cid = cw.dataset.cardId;
        if (!cid || cid === card.cardId) continue;
        const r = cw.getBoundingClientRect();
        if (px >= r.left && px <= r.right && py >= r.top && py <= r.bottom) {
          return { kind: "card", targetCardId: cid, targetFolderId: cw.dataset.folderId ?? "", el: cw };
        }
      }
      const piles = Array.from(mainStageEl.querySelectorAll<HTMLElement>(".pile-wrap[data-folder-id]"));
      for (const pl of piles) {
        const fid = pl.dataset.folderId;
        if (!fid) continue;
        const r = pl.getBoundingClientRect();
        if (px >= r.left && px <= r.right && py >= r.top && py <= r.bottom) {
          const fname = pl.querySelector(".pile-name")?.textContent ?? "堆叠";
          return { kind: "folder", folderId: fid, folderName: fname, el: pl };
        }
      }
      const folders = Array.from(mainStageEl.querySelectorAll<HTMLElement>(".folder-expanded[data-folder-id]"));
      for (const fl of folders) {
        const fid = fl.dataset.folderId;
        if (!fid || fid === folderId) continue;
        const r = fl.getBoundingClientRect();
        if (px >= r.left && px <= r.right && py >= r.top && py <= r.bottom) {
          const fname = fl.querySelector(".folder-title")?.textContent ?? "堆叠";
          return { kind: "folder", folderId: fid, folderName: fname, el: fl };
        }
      }
      if (folderId !== "") {
        const ownFolder = mainStageEl.querySelector<HTMLElement>(`.folder-expanded[data-folder-id="${CSS.escape(folderId)}"]`);
        if (ownFolder) {
          const fr = ownFolder.getBoundingClientRect();
          const insideOwn = px >= fr.left && px <= fr.right && py >= fr.top && py <= fr.bottom;
          if (!insideOwn) return { kind: "ungroup" };
        }
      }
      return { kind: "none" };
    };

    const clearTileLift = () => {
      cancelElementAnimations(tile);
      spacer?.remove();
      spacer = null;
      tile.removeAttribute("data-collection-lifted");
      tile.style.position = "";
      tile.style.left = "";
      tile.style.top = "";
      tile.style.width = "";
      tile.style.height = "";
      tile.style.margin = "";
      tile.style.zIndex = "";
      tile.style.transform = "";
      wrap.classList.remove("is-drag-source");
      document.body.style.cursor = "";
    };

    const onMove = (ev: PointerEvent) => {
      if (ev.pointerType === "mouse" && ev.buttons === 0) {
        void finish(false);
        return;
      }
      if (!lifted) {
        if (Math.hypot(ev.clientX - startX, ev.clientY - startY) < 6) return;
        lifted = true;
        suppressNextClick = true;
        cancelElementAnimations(tile);
        originRect = tile.getBoundingClientRect();
        spacer = document.createElement("div");
        spacer.className = "card-tile-spacer";
        spacer.style.width = `${originRect.width}px`;
        spacer.style.height = `${originRect.height}px`;
        wrap.insertBefore(spacer, tile);
        wrap.classList.add("is-drag-source");
        tile.setAttribute("data-collection-lifted", "true");
        tile.style.position = "fixed";
        tile.style.left = `${originRect.left}px`;
        tile.style.top = `${originRect.top}px`;
        tile.style.width = `${originRect.width}px`;
        tile.style.height = `${originRect.height}px`;
        tile.style.margin = "0";
        tile.style.zIndex = "82";
        document.body.style.cursor = "grabbing";
      }
      if (!originRect) return;
      lastDX = ev.clientX - startX;
      lastDY = ev.clientY - startY;
      tile.style.transform = `translate3d(${formatDragPx(lastDX)}px, ${formatDragPx(lastDY)}px, 0) scale(0.97)`;

      activeTarget = hitTestTarget(ev.clientX, ev.clientY);
      if (activeTarget.kind === "card" || activeTarget.kind === "folder") {
        setHighlight(activeTarget.el);
      } else {
        setHighlight(null);
      }
    };

    const finish = async (commit: boolean) => {
      if (finished) return;
      finished = true;
      if (activePointerDragCancel === cancelThisDrag) {
        activePointerDragCancel = null;
      }
      window.removeEventListener("pointermove", onMove, true);
      window.removeEventListener("pointerup", onUp, true);
      window.removeEventListener("pointercancel", onCancel, true);
      window.removeEventListener("keydown", onKey, true);
      window.removeEventListener("blur", onBlur);
      try {
        if (wrap.hasPointerCapture(down.pointerId)) wrap.releasePointerCapture(down.pointerId);
      } catch {
        // ignore
      }
      setHighlight(null);
      setInteracting(false);

      if (!lifted) return;
      const finalTarget: CollectionDropTarget = commit ? activeTarget : { kind: "none" };

      if (finalTarget.kind === "none" || !snapshot) {
        if (!prefersReducedMotion() && typeof tile.animate === "function" && (Math.abs(lastDX) > 1 || Math.abs(lastDY) > 1)) {
          const from = tile.style.transform || "none";
          cancelElementAnimations(tile);
          const anim = tile.animate([{ transform: from }, { transform: "translate3d(0px, 0px, 0) scale(1)" }], {
            duration: 240,
            easing: "cubic-bezier(0.22, 0.84, 0.24, 1)",
            fill: "forwards",
          });
          returnAnimations.set(tile, anim);
          const done = () => {
            if (returnAnimations.get(tile) !== anim) return;
            returnAnimations.delete(tile);
            anim.onfinish = null;
            anim.oncancel = null;
            try {
              anim.cancel();
            } catch {
              // ignore
            }
            clearTileLift();
          };
          anim.onfinish = done;
          anim.oncancel = done;
        } else {
          clearTileLift();
        }
        return;
      }

      const before = captureRects(mainStageEl, "[data-card-id]", "data-card-id");
      clearTileLift();
      try {
        let board: BoardDocument;
        if (finalTarget.kind === "card") {
          if (finalTarget.targetFolderId) {
            const loc = findCardLocation(snapshot.board, finalTarget.targetCardId);
            board = await adapter.moveCard(card.cardId, finalTarget.targetFolderId, loc ? loc.index : 0);
          } else {
            board = await adapter.groupCards(card.cardId, finalTarget.targetCardId, "新分组");
            showToast("已拖动合并为堆叠");
          }
        } else if (finalTarget.kind === "folder") {
          board = await adapter.moveCard(card.cardId, finalTarget.folderId, 0);
          showToast(`已移入「${finalTarget.folderName}」`);
        } else {
          board = await adapter.moveCard(card.cardId, "", 0);
          showToast("已移出堆叠");
        }
        snapshot.board = board;
        renderAll();
        animateSpringFlip(mainStageEl, "[data-card-id]", "data-card-id", before);
      } catch (err) {
        showToast(String(err));
      }
    };

    const onUp = () => void finish(true);
    const onCancel = () => void finish(false);
    const onBlur = () => void finish(false);
    const cancelThisDrag = () => void finish(false);
    activePointerDragCancel = cancelThisDrag;
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === "Escape") {
        ev.stopPropagation();
        void finish(false);
      }
    };

    window.addEventListener("pointermove", onMove, true);
    window.addEventListener("pointerup", onUp, true);
    window.addEventListener("pointercancel", onCancel, true);
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("blur", onBlur);
  });

  return wrap;
}

async function sendCardToActiveChalkboard(cardId: string): Promise<void> {
  if (!snapshot) return;
  const activePage = getActivePage(snapshot.board);
  if (!activePage) return;
  try {
    const board = await adapter.addCardToPage(activePage.id, cardId);
    snapshot.board = board;
    viewMode = "chalkboard";
    renderAll();
    showToast(`已放到「${activePage.name}」`);
  } catch (err) {
    showToast(String(err));
  }
}

function renderCollapsedPile(folder: BoardFolder, cards: CardSummary[]): HTMLElement {
  const wrap = document.createElement("div");
  wrap.className = "pile-wrap";
  wrap.dataset.folderId = folder.id;

  const stage = document.createElement("div");
  stage.className = "pile-stage";
  stage.title = "点击展开堆叠";

  const visible = cards.slice(0, MESSY_STACK_VISIBLE);
  const cardEls: HTMLElement[] = [];
  visible.forEach((card, i) => {
    const el = document.createElement("div");
    el.className = "pile-card";
    el.style.zIndex = String(visible.length - i);
    const restPose = messyStackPose(card.cardId, i, visible.length, { mess: 1, spread: 0.3, hovered: false });
    el.style.transform = poseToTransform(restPose);

    const viewport = document.createElement("div");
    viewport.className = "card-preview-viewport";
    const iframe = document.createElement("iframe");
    iframe.className = "card-preview-frame";
    iframe.setAttribute("sandbox", "allow-scripts");
    iframe.setAttribute("loading", "lazy");
    iframe.setAttribute("tabindex", "-1");
    iframe.src = card.embedUrl;
    viewport.appendChild(iframe);
    el.appendChild(viewport);
    stage.appendChild(el);
    cardEls.push(el);
  });

  stage.addEventListener("mouseenter", () => {
    cardEls.forEach((el, i) => {
      const hoverPose = messyStackPose(visible[i].cardId, i, visible.length, { mess: 1, spread: 0.3, hovered: true });
      el.style.transform = poseToTransform(hoverPose);
    });
  });

  stage.addEventListener("mouseleave", () => {
    cardEls.forEach((el, i) => {
      const restPose = messyStackPose(visible[i].cardId, i, visible.length, { mess: 1, spread: 0.3, hovered: false });
      el.style.transform = poseToTransform(restPose);
    });
  });

  stage.addEventListener("click", async () => {
    const before = captureRects(mainStageEl, "[data-card-id]", "data-card-id");
    const originRect = stage.getBoundingClientRect();
    try {
      const board = await adapter.setFolderCollapsed(folder.id, false);
      if (snapshot) snapshot.board = board;
      renderAll();
      animateSpringFlip(mainStageEl, "[data-card-id]", "data-card-id", before, originRect);
    } catch (err) {
      showToast(String(err));
    }
  });

  const meta = document.createElement("div");
  meta.className = "pile-meta";
  const name = document.createElement("span");
  name.className = "pile-name";
  name.textContent = folder.name;
  name.title = "双击重命名";
  name.addEventListener("dblclick", (e) => {
    e.stopPropagation();
    startInlineFolderRename(folder, name);
  });

  const count = document.createElement("span");
  count.className = "pile-count";
  count.textContent = String(cards.length);
  meta.append(name, count);
  wrap.append(stage, meta);
  wrap.addEventListener("contextmenu", (ev) => {
    ev.preventDefault();
    ev.stopPropagation();
    openFolderPileMenu(ev.clientX, ev.clientY, folder);
  });

  return wrap;
}

function renderExpandedFolder(folder: BoardFolder, cards: CardSummary[]): HTMLElement {
  const section = document.createElement("section");
  section.className = "folder-expanded";
  section.dataset.folderId = folder.id;

  const head = document.createElement("div");
  head.className = "folder-head";
  head.addEventListener("contextmenu", (ev) => {
    ev.preventDefault();
    ev.stopPropagation();
    openFolderPileMenu(ev.clientX, ev.clientY, folder);
  });

  const toggleBtn = document.createElement("button");
  toggleBtn.type = "button";
  toggleBtn.className = "chrome-btn";
  toggleBtn.title = "收起为堆叠";
  toggleBtn.innerHTML = chevronDownIcon();
  toggleBtn.addEventListener("click", async () => {
    const before = captureRects(mainStageEl, "[data-card-id]", "data-card-id");
    try {
      const board = await adapter.setFolderCollapsed(folder.id, true);
      if (snapshot) snapshot.board = board;
      renderAll();
      animateSpringFlip(mainStageEl, "[data-card-id]", "data-card-id", before);
    } catch (err) {
      showToast(String(err));
    }
  });

  const title = document.createElement("span");
  title.className = "folder-title";
  title.textContent = folder.name;
  title.title = "双击重命名";
  title.addEventListener("dblclick", () => startInlineFolderRename(folder, title));

  const count = document.createElement("span");
  count.className = "pile-count";
  count.textContent = String(cards.length);

  const actions = document.createElement("div");
  actions.className = "folder-head-actions";

  const ungroupBtn = document.createElement("button");
  ungroupBtn.type = "button";
  ungroupBtn.className = "chrome-btn";
  ungroupBtn.title = "解散堆叠（保留卡片）";
  ungroupBtn.innerHTML = ungroupIcon();
  ungroupBtn.addEventListener("click", async () => {
    try {
      const board = await adapter.deleteFolder(folder.id);
      if (snapshot) snapshot.board = board;
      renderAll();
      showToast("已解散堆叠");
    } catch (err) {
      showToast(String(err));
    }
  });
  actions.appendChild(ungroupBtn);

  head.append(toggleBtn, title, count, actions);

  const grid = document.createElement("div");
  grid.className = "folder-grid";
  for (const c of cards) {
    grid.appendChild(renderCollectionCardTile(c, folder.id));
  }

  section.append(head, grid);

  return section;
}

function startInlineFolderRename(folder: BoardFolder, labelEl: HTMLElement): void {
  const input = document.createElement("input");
  input.type = "text";
  input.className = "folder-title-input";
  input.value = folder.name;
  labelEl.replaceWith(input);
  input.focus();
  input.select();

  let committed = false;
  const finish = async (save: boolean) => {
    if (committed) return;
    committed = true;
    const next = input.value.trim();
    if (save && next && next !== folder.name) {
      try {
        const board = await adapter.renameFolder(folder.id, next);
        if (snapshot) snapshot.board = board;
      } catch (err) {
        showToast(String(err));
      }
    }
    renderAll();
  };

  input.addEventListener("blur", () => void finish(true));
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      void finish(true);
    } else if (e.key === "Escape") {
      e.preventDefault();
      void finish(false);
    }
  });
}

function updateThumbnailScales(root: HTMLElement): void {
  const viewports = root.querySelectorAll<HTMLElement>(".card-preview-viewport");
  for (const vp of viewports) {
    const iframe = vp.querySelector<HTMLIFrameElement>(".card-preview-frame");
    if (!iframe) continue;
    const w = vp.clientWidth;
    if (w > 0) {
      const scale = w / 640;
      iframe.style.transform = `scale(${scale})`;
    }
  }
}

/* ─── Collection Focus Preview Overlay ─────────────────────────────────────── */

function openFocusOverlay(card: CardSummary): void {
  closeFocusOverlay();
  focusCardId = card.cardId;

  const backdrop = document.createElement("div");
  backdrop.className = "focus-backdrop";
  backdrop.addEventListener("click", (e) => {
    if (e.target === backdrop) closeFocusOverlay();
  });

  const modal = document.createElement("div");
  modal.className = "focus-modal";

  const head = document.createElement("div");
  head.className = "focus-head";

  const closeBtn = document.createElement("button");
  closeBtn.type = "button";
  closeBtn.className = "chrome-btn";
  closeBtn.title = "关闭预览";
  closeBtn.innerHTML = closeIcon();
  closeBtn.addEventListener("click", () => closeFocusOverlay());

  const title = document.createElement("div");
  title.className = "focus-title";
  const focusAvatar = createAgentAvatarImg(card.sourceClient, 18);
  if (focusAvatar) title.appendChild(focusAvatar);
  const focusText = document.createElement("span");
  focusText.textContent = card.title || "未命名卡片";
  title.appendChild(focusText);

  const toBoardBtn = document.createElement("button");
  toBoardBtn.type = "button";
  toBoardBtn.className = "chrome-btn";
  toBoardBtn.title = "放到当前黑板页";
  toBoardBtn.innerHTML = boardAddIcon();
  toBoardBtn.addEventListener("click", async () => {
    closeFocusOverlay();
    await sendCardToActiveChalkboard(card.cardId);
  });

  const detachBtn = document.createElement("button");
  detachBtn.type = "button";
  detachBtn.className = "chrome-btn";
  detachBtn.title = "弹出为独立窗口";
  detachBtn.innerHTML = pictureInPicture2Icon(14);
  detachBtn.addEventListener("click", async () => {
    try {
      await adapter.detachCard(card.cardId);
      closeFocusOverlay();
      showToast("已弹出独立窗口");
    } catch (err) {
      showToast(String(err));
    }
  });

  const keepBtn = document.createElement("button");
  keepBtn.type = "button";
  keepBtn.className = "chrome-btn";
  keepBtn.setAttribute("aria-pressed", card.pinned ? "true" : "false");
  keepBtn.title = card.pinned ? "取消收藏" : "收藏";
  keepBtn.innerHTML = card.pinned ? starCheckIcon() : starIcon();
  keepBtn.addEventListener("click", async () => {
    try {
      const updated = await adapter.setCardKept(card.cardId, !card.pinned);
      card.pinned = updated.pinned;
      keepBtn.setAttribute("aria-pressed", card.pinned ? "true" : "false");
      keepBtn.innerHTML = card.pinned ? starCheckIcon() : starIcon();
      await refresh();
    } catch (err) {
      showToast(String(err));
    }
  });

  head.append(closeBtn, title, toBoardBtn, detachBtn, keepBtn);

  const body = document.createElement("div");
  body.className = "focus-body";
  const iframe = document.createElement("iframe");
  iframe.className = "focus-frame";
  iframe.setAttribute("sandbox", "allow-scripts allow-forms");
  iframe.src = card.embedUrl;
  body.appendChild(iframe);

  modal.append(head, body);
  backdrop.appendChild(modal);
  focusSlot.appendChild(backdrop);

  focusCleanup = bindCardIframeBridge(iframe, card.cardId, adapter);
}

function closeFocusOverlay(): void {
  focusCleanup?.();
  focusCleanup = null;
  focusCardId = null;
  focusSlot.innerHTML = "";
}

/* ─── Lifecycle & Wiring ───────────────────────────────────────────────────── */

async function refresh(): Promise<void> {
  if (isInteracting) {
    pendingRefresh = true;
    return;
  }
  try {
    snapshot = await adapter.getBoard();
    applyThemeToDocument(snapshot.settings.theme, snapshot.systemDark);
    renderAll();
    if (focusCardId && !snapshot.cards.some((c) => c.cardId === focusCardId)) {
      closeFocusOverlay();
    }
  } catch (err) {
    showToast(`加载失败：${err}`);
  }
}

btnCollection.addEventListener("click", () => {
  pageGridOpen = false;
  viewMode = viewMode === "collection" ? "chalkboard" : "collection";
  renderAll();
});

btnOpenStore.addEventListener("click", async () => {
  try {
    await adapter.openStore("recipes");
  } catch (err) {
    showToast(String(err));
  }
});

// Close PageGrid popover when clicking outside or pressing Escape
window.addEventListener(
  "pointerdown",
  (e) => {
    if (!pageGridOpen) return;
    if (!pageNavEl.contains(e.target as Node)) {
      pageGridOpen = false;
      pageGridEditMode = false;
      pageGridRenamingId = null;
      renderPageNav();
    }
  },
  true,
);

window.addEventListener("keydown", (e) => {
  if (e.key === "Escape") {
    if (focusCardId) closeFocusOverlay();
    else if (pageGridOpen) {
      pageGridOpen = false;
      pageGridEditMode = false;
      pageGridRenamingId = null;
      renderPageNav();
    }
  }
});

const resizeObs = new ResizeObserver(() => {
  if (viewMode === "collection") {
    updateThumbnailScales(mainStageEl);
  }
});
resizeObs.observe(mainStageEl);

(window as unknown as { __showcardSetView?: (mode: string) => void }).__showcardSetView = (mode: string) => {
  viewMode = mode === "collection" ? "collection" : "chalkboard";
  pageGridOpen = false;
  renderAll();
};

adapter.subscribeBoard(() => {
  if (Date.now() < suppressSSERefreshUntil) return;
  void refresh();
});
void refresh();
