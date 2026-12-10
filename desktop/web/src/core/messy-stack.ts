// Evergarden messy-stack geometry & WAAPI spring FLIP helpers.
// Ported faithfully from Evergarden (`src/messy-stack.ts`): mess = 1.0, hover spread = 0.3.

export interface MessyStackPose {
  rotate: number;
  x: number;
  y: number;
}

export interface MessyStackOptions {
  mess?: number;
  spread?: number;
  hovered?: boolean;
}

export const MESSY_STACK_VISIBLE = 3;

function fnv1a(text: string): number {
  let hash = 2166136261;
  for (let i = 0; i < text.length; i += 1) {
    hash ^= text.charCodeAt(i);
    hash = Math.imul(hash, 16777619);
  }
  return hash >>> 0;
}

function stableUnit(id: string, salt: string): number {
  return ((fnv1a(`${id}#${salt}`) % 10000) / 10000) * 2 - 1;
}

export function messyStackPose(
  id: string,
  slot: number,
  visible: number,
  { mess = 1, spread = 0.3, hovered = false }: MessyStackOptions = {},
): MessyStackPose {
  if (visible <= 1) return { rotate: 0, x: 0, y: hovered ? -3 : 0 };
  const tilt = stableUnit(id, "r");
  const drift = stableUnit(id, "x");
  const sink = stableUnit(id, "y");
  const front = slot === 0;
  let rotate = tilt * (1.5 + 7 * mess) * (front ? 0.45 : 1);
  let x = drift * (2 + 9 * mess) * (front ? 0.3 : 1);
  let y = -slot * 3 + sink * (1 + 4 * mess);
  if (hovered) {
    const depth = slot / Math.max(visible - 1, 1);
    rotate += (slot - (visible - 1) / 2) * (4 + 10 * spread);
    x += front ? 0 : Math.sign(drift || 1) * (6 + 22 * spread) * depth;
    y -= 4 + 6 * spread * depth;
  }
  return { rotate, x, y };
}

export function poseToTransform(p: MessyStackPose): string {
  return `translate3d(${p.x.toFixed(2)}px, ${p.y.toFixed(2)}px, 0) rotate(${p.rotate.toFixed(2)}deg)`;
}

export function captureRects(root: ParentNode, selector: string, keyAttr: string): Map<string, DOMRect> {
  const out = new Map<string, DOMRect>();
  root.querySelectorAll<HTMLElement>(selector).forEach((el) => {
    const k = el.getAttribute(keyAttr);
    if (k) out.set(k, el.getBoundingClientRect());
  });
  return out;
}

export function animateSpringFlip(
  root: ParentNode,
  selector: string,
  keyAttr: string,
  before: Map<string, DOMRect>,
  fallbackOrigin?: DOMRect | null,
): void {
  if (typeof window === "undefined" || !before.size) return;
  if (window.matchMedia?.("(prefers-reduced-motion: reduce)").matches) return;

  const cs = getComputedStyle(document.documentElement);
  const easing = cs.getPropertyValue("--ease-stack-spring").trim() || "cubic-bezier(0.16, 1, 0.3, 1)";
  const nodes = Array.from(root.querySelectorAll<HTMLElement>(selector));

  nodes.forEach((el, idx) => {
    const key = el.getAttribute(keyAttr);
    if (!key) return;
    const prev = before.get(key) ?? fallbackOrigin;
    if (!prev) return;
    const next = el.getBoundingClientRect();
    const dx = prev.left + prev.width / 2 - (next.left + next.width / 2);
    const dy = prev.top + prev.height / 2 - (next.top + next.height / 2);
    const sx = next.width > 0 ? prev.width / next.width : 1;
    const sy = next.height > 0 ? prev.height / next.height : 1;
    if (Math.abs(dx) < 1 && Math.abs(dy) < 1 && Math.abs(sx - 1) < 0.02 && Math.abs(sy - 1) < 0.02) {
      return;
    }
    el.animate(
      [
        { transform: `translate3d(${dx}px, ${dy}px, 0) scale(${sx}, ${sy})`, opacity: before.has(key) ? 1 : 0.4 },
        { transform: "translate3d(0, 0, 0) scale(1, 1)", opacity: 1 },
      ],
      {
        duration: 560,
        delay: Math.min(idx * 35, 180),
        easing,
        fill: "backwards",
      },
    );
  });
}
