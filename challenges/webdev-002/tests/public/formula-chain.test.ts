import { expect, it } from "vitest";

import { typed } from "./support";

it("updates a formula that reads another formula, whatever order they were typed in", () => {
  const book = typed([
    ["B1", "1"],
    ["B3", "=B1+B2"],
    ["B2", "=B1*10"],
  ]);
  book.setCell("Sheet1", "B1", "2");
  expect(book.getValue("Sheet1", "B2"), "B2 after changing B1 to 2").toBe(20);
  expect(book.getValue("Sheet1", "B3"), "B3 after changing B1 to 2").toBe(22);
});
