import { expect, it } from "vitest";

import { planJob } from "../src/planner";
import { GUSSET_JOB, GUSSET_NET_AREA } from "./support";

it("prices the corner gusset at its outline minus its two cut-outs", () => {
  const plate = planJob(GUSSET_JOB).plates[0];
  expect(plate.estimate?.netArea).toBeCloseTo(GUSSET_NET_AREA, 6);
  // 4,600 mm² x 3 mm of steel at 7,850 kg/m³
  expect(plate.estimate?.mass).toBeCloseTo(0.10833, 5);
});
