import { expect, it } from "vitest";

import { typed } from "./support";

it("[regression] shows #CYCLE! in circular references", () => {
  const book = typed([
    ["A1", "1"],
    ["B1", "=C1+A1"],
    ["C1", "=B1+1"],
    ["D1", "=D1+1"],
  ]);
  expect(book.display("Sheet1", "B1")).toBe("#CYCLE!");
  expect(book.display("Sheet1", "C1")).toBe("#CYCLE!");
  expect(book.display("Sheet1", "D1")).toBe("#CYCLE!");
  book.setCell("Sheet1", "A1", "2");
  expect(book.display("Sheet1", "B1")).toBe("#CYCLE!");
  expect(book.display("Sheet1", "C1")).toBe("#CYCLE!");
});
