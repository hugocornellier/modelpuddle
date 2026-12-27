import { expect, it } from "vitest";

import { World } from "../src/dynamics/world";
import { boxAt, edges } from "./support";

it("a small player that sank 20 px into a wide platform is pushed back up on top", () => {
  const world = new World();
  const player = world.add(boxAt(64, 12, 16, 16, "dynamic"));
  world.add(boxAt(0, 0, 160, 32));

  world.step(1 / 60);

  const after = edges(player);
  expect(after.left, "player's left edge").toBeCloseTo(64, 6);
  expect(after.bottom, "player's feet").toBeCloseTo(32, 6);
});
