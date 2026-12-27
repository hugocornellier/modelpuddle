import { expect, it } from "vitest";

import { meshArea } from "../src/mesh/measure";
import { planJob } from "../src/planner";
import { overlappingPairs } from "./support";

it("[regression] prices a plate with one cut-out at the outline minus the cut-out", () => {
  const job = planJob(`units mm
material steel-s235
thickness 2

plate "Cover" x3
  outline rect 0 0 120 80
  cut polygon 20,20 40,20 30,40
end
`);
  const plate = job.plates[0];
  expect(job.errors).toEqual([]);
  expect(plate.estimate?.netArea).toBeCloseTo(9400, 6);
  expect(meshArea(plate.mesh!.vertices, plate.mesh!.triangles)).toBeCloseTo(9400, 6);
  expect(overlappingPairs(plate.mesh!)).toEqual([]);
  expect(plate.issues).toEqual([]);
});
