import { expect, it } from "vitest";

import { Workbook } from "../src/engine/workbook";

it("shows correct results when opening a saved workbook", () => {
  const book = Workbook.fromJSON({
    version: 1,
    sheets: [
      { name: "Summary", cells: { B1: "=Expenses!C1+1", B2: "=SUM(Expenses!A1:A3)" } },
      { name: "Expenses", cells: { C1: "=B1*2", B1: "=A1+A2", A1: "3", A2: "4", A3: "5" } },
    ],
  });
  expect(book.getValue("Expenses", "B1")).toBe(7);
  expect(book.getValue("Expenses", "C1")).toBe(14);
  expect(book.getValue("Summary", "B1")).toBe(15);
  expect(book.getValue("Summary", "B2")).toBe(12);
});
