import { formatAddress, type CellAddress } from "./address";
import type { FormulaNode } from "./ast";

/** A cell identified across the whole workbook, such as "s2!B7". */
export type CellKey = string;

export function cellKey(sheetId: string, address: CellAddress): CellKey {
  return `${sheetId}!${formatAddress(address)}`;
}

export function splitCellKey(key: CellKey): { sheetId: string; address: string } {
  const separator = key.lastIndexOf("!");
  return { sheetId: key.slice(0, separator), address: key.slice(separator + 1) };
}

/**
 * The cells a formula reads, as keys. References to sheets that do not exist
 * are left out: such a formula shows #REF! until it is edited.
 */
export function collectReferences(
  node: FormulaNode,
  sheetId: string,
  resolveSheet: (name: string) => string | undefined,
): CellKey[] {
  const keys = new Set<CellKey>();

  const visit = (current: FormulaNode): void => {
    switch (current.type) {
      case "ref": {
        const target = current.sheet === null ? sheetId : resolveSheet(current.sheet);
        if (target !== undefined) {
          keys.add(cellKey(target, current.ref));
        }
        return;
      }
      case "range": {
        const target = current.sheet === null ? sheetId : resolveSheet(current.sheet);
        if (target !== undefined) {
          keys.add(cellKey(target, current.start));
          keys.add(cellKey(target, current.end));
        }
        return;
      }
      case "unary":
      case "percent":
        visit(current.operand);
        return;
      case "binary":
        visit(current.left);
        visit(current.right);
        return;
      case "call":
        current.args.forEach(visit);
        return;
      default:
        return;
    }
  };

  visit(node);
  return [...keys];
}
