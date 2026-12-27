import { expect, it } from "vitest";

import { failingSeeds } from "./support";

it("meshes random large plates with up to five cut-outs exactly", () => {
  const { plates, failing } = failingSeeds(15000, { size: 10, outlineCorners: [4, 8], holes: [1, 5], holeCorners: [3, 4], holeSize: 3 });
  expect(plates).toBe(15000);
  expect(failing).toEqual([]);
}, 60_000);
