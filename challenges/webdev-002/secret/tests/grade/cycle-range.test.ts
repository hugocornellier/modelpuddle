import { expect, it } from "vitest";

import { typed } from "./support";

it("shows #CYCLE! for a total whose range includes its own cell, and a result once it does not", () => {
  const book = typed([
    ["B1", "1"],
    ["B2", "2"],
    ["B4", "4"],
    ["B5", "5"],
    ["B3", "=SUM(B1:B5)"],
  ]);
  expect(book.display("Sheet1", "B3")).toBe("#CYCLE!");
  book.setCell("Sheet1", "B3", "=SUM(B1:B2)");
  expect(book.getValue("Sheet1", "B3"), "B3 after changing it to =SUM(B1:B2)").toBe(3);
});
