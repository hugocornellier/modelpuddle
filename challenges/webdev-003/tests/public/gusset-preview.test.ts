import { expect, it } from "vitest";

import { meshArea } from "../src/mesh/measure";
import { planJob } from "../src/planner";
import { GUSSET_JOB, GUSSET_NET_AREA, overlappingPairs } from "./support";

it("meshes the corner gusset without overlapping triangles or repairs", () => {
  const plate = planJob(GUSSET_JOB).plates[0];
  expect(meshArea(plate.mesh!.vertices, plate.mesh!.triangles)).toBeCloseTo(GUSSET_NET_AREA, 6);
  expect(overlappingPairs(plate.mesh!)).toEqual([]);
  expect(plate.issues).toEqual([]);
});
