import { it } from "vitest";

import { vec, type Vec } from "../src/math/vector";
import { convexHull, expectShortestPush, outline, randomSource } from "./support";

function randomConvex(random: () => number, centre: Vec, radius: number): Vec[] {
  for (;;) {
    const count = 3 + Math.floor(random() * 7);
    const stretch = 0.3 + random() * 1.4;
    const turn = random() * Math.PI * 2;
    const points: Vec[] = [];
    for (let index = 0; index < count; index++) {
      const angle = random() * Math.PI * 2;
      const reach = radius * (0.3 + 0.7 * random());
      const x = Math.cos(angle) * reach * stretch;
      const y = Math.sin(angle) * reach;
      points.push(
        vec(centre.x + x * Math.cos(turn) - y * Math.sin(turn), centre.y + x * Math.sin(turn) + y * Math.cos(turn)),
      );
    }
    const hull = convexHull(points);
    if (hull.length >= 3) {
      return hull;
    }
  }
}

it("pushes overlapping convex polygons apart by the shortest move, checked on 400 random pairs", () => {
  const random = randomSource(0xc0ffee);
  for (let index = 0; index < 400; index++) {
    const bigRadius = 10 + random() * 120;
    const big = outline(randomConvex(random, vec(0, 0), bigRadius));
    const radius = 3 + random() * (random() < 0.6 ? 30 : 120);
    const offset = random() * (bigRadius + radius);
    const angle = random() * Math.PI * 2;
    const small = outline(randomConvex(random, vec(Math.cos(angle) * offset, Math.sin(angle) * offset), radius));
    expectShortestPush(small, big, `pair ${index}`);
    expectShortestPush(big, small, `pair ${index} swapped`);
  }
});
