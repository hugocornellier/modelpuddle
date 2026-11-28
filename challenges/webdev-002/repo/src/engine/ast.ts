import { formatCellRef, type CellRef } from "./address";
import type { ErrorCode } from "./values";

export type BinaryOperator = "+" | "-" | "*" | "/" | "^" | "&" | "=" | "<>" | "<" | "<=" | ">" | ">=";

export type FormulaNode =
  | { type: "number"; value: number }
  | { type: "string"; value: string }
  | { type: "boolean"; value: boolean }
  | { type: "error"; code: ErrorCode }
  | { type: "ref"; sheet: string | null; ref: CellRef }
  | { type: "range"; sheet: string | null; start: CellRef; end: CellRef }
  | { type: "unary"; operator: "+" | "-"; operand: FormulaNode }
  | { type: "percent"; operand: FormulaNode }
  | { type: "binary"; operator: BinaryOperator; left: FormulaNode; right: FormulaNode }
  | { type: "call"; name: string; args: FormulaNode[] };

const PRECEDENCE: Record<BinaryOperator, number> = {
  "=": 1,
  "<>": 1,
  "<": 1,
  "<=": 1,
  ">": 1,
  ">=": 1,
  "&": 2,
  "+": 3,
  "-": 3,
  "*": 4,
  "/": 4,
  "^": 5,
};

export function binaryPrecedence(operator: BinaryOperator): number {
  return PRECEDENCE[operator];
}

const PLAIN_SHEET_NAME = /^[A-Za-z_][A-Za-z0-9_]*$/;

export function formatSheetPrefix(sheet: string | null): string {
  if (sheet === null) {
    return "";
  }
  if (PLAIN_SHEET_NAME.test(sheet)) {
    return `${sheet}!`;
  }
  return `'${sheet.replace(/'/g, "''")}'!`;
}

function formatNumber(value: number): string {
  return Number.isInteger(value) ? String(value) : String(Number(value.toPrecision(15)));
}

function wrap(node: FormulaNode, parentPrecedence: number, rightSide: boolean): string {
  const text = printNode(node);
  if (node.type !== "binary") {
    return text;
  }
  const own = binaryPrecedence(node.operator);
  if (own < parentPrecedence || (rightSide && own === parentPrecedence)) {
    return `(${text})`;
  }
  return text;
}

function printNode(node: FormulaNode): string {
  switch (node.type) {
    case "number":
      return formatNumber(node.value);
    case "string":
      return `"${node.value.replace(/"/g, '""')}"`;
    case "boolean":
      return node.value ? "TRUE" : "FALSE";
    case "error":
      return node.code;
    case "ref":
      return `${formatSheetPrefix(node.sheet)}${formatCellRef(node.ref)}`;
    case "range":
      return `${formatSheetPrefix(node.sheet)}${formatCellRef(node.start)}:${formatCellRef(node.end)}`;
    case "unary": {
      const inner = printNode(node.operand);
      return node.operand.type === "binary" ? `${node.operator}(${inner})` : `${node.operator}${inner}`;
    }
    case "percent": {
      const inner = printNode(node.operand);
      return node.operand.type === "binary" ? `(${inner})%` : `${inner}%`;
    }
    case "binary": {
      const precedence = binaryPrecedence(node.operator);
      return `${wrap(node.left, precedence, false)}${node.operator}${wrap(node.right, precedence, true)}`;
    }
    case "call":
      return `${node.name}(${node.args.map(printNode).join(",")})`;
  }
}

/** Prints a formula back to text, with the leading "=". */
export function printFormula(node: FormulaNode): string {
  return `=${printNode(node)}`;
}

/** Applies `transform` to every node, bottom-up, returning a new tree. */
export function mapNodes(node: FormulaNode, transform: (node: FormulaNode) => FormulaNode): FormulaNode {
  switch (node.type) {
    case "unary":
    case "percent":
      return transform({ ...node, operand: mapNodes(node.operand, transform) });
    case "binary":
      return transform({
        ...node,
        left: mapNodes(node.left, transform),
        right: mapNodes(node.right, transform),
      });
    case "call":
      return transform({ ...node, args: node.args.map((arg) => mapNodes(arg, transform)) });
    default:
      return transform(node);
  }
}
