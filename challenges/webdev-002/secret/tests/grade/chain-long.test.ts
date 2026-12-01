import { expect, it } from "vitest";

import { typed } from "./support";

it("updates a long chain of formulas typed from the end of the chain back", () => {
  const rows = Array.from({ length: 12 }, (_, index) => index + 1);
  const book = typed([
    ["A1", "1"],
    ...rows.map((row): [string, string] => [`B${row}`, row === 12 ? "=A1" : `=B${row + 1}+A1`]),
  ]);
  expect(book.getValue("Sheet1", "B1")).toBe(12);
  book.setCell("Sheet1", "A1", "2");
  expect(
    rows.map((row) => book.getValue("Sheet1", `B${row}`)),
    "B1:B12 after changing A1 to 2",
  ).toEqual(rows.map((row) => 2 * (13 - row)));
});
