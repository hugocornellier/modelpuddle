import {
  MAX_COLUMNS,
  MAX_ROWS,
  formatAddress,
  formatRange,
  normalizeRange,
  rangeCells,
  type CellAddress,
  type RangeAddress,
} from "../engine/address";
import type { Workbook } from "../engine/workbook";

export interface Selection {
  /** The cell the selection started from; it is the one being edited. */
  anchor: CellAddress;
  /** The opposite corner, moved by shift-click and shift-arrows. */
  focus: CellAddress;
}

export function singleCell(address: CellAddress): Selection {
  return { anchor: address, focus: address };
}

export function selectionRange(selection: Selection): RangeAddress {
  return normalizeRange({ start: selection.anchor, end: selection.focus });
}

export function selectionLabel(selection: Selection): string {
  return formatRange(selectionRange(selection));
}

export function isSelected(selection: Selection, address: CellAddress): boolean {
  const range = selectionRange(selection);
  return (
    address.row >= range.start.row &&
    address.row <= range.end.row &&
    address.col >= range.start.col &&
    address.col <= range.end.col
  );
}

function clamp(value: number, max: number): number {
  return Math.max(0, Math.min(max - 1, value));
}

export function moveAddress(address: CellAddress, rows: number, cols: number): CellAddress {
  return { row: clamp(address.row + rows, MAX_ROWS), col: clamp(address.col + cols, MAX_COLUMNS) };
}

export type ArrowKey = "ArrowUp" | "ArrowDown" | "ArrowLeft" | "ArrowRight";

const ARROWS: Record<ArrowKey, [number, number]> = {
  ArrowUp: [-1, 0],
  ArrowDown: [1, 0],
  ArrowLeft: [0, -1],
  ArrowRight: [0, 1],
};

export function isArrowKey(key: string): key is ArrowKey {
  return key in ARROWS;
}

/** Moves the selection with an arrow key; with shift held it grows instead. */
export function moveSelection(selection: Selection, key: ArrowKey, extend: boolean): Selection {
  const [rows, cols] = ARROWS[key];
  if (extend) {
    return { anchor: selection.anchor, focus: moveAddress(selection.focus, rows, cols) };
  }
  return singleCell(moveAddress(selection.anchor, rows, cols));
}

export interface SelectionSummary {
  count: number;
  numbers: number;
  sum: number;
  average: number | null;
}

/** The numbers shown in the status bar for the selected cells. */
export function summarize(book: Workbook, sheet: string, selection: Selection): SelectionSummary {
  let count = 0;
  let numbers = 0;
  let sum = 0;
  for (const address of rangeCells(selectionRange(selection))) {
    const value = book.getValue(sheet, formatAddress(address));
    if (value === null || value === "") {
      continue;
    }
    count++;
    if (typeof value === "number") {
      numbers++;
      sum += value;
    }
  }
  return { count, numbers, sum, average: numbers > 0 ? sum / numbers : null };
}
