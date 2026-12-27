import { expect, it } from "vitest";

import { problemsOf, pts } from "./support";

it("meshes plates with three cut-outs exactly", () => {
  const plates = [
    { outline: pts([1, 3], [0, 0], [4, 1], [6, 3], [7, 5], [4, 6], [0, 7]), holes: [pts([1, 5], [2, 6], [1, 6]), pts([3, 3], [4, 3], [3, 2]), pts([2, 2], [3, 1], [2, 1])] },
    { outline: pts([1, 1], [3, 4], [4, 0], [10, 4], [5, 10], [3, 9], [3, 8], [2, 8]), holes: [pts([4, 7], [6, 4], [4, 5]), pts([5, 7], [6, 6], [5, 8]), pts([2, 6], [3, 6], [4, 8])] },
    { outline: pts([0, 6], [2, 8], [2, 10], [5, 9], [7, 5], [7, 3], [4, 1], [1, 0]), holes: [pts([2, 7], [3, 7], [4, 9]), pts([1, 3], [2, 3], [1, 4]), pts([1, 5], [2, 5], [3, 4])] },
    { outline: pts([2, 10], [8, 7], [9, 6], [7, 3], [7, 2], [1, 2]), holes: [pts([2, 6], [3, 6], [4, 7]), pts([3, 4], [4, 4], [2, 5]), pts([4, 5], [6, 6], [5, 3])] },
  ];
  for (const { outline, holes } of plates) {
    expect(problemsOf(outline, holes), JSON.stringify({ outline, holes })).toEqual([]);
  }
});
