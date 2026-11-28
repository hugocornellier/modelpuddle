import { useEffect, useMemo, useState } from "react";

import { formatAddress, formatRange, rangeDimensions } from "./engine/address";
import { Workbook, type CellChange } from "./engine/workbook";
import { exportCsv, importCsv } from "./io/csv";
import { downloadName, loadWorkbook, saveWorkbook } from "./io/storage";
import { SAMPLE_WORKBOOK } from "./sample";
import { FormulaBar } from "./ui/FormulaBar";
import { Grid } from "./ui/Grid";
import { SheetTabs } from "./ui/SheetTabs";
import { StatusBar } from "./ui/StatusBar";
import { Toolbar } from "./ui/Toolbar";
import { moveAddress, selectionLabel, selectionRange, singleCell, summarize, type Selection } from "./ui/selection";
import { useWorkbookVersion } from "./ui/useWorkbook";

const VISIBLE_ROWS = 40;
const VISIBLE_COLUMNS = 12;

function openWorkbook(): Workbook {
  return loadWorkbook() ?? Workbook.fromJSON(SAMPLE_WORKBOOK);
}

function download(fileName: string, text: string, type: string) {
  const url = URL.createObjectURL(new Blob([text], { type }));
  const link = document.createElement("a");
  link.href = url;
  link.download = fileName;
  link.click();
  URL.revokeObjectURL(url);
}

export default function App() {
  const book = useMemo(openWorkbook, []);
  useWorkbookVersion(book);

  const [sheet, setSheet] = useState(() => book.sheetNames()[0]);
  const [selection, setSelection] = useState<Selection>(() => singleCell({ row: 0, col: 0 }));
  const [editing, setEditing] = useState<string | null>(null);
  const [message, setMessage] = useState<string | null>(null);

  useEffect(() => {
    return book.subscribe(() => {
      saveWorkbook(book);
    });
  }, [book]);

  const activeLabel = formatAddress(selection.anchor);

  const run = (action: () => void) => {
    try {
      action();
      setMessage(null);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : String(error));
    }
  };

  const startEdit = (initial: string | null) => {
    setEditing(initial ?? book.getInput(sheet, activeLabel));
  };

  const commit = (move: [number, number]) => {
    if (editing === null) {
      return;
    }
    const text = editing;
    setEditing(null);
    if (text !== book.getInput(sheet, activeLabel)) {
      run(() => book.setCell(sheet, activeLabel, text));
    }
    if (move[0] !== 0 || move[1] !== 0) {
      setSelection(singleCell(moveAddress(selection.anchor, move[0], move[1])));
    }
  };

  const clearSelection = () => {
    const changes: CellChange[] = [];
    const range = selectionRange(selection);
    for (let row = range.start.row; row <= range.end.row; row++) {
      for (let col = range.start.col; col <= range.end.col; col++) {
        const address = formatAddress({ row, col });
        if (book.getInput(sheet, address) !== "") {
          changes.push({ sheet, address, input: "" });
        }
      }
    }
    run(() => book.setCells(changes));
  };

  const fillDown = () => {
    const range = selectionRange(selection);
    if (rangeDimensions(range).rows < 2) {
      setMessage("Select the cell to copy and the cells below it, then fill down");
      return;
    }
    run(() => book.fill(sheet, formatAddress(range.start), formatRange(range)));
  };

  const changeSheet = (name: string) => {
    commit([0, 0]);
    setSheet(name);
    setSelection(singleCell({ row: 0, col: 0 }));
  };

  return (
    <div className="app">
      <header className="app-header">
        <h1>Budget sheet</h1>
        <Toolbar
          canUndo={book.canUndo}
          canRedo={book.canRedo}
          onUndo={() => run(() => book.undo())}
          onRedo={() => run(() => book.redo())}
          onSave={() => setMessage(saveWorkbook(book) ? "Saved" : "This browser cannot save workbooks")}
          onImport={(text, fileName) =>
            run(() => {
              const count = importCsv(book, sheet, text);
              setMessage(`Imported ${fileName} (${count} cells changed)`);
            })
          }
          onExport={() => download(downloadName(sheet, "csv"), exportCsv(book, sheet), "text/csv")}
        />
      </header>
      <FormulaBar
        label={selectionLabel(selection)}
        input={book.getInput(sheet, activeLabel)}
        editing={editing}
        onStartEdit={startEdit}
        onEditChange={setEditing}
        onCommit={() => commit([0, 0])}
        onCancel={() => setEditing(null)}
      />
      <main className="sheet">
        <Grid
          book={book}
          sheet={sheet}
          rows={VISIBLE_ROWS}
          cols={VISIBLE_COLUMNS}
          selection={selection}
          editing={editing}
          onSelect={(next) => {
            commit([0, 0]);
            setSelection(next);
          }}
          onStartEdit={startEdit}
          onEditChange={setEditing}
          onCommit={commit}
          onCancel={() => setEditing(null)}
          onClear={clearSelection}
          onFillDown={fillDown}
        />
      </main>
      <SheetTabs
        sheets={book.sheetNames()}
        active={sheet}
        onSelect={changeSheet}
        onAdd={() => run(() => changeSheet(book.addSheet()))}
      />
      <StatusBar summary={summarize(book, sheet, selection)} message={message} />
    </div>
  );
}
