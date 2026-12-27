import { expect, it } from "vitest";

import { problemsOf, pts } from "./support";

it("meshes plates with four or five cut-outs exactly", () => {
  const plates = [
    {
      outline: pts([2, 8], [5, 9], [6, 7], [8, 7], [8, 2], [6, 0], [0, 5]),
      holes: [pts([5, 2], [7, 2], [6, 1]), pts([6, 4], [6, 3], [7, 5]), pts([5, 7], [6, 6], [3, 6]), pts([4, 5], [5, 5], [5, 4], [4, 2]), pts([3, 7], [1, 5], [1, 6])],
    },
    {
      outline: pts([1, 5], [0, 0], [1, 1], [9, 2], [10, 7], [9, 9], [2, 10], [0, 8]),
      holes: [pts([7, 4], [8, 4], [6, 6], [6, 5]), pts([5, 8], [7, 8], [7, 7], [5, 7]), pts([1, 4], [2, 2], [1, 3]), pts([2, 5], [4, 5], [5, 4], [3, 3]), pts([2, 7], [3, 6], [3, 9])],
    },
    {
      outline: pts([1, 2], [0, 0], [5, 1], [10, 1], [10, 8], [8, 10], [0, 10], [0, 7]),
      holes: [pts([5, 7], [6, 8], [5, 8]), pts([4, 6], [3, 4], [3, 5], [2, 5]), pts([8, 6], [7, 5], [9, 6], [8, 7]), pts([2, 2], [4, 2], [4, 5])],
    },
  ];
  for (const { outline, holes } of plates) {
    expect(problemsOf(outline, holes), JSON.stringify({ outline, holes })).toEqual([]);
  }
});
