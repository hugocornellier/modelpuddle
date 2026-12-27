import { expect, it } from "vitest";

import { failingSeeds } from "./support";

it("meshes random small plates with several cut-outs exactly", () => {
  const { plates, failing } = failingSeeds(15000, { size: 8, outlineCorners: [4, 8], holes: [1, 3], holeCorners: [3, 4], holeSize: 2 });
  expect(plates).toBe(15000);
  expect(failing).toEqual([]);
}, 60_000);
