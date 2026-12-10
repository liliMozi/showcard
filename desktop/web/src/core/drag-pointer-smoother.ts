// Frame-rate-independent pointer smoother for Chalkboard card dragging.

export const DEFAULT_DRAG_SMOOTH_OMEGA = 95;
const DEFAULT_SETTLE_DISTANCE_PX = 0.15;
const DEFAULT_SETTLE_SPEED_PX_PER_SEC = 2;
const MAX_DT_SECONDS = 0.05;

export interface DragPointerSmootherOptions {
  omega?: number;
  settleDistancePx?: number;
  settleSpeedPxPerSec?: number;
  onUpdate: (x: number, y: number) => void;
}

export interface DragPointerSmoother {
  setTarget: (x: number, y: number) => void;
  snap: (x: number, y: number) => void;
  getPosition: () => { x: number; y: number };
  stop: () => void;
}

export function formatDragPx(value: number): number {
  const rounded = Math.round(value * 100) / 100;
  return Object.is(rounded, -0) ? 0 : rounded;
}

export function stepCriticallyDampedAxis(
  value: number,
  velocity: number,
  target: number,
  omega: number,
  dtSeconds: number,
): { value: number; velocity: number } {
  if (!(dtSeconds > 0) || !(omega > 0)) {
    return { value, velocity };
  }
  const u = value - target;
  const b = velocity + omega * u;
  const decay = Math.exp(-omega * dtSeconds);
  return {
    value: target + decay * (u + b * dtSeconds),
    velocity: decay * (velocity - omega * b * dtSeconds),
  };
}

export function createDragPointerSmoother(options: DragPointerSmootherOptions): DragPointerSmoother {
  const omega = options.omega ?? DEFAULT_DRAG_SMOOTH_OMEGA;
  const settleDistancePx = options.settleDistancePx ?? DEFAULT_SETTLE_DISTANCE_PX;
  const settleSpeedPxPerSec = options.settleSpeedPxPerSec ?? DEFAULT_SETTLE_SPEED_PX_PER_SEC;

  let x = 0;
  let y = 0;
  let vx = 0;
  let vy = 0;
  let targetX = 0;
  let targetY = 0;
  let running = false;
  let rafId = 0;
  let lastTime = 0;

  const stopRaf = () => {
    if (rafId) {
      cancelAnimationFrame(rafId);
      rafId = 0;
    }
  };

  const step = () => {
    rafId = 0;
    if (!running) return;
    const now = performance.now();
    const dt = Math.min(Math.max((now - lastTime) / 1000, 0), MAX_DT_SECONDS);
    lastTime = now;

    if (dt > 0) {
      const nextX = stepCriticallyDampedAxis(x, vx, targetX, omega, dt);
      const nextY = stepCriticallyDampedAxis(y, vy, targetY, omega, dt);
      x = nextX.value;
      vx = nextX.velocity;
      y = nextY.value;
      vy = nextY.velocity;
    }

    if (
      Math.hypot(targetX - x, targetY - y) <= settleDistancePx &&
      Math.hypot(vx, vy) <= settleSpeedPxPerSec
    ) {
      x = targetX;
      y = targetY;
      vx = 0;
      vy = 0;
      running = false;
      options.onUpdate(x, y);
      return;
    }

    options.onUpdate(x, y);
    rafId = requestAnimationFrame(step);
  };

  const snap = (nextX: number, nextY: number) => {
    stopRaf();
    running = false;
    x = nextX;
    y = nextY;
    targetX = nextX;
    targetY = nextY;
    vx = 0;
    vy = 0;
    options.onUpdate(x, y);
  };

  const setTarget = (nextX: number, nextY: number) => {
    targetX = nextX;
    targetY = nextY;
    if (
      !running &&
      Math.hypot(targetX - x, targetY - y) <= settleDistancePx &&
      Math.hypot(vx, vy) <= settleSpeedPxPerSec
    ) {
      snap(nextX, nextY);
      return;
    }
    if (!running) {
      running = true;
      lastTime = performance.now();
      rafId = requestAnimationFrame(step);
    }
  };

  const stop = () => {
    running = false;
    vx = 0;
    vy = 0;
    stopRaf();
  };

  return {
    setTarget,
    snap,
    getPosition: () => ({ x, y }),
    stop,
  };
}
