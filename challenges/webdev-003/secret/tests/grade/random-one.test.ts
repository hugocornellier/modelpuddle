import { expect, it } from "vitest";

import { failingSeeds } from "./support";

it("[regression] meshes random plates with one cut-out exactly", () => {
  const { plates, failing } = failingSeeds(20000, { size: 6, outlineCorners: [3, 6], holes: [1, 1], holeCorners: [3, 4], holeSize: 2 });
  expect(plates).toBe(20000);
  expect(failing).toEqual([]);
}, 60_000);
