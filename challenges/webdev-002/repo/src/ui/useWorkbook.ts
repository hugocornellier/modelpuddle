import { useSyncExternalStore } from "react";

import type { Workbook } from "../engine/workbook";

/** Rerenders the calling component after every change to the workbook. */
export function useWorkbookVersion(book: Workbook): number {
  return useSyncExternalStore(
    (onChange) => book.subscribe(onChange),
    () => book.version,
    () => book.version,
  );
}
