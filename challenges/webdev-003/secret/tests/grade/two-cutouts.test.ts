import { expect, it } from "vitest";

import { problemsOf, pts } from "./support";

it("meshes plates with two cut-outs exactly", () => {
  const plates = [
    { outline: pts([1, 0], [6, 1], [9, 2], [8, 6], [10, 10], [4, 8]), holes: [pts([3, 3], [5, 6], [4, 5]), pts([5, 1], [6, 2], [5, 2])] },
    { outline: pts([1, 8], [8, 8], [6, 6], [8, 5], [8, 4], [0, 2], [3, 5], [2, 5]), holes: [pts([6, 5], [7, 5], [5, 4]), pts([4, 4], [5, 6], [4, 6])] },
    { outline: pts([3, 9], [8, 8], [5, 6], [8, 5], [1, 3], [0, 4]), holes: [pts([4, 4], [5, 5], [4, 5]), pts([4, 8], [6, 8], [3, 7])] },
    { outline: pts([1, 0], [6, 3], [9, 1], [8, 3], [7, 6], [5, 9]), holes: [pts([4, 2], [5, 3], [4, 3]), pts([4, 6], [5, 6], [3, 4])] },
  ];
  for (const { outline, holes } of plates) {
    expect(problemsOf(outline, holes), JSON.stringify({ outline, holes })).toEqual([]);
  }
});
