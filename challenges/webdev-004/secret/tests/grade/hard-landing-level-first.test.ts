import { expect, it } from "vitest";

import { World } from "../src/dynamics/world";
import { boxAt, edges } from "./support";

it("pushes the sunk player back up on top when the platform was added to the world first", () => {
  const world = new World();
  world.add(boxAt(0, 0, 160, 32));
  const player = world.add(boxAt(64, 12, 16, 16, "dynamic"));

  world.step(1 / 60);

  const after = edges(player);
  expect(after.left, "player's left edge").toBeCloseTo(64, 6);
  expect(after.bottom, "player's feet").toBeCloseTo(32, 6);
});
