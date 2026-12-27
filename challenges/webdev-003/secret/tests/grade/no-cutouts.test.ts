import { expect, it } from "vitest";

import { triangulate } from "../src/mesh/triangulate";
import { meshProblems, pts } from "./support";

it("[regression] meshes outlines without cut-outs exactly", () => {
  const outlines = [
    pts([0, 0], [100, 0], [100, 60], [0, 60]),
    pts([0, 0], [80, 0], [80, 20], [20, 20], [20, 80], [0, 80]),
    pts([0, 0], [40, 10], [80, 0], [70, 40], [80, 80], [40, 70], [0, 80], [10, 40]),
    pts([0, 0], [30, 0], [30, 10], [10, 10], [10, 20], [30, 20], [30, 30], [0, 30]),
  ];
  for (const outline of outlines) {
    expect(meshProblems(outline, [], triangulate(outline)), JSON.stringify(outline)).toEqual([]);
    const reversed = [...outline].reverse();
    expect(meshProblems(reversed, [], triangulate(reversed)), JSON.stringify(reversed)).toEqual([]);
  }
});
