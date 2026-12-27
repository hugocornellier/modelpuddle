import {
  formatAddress,
  parseAddress,
  parseRange,
  rangeCells,
  type CellAddress,
  type RangeAddress,
} from "./address";
import type { FormulaNode } from "./ast";
import { evaluateCell, type EvaluationContext } from "./evaluate";
import { shiftInput } from "./fill";
import { formatValue, isFormulaInput, parseLiteral } from "./format";
import { DependencyGraph } from "./graph";
import { History } from "./history";
import { parseFormula } from "./parser";
import { cellKey, collectReferences, splitCellKey, type CellKey } from "./references";
import { FormulaSyntaxError } from "./tokens";
import { cellError, type Scalar } from "./values";

export interface CellRecord {
  input: string;
  formula: FormulaNode | null;
  value: Scalar;
  problem?: string;
}

interface Sheet {
  id: string;
  name: string;
  cells: Map<string, CellRecord>;
}

/** One typed entry. An empty input clears the cell. */
export interface CellChange {
  sheet: string;
  address: string;
  input: string;
}

interface Step {
  before: CellChange[];
  after: CellChange[];
}

export interface SheetData {
  name: string;
  /** Typed inputs by address, such as { "B2": "120", "B9": "=SUM(B2:B8)" }. */
  cells: Record<string, string>;
}

export interface WorkbookData {
  version: 1;
  sheets: SheetData[];
}

const SHEET_NAME = /^[^!'\[\]*?:/\\]{1,31}$/;

export class Workbook {
  private readonly sheets: Sheet[] = [];
  private readonly graph = new DependencyGraph();
  private readonly history = new History<Step>();
  private readonly listeners = new Set<() => void>();
  private sheetCounter = 0;
  private revision = 0;

  constructor(options: { sheets?: string[] } = {}) {
    for (const name of options.sheets ?? ["Sheet1"]) {
      this.createSheet(name);
    }
  }

  static fromJSON(data: WorkbookData): Workbook {
    if (data.version !== 1 || !Array.isArray(data.sheets) || data.sheets.length === 0) {
      throw new Error("Unsupported workbook file");
    }
    const book = new Workbook({ sheets: data.sheets.map((sheet) => sheet.name) });
    const written: CellKey[] = [];
    for (const sheetData of data.sheets) {
      const sheet = book.requireSheet(sheetData.name);
      for (const [address, input] of Object.entries(sheetData.cells)) {
        written.push(book.writeInput(sheet, book.requireAddress(address), input));
      }
    }
    book.recalculate(written);
    return book;
  }

  toJSON(): WorkbookData {
    return {
      version: 1,
      sheets: this.sheets.map((sheet) => ({
        name: sheet.name,
        cells: Object.fromEntries([...sheet.cells].map(([address, record]) => [address, record.input])),
      })),
    };
  }

  // Sheets

  sheetNames(): string[] {
    return this.sheets.map((sheet) => sheet.name);
  }

  hasSheet(name: string): boolean {
    return this.findSheet(name) !== undefined;
  }

  /** Adds a sheet and returns its name. Without a name it is called "SheetN". */
  addSheet(name?: string): string {
    let chosen = name?.trim();
    if (!chosen) {
      let number = this.sheets.length + 1;
      while (this.hasSheet(`Sheet${number}`)) {
        number++;
      }
      chosen = `Sheet${number}`;
    }
    this.createSheet(chosen);
    this.emit();
    return chosen;
  }

  private createSheet(name: string): Sheet {
    if (!SHEET_NAME.test(name)) {
      throw new Error(`"${name}" cannot be used as a sheet name`);
    }
    if (this.hasSheet(name)) {
      throw new Error(`There is already a sheet named "${name}"`);
    }
    this.sheetCounter++;
    const sheet: Sheet = { id: `s${this.sheetCounter}`, name, cells: new Map() };
    this.sheets.push(sheet);
    return sheet;
  }

  private findSheet(name: string): Sheet | undefined {
    const wanted = name.toLowerCase();
    return this.sheets.find((sheet) => sheet.name.toLowerCase() === wanted);
  }

  private requireSheet(name: string): Sheet {
    const sheet = this.findSheet(name);
    if (!sheet) {
      throw new Error(`No sheet named "${name}"`);
    }
    return sheet;
  }

  private sheetById(id: string): Sheet | undefined {
    return this.sheets.find((sheet) => sheet.id === id);
  }

  private requireAddress(text: string): CellAddress {
    const address = parseAddress(text);
    if (!address) {
      throw new Error(`"${text}" is not a cell address`);
    }
    return address;
  }

  // Reading cells

  getInput(sheet: string, address: string): string {
    return this.record(sheet, address)?.input ?? "";
  }

  getValue(sheet: string, address: string): Scalar {
    return this.record(sheet, address)?.value ?? null;
  }

  /** The text the cell shows in the grid. */
  display(sheet: string, address: string): string {
    return formatValue(this.getValue(sheet, address));
  }

  /** Why a formula could not be read, if it could not. */
  problem(sheet: string, address: string): string | undefined {
    return this.record(sheet, address)?.problem;
  }

  private record(sheetName: string, addressText: string): CellRecord | undefined {
    const sheet = this.requireSheet(sheetName);
    return sheet.cells.get(formatAddress(this.requireAddress(addressText)));
  }

  /** The smallest range holding every non-empty cell of the sheet. */
  usedRange(sheetName: string): RangeAddress | null {
    const sheet = this.requireSheet(sheetName);
    let range: RangeAddress | null = null;
    for (const key of sheet.cells.keys()) {
      const address = this.requireAddress(key);
      if (!range) {
        range = { start: { ...address }, end: { ...address } };
        continue;
      }
      range.start.row = Math.min(range.start.row, address.row);
      range.start.col = Math.min(range.start.col, address.col);
      range.end.row = Math.max(range.end.row, address.row);
      range.end.col = Math.max(range.end.col, address.col);
    }
    return range;
  }

  // Editing

  setCell(sheet: string, address: string, input: string): void {
    this.setCells([{ sheet, address, input }]);
  }

  clearCell(sheet: string, address: string): void {
    this.setCell(sheet, address, "");
  }

  /** Applies several entries as one step, which one undo reverses. */
  setCells(changes: CellChange[]): void {
    if (changes.length === 0) {
      return;
    }
    const before = changes.map((change) => ({ ...change, input: this.getInput(change.sheet, change.address) }));
    this.apply(changes);
    this.history.record({ before, after: changes.map((change) => ({ ...change })) });
  }

  /** Copies the source cell into every other cell of the target range. */
  fill(sheetName: string, source: string, target: string): void {
    const from = this.requireAddress(source);
    const range = parseRange(target);
    if (!range) {
      throw new Error(`"${target}" is not a range`);
    }
    const input = this.getInput(sheetName, source);
    const changes: CellChange[] = [];
    for (const address of rangeCells(range)) {
      if (address.row === from.row && address.col === from.col) {
        continue;
      }
      changes.push({
        sheet: sheetName,
        address: formatAddress(address),
        input: shiftInput(input, address.row - from.row, address.col - from.col),
      });
    }
    this.setCells(changes);
  }

  undo(): boolean {
    const step = this.history.takeUndo();
    if (!step) {
      return false;
    }
    this.apply([...step.before].reverse());
    return true;
  }

  redo(): boolean {
    const step = this.history.takeRedo();
    if (!step) {
      return false;
    }
    this.apply(step.after);
    return true;
  }

  get canUndo(): boolean {
    return this.history.canUndo;
  }

  get canRedo(): boolean {
    return this.history.canRedo;
  }

  private apply(changes: CellChange[]): void {
    const written = changes.map((change) =>
      this.writeInput(this.requireSheet(change.sheet), this.requireAddress(change.address), change.input),
    );
    this.recalculate(written);
    this.emit();
  }

  /** Stores a typed entry and its dependencies without recalculating anything. */
  private writeInput(sheet: Sheet, address: CellAddress, input: string): CellKey {
    const label = formatAddress(address);
    const key = cellKey(sheet.id, address);
    if (input === "") {
      sheet.cells.delete(label);
      this.graph.remove(key);
      return key;
    }
    if (!isFormulaInput(input)) {
      sheet.cells.set(label, { input, formula: null, value: parseLiteral(input) });
      this.graph.remove(key);
      return key;
    }
    try {
      const formula = parseFormula(input);
      sheet.cells.set(label, { input, formula, value: null });
      this.graph.setPrecedents(key, collectReferences(formula, sheet.id, (name) => this.findSheet(name)?.id));
    } catch (error) {
      if (!(error instanceof FormulaSyntaxError)) {
        throw error;
      }
      sheet.cells.set(label, { input, formula: null, value: cellError("#ERROR!"), problem: error.message });
      this.graph.remove(key);
    }
    return key;
  }

  // Recalculation

  private recordByKey(key: CellKey): CellRecord | undefined {
    const { sheetId, address } = splitCellKey(key);
    return this.sheetById(sheetId)?.cells.get(address);
  }

  private context(sheetId: string): EvaluationContext {
    return {
      sheetId,
      resolveSheet: (name) => this.findSheet(name)?.id,
      valueAt: (id, address) => this.sheetById(id)?.cells.get(formatAddress(address))?.value ?? null,
    };
  }

  /** Brings every formula that depends on the changed cells up to date. */
  private recalculate(changed: CellKey[]): void {
    const formulas = this.graph.affectedBy(changed).filter((key) => this.recordByKey(key)?.formula);
    const cyclic = this.graph.findCycles(formulas);
    for (const key of cyclic) {
      this.recordByKey(key)!.value = cellError("#CYCLE!");
    }
    for (const key of formulas) {
      if (cyclic.has(key)) {
        continue;
      }
      const record = this.recordByKey(key)!;
      record.value = evaluateCell(record.formula!, this.context(splitCellKey(key).sheetId));
    }
  }

  // Change notifications

  /** Calls `listener` after every change; returns a function that stops it. */
  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  }

  /** A number that grows with every change, for views that cache what they show. */
  get version(): number {
    return this.revision;
  }

  private emit(): void {
    this.revision++;
    for (const listener of this.listeners) {
      listener();
    }
  }
}
