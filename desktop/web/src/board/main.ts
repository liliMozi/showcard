import {
  applyThemeToDocument,
  bindCardIframeBridge,
  LoopbackAdapter,
  type ShowcardAdapter,
} from "../core/api";
import {
  computeBoardEntries,
  type BoardFolder,
  type BoardSnapshot,
  type CardSummary,
} from "../core/board-model";
import {
  chevronDownIcon,
  closeIcon,
  folderPlusIcon,
  layersEmptyIcon,
  popOutIcon,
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

const adapter: ShowcardAdapter = new LoopbackAdapter();
const boardRoot = document.getElementById("board-root")!;
const focusSlot = document.getElementById("focus-slot")!;
const toastEl = document.getElementById("toast")!;
const btnNewFolder = document.getElementById("btn-new-folder") as HTMLButtonElement;
const btnOpenStore = document.getElementById("btn-open-store") as HTMLButtonElement;

btnNewFolder.innerHTML = folderPlusIcon();
btnOpenStore.innerHTML = storeIcon();

let snapshot: BoardSnapshot | null = null;
let draggingCardId: string | null = null;
let focusedCardId: string | null = null;
let stopFocusBridge: (() => void) | null = null;
let toastTimer = 0;

function showToast(msg: string): void {
  toastEl.textContent = msg;
  toastEl.setAttribute("data-open", "true");
  if (toastTimer) window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => {
    toastEl.setAttribute("data-open", "false");
  }, 1800);
}

const previewObserver = new ResizeObserver((entries) => {
  for (const entry of entries) {
    const vp = entry.target as HTMLElement;
    const frame = vp.querySelector<HTMLIFrameElement>(".card-preview-frame");
    if (!frame) continue;
    const w = entry.contentRect.width;
    if (w > 0) {
      const scale = w / 640;
      frame.style.transform = `scale(${scale.toFixed(4)})`;
    }
  }
});

function createScaledPreview(card: CardSummary): HTMLElement {
  const vp = document.createElement("div");
  vp.className = "card-preview-viewport";
  const frame = document.createElement("iframe");
  frame.className = "card-preview-frame";
  frame.setAttribute("sandbox", "allow-scripts allow-forms");
  frame.setAttribute("loading", "lazy");
  frame.setAttribute("tabindex", "-1");
  frame.src = card.embedUrl;
  vp.appendChild(frame);
  previewObserver.observe(vp);
  return vp;
}

function buildCardTile(card: CardSummary): HTMLElement {
  const wrap = document.createElement("div");
  wrap.className = "card-tile-wrap";
  wrap.setAttribute("data-card-id", card.cardId);
  wrap.draggable = true;

  wrap.addEventListener("dragstart", (ev) => {
    draggingCardId = card.cardId;
    wrap.classList.add("is-dragging");
    ev.dataTransfer?.setData("text/plain", card.cardId);
    if (ev.dataTransfer) ev.dataTransfer.effectAllowed = "move";
  });

  wrap.addEventListener("dragend", () => {
    draggingCardId = null;
    wrap.classList.remove("is-dragging");
    boardRoot.querySelectorAll(".is-drop-target").forEach((el) => el.classList.remove("is-drop-target"));
  });

  wrap.addEventListener("dragover", (ev) => {
    if (!draggingCardId || draggingCardId === card.cardId) return;
    ev.preventDefault();
    ev.stopPropagation();
    wrap.classList.add("is-drop-target");
  });

  wrap.addEventListener("dragleave", () => {
    wrap.classList.remove("is-drop-target");
  });

  wrap.addEventListener("drop", async (ev) => {
    ev.preventDefault();
    ev.stopPropagation();
    wrap.classList.remove("is-drop-target");
    const srcId = draggingCardId || ev.dataTransfer?.getData("text/plain");
    if (!srcId || srcId === card.cardId) return;
    const before = captureRects(boardRoot, "[data-card-id]", "data-card-id");
    try {
      await adapter.groupCards(srcId, card.cardId, "新分组");
      await refresh(before);
      showToast("已归为一组");
    } catch (err) {
      showToast(String(err));
    }
  });

  const tile = document.createElement("div");
  tile.className = "card-tile";
  tile.appendChild(createScaledPreview(card));

  tile.addEventListener("click", () => openFocus(card));
  tile.addEventListener("dblclick", (ev) => {
    ev.stopPropagation();
    closeFocus();
    void adapter.detachCard(card.cardId);
  });

  // Hover-only quiet mini actions (zero visual clutter at rest)
  const actions = document.createElement("div");
  actions.className = "card-tile-actions";
  actions.addEventListener("click", (ev) => ev.stopPropagation());

  const detachBtn = document.createElement("button");
  detachBtn.type = "button";
  detachBtn.className = "chrome-btn";
  detachBtn.title = "拆窗";
  detachBtn.setAttribute("aria-label", "拆窗");
  detachBtn.innerHTML = popOutIcon();
  detachBtn.addEventListener("click", () => void adapter.detachCard(card.cardId));

  const keepBtn = document.createElement("button");
  keepBtn.type = "button";
  keepBtn.className = "chrome-btn";
  keepBtn.title = card.pinned ? "取消收藏" : "收藏";
  keepBtn.setAttribute("aria-label", keepBtn.title);
  keepBtn.setAttribute("aria-pressed", card.pinned ? "true" : "false");
  keepBtn.innerHTML = card.pinned ? starCheckIcon() : starIcon();
  keepBtn.addEventListener("click", async () => {
    await adapter.setCardKept(card.cardId, !card.pinned);
    await refresh();
  });

  const delBtn = document.createElement("button");
  delBtn.type = "button";
  delBtn.className = "chrome-btn chrome-btn--danger";
  delBtn.title = "删除";
  delBtn.setAttribute("aria-label", "删除");
  delBtn.innerHTML = trashIcon();
  delBtn.addEventListener("click", async () => {
    await adapter.deleteCard(card.cardId);
    await refresh();
  });

  actions.append(detachBtn, keepBtn, delBtn);
  tile.appendChild(actions);

  const meta = document.createElement("div");
  meta.className = "card-tile-meta";
  const titleEl = document.createElement("div");
  titleEl.className = "card-tile-title";
  titleEl.textContent = card.title;
  meta.appendChild(titleEl);
  if (card.pinned) {
    const pin = document.createElement("span");
    pin.className = "card-tile-pin";
    pin.innerHTML = starCheckIcon();
    meta.appendChild(pin);
  }

  wrap.append(tile, meta);
  return wrap;
}

function buildCollapsedFolder(folder: BoardFolder, cards: CardSummary[]): HTMLElement {
  const wrap = document.createElement("div");
  wrap.className = "folder-tile-wrap";
  wrap.setAttribute("data-folder-id", folder.id);

  const stage = document.createElement("div");
  stage.className = "folder-stack-stage";

  const visible = cards.slice(0, MESSY_STACK_VISIBLE);
  const sheets: Array<{ el: HTMLElement; id: string; slot: number }> = [];

  if (visible.length === 0) {
    const empty = document.createElement("div");
    empty.className = "folder-stack-empty";
    empty.textContent = "拖入卡片归类";
    stage.appendChild(empty);
  } else {
    // Draw back-to-front so slot 0 sits on top
    for (let slot = visible.length - 1; slot >= 0; slot -= 1) {
      const c = visible[slot];
      const sheet = document.createElement("div");
      sheet.className = "folder-stack-sheet";
      sheet.style.zIndex = String(visible.length - slot);
      sheet.style.transform = poseToTransform(
        messyStackPose(c.cardId, slot, visible.length, { mess: 1, spread: 0.3, hovered: false }),
      );
      const inner = document.createElement("div");
      inner.className = "folder-stack-sheet-inner";
      inner.appendChild(createScaledPreview(c));
      sheet.appendChild(inner);
      stage.appendChild(sheet);
      sheets.push({ el: sheet, id: c.cardId, slot });
    }
  }

  const updateFan = (hovered: boolean) => {
    for (const s of sheets) {
      s.el.style.transform = poseToTransform(
        messyStackPose(s.id, s.slot, visible.length, { mess: 1, spread: 0.3, hovered }),
      );
    }
  };

  wrap.addEventListener("mouseenter", () => updateFan(true));
  wrap.addEventListener("mouseleave", () => updateFan(false));

  wrap.addEventListener("click", async () => {
    const origin = stage.getBoundingClientRect();
    const before = captureRects(boardRoot, "[data-card-id]", "data-card-id");
    await adapter.setFolderCollapsed(folder.id, false);
    await refresh(before, origin);
  });

  wrap.addEventListener("dragover", (ev) => {
    if (!draggingCardId) return;
    ev.preventDefault();
    ev.stopPropagation();
    wrap.classList.add("is-drop-target");
  });

  wrap.addEventListener("dragleave", () => wrap.classList.remove("is-drop-target"));

  wrap.addEventListener("drop", async (ev) => {
    ev.preventDefault();
    ev.stopPropagation();
    wrap.classList.remove("is-drop-target");
    const srcId = draggingCardId || ev.dataTransfer?.getData("text/plain");
    if (!srcId) return;
    await adapter.moveCard(srcId, folder.id, 0);
    await refresh();
    showToast(`已移入「${folder.name}」`);
  });

  const meta = document.createElement("div");
  meta.className = "folder-stack-meta";
  const nameEl = document.createElement("span");
  nameEl.className = "folder-name";
  nameEl.textContent = folder.name;
  const countEl = document.createElement("span");
  countEl.className = "folder-count";
  countEl.textContent = String(cards.length);
  meta.append(nameEl, countEl);

  wrap.append(stage, meta);
  return wrap;
}

function buildExpandedFolder(folder: BoardFolder, cards: CardSummary[]): HTMLElement {
  const box = document.createElement("section");
  box.className = "folder-expanded";
  box.setAttribute("data-folder-id", folder.id);

  box.addEventListener("dragover", (ev) => {
    if (!draggingCardId) return;
    ev.preventDefault();
    ev.stopPropagation();
    box.classList.add("is-drop-target");
  });
  box.addEventListener("dragleave", () => box.classList.remove("is-drop-target"));
  box.addEventListener("drop", async (ev) => {
    ev.preventDefault();
    ev.stopPropagation();
    box.classList.remove("is-drop-target");
    const srcId = draggingCardId || ev.dataTransfer?.getData("text/plain");
    if (!srcId) return;
    await adapter.moveCard(srcId, folder.id, cards.length);
    await refresh();
  });

  const head = document.createElement("div");
  head.className = "folder-expanded-head";

  const collapseBtn = document.createElement("button");
  collapseBtn.type = "button";
  collapseBtn.className = "chrome-btn";
  collapseBtn.title = "合起分组";
  collapseBtn.setAttribute("aria-label", "合起分组");
  collapseBtn.innerHTML = chevronDownIcon();
  collapseBtn.addEventListener("click", async () => {
    const before = captureRects(boardRoot, "[data-card-id]", "data-card-id");
    await adapter.setFolderCollapsed(folder.id, true);
    await refresh(before);
  });

  const nameSpan = document.createElement("span");
  nameSpan.className = "folder-name";
  nameSpan.textContent = folder.name;
  nameSpan.title = "双击重命名";
  nameSpan.addEventListener("dblclick", () => {
    const input = document.createElement("input");
    input.type = "text";
    input.className = "folder-rename-input";
    input.value = folder.name;
    const commit = async () => {
      const next = input.value.trim();
      if (next && next !== folder.name) {
        await adapter.renameFolder(folder.id, next);
      }
      await refresh();
    };
    input.addEventListener("keydown", (e) => {
      if (e.key === "Enter") void commit();
      if (e.key === "Escape") void refresh();
    });
    input.addEventListener("blur", () => void commit());
    nameSpan.replaceWith(input);
    input.focus();
    input.select();
  });

  const count = document.createElement("span");
  count.className = "folder-count";
  count.textContent = `${cards.length}`;

  const actions = document.createElement("div");
  actions.className = "folder-expanded-actions";
  const ungroupBtn = document.createElement("button");
  ungroupBtn.type = "button";
  ungroupBtn.className = "chrome-btn";
  ungroupBtn.title = "解散分组（保留卡片）";
  ungroupBtn.setAttribute("aria-label", "解散分组");
  ungroupBtn.innerHTML = ungroupIcon();
  ungroupBtn.addEventListener("click", async () => {
    const before = captureRects(boardRoot, "[data-card-id]", "data-card-id");
    await adapter.deleteFolder(folder.id);
    await refresh(before);
    showToast("已解散分组");
  });
  actions.appendChild(ungroupBtn);

  head.append(collapseBtn, nameSpan, count, actions);
  box.appendChild(head);

  const grid = document.createElement("div");
  grid.className = "folder-expanded-grid";
  if (cards.length === 0) {
    const hint = document.createElement("div");
    hint.style.color = "var(--text-muted)";
    hint.style.fontSize = "12px";
    hint.style.padding = "12px 4px";
    hint.textContent = "把桌面上的卡片拖进来即可归类";
    grid.appendChild(hint);
  } else {
    for (const c of cards) {
      grid.appendChild(buildCardTile(c));
    }
  }
  box.appendChild(grid);
  return box;
}

function openFocus(card: CardSummary): void {
  closeFocus();
  focusedCardId = card.cardId;

  const overlay = document.createElement("div");
  overlay.className = "focus-backdrop";

  const bar = document.createElement("div");
  bar.className = "focus-bar";

  const title = document.createElement("div");
  title.className = "focus-title";
  title.textContent = card.title;

  const detachBtn = document.createElement("button");
  detachBtn.type = "button";
  detachBtn.className = "chrome-btn";
  detachBtn.title = "拆窗到桌面";
  detachBtn.setAttribute("aria-label", "拆窗到桌面");
  detachBtn.innerHTML = popOutIcon();
  detachBtn.addEventListener("click", () => {
    closeFocus();
    void adapter.detachCard(card.cardId);
  });

  const keepBtn = document.createElement("button");
  keepBtn.type = "button";
  keepBtn.className = "chrome-btn";
  keepBtn.title = card.pinned ? "取消收藏" : "收藏";
  keepBtn.setAttribute("aria-pressed", card.pinned ? "true" : "false");
  keepBtn.innerHTML = card.pinned ? starCheckIcon() : starIcon();
  keepBtn.addEventListener("click", async () => {
    const next = !card.pinned;
    await adapter.setCardKept(card.cardId, next);
    card.pinned = next;
    keepBtn.setAttribute("aria-pressed", next ? "true" : "false");
    keepBtn.innerHTML = next ? starCheckIcon() : starIcon();
    await refresh();
  });

  const closeBtn = document.createElement("button");
  closeBtn.type = "button";
  closeBtn.className = "chrome-btn";
  closeBtn.title = "关闭";
  closeBtn.setAttribute("aria-label", "关闭");
  closeBtn.innerHTML = closeIcon();
  closeBtn.addEventListener("click", closeFocus);

  bar.append(title, detachBtn, keepBtn, closeBtn);

  const iframe = document.createElement("iframe");
  iframe.className = "focus-frame";
  iframe.setAttribute("sandbox", "allow-scripts allow-forms");
  iframe.src = card.embedUrl;

  overlay.append(bar, iframe);
  focusSlot.appendChild(overlay);
  stopFocusBridge = bindCardIframeBridge(iframe, card.cardId, adapter);
}

function closeFocus(): void {
  focusedCardId = null;
  if (stopFocusBridge) {
    stopFocusBridge();
    stopFocusBridge = null;
  }
  focusSlot.innerHTML = "";
}

function render(snap: BoardSnapshot, before?: Map<string, DOMRect>, fallbackOrigin?: DOMRect | null): void {
  applyThemeToDocument(snap.settings.theme, snap.systemDark);
  previewObserver.disconnect();
  boardRoot.innerHTML = "";

  const entries = computeBoardEntries(snap.board, snap.cards);
  if (entries.length === 0) {
    const empty = document.createElement("div");
    empty.className = "board-empty";
    empty.innerHTML = `<div class="board-empty-icon">${layersEmptyIcon()}</div><p class="board-empty-text">让 Codex、Antigravity 或 Claude 铸一张卡片，它会安静落在桌面上。</p>`;
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "hana-btn";
    btn.textContent = "铸一张示例卡";
    btn.addEventListener("click", async () => {
      btn.disabled = true;
      try {
        await adapter.mintSampleCard();
        await refresh();
      } finally {
        btn.disabled = false;
      }
    });
    empty.appendChild(btn);
    boardRoot.appendChild(empty);
    return;
  }

  const grid = document.createElement("div");
  grid.className = "board-grid";

  // Dropping a card onto empty Chalkboard background moves it out of its folder back to root.
  boardRoot.ondragover = (ev) => {
    if (!draggingCardId) return;
    ev.preventDefault();
  };
  boardRoot.ondrop = async (ev) => {
    if (!draggingCardId) return;
    ev.preventDefault();
    const srcId = draggingCardId;
    draggingCardId = null;
    await adapter.moveCard(srcId, "", 0);
    await refresh();
  };

  for (const entry of entries) {
    if (entry.kind === "folder") {
      grid.appendChild(
        entry.folder.collapsed
          ? buildCollapsedFolder(entry.folder, entry.cards)
          : buildExpandedFolder(entry.folder, entry.cards),
      );
    } else {
      grid.appendChild(buildCardTile(entry.card));
    }
  }

  boardRoot.appendChild(grid);
  if (before && before.size > 0) {
    animateSpringFlip(boardRoot, "[data-card-id]", "data-card-id", before, fallbackOrigin);
  }
}

async function refresh(before?: Map<string, DOMRect>, fallbackOrigin?: DOMRect | null): Promise<void> {
  snapshot = await adapter.getBoard();
  render(snapshot, before, fallbackOrigin);
  if (focusedCardId && !snapshot.cards.some((c) => c.cardId === focusedCardId)) {
    closeFocus();
  }
}

btnNewFolder.addEventListener("click", async () => {
  await adapter.createFolder("新分组", []);
  await refresh();
  showToast("已新建分组");
});

btnOpenStore.addEventListener("click", () => {
  void adapter.openStore("recipes");
});

window.addEventListener("keydown", (ev) => {
  if (ev.key === "Escape" && focusedCardId) {
    closeFocus();
  }
});

void refresh();
adapter.subscribeBoard(() => {
  void refresh();
});
