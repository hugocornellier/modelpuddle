import {
  cellError,
  compareValues,
  isError,
  isRange,
  parseNumber,
  toBoolean,
  toNumber,
  toScalar,
  toText,
  type CellError,
  type Scalar,
  type Value,
} from "./values";

/** Function arguments are evaluated on demand, so IF and IFERROR only evaluate the branch they use. */
export type Argument = () => Value;

export interface FunctionSpec {
  minArgs: number;
  maxArgs: number;
  call(args: Argument[]): Value;
}

/** Numbers taken from the arguments the way SUM and friends read them. */
function collectNumbers(args: Argument[]): number[] | CellError {
  const numbers: number[] = [];
  for (const arg of args) {
    const value = arg();
    if (isRange(value)) {
      for (const item of value.values) {
        if (isError(item)) {
          return item;
        }
        if (typeof item === "number") {
          numbers.push(item);
        }
      }
      continue;
    }
    if (value === null) {
      continue;
    }
    const number = toNumber(value);
    if (isError(number)) {
      return number;
    }
    numbers.push(number);
  }
  return numbers;
}

function flatten(args: Argument[]): Scalar[] {
  const items: Scalar[] = [];
  for (const arg of args) {
    const value = arg();
    if (isRange(value)) {
      items.push(...value.values);
    } else {
      items.push(value);
    }
  }
  return items;
}

function aggregate(reduce: (numbers: number[]) => Value): FunctionSpec["call"] {
  return (args) => {
    const numbers = collectNumbers(args);
    return isError(numbers) ? numbers : reduce(numbers);
  };
}

function numberArg(arg: Argument): number | CellError {
  return toNumber(arg());
}

function textArg(arg: Argument): string | CellError {
  return toText(arg());
}

function roundTo(value: number, digits: number, mode: "nearest" | "up" | "down"): number {
  const factor = 10 ** digits;
  const scaled = Math.abs(value) * factor;
  const nudged = Number(scaled.toPrecision(15));
  let rounded: number;
  if (mode === "nearest") {
    rounded = Math.round(nudged);
  } else if (mode === "up") {
    rounded = Math.ceil(nudged);
  } else {
    rounded = Math.floor(nudged);
  }
  return (Math.sign(value) * rounded) / factor;
}

function rounding(mode: "nearest" | "up" | "down"): FunctionSpec["call"] {
  return ([valueArg, digitsArg]) => {
    const value = numberArg(valueArg);
    if (isError(value)) {
      return value;
    }
    const digits = digitsArg ? numberArg(digitsArg) : 0;
    if (isError(digits)) {
      return digits;
    }
    return roundTo(value, Math.trunc(digits), mode);
  };
}

type Criterion = (value: Scalar) => boolean;

/** Reads a SUMIF/COUNTIF criterion such as 10, ">100", "<>0" or "rent". */
export function parseCriterion(raw: Scalar): Criterion | CellError {
  if (isError(raw)) {
    return raw;
  }
  if (typeof raw === "number" || typeof raw === "boolean" || raw === null) {
    return (value) => !isError(value) && compareValues(value, raw) === 0 && typeof value === typeof raw;
  }
  const match = /^(<=|>=|<>|<|>|=)?(.*)$/s.exec(raw);
  const operator = match?.[1] ?? "=";
  const operandText = match?.[2] ?? "";
  const operandNumber = parseNumber(operandText);
  const operand: Scalar = operandNumber ?? operandText;
  return (value) => {
    if (isError(value)) {
      return false;
    }
    if (operandText === "" && operator === "=") {
      return value === null || value === "";
    }
    if (typeof operand === "number" && typeof value !== "number") {
      return operator === "<>";
    }
    if (typeof operand === "string" && typeof value !== "string") {
      return operator === "<>";
    }
    const order = compareValues(value, operand);
    switch (operator) {
      case "<":
        return order < 0;
      case "<=":
        return order <= 0;
      case ">":
        return order > 0;
      case ">=":
        return order >= 0;
      case "<>":
        return order !== 0;
      default:
        return order === 0;
    }
  };
}

function rangeItems(value: Value): Scalar[] {
  return isRange(value) ? value.values : [toScalar(value)];
}

export const FUNCTIONS: Record<string, FunctionSpec> = {
  SUM: {
    minArgs: 1,
    maxArgs: 255,
    call: aggregate((numbers) => numbers.reduce((total, n) => total + n, 0)),
  },
  PRODUCT: {
    minArgs: 1,
    maxArgs: 255,
    call: aggregate((numbers) => numbers.reduce((total, n) => total * n, 1)),
  },
  AVERAGE: {
    minArgs: 1,
    maxArgs: 255,
    call: aggregate((numbers) =>
      numbers.length === 0 ? cellError("#DIV/0!") : numbers.reduce((total, n) => total + n, 0) / numbers.length,
    ),
  },
  MIN: {
    minArgs: 1,
    maxArgs: 255,
    call: aggregate((numbers) => (numbers.length === 0 ? 0 : Math.min(...numbers))),
  },
  MAX: {
    minArgs: 1,
    maxArgs: 255,
    call: aggregate((numbers) => (numbers.length === 0 ? 0 : Math.max(...numbers))),
  },
  COUNT: {
    minArgs: 1,
    maxArgs: 255,
    call: (args) => flatten(args).filter((item) => typeof item === "number").length,
  },
  COUNTA: {
    minArgs: 1,
    maxArgs: 255,
    call: (args) => flatten(args).filter((item) => item !== null && item !== "").length,
  },
  ROUND: { minArgs: 1, maxArgs: 2, call: rounding("nearest") },
  ROUNDUP: { minArgs: 1, maxArgs: 2, call: rounding("up") },
  ROUNDDOWN: { minArgs: 1, maxArgs: 2, call: rounding("down") },
  ABS: {
    minArgs: 1,
    maxArgs: 1,
    call: ([arg]) => {
      const value = numberArg(arg);
      return isError(value) ? value : Math.abs(value);
    },
  },
  IF: {
    minArgs: 2,
    maxArgs: 3,
    call: ([conditionArg, whenTrue, whenFalse]) => {
      const condition = toBoolean(conditionArg());
      if (isError(condition)) {
        return condition;
      }
      if (condition) {
        return toScalar(whenTrue());
      }
      return whenFalse ? toScalar(whenFalse()) : false;
    },
  },
  IFERROR: {
    minArgs: 2,
    maxArgs: 2,
    call: ([valueArg, fallback]) => {
      const value = toScalar(valueArg());
      return isError(value) ? toScalar(fallback()) : value;
    },
  },
  AND: {
    minArgs: 1,
    maxArgs: 255,
    call: (args) => {
      for (const item of flatten(args)) {
        if (item === null) {
          continue;
        }
        const truth = toBoolean(item);
        if (isError(truth)) {
          return truth;
        }
        if (!truth) {
          return false;
        }
      }
      return true;
    },
  },
  OR: {
    minArgs: 1,
    maxArgs: 255,
    call: (args) => {
      let result = false;
      for (const item of flatten(args)) {
        if (item === null) {
          continue;
        }
        const truth = toBoolean(item);
        if (isError(truth)) {
          return truth;
        }
        result = result || truth;
      }
      return result;
    },
  },
  NOT: {
    minArgs: 1,
    maxArgs: 1,
    call: ([arg]) => {
      const truth = toBoolean(arg());
      return isError(truth) ? truth : !truth;
    },
  },
  CONCAT: {
    minArgs: 1,
    maxArgs: 255,
    call: (args) => {
      let text = "";
      for (const item of flatten(args)) {
        const part = toText(item);
        if (isError(part)) {
          return part;
        }
        text += part;
      }
      return text;
    },
  },
  LEN: {
    minArgs: 1,
    maxArgs: 1,
    call: ([arg]) => {
      const text = textArg(arg);
      return isError(text) ? text : text.length;
    },
  },
  UPPER: {
    minArgs: 1,
    maxArgs: 1,
    call: ([arg]) => {
      const text = textArg(arg);
      return isError(text) ? text : text.toUpperCase();
    },
  },
  LOWER: {
    minArgs: 1,
    maxArgs: 1,
    call: ([arg]) => {
      const text = textArg(arg);
      return isError(text) ? text : text.toLowerCase();
    },
  },
  SUMIF: {
    minArgs: 2,
    maxArgs: 3,
    call: ([rangeArg, criterionArg, sumRangeArg]) => {
      const tested = rangeItems(rangeArg());
      const criterion = parseCriterion(toScalar(criterionArg()));
      if (isError(criterion)) {
        return criterion;
      }
      const summed = sumRangeArg ? rangeItems(sumRangeArg()) : tested;
      if (summed.length !== tested.length) {
        return cellError("#VALUE!", "SUMIF ranges must be the same size");
      }
      let total = 0;
      for (let index = 0; index < tested.length; index++) {
        if (!criterion(tested[index])) {
          continue;
        }
        const item = summed[index];
        if (isError(item)) {
          return item;
        }
        if (typeof item === "number") {
          total += item;
        }
      }
      return total;
    },
  },
  COUNTIF: {
    minArgs: 2,
    maxArgs: 2,
    call: ([rangeArg, criterionArg]) => {
      const criterion = parseCriterion(toScalar(criterionArg()));
      if (isError(criterion)) {
        return criterion;
      }
      return rangeItems(rangeArg()).filter(criterion).length;
    },
  },
};
