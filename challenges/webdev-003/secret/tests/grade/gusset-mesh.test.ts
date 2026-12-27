import { expect, it } from "vitest";

import { planJob } from "../src/planner";
import { GUSSET_JOB, meshProblems } from "./support";

it("meshes the corner gusset exactly", () => {
  const plate = planJob(GUSSET_JOB).plates[0];
  expect(meshProblems(plate.outline, plate.cutouts, plate.mesh!)).toEqual([]);
  expect(plate.issues).toEqual([]);
});
