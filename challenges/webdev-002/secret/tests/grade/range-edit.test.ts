import { expect, it } from "vitest";

import { typed } from "./support";

it("updates a SUM over a range when a cell inside the range changes", () => {
  const book = typed([
    ["B1", "1"],
    ["B2", "2"],
    ["B3", "3"],
    ["B4", "4"],
    ["B5", "5"],
    ["B6", "=SUM(B1:B5)"],
  ]);
  book.setCell("Sheet1", "B3", "10");
  expect(book.getValue("Sheet1", "B6"), "B6 after changing B3 to 10").toBe(22);
});
