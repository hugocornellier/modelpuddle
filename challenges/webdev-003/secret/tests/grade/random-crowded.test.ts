import { expect, it } from "vitest";

import { failingSeeds } from "./support";

it("meshes random plates crowded with cut-outs exactly", () => {
  const { plates, failing } = failingSeeds(10000, { size: 12, outlineCorners: [4, 8], holes: [4, 8], holeCorners: [3, 3], holeSize: 2 });
  expect(plates).toBe(10000);
  expect(failing).toEqual([]);
}, 60_000);
