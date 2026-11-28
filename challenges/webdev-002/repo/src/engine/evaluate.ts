import { normalizeRange, rangeCells, type CellAddress } from "./address";
import type { BinaryOperator, FormulaNode } from "./ast";
import { FUNCTIONS } from "./functions";
import {
  cellError,
  compareValues,
  isError,
  toNumber,
  toScalar,
  toText,
  type Scalar,
  type Value,
} from "./values";

export interface EvaluationContext {
  /** The id of the sheet that holds the formula. */
  sheetId: string;
  /** Finds a sheet id by the name used in a formula. */
  resolveSheet(name: string): string | undefined;
  /** The current value of a cell. */
  valueAt(sheetId: string, address: CellAddress): Scalar;
}

function arithmetic(operator: BinaryOperator, left: number, right: number): Scalar {
  switch (operator) {
    case "+":
      return left + right;
    case "-":
      return left - right;
    case "*":
      return left * right;
    case "/":
      return right === 0 ? cellError("#DIV/0!") : left / right;
    case "^": {
      const result = left ** right;
      return Number.isFinite(result) ? result : cellError("#NUM!");
    }
    default:
      return cellError("#ERROR!", `Unknown operator ${operator}`);
  }
}

function comparison(operator: BinaryOperator, left: Scalar, right: Scalar): boolean {
  const order = compareValues(left, right);
  switch (operator) {
    case "=":
      return order === 0;
    case "<>":
      return order !== 0;
    case "<":
      return order < 0;
    case "<=":
      return order <= 0;
    case ">":
      return order > 0;
    default:
      return order >= 0;
  }
}

function evaluateBinary(operator: BinaryOperator, leftValue: Value, rightValue: Value): Value {
  const left = toScalar(leftValue);
  if (isError(left)) {
    return left;
  }
  const right = toScalar(rightValue);
  if (isError(right)) {
    return right;
  }
  if (operator === "&") {
    const leftText = toText(left);
    const rightText = toText(right);
    if (isError(leftText)) {
      return leftText;
    }
    if (isError(rightText)) {
      return rightText;
    }
    return leftText + rightText;
  }
  if (operator === "=" || operator === "<>" || operator === "<" || operator === "<=" || operator === ">" || operator === ">=") {
    return comparison(operator, left, right);
  }
  const leftNumber = toNumber(left);
  if (isError(leftNumber)) {
    return leftNumber;
  }
  const rightNumber = toNumber(right);
  if (isError(rightNumber)) {
    return rightNumber;
  }
  return arithmetic(operator, leftNumber, rightNumber);
}

export function evaluate(node: FormulaNode, context: EvaluationContext): Value {
  switch (node.type) {
    case "number":
    case "string":
    case "boolean":
      return node.value;
    case "error":
      return cellError(node.code);
    case "ref": {
      const sheetId = node.sheet === null ? context.sheetId : context.resolveSheet(node.sheet);
      if (sheetId === undefined) {
        return cellError("#REF!", `No sheet named ${node.sheet}`);
      }
      return context.valueAt(sheetId, node.ref);
    }
    case "range": {
      const sheetId = node.sheet === null ? context.sheetId : context.resolveSheet(node.sheet);
      if (sheetId === undefined) {
        return cellError("#REF!", `No sheet named ${node.sheet}`);
      }
      const bounds = normalizeRange({ start: node.start, end: node.end });
      return {
        kind: "range",
        rows: bounds.end.row - bounds.start.row + 1,
        cols: bounds.end.col - bounds.start.col + 1,
        values: rangeCells(bounds).map((address) => context.valueAt(sheetId, address)),
      };
    }
    case "unary": {
      const operand = toNumber(evaluate(node.operand, context));
      if (isError(operand)) {
        return operand;
      }
      return node.operator === "-" ? -operand : operand;
    }
    case "percent": {
      const operand = toNumber(evaluate(node.operand, context));
      return isError(operand) ? operand : operand / 100;
    }
    case "binary":
      return evaluateBinary(node.operator, evaluate(node.left, context), evaluate(node.right, context));
    case "call": {
      const spec = FUNCTIONS[node.name];
      if (!spec) {
        return cellError("#NAME?", `Unknown function ${node.name}`);
      }
      if (node.args.length < spec.minArgs || node.args.length > spec.maxArgs) {
        return cellError("#VALUE!", `Wrong number of arguments for ${node.name}`);
      }
      return spec.call(node.args.map((arg) => () => evaluate(arg, context)));
    }
  }
}

/** Evaluates a cell's formula down to the single value the cell shows. */
export function evaluateCell(node: FormulaNode, context: EvaluationContext): Scalar {
  const result = toScalar(evaluate(node, context));
  if (result === null) {
    return 0;
  }
  if (typeof result === "number" && !Number.isFinite(result)) {
    return cellError("#NUM!");
  }
  return result;
}
