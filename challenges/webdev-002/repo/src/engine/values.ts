export type ErrorCode = "#DIV/0!" | "#VALUE!" | "#REF!" | "#NAME?" | "#NUM!" | "#N/A" | "#CYCLE!" | "#ERROR!";

export interface CellError {
  kind: "error";
  code: ErrorCode;
  detail?: string;
}

/** A single cell value. `null` is an empty cell. */
export type Scalar = number | string | boolean | null | CellError;

export interface RangeValue {
  kind: "range";
  rows: number;
  cols: number;
  /** Row by row, starting at the top-left cell. */
  values: Scalar[];
}

export type Value = Scalar | RangeValue;

export const ERROR_CODES: readonly ErrorCode[] = [
  "#DIV/0!",
  "#VALUE!",
  "#REF!",
  "#NAME?",
  "#NUM!",
  "#N/A",
  "#CYCLE!",
  "#ERROR!",
];

export function cellError(code: ErrorCode, detail?: string): CellError {
  return detail === undefined ? { kind: "error", code } : { kind: "error", code, detail };
}

export function isError(value: unknown): value is CellError {
  return typeof value === "object" && value !== null && (value as { kind?: unknown }).kind === "error";
}

export function isRange(value: Value): value is RangeValue {
  return typeof value === "object" && value !== null && value.kind === "range";
}

export function isErrorCode(text: string): text is ErrorCode {
  return (ERROR_CODES as readonly string[]).includes(text);
}

/** Collapses a range used where one value is expected to its single cell. */
export function toScalar(value: Value): Scalar {
  if (!isRange(value)) {
    return value;
  }
  if (value.values.length === 1) {
    return value.values[0];
  }
  return cellError("#VALUE!", "A range cannot be used as a single value");
}

const NUMERIC_TEXT = /^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?$/;

export function parseNumber(text: string): number | null {
  const trimmed = text.trim().replace(/,/g, "");
  if (trimmed === "") {
    return null;
  }
  if (trimmed.endsWith("%")) {
    const base = parseNumber(trimmed.slice(0, -1));
    return base === null ? null : base / 100;
  }
  if (!NUMERIC_TEXT.test(trimmed)) {
    return null;
  }
  const value = Number(trimmed);
  return Number.isFinite(value) ? value : null;
}

export function toNumber(value: Value): number | CellError {
  const scalar = toScalar(value);
  if (isError(scalar)) {
    return scalar;
  }
  if (scalar === null) {
    return 0;
  }
  if (typeof scalar === "number") {
    return scalar;
  }
  if (typeof scalar === "boolean") {
    return scalar ? 1 : 0;
  }
  const parsed = parseNumber(scalar);
  return parsed === null ? cellError("#VALUE!", `"${scalar}" is not a number`) : parsed;
}

export function toText(value: Value): string | CellError {
  const scalar = toScalar(value);
  if (isError(scalar)) {
    return scalar;
  }
  if (scalar === null) {
    return "";
  }
  if (typeof scalar === "boolean") {
    return scalar ? "TRUE" : "FALSE";
  }
  return String(scalar);
}

export function toBoolean(value: Value): boolean | CellError {
  const scalar = toScalar(value);
  if (isError(scalar)) {
    return scalar;
  }
  if (scalar === null) {
    return false;
  }
  if (typeof scalar === "boolean") {
    return scalar;
  }
  if (typeof scalar === "number") {
    return scalar !== 0;
  }
  const upper = scalar.trim().toUpperCase();
  if (upper === "TRUE") {
    return true;
  }
  if (upper === "FALSE") {
    return false;
  }
  return cellError("#VALUE!", `"${scalar}" is not TRUE or FALSE`);
}

function typeRank(value: Scalar): number {
  if (typeof value === "number" || value === null) {
    return 0;
  }
  if (typeof value === "string") {
    return 1;
  }
  return 2;
}

/** Orders two values the way comparison operators do: numbers, then text, then booleans. */
export function compareValues(left: Scalar, right: Scalar): number {
  const leftRank = typeRank(left);
  const rightRank = typeRank(right);
  if (leftRank !== rightRank) {
    if (left === null && typeof right === "string") {
      return right === "" ? 0 : -1;
    }
    if (right === null && typeof left === "string") {
      return left === "" ? 0 : 1;
    }
    return leftRank - rightRank;
  }
  if (leftRank === 0) {
    const a = left === null ? 0 : (left as number);
    const b = right === null ? 0 : (right as number);
    return a === b ? 0 : a < b ? -1 : 1;
  }
  if (leftRank === 1) {
    const a = (left as string).toLowerCase();
    const b = (right as string).toLowerCase();
    return a === b ? 0 : a < b ? -1 : 1;
  }
  return Number(left) - Number(right);
}

export function valuesEqual(left: Scalar, right: Scalar): boolean {
  if (isError(left) || isError(right)) {
    return isError(left) && isError(right) && left.code === right.code;
  }
  return left === right;
}
