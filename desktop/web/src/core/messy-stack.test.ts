import { describe, expect, test } from "bun:test";
import { MESSY_STACK_VISIBLE, messyStackPose, poseToTransform } from "./messy-stack";

describe("messy-stack", () => {
  test("single-card pile stays upright and lifts on hover", () => {
    expect(messyStackPose("card-1", 0, 1, { hovered: false })).toEqual({ rotate: 0, x: 0, y: 0 });
    expect(messyStackPose("card-1", 0, 1, { hovered: true })).toEqual({ rotate: 0, x: 0, y: -3 });
  });

  test("multi-card pile is deterministic and fans out on hover", () => {
    const rest0 = messyStackPose("card-a", 0, MESSY_STACK_VISIBLE, { hovered: false });
    const rest0Repeat = messyStackPose("card-a", 0, MESSY_STACK_VISIBLE, { hovered: false });
    expect(rest0).toEqual(rest0Repeat);

    const rest2 = messyStackPose("card-c", 2, MESSY_STACK_VISIBLE, { hovered: false });
    const hover2 = messyStackPose("card-c", 2, MESSY_STACK_VISIBLE, { hovered: true });
    expect(hover2.y).toBeLessThan(rest2.y);
    expect(Math.abs(hover2.x)).toBeGreaterThan(Math.abs(rest2.x));
    expect(poseToTransform(hover2)).toContain("translate3d(");
  });
});
