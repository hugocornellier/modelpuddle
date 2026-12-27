import { expect, it } from "vitest";

import { overlaps, pushOut } from "../src/collision/query";
import { vec } from "../src/math/vector";
import { boxAt, outline, turnedBoxCorners } from "./support";

it("[regression] gives no push for shapes that do not overlap", () => {
  const platform = boxAt(0, 0, 160, 32);
  const pairs = [
    ["player above the platform", boxAt(64, 40, 16, 16), platform],
    ["player beside the platform", boxAt(170, 8, 16, 16), platform],
    ["player below the platform", boxAt(64, -30, 16, 16), platform],
    // The turned square's corner reaches past the platform's corner in x and y, but not across its edge.
    ["turned square off the corner", outline(turnedBoxCorners(vec(172, 44), 20, 20, Math.PI / 4)), platform],
    ["triangle off the corner", outline([vec(150, 50), vec(175, 25), vec(175, 50)]), platform],
  ] as const;
  for (const [label, shape, other] of pairs) {
    expect(pushOut(shape, other), `${label}: pushOut`).toBeNull();
    expect(pushOut(other, shape), `${label}: pushOut swapped`).toBeNull();
    expect(overlaps(shape, other), `${label}: overlaps`).toBe(false);
  }
});
