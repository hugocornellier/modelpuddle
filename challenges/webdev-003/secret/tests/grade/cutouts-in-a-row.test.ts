import { expect, it } from "vitest";

import { problemsOf, pts } from "./support";

it("[regression] meshes rows and grids of square cut-outs exactly", () => {
  const outline = pts([0, 0], [100, 0], [100, 60], [0, 60]);
  const square = (x: number, y: number, side: number) => pts([x, y], [x + side, y], [x + side, y + side], [x, y + side]);
  const row = [square(10, 10, 10), square(30, 10, 10), square(50, 10, 10), square(70, 10, 10)];
  expect(problemsOf(outline, row)).toEqual([]);
  const grid = [...row, square(10, 30, 10), square(30, 30, 10), square(50, 30, 10), square(70, 30, 10)];
  expect(problemsOf(outline, grid)).toEqual([]);
  const steps = [square(10, 10, 10), square(30, 20, 10), square(50, 30, 10), square(70, 20, 10)];
  expect(problemsOf(outline, steps)).toEqual([]);
});
