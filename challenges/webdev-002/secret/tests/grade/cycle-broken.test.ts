import { expect, it } from "vitest";

import { typed } from "./support";

it("[regression] shows results again once a circular reference is removed", () => {
  const book = typed([
    ["A1", "=B1+1"],
    ["B1", "=A1+1"],
  ]);
  expect(book.display("Sheet1", "A1")).toBe("#CYCLE!");
  book.setCell("Sheet1", "B1", "5");
  expect(book.getValue("Sheet1", "A1")).toBe(6);
});
