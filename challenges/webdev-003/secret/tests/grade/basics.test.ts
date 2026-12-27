import { expect, it } from "vitest";

import { planJob } from "../src/planner";
import { meshProblems } from "./support";

it("[regression] meshes plates with one cut-out exactly", () => {
  const job = planJob(`units mm
material alu-5083
thickness 2

plate "Cover" x3
  outline rect 0 0 120 80
  cut polygon 20,20 40,20 30,40
end

plate "Tab"
  outline polygon 0,0 60,0 60,30 30,45 0,30
  cut polygon 40,10 50,20 40,25 35,15
end

plate "Ring"
  outline rect 0 0 50 50 r8
  cut circle 25 25 d20
end

plate "Strap"
  outline rect 0 0 200 30 r15
  cut slot 30 15 170 15 w8
end

plate "Flange"
  outline polygon 0,0 70,0 80,40 0,40
  cut circle 35.5 20.35 d12.7
end
`);
  expect(job.errors).toEqual([]);
  for (const plate of job.plates) {
    expect(plate.issues, plate.name).toEqual([]);
    expect(meshProblems(plate.outline, plate.cutouts, plate.mesh!), plate.name).toEqual([]);
  }
});
