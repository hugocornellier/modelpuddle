import { expect, it } from "vitest";

import { planJob } from "../src/planner";
import { GUSSET_JOB } from "./support";

it("prices the corner gusset at its outline minus its two cut-outs", () => {
  const job = planJob(GUSSET_JOB);
  const plate = job.plates[0];
  expect(plate.estimate?.netArea).toBeCloseTo(4600, 6);
  expect(plate.estimate?.mass).toBeCloseTo(0.10833, 5);
  expect(plate.issues).toEqual([]);
  expect(job.total).toBeCloseTo(plate.estimate!.total, 9);
});
