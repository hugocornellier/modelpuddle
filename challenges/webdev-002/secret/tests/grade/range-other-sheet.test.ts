import { expect, it } from "vitest";

import { Workbook } from "../src/engine/workbook";

it("updates a total over a range on another sheet", () => {
  const book = new Workbook({ sheets: ["Summary", "Expenses"] });
  book.setCell("Expenses", "B1", "100");
  book.setCell("Expenses", "B2", "200");
  book.setCell("Expenses", "B3", "300");
  book.setCell("Expenses", "B4", "400");
  book.setCell("Summary", "B2", "5");
  book.setCell("Summary", "B1", "=SUM(Expenses!B1:B4)");
  expect(book.getValue("Summary", "B1")).toBe(1000);
  book.setCell("Expenses", "B2", "250");
  expect(book.getValue("Summary", "B1"), "Summary!B1 after changing Expenses!B2").toBe(1050);
  book.setCell("Expenses", "B3", "0");
  expect(book.getValue("Summary", "B1"), "Summary!B1 after changing Expenses!B3").toBe(750);
});
