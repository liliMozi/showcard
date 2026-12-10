import {
  applyThemeToDocument,
  installAppChromeGuards,
  LoopbackAdapter,
  type HostStatus,
  type RecipeItem,
  type ShowcardAdapter,
} from "../core/api";
import type { AppSettings } from "../core/board-model";
import { createAgentAvatarImg } from "../core/agent-avatar";
import { openHanaContextMenu } from "../core/context-menu";
import { closeIcon, copyIcon } from "../core/icons";

installAppChromeGuards();
const adapter: ShowcardAdapter = new LoopbackAdapter();
const root = document.getElementById("store-root")!;
const previewSlot = document.getElementById("preview-slot")!;
const tabsEl = document.getElementById("store-tabs")!;
const toastEl = document.getElementById("toast")!;

type StoreTab = "recipes" | "connect";

const params = new URLSearchParams(location.search);
let activeTab: StoreTab = params.get("tab") === "connect" ? "connect" : "recipes";
let activeCategory = "all";
let recipes: RecipeItem[] = [];
let hostsList: HostStatus[] = [];
let curSettings: AppSettings = {
  theme: "auto",
  alwaysOnTop: false,
  restorePinnedOnLaunch: true,
  autoOpenOnDetach: true,
};
let toastTimer = 0;

function showToast(msg: string): void {
  toastEl.textContent = msg;
  toastEl.setAttribute("data-open", "true");
  if (toastTimer) window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => {
    toastEl.setAttribute("data-open", "false");
  }, 1800);
}

function categoryMatch(rec: RecipeItem, cat: string): boolean {
  if (cat === "all") return true;
  if (cat === "folio") return rec.id.startsWith("hana-folio-") || rec.id === "hana-card-style";
  if (cat === "magic") return rec.id.startsWith("hana-magic-");
  return !rec.id.startsWith("hana-");
}

function openRecipePreview(rec: RecipeItem): void {
  previewSlot.innerHTML = "";
  const overlay = document.createElement("div");
  overlay.className = "focus-backdrop";
  overlay.style.top = "42px";

  const bar = document.createElement("div");
  bar.className = "focus-bar";

  const title = document.createElement("div");
  title.className = "focus-title";
  title.textContent = rec.name;

  const closeBtn = document.createElement("button");
  closeBtn.type = "button";
  closeBtn.className = "chrome-btn";
  closeBtn.title = "关闭预览";
  closeBtn.innerHTML = closeIcon();
  closeBtn.addEventListener("click", () => {
    previewSlot.innerHTML = "";
  });

  bar.append(title, closeBtn);

  const isDark = document.documentElement.getAttribute("data-theme") === "midnight";
  const iframe = document.createElement("iframe");
  iframe.className = "focus-frame";
  iframe.setAttribute("sandbox", "allow-scripts allow-forms");
  iframe.src = `/recipes/${encodeURIComponent(rec.id)}/preview/index.html?theme=${isDark ? "dark" : "light"}`;

  overlay.append(bar, iframe);
  previewSlot.appendChild(overlay);
}

function renderRecipes(): void {
  root.innerHTML = "";

  const pills = document.createElement("div");
  pills.className = "category-pills";
  const categories = [
    { id: "all", label: "全部" },
    { id: "folio", label: "花笺" },
    { id: "magic", label: "魔法卡片" },
    { id: "dev", label: "开发工具" },
  ];
  for (const cat of categories) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "cat-pill";
    btn.textContent = cat.label;
    btn.setAttribute("aria-pressed", activeCategory === cat.id ? "true" : "false");
    btn.addEventListener("click", () => {
      activeCategory = cat.id;
      renderRecipes();
    });
    pills.appendChild(btn);
  }
  root.appendChild(pills);

  const grid = document.createElement("div");
  grid.className = "recipe-grid";
  for (const rec of recipes.filter((r) => categoryMatch(r, activeCategory))) {
    const card = document.createElement("div");
    card.className = "recipe-card";
    card.addEventListener("click", () => openRecipePreview(rec));
    card.addEventListener("contextmenu", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      openHanaContextMenu(ev.clientX, ev.clientY, [
        { label: "预览配方", onSelect: () => openRecipePreview(rec) },
        {
          label: rec.installed ? "停用配方" : "启用配方",
          checked: rec.installed,
          onSelect: async () => {
            try {
              await adapter.setRecipeInstalled(rec.id, !rec.installed);
              recipes = await adapter.listRecipes();
              renderRecipes();
            } catch (err) {
              showToast(String(err));
            }
          },
        },
      ]);
    });

    const icon = document.createElement("img");
    icon.className = "recipe-icon";
    icon.src = `/ui/assets/recipe_icons/${encodeURIComponent(rec.id)}.png`;
    icon.alt = "";
    icon.draggable = false;

    const info = document.createElement("div");
    info.className = "recipe-info";
    const name = document.createElement("div");
    name.className = "recipe-name";
    name.textContent = rec.name;
    const sum = document.createElement("div");
    sum.className = "recipe-summary";
    sum.textContent = rec.summary;
    info.append(name, sum);

    const toggle = document.createElement("button");
    toggle.type = "button";
    toggle.className = `hana-btn hana-btn--sm ${rec.installed ? "hana-btn--active" : ""}`;
    toggle.textContent = rec.installed ? "已启用" : "启用";
    toggle.addEventListener("click", async (ev) => {
      ev.stopPropagation();
      toggle.disabled = true;
      try {
        await adapter.setRecipeInstalled(rec.id, !rec.installed);
        recipes = await adapter.listRecipes();
        renderRecipes();
      } catch (err) {
        showToast(String(err));
      } finally {
        toggle.disabled = false;
      }
    });

    card.append(icon, info, toggle);
    grid.appendChild(card);
  }
  root.appendChild(grid);
}

function renderConnect(): void {
  root.innerHTML = "";
  const wrap = document.createElement("div");
  wrap.className = "connect-section";

  // Coding Agents
  const agentsBlock = document.createElement("section");
  const agentsTitle = document.createElement("h3");
  agentsTitle.className = "section-title";
  agentsTitle.textContent = "Coding Agent 接入";
  agentsBlock.appendChild(agentsTitle);

  const list = document.createElement("div");
  list.className = "agent-list";
  for (const host of hostsList) {
    const row = document.createElement("div");
    row.className = "agent-row";
    row.addEventListener("contextmenu", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      openHanaContextMenu(ev.clientX, ev.clientY, [
        {
          label: "复制配置片段",
          icon: copyIcon(),
          onSelect: async () => {
            await adapter.copyText(host.snippet);
            showToast(`已复制 ${host.name} 配置`);
          },
        },
        {
          label: host.connected ? "断开接入" : "一键接入",
          checked: host.connected,
          onSelect: async () => {
            try {
              const res = await adapter.setHostConnected(host.id, !host.connected);
              hostsList = res.hosts;
              renderConnect();
              if (res.message) showToast(res.message);
            } catch (err) {
              showToast(String(err));
            }
          },
        },
      ]);
    });

    const dot = document.createElement("span");
    dot.className = `status-dot ${host.connected ? "status-dot--on" : ""}`;

    const avatar = createAgentAvatarImg(host.id, 22);

    const name = document.createElement("span");
    name.className = "agent-name";
    name.textContent = host.name;

    const mode = document.createElement("span");
    mode.className = "agent-mode";
    mode.textContent = host.inlineLabel;

    const copyBtn = document.createElement("button");
    copyBtn.type = "button";
    copyBtn.className = "chrome-btn";
    copyBtn.title = "复制配置片段";
    copyBtn.innerHTML = copyIcon();
    copyBtn.addEventListener("click", async () => {
      await adapter.copyText(host.snippet);
      showToast(`已复制 ${host.name} 配置`);
    });

    const actBtn = document.createElement("button");
    actBtn.type = "button";
    actBtn.className = `hana-btn hana-btn--sm ${host.connected ? "hana-btn--active" : ""}`;
    actBtn.textContent = !host.canAutoInstall && host.connected ? "已内置" : host.connected ? "已接入" : "接入";
    actBtn.addEventListener("click", async () => {
      actBtn.disabled = true;
      try {
        const res = await adapter.setHostConnected(host.id, !host.connected);
        hostsList = res.hosts;
        renderConnect();
        showToast(res.message || (host.connected ? `已断开 ${host.name}` : `已接入 ${host.name}`));
      } catch (err) {
        showToast(String(err));
      } finally {
        actBtn.disabled = false;
      }
    });

    if (avatar) {
      row.append(dot, avatar, name, mode, copyBtn, actBtn);
    } else {
      row.append(dot, name, mode, copyBtn, actBtn);
    }
    list.appendChild(row);
  }
  agentsBlock.appendChild(list);
  wrap.appendChild(agentsBlock);

  const div = document.createElement("div");
  div.className = "divider";
  wrap.appendChild(div);

  // Appearance & Behavior
  const prefBlock = document.createElement("section");
  const prefTitle = document.createElement("h3");
  prefTitle.className = "section-title";
  prefTitle.textContent = "外观与行为";
  prefBlock.appendChild(prefTitle);

  // Theme
  const themeRow = document.createElement("div");
  themeRow.className = "setting-row";
  const themeLbl = document.createElement("span");
  themeLbl.className = "setting-label";
  themeLbl.textContent = "主题";
  const seg = document.createElement("div");
  seg.className = "seg-group";
  const themeOpts: Array<{ id: AppSettings["theme"]; label: string }> = [
    { id: "warm-paper", label: "暖纸" },
    { id: "midnight", label: "夜色" },
    { id: "auto", label: "跟随系统" },
  ];
  for (const opt of themeOpts) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "seg-opt";
    b.textContent = opt.label;
    b.setAttribute("aria-pressed", curSettings.theme === opt.id ? "true" : "false");
    b.addEventListener("click", async () => {
      curSettings = await adapter.updateSettings({ theme: opt.id });
      applyThemeToDocument(curSettings.theme, matchMedia("(prefers-color-scheme: dark)").matches);
      renderConnect();
    });
    seg.appendChild(b);
  }
  themeRow.append(themeLbl, seg);
  prefBlock.appendChild(themeRow);

  // Two essential behavior toggles
  const toggles: Array<{ key: "autoOpenOnDetach" | "restorePinnedOnLaunch"; label: string }> = [
    { key: "autoOpenOnDetach", label: "拆窗时自动弹出独立窗口" },
    { key: "restorePinnedOnLaunch", label: "启动时恢复已收藏的卡片窗口" },
  ];
  for (const item of toggles) {
    const row = document.createElement("div");
    row.className = "setting-row";
    const lbl = document.createElement("span");
    lbl.className = "setting-label";
    lbl.textContent = item.label;
    const sw = document.createElement("button");
    sw.type = "button";
    sw.role = "switch";
    sw.className = "hana-switch";
    sw.setAttribute("aria-checked", curSettings[item.key] ? "true" : "false");
    sw.addEventListener("click", async () => {
      curSettings = await adapter.updateSettings({ [item.key]: !curSettings[item.key] });
      renderConnect();
    });
    row.append(lbl, sw);
    prefBlock.appendChild(row);
  }

  wrap.appendChild(prefBlock);
  root.appendChild(wrap);
}

function syncTabs(): void {
  tabsEl.querySelectorAll<HTMLButtonElement>(".store-tab").forEach((btn) => {
    btn.setAttribute("aria-selected", btn.dataset.tab === activeTab ? "true" : "false");
  });
  if (activeTab === "recipes") renderRecipes();
  else renderConnect();
}

tabsEl.querySelectorAll<HTMLButtonElement>(".store-tab").forEach((btn) => {
  btn.addEventListener("click", () => {
    activeTab = btn.dataset.tab === "connect" ? "connect" : "recipes";
    previewSlot.innerHTML = "";
    syncTabs();
  });
});

(window as unknown as { __showcardSwitchTab?: (tab: string) => void }).__showcardSwitchTab = (tab: string) => {
  activeTab = tab === "connect" ? "connect" : "recipes";
  previewSlot.innerHTML = "";
  syncTabs();
};

window.addEventListener("keydown", (ev) => {
  if (ev.key === "Escape" && previewSlot.innerHTML !== "") {
    previewSlot.innerHTML = "";
  }
});

async function loadAll(): Promise<void> {
  const [r, h, s] = await Promise.all([adapter.listRecipes(), adapter.listHosts(), adapter.getSettings()]);
  recipes = r;
  hostsList = h;
  curSettings = s;
  applyThemeToDocument(s.theme, matchMedia("(prefers-color-scheme: dark)").matches);
  syncTabs();
}

void loadAll();
adapter.subscribeBoard(() => {
  void loadAll();
});
