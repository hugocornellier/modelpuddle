import { expect, it } from "vitest";

import { typed } from "./support";

it("[regression] shows the results of typed formulas", () => {
  const book = typed([
    ["A1", "4"],
    ["A2", "6"],
    ["A3", "=A1*A2+1"],
    ["A4", "=ROUND(A3/4,1)"],
    ["A5", '=IF(A3>20,"high","low")'],
  ]);
  expect(book.display("Sheet1", "A3")).toBe("25");
  expect(book.display("Sheet1", "A4")).toBe("6.3");
  expect(book.display("Sheet1", "A5")).toBe("high");
});
