import { expect, it } from "vitest";

import { typed } from "./support";

it("updates a range written from the bottom corner up", () => {
  const book = typed([
    ["B1", "1"],
    ["B2", "2"],
    ["B3", "3"],
    ["B4", "4"],
    ["B5", "5"],
    ["B6", "=SUM(B5:B1)"],
    ["D3", "=SUM(C3:A1)"],
  ]);
  expect(book.getValue("Sheet1", "B6")).toBe(15);
  book.setCell("Sheet1", "B3", "10");
  expect(book.getValue("Sheet1", "B6"), "B6 after changing B3").toBe(22);
  book.setCell("Sheet1", "A2", "100");
  expect(book.getValue("Sheet1", "D3"), "D3 after changing A2").toBe(113);
});
