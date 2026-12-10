import {
  applyThemeToDocument,
  bindCardIframeBridge,
  installAppChromeGuards,
  LoopbackAdapter,
  type ShowcardAdapter,
} from "../core/api";
import { resolveSourceAgentMeta } from "../core/agent-avatar";
import { openHanaContextMenu } from "../core/context-menu";
import {
  closeIcon,
  dockBackIcon,
  exportIcon,
  fullScreenIcon,
  minimizeIcon,
  pinIcon,
  screenshotIcon,
  starCheckIcon,
  starIcon,
  unpinIcon,
} from "../core/icons";

installAppChromeGuards();
const adapter: ShowcardAdapter = new LoopbackAdapter();
const params = new URLSearchParams(location.search);
const cardId = params.get("cardId") ?? "";

const titleEl = document.getElementById("detached-title")!;
const avatarEl = document.getElementById("detached-agent-avatar") as HTMLImageElement | null;
const bodyEl = document.getElementById("detached-body")!;
const toastEl = document.getElementById("toast")!;

const btnClose = document.getElementById("btn-close") as HTMLButtonElement;
const btnDockBack = document.getElementById("btn-dock-back") as HTMLButtonElement;
const btnPinTop = document.getElementById("btn-pin-top") as HTMLButtonElement;
const btnKeep = document.getElementById("btn-keep") as HTMLButtonElement;
const btnScreenshot = document.getElementById("btn-screenshot") as HTMLButtonElement;
const btnExport = document.getElementById("btn-export") as HTMLButtonElement;
const btnMinimize = document.getElementById("btn-minimize") as HTMLButtonElement;
const btnFullScreen = document.getElementById("btn-fullscreen") as HTMLButtonElement;

let alwaysOnTop = false;
let pinned = false;
let fullScreen = false;
let toastTimer = 0;

function showToast(msg: string): void {
  toastEl.textContent = msg;
  toastEl.setAttribute("data-open", "true");
  if (toastTimer) window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => {
    toastEl.setAttribute("data-open", "false");
  }, 1800);
}

function syncChromeIcons(): void {
  btnClose.innerHTML = closeIcon();
  btnDockBack.innerHTML = dockBackIcon();
  btnPinTop.innerHTML = alwaysOnTop ? unpinIcon() : pinIcon();
  btnPinTop.setAttribute("aria-pressed", alwaysOnTop ? "true" : "false");
  btnPinTop.title = alwaysOnTop ? "取消置顶" : "置顶窗口";

  btnKeep.innerHTML = pinned ? starCheckIcon() : starIcon();
  btnKeep.setAttribute("aria-pressed", pinned ? "true" : "false");
  btnKeep.title = pinned ? "取消收藏" : "收藏此卡";

  btnScreenshot.innerHTML = screenshotIcon();
  btnExport.innerHTML = exportIcon();
  btnMinimize.innerHTML = minimizeIcon();

  btnFullScreen.innerHTML = fullScreenIcon(fullScreen);
  btnFullScreen.setAttribute("aria-pressed", fullScreen ? "true" : "false");
  btnFullScreen.title = fullScreen ? "退出全屏" : "全屏";
}

syncChromeIcons();

btnClose.addEventListener("click", () => {
  void adapter.windowAction(cardId, "close");
});

btnDockBack.addEventListener("click", () => {
  void adapter.windowAction(cardId, "dock-back");
});

btnPinTop.addEventListener("click", async () => {
  const res = await adapter.windowAction(cardId, "pin-top");
  alwaysOnTop = Boolean(res.alwaysOnTop);
  syncChromeIcons();
});

btnKeep.addEventListener("click", async () => {
  const next = !pinned;
  const updated = await adapter.setCardKept(cardId, next);
  pinned = Boolean(updated.pinned);
  syncChromeIcons();
  showToast(pinned ? "已收藏到桌面" : "已取消收藏");
});

btnScreenshot.addEventListener("click", async () => {
  btnScreenshot.disabled = true;
  try {
    const res = await adapter.windowAction(cardId, "screenshot");
    if (res.savedPath) showToast("已保存截图");
  } catch (err) {
    showToast(String(err));
  } finally {
    btnScreenshot.disabled = false;
  }
});

btnExport.addEventListener("click", async () => {
  btnExport.disabled = true;
  try {
    const res = await adapter.windowAction(cardId, "export");
    if (res.savedPath) showToast("已导出卡片");
  } catch (err) {
    showToast(String(err));
  } finally {
    btnExport.disabled = false;
  }
});

btnMinimize.addEventListener("click", () => {
  void adapter.windowAction(cardId, "minimize");
});

btnFullScreen.addEventListener("click", () => {
  void adapter.windowAction(cardId, "fullscreen");
});

(window as unknown as { __showcardSetFullScreen?: (active: boolean) => void }).__showcardSetFullScreen = (active: boolean) => {
  fullScreen = Boolean(active);
  syncChromeIcons();
};

async function init(): Promise<void> {
  if (!cardId) return;
  const [cardRes, winState, settings] = await Promise.all([
    adapter.getCard(cardId),
    adapter.windowAction(cardId, "state").catch(() => ({})),
    adapter.getSettings().catch(() => ({ theme: "auto" })),
  ]);

  const theme = applyThemeToDocument(
    (settings as { theme?: string }).theme ?? "auto",
    matchMedia("(prefers-color-scheme: dark)").matches,
  );
  titleEl.textContent = cardRes.card.title || "Showcard";
  document.title = cardRes.card.title || "Showcard";
  if (avatarEl) {
    const meta = resolveSourceAgentMeta(cardRes.card.sourceClient, theme === "midnight");
    if (meta) {
      avatarEl.src = meta.avatarUrl;
      avatarEl.alt = meta.label;
      avatarEl.title = `来自 ${meta.label}`;
      avatarEl.hidden = false;
    } else {
      avatarEl.hidden = true;
    }
  }
  pinned = Boolean(cardRes.card.pinned);
  alwaysOnTop = Boolean((winState as { alwaysOnTop?: boolean }).alwaysOnTop);
  fullScreen = Boolean((winState as { fullScreen?: boolean }).fullScreen);
  syncChromeIcons();

  function openDetachedMenu(x: number, y: number): void {
    openHanaContextMenu(x, y, [
      { label: "回到黑板桌面", icon: dockBackIcon(), onSelect: () => { void adapter.windowAction(cardId, "dock-back"); } },
      {
        label: alwaysOnTop ? "取消置顶" : "置顶窗口",
        icon: alwaysOnTop ? unpinIcon() : pinIcon(),
        checked: alwaysOnTop,
        onSelect: () => { btnPinTop.click(); },
      },
      {
        label: pinned ? "取消收藏" : "收藏此卡",
        icon: pinned ? starCheckIcon() : starIcon(),
        checked: pinned,
        onSelect: () => { btnKeep.click(); },
      },
      {
        label: fullScreen ? "退出全屏" : "全屏",
        icon: fullScreenIcon(fullScreen),
        checked: fullScreen,
        onSelect: () => { btnFullScreen.click(); },
      },
      { kind: "sep" },
      { label: "存为图片 (.png)", icon: screenshotIcon(), onSelect: () => { btnScreenshot.click(); } },
      { label: "导出卡片 (.card.zip)", icon: exportIcon(), onSelect: () => { btnExport.click(); } },
      { kind: "sep" },
      { label: "关闭窗口", icon: closeIcon(), danger: true, onSelect: () => { btnClose.click(); } },
    ]);
  }

  document.addEventListener("contextmenu", (ev) => {
    ev.preventDefault();
    openDetachedMenu(ev.clientX, ev.clientY);
  });

  const iframe = document.createElement("iframe");
  iframe.className = "detached-frame";
  iframe.setAttribute("sandbox", "allow-scripts allow-forms");
  const themeParam = theme === "midnight" ? "dark" : "light";
  iframe.src = `${cardRes.viewUrl}?embed=1&theme=${themeParam}`;
  bodyEl.innerHTML = "";
  bodyEl.appendChild(iframe);
  bindCardIframeBridge(iframe, cardId, adapter, {
    onContextMenu: (pos) => openDetachedMenu(pos.clientX, pos.clientY),
  });
}

void init();
