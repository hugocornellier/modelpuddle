export type TokenType =
  | "number"
  | "string"
  | "word"
  | "quotedSheet"
  | "error"
  | "operator"
  | "percent"
  | "bang"
  | "colon"
  | "comma"
  | "open"
  | "close"
  | "end";

export interface Token {
  type: TokenType;
  text: string;
  position: number;
}

export class FormulaSyntaxError extends Error {
  constructor(
    message: string,
    readonly position: number,
  ) {
    super(message);
    this.name = "FormulaSyntaxError";
  }
}

const TWO_CHAR_OPERATORS = new Set(["<>", "<=", ">="]);
const ONE_CHAR_OPERATORS = new Set(["+", "-", "*", "/", "^", "&", "=", "<", ">"]);
const ERROR_LITERAL = /^#(DIV\/0!|VALUE!|REF!|NAME\?|NUM!|N\/A|CYCLE!|ERROR!)/i;

function isDigit(char: string): boolean {
  return char >= "0" && char <= "9";
}

function isWordStart(char: string): boolean {
  return /[A-Za-z_$]/.test(char);
}

function isWordPart(char: string): boolean {
  return /[A-Za-z0-9_.$]/.test(char);
}

function readNumber(source: string, start: number): number {
  let index = start;
  while (index < source.length && isDigit(source[index])) {
    index++;
  }
  if (source[index] === ".") {
    index++;
    while (index < source.length && isDigit(source[index])) {
      index++;
    }
  }
  if (source[index] === "e" || source[index] === "E") {
    let next = index + 1;
    if (source[next] === "+" || source[next] === "-") {
      next++;
    }
    if (isDigit(source[next] ?? "")) {
      index = next;
      while (index < source.length && isDigit(source[index])) {
        index++;
      }
    }
  }
  return index;
}

function readQuoted(source: string, start: number, quote: string): { text: string; end: number } {
  let text = "";
  let index = start + 1;
  while (index < source.length) {
    const char = source[index];
    if (char === quote) {
      if (source[index + 1] === quote) {
        text += quote;
        index += 2;
        continue;
      }
      return { text, end: index + 1 };
    }
    text += char;
    index++;
  }
  throw new FormulaSyntaxError(quote === '"' ? "Unclosed text" : "Unclosed sheet name", start);
}

/** Splits the text after a formula's "=" into tokens. */
export function tokenize(source: string): Token[] {
  const tokens: Token[] = [];
  let index = 0;
  while (index < source.length) {
    const char = source[index];
    if (char === " " || char === "\t" || char === "\n") {
      index++;
      continue;
    }
    if (isDigit(char) || (char === "." && isDigit(source[index + 1] ?? ""))) {
      const end = readNumber(source, index);
      tokens.push({ type: "number", text: source.slice(index, end), position: index });
      index = end;
      continue;
    }
    if (char === '"') {
      const { text, end } = readQuoted(source, index, '"');
      tokens.push({ type: "string", text, position: index });
      index = end;
      continue;
    }
    if (char === "'") {
      const { text, end } = readQuoted(source, index, "'");
      tokens.push({ type: "quotedSheet", text, position: index });
      index = end;
      continue;
    }
    if (char === "#") {
      const match = ERROR_LITERAL.exec(source.slice(index));
      if (!match) {
        throw new FormulaSyntaxError("Unknown error value", index);
      }
      tokens.push({ type: "error", text: match[0].toUpperCase(), position: index });
      index += match[0].length;
      continue;
    }
    if (isWordStart(char)) {
      let end = index + 1;
      while (end < source.length && isWordPart(source[end])) {
        end++;
      }
      tokens.push({ type: "word", text: source.slice(index, end), position: index });
      index = end;
      continue;
    }
    const pair = source.slice(index, index + 2);
    if (TWO_CHAR_OPERATORS.has(pair)) {
      tokens.push({ type: "operator", text: pair, position: index });
      index += 2;
      continue;
    }
    if (ONE_CHAR_OPERATORS.has(char)) {
      tokens.push({ type: "operator", text: char, position: index });
      index++;
      continue;
    }
    const single: Partial<Record<string, TokenType>> = {
      "%": "percent",
      "!": "bang",
      ":": "colon",
      ",": "comma",
      ";": "comma",
      "(": "open",
      ")": "close",
    };
    const type = single[char];
    if (!type) {
      throw new FormulaSyntaxError(`Unexpected character "${char}"`, index);
    }
    tokens.push({ type, text: char, position: index });
    index++;
  }
  tokens.push({ type: "end", text: "", position: source.length });
  return tokens;
}
