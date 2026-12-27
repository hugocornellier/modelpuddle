import { shiftRef } from "./address";
import { mapNodes, printFormula, type FormulaNode } from "./ast";
import { parseFormula } from "./parser";
import { FormulaSyntaxError } from "./tokens";

/**
 * Moves a formula's relative references by an offset, as when a formula is
 * copied to another cell. References pushed off the grid become #REF!.
 */
export function shiftFormula(node: FormulaNode, rowOffset: number, colOffset: number): FormulaNode {
  return mapNodes(node, (current) => {
    if (current.type === "ref") {
      const ref = shiftRef(current.ref, rowOffset, colOffset);
      return ref ? { ...current, ref } : { type: "error", code: "#REF!" };
    }
    if (current.type === "range") {
      const start = shiftRef(current.start, rowOffset, colOffset);
      const end = shiftRef(current.end, rowOffset, colOffset);
      return start && end ? { ...current, start, end } : { type: "error", code: "#REF!" };
    }
    return current;
  });
}

/** The input a copied cell gets: formulas are shifted, anything else is copied as typed. */
export function shiftInput(input: string, rowOffset: number, colOffset: number): string {
  if (!input.startsWith("=") || input.length < 2) {
    return input;
  }
  try {
    return printFormula(shiftFormula(parseFormula(input), rowOffset, colOffset));
  } catch (error) {
    if (error instanceof FormulaSyntaxError) {
      return input;
    }
    throw error;
  }
}
