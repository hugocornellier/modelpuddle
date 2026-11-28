import { columnLabel, formatAddress, rangeCells, MAX_COLUMNS, MAX_ROWS } from "../engine/address";
import type { CellChange, Workbook } from "../engine/workbook";

/** Reads comma-separated text with RFC 4180 quoting into rows of fields. */
export function parseCsv(text: string): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let field = "";
  let quoted = false;
  let index = 0;
  const source = text.replace(/^﻿/, "");

  const endField = () => {
    row.push(field);
    field = "";
  };
  const endRow = () => {
    endField();
    rows.push(row);
    row = [];
  };

  while (index < source.length) {
    const char = source[index];
    if (quoted) {
      if (char === '"') {
        if (source[index + 1] === '"') {
          field += '"';
          index += 2;
          continue;
        }
        quoted = false;
        index++;
        continue;
      }
      field += char;
      index++;
      continue;
    }
    if (char === '"' && field === "") {
      quoted = true;
    } else if (char === ",") {
      endField();
    } else if (char === "\r" && source[index + 1] === "\n") {
      endRow();
      index++;
    } else if (char === "\n" || char === "\r") {
      endRow();
    } else {
      field += char;
    }
    index++;
  }
  if (field !== "" || row.length > 0) {
    endRow();
  }
  return rows;
}

function quoteField(field: string): string {
  return /[",\r\n]/.test(field) || field !== field.trim() ? `"${field.replace(/"/g, '""')}"` : field;
}

export function toCsv(rows: string[][]): string {
  return rows.map((row) => row.map(quoteField).join(",")).join("\r\n");
}

/** Replaces a sheet's contents with the rows of a CSV file, as one undoable step. */
export function importCsv(book: Workbook, sheet: string, text: string): number {
  const rows = parseCsv(text);
  if (rows.length > MAX_ROWS || rows.some((row) => row.length > MAX_COLUMNS)) {
    throw new Error("The file has more rows or columns than a sheet can hold");
  }
  const changes: CellChange[] = [];
  const incoming = new Set<string>();
  rows.forEach((row, rowIndex) => {
    row.forEach((input, colIndex) => {
      if (input === "") {
        return;
      }
      const address = `${columnLabel(colIndex)}${rowIndex + 1}`;
      incoming.add(address);
      changes.push({ sheet, address, input });
    });
  });
  const used = book.usedRange(sheet);
  if (used) {
    for (const address of rangeCells(used)) {
      const label = formatAddress(address);
      if (!incoming.has(label) && book.getInput(sheet, label) !== "") {
        changes.unshift({ sheet, address: label, input: "" });
      }
    }
  }
  book.setCells(changes);
  return changes.length;
}

/** The sheet as CSV: typed inputs, or the values the cells show. */
export function exportCsv(book: Workbook, sheet: string, mode: "inputs" | "values" = "values"): string {
  const used = book.usedRange(sheet);
  if (!used) {
    return "";
  }
  const rows: string[][] = [];
  for (let row = 0; row <= used.end.row; row++) {
    const fields: string[] = [];
    for (let col = 0; col <= used.end.col; col++) {
      const label = formatAddress({ row, col });
      fields.push(mode === "inputs" ? book.getInput(sheet, label) : book.display(sheet, label));
    }
    rows.push(fields);
  }
  return toCsv(rows);
}
