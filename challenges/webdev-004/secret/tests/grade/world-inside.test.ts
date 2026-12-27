import { expect, it } from "vitest";

import { loadLevel } from "../src/editor/level";
import { edges } from "./support";

it("a crate placed inside a block comes out by the block's nearest side on the next step", () => {
  const level = loadLevel({
    name: "Crates in blocks",
    gravity: 0,
    spawn: [1000, 1000],
    pieces: [
      // Block covering x 0 to 200 and y 0 to 100; the crate's top-left corner area is nearest the top.
      { type: "block", at: [100, 50], size: [200, 100] },
      { type: "crate", at: [62, 82], size: [24, 24] },
      // Block covering x 400 to 600 and y 0 to 100; this crate is nearest the right side.
      { type: "block", at: [500, 50], size: [200, 100] },
      { type: "crate", at: [585, 40], size: [20, 40] },
    ],
  });
  level.world.step(1 / 60);
  const [, topCrate, , sideCrate] = level.world.bodies;

  const top = edges(topCrate);
  expect(top.bottom, "first crate's bottom").toBeCloseTo(100, 6);
  expect(top.left, "first crate's left edge").toBeCloseTo(50, 6);

  const side = edges(sideCrate);
  expect(side.left, "second crate's left edge").toBeCloseTo(600, 6);
  expect(side.bottom, "second crate's bottom").toBeCloseTo(20, 6);
});
