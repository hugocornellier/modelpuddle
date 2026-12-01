import { expect, it } from "vitest";

import { typed } from "./support";

it("updates a total over a range of several columns when a middle cell changes", () => {
  const book = typed([
    ["A1", "1"],
    ["B1", "2"],
    ["C1", "3"],
    ["A2", "4"],
    ["B2", "5"],
    ["C2", "6"],
    ["A3", "7"],
    ["B3", "8"],
    ["C3", "9"],
    ["E1", "=SUM(A1:C3)"],
  ]);
  book.setCell("Sheet1", "B2", "50");
  expect(book.getValue("Sheet1", "E1"), "E1 after changing B2").toBe(90);
  book.setCell("Sheet1", "C1", "30");
  expect(book.getValue("Sheet1", "E1"), "E1 after changing C1").toBe(117);
  book.setCell("Sheet1", "A3", "");
  expect(book.getValue("Sheet1", "E1"), "E1 after clearing A3").toBe(110);
  book.setCell("Sheet1", "A1", "11");
  expect(book.getValue("Sheet1", "E1"), "E1 after changing A1").toBe(120);
});
