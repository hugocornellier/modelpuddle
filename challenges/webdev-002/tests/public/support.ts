import { Workbook } from "../src/engine/workbook";

/** A one-sheet workbook with the given entries typed in order. */
export function typed(entries: [string, string][], sheet = "Sheet1"): Workbook {
  const book = new Workbook({ sheets: [sheet] });
  for (const [address, input] of entries) {
    book.setCell(sheet, address, input);
  }
  return book;
}
