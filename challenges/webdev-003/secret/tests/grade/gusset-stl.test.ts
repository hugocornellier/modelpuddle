import { expect, it } from "vitest";

import { plateStl } from "../src/export/stl";
import { planJob } from "../src/planner";
import { GUSSET_JOB, stlProblems } from "./support";

it("exports the corner gusset as a closed solid", () => {
  const plate = planJob(GUSSET_JOB).plates[0];
  const stl = plateStl(plate.name, plate.mesh!, 3);
  expect(stlProblems(stl, plate.estimate!.cutLength, 3)).toEqual([]);
});
