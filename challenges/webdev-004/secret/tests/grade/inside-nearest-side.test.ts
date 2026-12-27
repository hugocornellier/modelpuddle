import { it } from "vitest";

import { pushOut } from "../src/collision/query";
import { vec } from "../src/math/vector";
import { boxAt, expectPush } from "./support";

it("a box completely inside another leaves by the nearest side, whichever box is first", () => {
  // The outer block covers x 0 to 200 and y 0 to 100.
  const block = boxAt(0, 0, 200, 100);
  const cases = [
    // [label, left, bottom, width, height, direction out of the block, distance]
    ["near the top", 50, 70, 24, 24, vec(0, 1), 30],
    ["near the bottom", 120, 9, 10, 30, vec(0, -1), 39],
    ["near the left side", 12, 40, 30, 12, vec(-1, 0), 42],
    ["near the right side", 160, 20, 30, 50, vec(1, 0), 40],
    ["tall and thin near the top", 90, 60, 6, 36, vec(0, 1), 40],
    ["wide and flat near the left side", 4, 30, 60, 40, vec(-1, 0), 64],
  ] as const;
  for (const [label, left, bottom, width, height, direction, distance] of cases) {
    const inner = boxAt(left, bottom, width, height, "dynamic");
    expectPush(pushOut(inner, block), direction, distance, `${label}: inner out of block`);
    expectPush(pushOut(block, inner), vec(-direction.x, -direction.y), distance, `${label}: block off inner`);
  }
});
