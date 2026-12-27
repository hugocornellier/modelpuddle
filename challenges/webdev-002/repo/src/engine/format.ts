import { isError, parseNumber, type Scalar } from "./values";

const MAX_DISPLAY_DIGITS = 10;

function trimZeros(text: string): string {
  if (!text.includes(".") || text.includes("e")) {
    return text;
  }
  return text.replace(/\.?0+$/, "");
}

export function formatNumber(value: number): string {
  if (Object.is(value, -0)) {
    return "0";
  }
  if (Number.isInteger(value) && Math.abs(value) < 1e15) {
    return String(value);
  }
  const magnitude = Math.abs(value);
  if (magnitude !== 0 && (magnitude >= 1e15 || magnitude < 1e-9)) {
    const [mantissa, exponent] = value.toExponential(MAX_DISPLAY_DIGITS - 5).split("e");
    return `${trimZeros(mantissa)}E${exponent.startsWith("-") ? exponent : `+${exponent}`}`;
  }
  return trimZeros(value.toPrecision(MAX_DISPLAY_DIGITS));
}

/** The text a cell shows for its value. */
export function formatValue(value: Scalar): string {
  if (value === null) {
    return "";
  }
  if (isError(value)) {
    return value.code;
  }
  if (typeof value === "boolean") {
    return value ? "TRUE" : "FALSE";
  }
  if (typeof value === "number") {
    return formatNumber(value);
  }
  return value;
}

/** What a typed entry that is not a formula means. */
export function parseLiteral(input: string): Scalar {
  if (input === "") {
    return null;
  }
  if (input.startsWith("'")) {
    return input.slice(1);
  }
  const number = parseNumber(input);
  if (number !== null) {
    return number;
  }
  const upper = input.trim().toUpperCase();
  if (upper === "TRUE" || upper === "FALSE") {
    return upper === "TRUE";
  }
  return input;
}

export function isFormulaInput(input: string): boolean {
  return input.length > 1 && input.startsWith("=");
}
