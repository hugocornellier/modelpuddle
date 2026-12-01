import { parseCellRef, type CellRef } from "./address";
import { binaryPrecedence, type BinaryOperator, type FormulaNode } from "./ast";
import { FormulaSyntaxError, tokenize, type Token } from "./tokens";
import type { ErrorCode } from "./values";

const BINARY_OPERATORS = new Set<string>(["+", "-", "*", "/", "^", "&", "=", "<>", "<", "<=", ">", ">="]);

class Parser {
  private index = 0;

  constructor(private readonly tokens: Token[]) {}

  parse(): FormulaNode {
    const node = this.parseBinary(0);
    const next = this.peek();
    if (next.type !== "end") {
      throw new FormulaSyntaxError(`Unexpected "${next.text}"`, next.position);
    }
    return node;
  }

  private peek(offset = 0): Token {
    return this.tokens[Math.min(this.index + offset, this.tokens.length - 1)];
  }

  private advance(): Token {
    const token = this.peek();
    if (token.type !== "end") {
      this.index++;
    }
    return token;
  }

  private expect(type: Token["type"], description: string): Token {
    const token = this.peek();
    if (token.type !== type) {
      throw new FormulaSyntaxError(`Expected ${description}`, token.position);
    }
    return this.advance();
  }

  private parseBinary(minPrecedence: number): FormulaNode {
    let left = this.parseUnary();
    for (;;) {
      const token = this.peek();
      if (token.type !== "operator" || !BINARY_OPERATORS.has(token.text)) {
        return left;
      }
      const operator = token.text as BinaryOperator;
      const precedence = binaryPrecedence(operator);
      if (precedence <= minPrecedence) {
        return left;
      }
      this.advance();
      const right = this.parseBinary(precedence);
      left = { type: "binary", operator, left, right };
    }
  }

  private parseUnary(): FormulaNode {
    const token = this.peek();
    if (token.type === "operator" && (token.text === "-" || token.text === "+")) {
      this.advance();
      return { type: "unary", operator: token.text, operand: this.parseUnary() };
    }
    return this.parsePostfix();
  }

  private parsePostfix(): FormulaNode {
    let node = this.parsePrimary();
    while (this.peek().type === "percent") {
      this.advance();
      node = { type: "percent", operand: node };
    }
    return node;
  }

  private parsePrimary(): FormulaNode {
    const token = this.peek();
    switch (token.type) {
      case "number":
        this.advance();
        return { type: "number", value: Number(token.text) };
      case "string":
        this.advance();
        return { type: "string", value: token.text };
      case "error":
        this.advance();
        return { type: "error", code: token.text as ErrorCode };
      case "open": {
        this.advance();
        const inner = this.parseBinary(0);
        this.expect("close", '")"');
        return inner;
      }
      case "quotedSheet":
        this.advance();
        this.expect("bang", '"!" after the sheet name');
        return this.parseReference(token.text);
      case "word":
        return this.parseWord();
      default:
        throw new FormulaSyntaxError(
          token.type === "end" ? "The formula ends too early" : `Unexpected "${token.text}"`,
          token.position,
        );
    }
  }

  private parseWord(): FormulaNode {
    const token = this.advance();
    const next = this.peek();
    if (next.type === "bang") {
      this.advance();
      return this.parseReference(token.text);
    }
    if (next.type === "open") {
      this.advance();
      return { type: "call", name: token.text.toUpperCase(), args: this.parseArguments() };
    }
    const upper = token.text.toUpperCase();
    if (upper === "TRUE" || upper === "FALSE") {
      return { type: "boolean", value: upper === "TRUE" };
    }
    const ref = parseCellRef(token.text);
    if (ref) {
      return this.finishReference(null, ref);
    }
    return { type: "error", code: "#NAME?" };
  }

  private parseArguments(): FormulaNode[] {
    const args: FormulaNode[] = [];
    if (this.peek().type === "close") {
      this.advance();
      return args;
    }
    for (;;) {
      args.push(this.parseBinary(0));
      const token = this.advance();
      if (token.type === "close") {
        return args;
      }
      if (token.type !== "comma") {
        throw new FormulaSyntaxError('Expected "," or ")"', token.position);
      }
    }
  }

  private parseReference(sheet: string): FormulaNode {
    const token = this.expect("word", "a cell reference");
    const ref = parseCellRef(token.text);
    if (!ref) {
      throw new FormulaSyntaxError(`"${token.text}" is not a cell reference`, token.position);
    }
    return this.finishReference(sheet, ref);
  }

  private finishReference(sheet: string | null, start: CellRef): FormulaNode {
    if (this.peek().type !== "colon") {
      return { type: "ref", sheet, ref: start };
    }
    this.advance();
    const token = this.expect("word", "the end of the range");
    const end = parseCellRef(token.text);
    if (!end) {
      throw new FormulaSyntaxError(`"${token.text}" is not a cell reference`, token.position);
    }
    return { type: "range", sheet, start, end };
  }
}

/** Parses formula text, with or without its leading "=". */
export function parseFormula(text: string): FormulaNode {
  const source = text.startsWith("=") ? text.slice(1) : text;
  return new Parser(tokenize(source)).parse();
}
