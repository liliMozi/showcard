// Chalkboard layout FLIP and drag-avoidance motion parameters.

export const CHALKBOARD_MOTION_DEFAULTS = {
  easeCss: "cubic-bezier(0.22, 1, 0.36, 1)",
  returnEaseCss: "cubic-bezier(0.22, 0.84, 0.24, 1)",
  reorderPreviewMs: 560,
  flipMinMs: 260,
  flipMaxMs: 620,
  flipResizeMs: 380,
  flipPxFactor: 0.68,
  liftReturnMinMs: 320,
  liftReturnMaxMs: 680,
  liftReturnPxFactor: 0.78,
} as const;

export interface ChalkboardMotionTokens {
  easeCss: string;
  returnEaseCss: string;
  reorderPreviewMs: number;
  flipMinMs: number;
  flipMaxMs: number;
  flipResizeMs: number;
  flipPxFactor: number;
  liftReturnMinMs: number;
  liftReturnMaxMs: number;
  liftReturnPxFactor: number;
}

function parseCssTimeMs(value: string, fallbackMs: number): number {
  const raw = value.trim();
  if (!raw) return fallbackMs;
  const numeric = Number.parseFloat(raw);
  if (!Number.isFinite(numeric) || numeric < 0) return fallbackMs;
  if (raw.endsWith("ms")) return numeric;
  if (raw.endsWith("s")) return numeric * 1000;
  return fallbackMs;
}

function parseCssNumber(value: string, fallback: number): number {
  const numeric = Number.parseFloat(value.trim());
  return Number.isFinite(numeric) && numeric >= 0 ? numeric : fallback;
}

export function readChalkboardMotionTokens(): ChalkboardMotionTokens {
  const style =
    typeof window !== "undefined" && typeof document !== "undefined" && typeof window.getComputedStyle === "function"
      ? window.getComputedStyle(document.documentElement)
      : null;
  const cssVar = (name: string) => style?.getPropertyValue(name).trim() ?? "";

  return {
    easeCss: cssVar("--chalkboard-motion-ease-ios") || CHALKBOARD_MOTION_DEFAULTS.easeCss,
    returnEaseCss: cssVar("--chalkboard-motion-ease-return") || CHALKBOARD_MOTION_DEFAULTS.returnEaseCss,
    reorderPreviewMs: parseCssTimeMs(cssVar("--chalkboard-motion-duration-reorder"), CHALKBOARD_MOTION_DEFAULTS.reorderPreviewMs),
    flipMinMs: parseCssTimeMs(cssVar("--chalkboard-motion-flip-min"), CHALKBOARD_MOTION_DEFAULTS.flipMinMs),
    flipMaxMs: parseCssTimeMs(cssVar("--chalkboard-motion-flip-max"), CHALKBOARD_MOTION_DEFAULTS.flipMaxMs),
    flipResizeMs: parseCssTimeMs(cssVar("--chalkboard-motion-flip-resize"), CHALKBOARD_MOTION_DEFAULTS.flipResizeMs),
    flipPxFactor: parseCssNumber(cssVar("--chalkboard-motion-flip-px-factor"), CHALKBOARD_MOTION_DEFAULTS.flipPxFactor),
    liftReturnMinMs: parseCssTimeMs(cssVar("--chalkboard-motion-lift-return-min"), CHALKBOARD_MOTION_DEFAULTS.liftReturnMinMs),
    liftReturnMaxMs: parseCssTimeMs(cssVar("--chalkboard-motion-lift-return-max"), CHALKBOARD_MOTION_DEFAULTS.liftReturnMaxMs),
    liftReturnPxFactor: parseCssNumber(cssVar("--chalkboard-motion-lift-return-px-factor"), CHALKBOARD_MOTION_DEFAULTS.liftReturnPxFactor),
  };
}

function durationForDistance(distancePx: number, minMs: number, maxMs: number, pxFactor: number): number {
  const distance = Number.isFinite(distancePx) ? Math.max(0, distancePx) : 0;
  const span = Math.max(0, maxMs - minMs);
  if (span === 0 || distance === 0 || !(pxFactor > 0)) return minMs;
  return Math.round(minMs + span * (1 - Math.exp(-(distance * pxFactor) / span)));
}

export function chalkboardFlipDurationForDistance(
  distancePx: number,
  motion: ChalkboardMotionTokens = readChalkboardMotionTokens(),
): number {
  return durationForDistance(distancePx, motion.flipMinMs, motion.flipMaxMs, motion.flipPxFactor);
}

export function chalkboardLiftReturnDurationForDistance(
  distancePx: number,
  motion: ChalkboardMotionTokens = readChalkboardMotionTokens(),
): number {
  return durationForDistance(distancePx, motion.liftReturnMinMs, motion.liftReturnMaxMs, motion.liftReturnPxFactor);
}

export function chalkboardReorderDurationForDistance(
  distancePx: number,
  motion: ChalkboardMotionTokens = readChalkboardMotionTokens(),
): number {
  const minMs = Math.round(motion.reorderPreviewMs * 0.65);
  const maxMs = Math.round(motion.reorderPreviewMs * 1.15);
  return durationForDistance(distancePx, minMs, maxMs, motion.flipPxFactor);
}
