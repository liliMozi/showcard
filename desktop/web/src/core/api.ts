// Decoupled ShowcardAdapter interface + loopback HTTP/SSE implementation.
// Swapping this adapter connects the same Chalkboard UI to alternate host transports.

import type { AppSettings, BoardDocument, BoardPage, BoardSnapshot, CardSummary } from "./board-model";
import type { LayoutNode } from "./chalkboard-tree";

export interface RecipeItem {
  id: string;
  name: string;
  summary: string;
  category: string;
  author: string;
  installed: boolean;
  castMode?: string;
}

export interface HostStatus {
  id: string;
  name: string;
  detected: boolean;
  connected: boolean;
  inlineLabel: string;
  snippet: string;
  canAutoInstall: boolean;
}

export interface WindowRuntimeState {
  alwaysOnTop: boolean;
  fullScreen: boolean;
  pinned: boolean;
}

export interface ShowcardAdapter {
  getBoard(): Promise<BoardSnapshot>;
  subscribeBoard(onRefresh: () => void): () => void;
  // Multi-page Chalkboard
  createPage(name: string): Promise<{ board: BoardDocument; page: BoardPage }>;
  renamePage(pageId: string, name: string): Promise<BoardDocument>;
  setActivePage(pageId: string): Promise<BoardDocument>;
  deletePage(pageId: string): Promise<BoardDocument>;
  savePageLayout(pageId: string, root: LayoutNode | null): Promise<BoardDocument>;
  addCardToPage(pageId: string, cardId: string): Promise<BoardDocument>;
  removeCardFromPage(pageId: string, cardId: string): Promise<BoardDocument>;
  reorderPages(fromIndex: number, toIndex: number): Promise<BoardDocument>;
  moveCardToPage(cardId: string, fromPageId: string, toPageId: string): Promise<BoardDocument>;
  createPageWithCard(cardId: string, fromPageId: string, name?: string): Promise<{ board: BoardDocument; page: BoardPage }>;
  // Evergarden Collection piles
  createFolder(name: string, cardIds?: string[]): Promise<BoardDocument>;
  renameFolder(folderId: string, name: string): Promise<BoardDocument>;
  setFolderCollapsed(folderId: string, collapsed: boolean): Promise<BoardDocument>;
  deleteFolder(folderId: string): Promise<BoardDocument>;
  moveCard(cardId: string, folderId: string, index: number): Promise<BoardDocument>;
  groupCards(sourceCardId: string, targetCardId: string, name?: string): Promise<BoardDocument>;
  // Cards
  setCardKept(cardId: string, pinned: boolean): Promise<CardSummary>;
  detachCard(cardId: string): Promise<void>;
  forkCardToBoard(cardId: string): Promise<{ card: CardSummary; board: BoardDocument }>;
  deleteCard(cardId: string): Promise<void>;
  mintSampleCard(pageId?: string): Promise<void>;
  openStore(tab?: string): Promise<void>;
  getCard(cardId: string): Promise<{ card: CardSummary; viewUrl: string }>;
  setCardState(cardId: string, payload: Record<string, unknown>): Promise<Record<string, unknown>>;
  replyCardAction(cardId: string, payload: Record<string, unknown>): Promise<void>;
  subscribeCardState(
    cardId: string,
    onState: (state: Record<string, unknown>, rev: number) => void,
    onAction?: (req: Record<string, unknown>) => void,
  ): () => void;
  listRecipes(): Promise<RecipeItem[]>;
  setRecipeInstalled(id: string, install: boolean): Promise<void>;
  listHosts(): Promise<HostStatus[]>;
  setHostConnected(id: string, connect: boolean): Promise<{ message?: string; hosts: HostStatus[] }>;
  getSettings(): Promise<AppSettings>;
  updateSettings(patch: Partial<AppSettings>): Promise<AppSettings>;
  copyText(text: string): Promise<void>;
  windowAction(cardId: string, action: string, payload?: Record<string, unknown>): Promise<Record<string, unknown>>;
}

function readToken(): string {
  const meta = document.querySelector<HTMLMetaElement>('meta[name="showcard-token"]');
  return meta?.content?.trim() ?? "";
}

export class LoopbackAdapter implements ShowcardAdapter {
  private readonly token: string;

  constructor(token = readToken()) {
    this.token = token;
  }

  private async req<T>(method: string, path: string, body?: unknown): Promise<T> {
    const headers: Record<string, string> = {};
    if (this.token) headers["X-Showcard-Token"] = this.token;
    if (body !== undefined) headers["Content-Type"] = "application/json";
    const resp = await fetch(path, {
      method,
      headers,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    const data = (await resp.json()) as T & { ok?: boolean; error?: string };
    if (!resp.ok || data.ok === false) {
      throw new Error(data.error || `HTTP ${resp.status}`);
    }
    return data;
  }

  async getBoard(): Promise<BoardSnapshot> {
    return this.req<BoardSnapshot>("GET", "/api/board");
  }

  subscribeBoard(onRefresh: () => void): () => void {
    let closed = false;
    let es: EventSource | null = null;
    let timer = 0;

    const connect = () => {
      if (closed) return;
      es = new EventSource(`/api/board/events?token=${encodeURIComponent(this.token)}`);
      es.addEventListener("refresh", () => onRefresh());
      es.onerror = () => {
        es?.close();
        es = null;
        if (!closed) {
          timer = window.setTimeout(connect, 1500);
        }
      };
    };
    connect();

    return () => {
      closed = true;
      if (timer) window.clearTimeout(timer);
      es?.close();
    };
  }

  async createPage(name: string): Promise<{ board: BoardDocument; page: BoardPage }> {
    return this.req<{ board: BoardDocument; page: BoardPage }>("POST", "/api/board/pages", { name });
  }

  async renamePage(pageId: string, name: string): Promise<BoardDocument> {
    const res = await this.req<{ board: BoardDocument }>("PATCH", `/api/board/pages/${encodeURIComponent(pageId)}`, { name });
    return res.board;
  }

  async setActivePage(pageId: string): Promise<BoardDocument> {
    const res = await this.req<{ board: BoardDocument }>("PATCH", `/api/board/pages/${encodeURIComponent(pageId)}`, { active: true });
    return res.board;
  }

  async deletePage(pageId: string): Promise<BoardDocument> {
    const res = await this.req<{ board: BoardDocument }>("DELETE", `/api/board/pages/${encodeURIComponent(pageId)}`);
    return res.board;
  }

  async savePageLayout(pageId: string, root: LayoutNode | null): Promise<BoardDocument> {
    const res = await this.req<{ board: BoardDocument }>("PUT", `/api/board/pages/${encodeURIComponent(pageId)}/layout`, { root });
    return res.board;
  }

  async addCardToPage(pageId: string, cardId: string): Promise<BoardDocument> {
    const res = await this.req<{ board: BoardDocument }>("POST", `/api/board/pages/${encodeURIComponent(pageId)}/cards`, { cardId });
    return res.board;
  }

  async removeCardFromPage(pageId: string, cardId: string): Promise<BoardDocument> {
    const res = await this.req<{ board: BoardDocument }>(
      "DELETE",
      `/api/board/pages/${encodeURIComponent(pageId)}/cards/${encodeURIComponent(cardId)}`,
    );
    return res.board;
  }

  async reorderPages(fromIndex: number, toIndex: number): Promise<BoardDocument> {
    const res = await this.req<{ board: BoardDocument }>("POST", "/api/board/pages/reorder", { fromIndex, toIndex });
    return res.board;
  }

  async moveCardToPage(cardId: string, fromPageId: string, toPageId: string): Promise<BoardDocument> {
    const res = await this.req<{ board: BoardDocument }>("POST", "/api/board/pages/move-card", {
      cardId,
      fromPageId,
      toPageId,
    });
    return res.board;
  }

  async createPageWithCard(
    cardId: string,
    fromPageId: string,
    name = "",
  ): Promise<{ board: BoardDocument; page: BoardPage }> {
    return this.req<{ board: BoardDocument; page: BoardPage }>("POST", "/api/board/pages/create-with-card", {
      cardId,
      fromPageId,
      name,
    });
  }

  async createFolder(name: string, cardIds: string[] = []): Promise<BoardDocument> {
    const res = await this.req<{ board: BoardDocument }>("POST", "/api/board/folders", { name, cardIds });
    return res.board;
  }

  async renameFolder(folderId: string, name: string): Promise<BoardDocument> {
    const res = await this.req<{ board: BoardDocument }>("PATCH", `/api/board/folders/${encodeURIComponent(folderId)}`, { name });
    return res.board;
  }

  async setFolderCollapsed(folderId: string, collapsed: boolean): Promise<BoardDocument> {
    const res = await this.req<{ board: BoardDocument }>("PATCH", `/api/board/folders/${encodeURIComponent(folderId)}`, { collapsed });
    return res.board;
  }

  async deleteFolder(folderId: string): Promise<BoardDocument> {
    const res = await this.req<{ board: BoardDocument }>("DELETE", `/api/board/folders/${encodeURIComponent(folderId)}`);
    return res.board;
  }

  async moveCard(cardId: string, folderId: string, index: number): Promise<BoardDocument> {
    const res = await this.req<{ board: BoardDocument }>("POST", "/api/board/move", { cardId, folderId, index });
    return res.board;
  }

  async groupCards(sourceCardId: string, targetCardId: string, name = "新分组"): Promise<BoardDocument> {
    const res = await this.req<{ board: BoardDocument }>("POST", "/api/board/group", { sourceCardId, targetCardId, name });
    return res.board;
  }

  async setCardKept(cardId: string, pinned: boolean): Promise<CardSummary> {
    const res = await this.req<{ card: CardSummary }>("POST", `/api/cards/${encodeURIComponent(cardId)}/keep`, { pinned });
    return res.card;
  }

  async detachCard(cardId: string): Promise<void> {
    await this.req("POST", `/api/cards/${encodeURIComponent(cardId)}/detach`, {});
  }

  async forkCardToBoard(cardId: string): Promise<{ card: CardSummary; board: BoardDocument }> {
    return this.req("POST", `/api/cards/${encodeURIComponent(cardId)}/fork-to-board`, {});
  }

  async deleteCard(cardId: string): Promise<void> {
    await this.req("DELETE", `/api/cards/${encodeURIComponent(cardId)}`);
  }

  async mintSampleCard(pageId?: string): Promise<void> {
    await this.req("POST", "/api/ui/sample-card", pageId ? { pageId } : {});
  }

  async openStore(tab = "recipes"): Promise<void> {
    await this.req("POST", "/api/ui/open-store", { tab });
  }

  async getCard(cardId: string): Promise<{ card: CardSummary; viewUrl: string }> {
    return this.req("GET", `/api/cards/${encodeURIComponent(cardId)}`);
  }

  async setCardState(cardId: string, payload: Record<string, unknown>): Promise<Record<string, unknown>> {
    return this.req("POST", `/api/cards/${encodeURIComponent(cardId)}/state`, payload);
  }

  async replyCardAction(cardId: string, payload: Record<string, unknown>): Promise<void> {
    await this.req("POST", `/api/cards/${encodeURIComponent(cardId)}/actions/reply`, payload);
  }

  subscribeCardState(
    cardId: string,
    onState: (state: Record<string, unknown>, rev: number) => void,
    onAction?: (req: Record<string, unknown>) => void,
  ): () => void {
    const es = new EventSource(`/api/cards/${encodeURIComponent(cardId)}/events`);
    es.addEventListener("state", (ev) => {
      try {
        const data = JSON.parse((ev as MessageEvent).data);
        if (data.state) onState(data.state, Number(data.stateRevision ?? 0));
      } catch {
        // ignore malformed frames
      }
    });
    if (onAction) {
      es.addEventListener("ui_action", (ev) => {
        try {
          const data = JSON.parse((ev as MessageEvent).data);
          if (data && typeof data === "object") onAction(data as Record<string, unknown>);
        } catch {
          // ignore malformed frames
        }
      });
    }
    return () => es.close();
  }

  async listRecipes(): Promise<RecipeItem[]> {
    const res = await this.req<{ recipes: RecipeItem[] }>("GET", "/api/recipes");
    return res.recipes ?? [];
  }

  async setRecipeInstalled(id: string, install: boolean): Promise<void> {
    const action = install ? "install" : "uninstall";
    await this.req("POST", `/api/recipes/${encodeURIComponent(id)}/${action}`, {});
  }

  async listHosts(): Promise<HostStatus[]> {
    const res = await this.req<{ hosts: HostStatus[] }>("GET", "/api/hosts");
    return res.hosts ?? [];
  }

  async setHostConnected(id: string, connect: boolean): Promise<{ message?: string; hosts: HostStatus[] }> {
    const action = connect ? "install" : "uninstall";
    return this.req("POST", `/api/hosts/${encodeURIComponent(id)}/${action}`, {});
  }

  async getSettings(): Promise<AppSettings> {
    const res = await this.req<{ settings: AppSettings }>("GET", "/api/settings");
    return res.settings;
  }

  async updateSettings(patch: Partial<AppSettings>): Promise<AppSettings> {
    const res = await this.req<{ settings: AppSettings }>("POST", "/api/settings", patch);
    return res.settings;
  }

  async copyText(text: string): Promise<void> {
    await this.req("POST", "/api/ui/copy", { text });
  }

  async windowAction(cardId: string, action: string, payload?: Record<string, unknown>): Promise<Record<string, unknown>> {
    return this.req("POST", `/api/windows/${encodeURIComponent(cardId)}/${encodeURIComponent(action)}`, payload ?? {});
  }
}

export interface CardIframeBridgeOptions {
  onContextMenu?: (pos: { clientX: number; clientY: number }) => void;
}

/**
 * Bridges postMessage calls from a sandboxed <iframe sandbox="allow-scripts allow-forms">
 * (NO allow-same-origin) to the loopback daemon, and pushes live SSE state updates back in.
 */
export function bindCardIframeBridge(
  iframe: HTMLIFrameElement,
  cardId: string,
  adapter: ShowcardAdapter,
  options?: CardIframeBridgeOptions,
): () => void {
  let iframeReady = false;
  const queuedActions: Record<string, unknown>[] = [];

  const dispatchActionToFrame = (req: Record<string, unknown>) => {
    const requestId = typeof req.requestId === "string" ? req.requestId : "";
    if (!requestId) return;
    if (!iframeReady) {
      queuedActions.push(req);
      return;
    }
    iframe.contentWindow?.postMessage({ __showcardHost: true, type: "ui_action", requestId, payload: req }, "*");
  };

  const onIframeLoad = () => {
    window.setTimeout(() => {
      iframeReady = true;
      while (queuedActions.length > 0) {
        const next = queuedActions.shift();
        if (next) dispatchActionToFrame(next);
      }
    }, 60);
  };
  iframe.addEventListener("load", onIframeLoad);

  const onMessage = async (event: MessageEvent) => {
    if (event.source !== iframe.contentWindow) return;
    const msg = event.data;
    if (!msg || typeof msg !== "object" || !msg.__showcardFrame || msg.cardId !== cardId) return;

    if (msg.action === "ui_action_result") {
      const requestId = typeof msg.requestId === "string" ? msg.requestId : (typeof msg.reqId === "string" ? msg.reqId : "");
      if (requestId) {
        const resp = (msg.response && typeof msg.response === "object" ? msg.response : {}) as Record<string, unknown>;
        void adapter.replyCardAction(cardId, { requestId, ...resp }).catch(() => {});
      }
      return;
    }

    if (msg.action === "resize") {
      iframeReady = true;
      return;
    }

    if (msg.action === "contextmenu") {
      const rect = iframe.getBoundingClientRect();
      const rawX = Number(msg.payload?.clientX ?? 0);
      const rawY = Number(msg.payload?.clientY ?? 0);
      options?.onContextMenu?.({
        clientX: rect.left + (Number.isFinite(rawX) ? rawX : 0),
        clientY: rect.top + (Number.isFinite(rawY) ? rawY : 0),
      });
      return;
    }

    let response: Record<string, unknown>;
    try {
      if (msg.action === "state.set") {
        const res = await adapter.setCardState(cardId, (msg.payload ?? {}) as Record<string, unknown>);
        response = { ok: true, result: { state: res.state, revision: res.stateRevision } };
      } else if (msg.action === "detach") {
        await adapter.detachCard(cardId);
        response = { ok: true, result: { detached: true } };
      } else if (msg.action === "hydrate") {
        const res = await adapter.getCard(cardId);
        response = { ok: true, result: res };
      } else {
        response = { ok: false, error: "unsupported action", result: {} };
      }
    } catch (err) {
      response = { ok: false, error: String(err), result: {} };
    }

    iframe.contentWindow?.postMessage({ __showcardHost: true, reqId: msg.reqId, response }, "*");
  };

  window.addEventListener("message", onMessage);
  const stopSSE = adapter.subscribeCardState(
    cardId,
    (state, stateRevision) => {
      iframe.contentWindow?.postMessage({ __showcardHost: true, type: "state", cardId, state, stateRevision }, "*");
    },
    (req) => {
      dispatchActionToFrame(req);
    },
  );

  return () => {
    iframe.removeEventListener("load", onIframeLoad);
    window.removeEventListener("message", onMessage);
    stopSSE();
  };
}

export function applyThemeToDocument(choice: string, systemDark: boolean): "warm-paper" | "midnight" {
  const resolved = choice === "midnight" ? "midnight" : choice === "warm-paper" ? "warm-paper" : systemDark ? "midnight" : "warm-paper";
  document.documentElement.setAttribute("data-theme-choice", choice || "auto");
  document.documentElement.setAttribute("data-theme", resolved);
  return resolved;
}

function isEditableTarget(target: EventTarget | null): boolean {
  return target instanceof Element && Boolean(target.closest('input, textarea, [contenteditable="true"]'));
}

/**
 * Prevents accidental text selection and native WebKit image/text drags across app chrome
 * while keeping editable inputs (page/folder rename) fully selectable.
 */
export function installAppChromeGuards(): void {
  document.addEventListener(
    "selectstart",
    (e) => {
      if (!isEditableTarget(e.target)) {
        e.preventDefault();
      }
    },
    true,
  );
  document.addEventListener(
    "dragstart",
    (e) => {
      if (!isEditableTarget(e.target)) {
        e.preventDefault();
      }
    },
    true,
  );
  document.addEventListener(
    "contextmenu",
    (e) => {
      if (!isEditableTarget(e.target)) {
        e.preventDefault();
      }
    },
    true,
  );
}
