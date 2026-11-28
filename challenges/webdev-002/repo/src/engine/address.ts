export const MAX_ROWS = 999;
export const MAX_COLUMNS = 52;

export interface CellAddress {
  row: number;
  col: number;
}

export interface CellRef extends CellAddress {
  rowAbsolute: boolean;
  colAbsolute: boolean;
}

export interface RangeAddress {
  start: CellAddress;
  end: CellAddress;
}

const CELL_PATTERN = /^(\$?)([A-Za-z]{1,2})(\$?)([0-9]{1,4})$/;

export function columnLabel(col: number): string {
  if (!Number.isInteger(col) || col < 0) {
    throw new RangeError(`Invalid column index ${col}`);
  }
  let label = "";
  let rest = col + 1;
  while (rest > 0) {
    const digit = (rest - 1) % 26;
    label = String.fromCharCode(65 + digit) + label;
    rest = Math.floor((rest - 1) / 26);
  }
  return label;
}

export function columnIndex(label: string): number {
  let index = 0;
  for (const char of label.toUpperCase()) {
    const code = char.charCodeAt(0);
    if (code < 65 || code > 90) {
      return -1;
    }
    index = index * 26 + (code - 64);
  }
  return index - 1;
}

export function isInBounds(address: CellAddress): boolean {
  return (
    Number.isInteger(address.row) &&
    Number.isInteger(address.col) &&
    address.row >= 0 &&
    address.col >= 0 &&
    address.row < MAX_ROWS &&
    address.col < MAX_COLUMNS
  );
}

export function parseCellRef(text: string): CellRef | null {
  const match = CELL_PATTERN.exec(text.trim());
  if (!match) {
    return null;
  }
  const col = columnIndex(match[2]);
  const row = Number(match[4]) - 1;
  const ref: CellRef = {
    row,
    col,
    colAbsolute: match[1] === "$",
    rowAbsolute: match[3] === "$",
  };
  return isInBounds(ref) ? ref : null;
}

export function parseAddress(text: string): CellAddress | null {
  const ref = parseCellRef(text);
  return ref ? { row: ref.row, col: ref.col } : null;
}

export function formatAddress(address: CellAddress): string {
  return `${columnLabel(address.col)}${address.row + 1}`;
}

export function formatCellRef(ref: CellRef): string {
  return `${ref.colAbsolute ? "$" : ""}${columnLabel(ref.col)}${ref.rowAbsolute ? "$" : ""}${ref.row + 1}`;
}

export function sameAddress(left: CellAddress, right: CellAddress): boolean {
  return left.row === right.row && left.col === right.col;
}

export function normalizeRange(range: RangeAddress): RangeAddress {
  return {
    start: {
      row: Math.min(range.start.row, range.end.row),
      col: Math.min(range.start.col, range.end.col),
    },
    end: {
      row: Math.max(range.start.row, range.end.row),
      col: Math.max(range.start.col, range.end.col),
    },
  };
}

export function rangeDimensions(range: RangeAddress): { rows: number; cols: number } {
  const normal = normalizeRange(range);
  return {
    rows: normal.end.row - normal.start.row + 1,
    cols: normal.end.col - normal.start.col + 1,
  };
}

/** The cells of a range, row by row, starting at its top-left corner. */
export function rangeCells(range: RangeAddress): CellAddress[] {
  const normal = normalizeRange(range);
  const cells: CellAddress[] = [];
  for (let row = normal.start.row; row <= normal.end.row; row++) {
    for (let col = normal.start.col; col <= normal.end.col; col++) {
      cells.push({ row, col });
    }
  }
  return cells;
}

export function rangeContains(range: RangeAddress, address: CellAddress): boolean {
  const normal = normalizeRange(range);
  return (
    address.row >= normal.start.row &&
    address.row <= normal.end.row &&
    address.col >= normal.start.col &&
    address.col <= normal.end.col
  );
}

export function parseRange(text: string): RangeAddress | null {
  const parts = text.split(":");
  if (parts.length === 1) {
    const single = parseAddress(parts[0]);
    return single ? { start: single, end: single } : null;
  }
  if (parts.length !== 2) {
    return null;
  }
  const start = parseAddress(parts[0]);
  const end = parseAddress(parts[1]);
  return start && end ? { start, end } : null;
}

export function formatRange(range: RangeAddress): string {
  if (sameAddress(range.start, range.end)) {
    return formatAddress(range.start);
  }
  return `${formatAddress(range.start)}:${formatAddress(range.end)}`;
}

/** Moves a reference by an offset, keeping its absolute parts fixed. */
export function shiftRef(ref: CellRef, rowOffset: number, colOffset: number): CellRef | null {
  const shifted: CellRef = {
    ...ref,
    row: ref.rowAbsolute ? ref.row : ref.row + rowOffset,
    col: ref.colAbsolute ? ref.col : ref.col + colOffset,
  };
  return isInBounds(shifted) ? shifted : null;
}
