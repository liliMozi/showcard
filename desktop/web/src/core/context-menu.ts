// Hana / Evergarden custom context menu & WKWebView-native inline prompt.
// Replaces WebKit's default Reload / Inspect Element menu across all Showcard surfaces.

export type HanaMenuEntry =
  | {
      kind?: "item";
      label: string;
      icon?: string;
      checked?: boolean;
      danger?: boolean;
      disabled?: boolean;
      onSelect: () => void | Promise<void>;
    }
  | { kind: "sep" }
  | { kind: "label"; text: string };

export interface HanaInlinePromptOptions {
  x: number;
  y: number;
  title: string;
  initialValue?: string;
  placeholder?: string;
  confirmLabel?: string;
}

const VIEWPORT_MARGIN = 8;
let activeCleanup: (() => void) | null = null;

export function closeHanaContextMenu(): void {
  if (activeCleanup) {
    const fn = activeCleanup;
    activeCleanup = null;
    fn();
  }
}

function clampPopoverPosition(
  x: number,
  y: number,
  width: number,
  height: number,
): { left: number; top: number; origin: string } {
  const vw = Math.max(200, window.innerWidth || 800);
  const vh = Math.max(200, window.innerHeight || 600);
  let left = x;
  let top = y;
  let flipX = false;
  let flipY = false;

  if (left + width > vw - VIEWPORT_MARGIN) {
    left = Math.max(VIEWPORT_MARGIN, x - width);
    flipX = true;
  }
  if (left < VIEWPORT_MARGIN) left = VIEWPORT_MARGIN;

  if (top + height > vh - VIEWPORT_MARGIN) {
    top = Math.max(VIEWPORT_MARGIN, y - height);
    flipY = true;
  }
  if (top < VIEWPORT_MARGIN) top = VIEWPORT_MARGIN;

  const origin = `${flipY ? "bottom" : "top"} ${flipX ? "right" : "left"}`;
  return { left, top, origin };
}

export function openHanaContextMenu(x: number, y: number, entries: HanaMenuEntry[]): void {
  closeHanaContextMenu();

  // Prune leading/trailing/consecutive separators for a clean menu surface.
  const cleaned: HanaMenuEntry[] = [];
  for (const entry of entries) {
    if (entry.kind === "sep") {
      if (cleaned.length === 0 || cleaned[cleaned.length - 1].kind === "sep") continue;
    }
    cleaned.push(entry);
  }
  while (cleaned.length > 0 && cleaned[cleaned.length - 1].kind === "sep") {
    cleaned.pop();
  }
  if (cleaned.length === 0) return;

  const root = document.createElement("div");
  root.className = "hana-menu";
  root.setAttribute("role", "menu");
  root.tabIndex = -1;

  const surface = document.createElement("div");
  surface.className = "hana-menu-surface";

  const focusableButtons: HTMLButtonElement[] = [];

  for (const entry of cleaned) {
    if (entry.kind === "sep") {
      const sep = document.createElement("div");
      sep.className = "hana-menu-sep";
      sep.setAttribute("role", "separator");
      surface.appendChild(sep);
      continue;
    }
    if (entry.kind === "label") {
      const lbl = document.createElement("div");
      lbl.className = "hana-menu-label";
      lbl.textContent = entry.text;
      surface.appendChild(lbl);
      continue;
    }

    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = `hana-menu-item${entry.danger ? " hana-menu-item--danger" : ""}`;
    btn.setAttribute("role", "menuitem");
    if (entry.disabled) {
      btn.disabled = true;
    }

    if (entry.icon) {
      const ic = document.createElement("span");
      ic.className = "hana-menu-icon";
      ic.setAttribute("aria-hidden", "true");
      ic.innerHTML = entry.icon;
      btn.appendChild(ic);
    }

    const txt = document.createElement("span");
    txt.className = "hana-menu-text";
    txt.textContent = entry.label;
    btn.appendChild(txt);

    if (entry.checked) {
      const check = document.createElement("span");
      check.className = "hana-menu-check";
      check.setAttribute("aria-hidden", "true");
      check.innerHTML = `<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg>`;
      btn.appendChild(check);
    }

    btn.addEventListener("click", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      if (entry.disabled) return;
      closeHanaContextMenu();
      void entry.onSelect();
    });

    if (!entry.disabled) {
      focusableButtons.push(btn);
    }
    surface.appendChild(btn);
  }

  root.appendChild(surface);
  root.style.left = "0px";
  root.style.top = "0px";
  root.style.visibility = "hidden";
  document.body.appendChild(root);

  const rect = root.getBoundingClientRect();
  const pos = clampPopoverPosition(x, y, rect.width || 184, rect.height || 160);
  root.style.left = `${Math.round(pos.left)}px`;
  root.style.top = `${Math.round(pos.top)}px`;
  surface.style.transformOrigin = pos.origin;
  root.style.visibility = "";
  requestAnimationFrame(() => {
    root.setAttribute("data-open", "true");
  });

  let focusedIndex = -1;
  const setFocused = (idx: number) => {
    focusedIndex = idx;
    focusableButtons.forEach((b, i) => {
      if (i === idx) {
        b.setAttribute("data-focused", "true");
        b.focus({ preventScroll: true });
      } else {
        b.removeAttribute("data-focused");
      }
    });
  };

  const onPointerDown = (ev: PointerEvent) => {
    if (!root.contains(ev.target as Node | null)) {
      closeHanaContextMenu();
    }
  };
  const onKeyDown = (ev: KeyboardEvent) => {
    if (ev.key === "Escape") {
      ev.preventDefault();
      closeHanaContextMenu();
      return;
    }
    if (focusableButtons.length === 0) return;
    if (ev.key === "ArrowDown") {
      ev.preventDefault();
      setFocused((focusedIndex + 1) % focusableButtons.length);
    } else if (ev.key === "ArrowUp") {
      ev.preventDefault();
      setFocused((focusedIndex - 1 + focusableButtons.length) % focusableButtons.length);
    } else if (ev.key === "Home") {
      ev.preventDefault();
      setFocused(0);
    } else if (ev.key === "End") {
      ev.preventDefault();
      setFocused(focusableButtons.length - 1);
    } else if (ev.key === "Enter" && focusedIndex >= 0) {
      ev.preventDefault();
      focusableButtons[focusedIndex]?.click();
    }
  };
  const onDismiss = () => closeHanaContextMenu();

  window.addEventListener("pointerdown", onPointerDown, true);
  window.addEventListener("keydown", onKeyDown, true);
  window.addEventListener("blur", onDismiss);
  window.addEventListener("resize", onDismiss);

  activeCleanup = () => {
    window.removeEventListener("pointerdown", onPointerDown, true);
    window.removeEventListener("keydown", onKeyDown, true);
    window.removeEventListener("blur", onDismiss);
    window.removeEventListener("resize", onDismiss);
    root.remove();
  };
}

export function openHanaInlinePrompt(opts: HanaInlinePromptOptions): Promise<string | null> {
  closeHanaContextMenu();

  return new Promise((resolve) => {
    let settled = false;
    const finish = (value: string | null) => {
      if (settled) return;
      settled = true;
      closeHanaContextMenu();
      resolve(value);
    };

    const root = document.createElement("div");
    root.className = "hana-menu hana-prompt";
    root.setAttribute("role", "dialog");
    root.setAttribute("aria-label", opts.title);

    const surface = document.createElement("div");
    surface.className = "hana-menu-surface hana-prompt-surface";

    const title = document.createElement("div");
    title.className = "hana-prompt-title";
    title.textContent = opts.title;

    const input = document.createElement("input");
    input.type = "text";
    input.className = "hana-prompt-input";
    input.value = opts.initialValue ?? "";
    input.placeholder = opts.placeholder ?? "";

    const actions = document.createElement("div");
    actions.className = "hana-prompt-actions";

    const cancelBtn = document.createElement("button");
    cancelBtn.type = "button";
    cancelBtn.className = "hana-btn hana-btn--sm";
    cancelBtn.textContent = "取消";
    cancelBtn.addEventListener("click", () => finish(null));

    const okBtn = document.createElement("button");
    okBtn.type = "button";
    okBtn.className = "hana-btn hana-btn--sm hana-btn--primary";
    okBtn.textContent = opts.confirmLabel ?? "确定";
    okBtn.addEventListener("click", () => {
      const trimmed = input.value.trim();
      finish(trimmed ? trimmed : null);
    });

    actions.append(cancelBtn, okBtn);
    surface.append(title, input, actions);
    root.appendChild(surface);

    root.style.left = "0px";
    root.style.top = "0px";
    root.style.visibility = "hidden";
    document.body.appendChild(root);

    const rect = root.getBoundingClientRect();
    const pos = clampPopoverPosition(opts.x, opts.y, rect.width || 240, rect.height || 108);
    root.style.left = `${Math.round(pos.left)}px`;
    root.style.top = `${Math.round(pos.top)}px`;
    surface.style.transformOrigin = pos.origin;
    root.style.visibility = "";
    requestAnimationFrame(() => {
      root.setAttribute("data-open", "true");
      input.focus();
      input.select();
    });

    input.addEventListener("keydown", (ev) => {
      if (ev.key === "Enter") {
        ev.preventDefault();
        okBtn.click();
      } else if (ev.key === "Escape") {
        ev.preventDefault();
        finish(null);
      }
    });

    const onPointerDown = (ev: PointerEvent) => {
      if (!root.contains(ev.target as Node | null)) {
        finish(null);
      }
    };
    const onResize = () => finish(null);

    window.addEventListener("pointerdown", onPointerDown, true);
    window.addEventListener("resize", onResize);

    activeCleanup = () => {
      window.removeEventListener("pointerdown", onPointerDown, true);
      window.removeEventListener("resize", onResize);
      root.remove();
      if (!settled) {
        settled = true;
        resolve(null);
      }
    };
  });
}
