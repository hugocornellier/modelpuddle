import { useEffect, useRef, type KeyboardEvent } from "react";

import { columnLabel, formatAddress, type CellAddress } from "../engine/address";
import type { Workbook } from "../engine/workbook";
import { isArrowKey, isSelected, moveAddress, moveSelection, singleCell, type Selection } from "./selection";

export interface GridProps {
  book: Workbook;
  sheet: string;
  rows: number;
  cols: number;
  selection: Selection;
  editing: string | null;
  onSelect(selection: Selection): void;
  onStartEdit(initial: string | null): void;
  onEditChange(text: string): void;
  onCommit(move: [number, number]): void;
  onCancel(): void;
  onClear(): void;
  onFillDown(): void;
}

function isNumeric(value: unknown): boolean {
  return typeof value === "number";
}

export function Grid(props: GridProps) {
  const { book, sheet, rows, cols, selection, editing } = props;
  const editorRef = useRef<HTMLInputElement>(null);
  const gridRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (editing !== null) {
      editorRef.current?.focus();
    } else {
      gridRef.current?.focus();
    }
  }, [editing]);

  const handleGridKey = (event: KeyboardEvent<HTMLDivElement>) => {
    if (editing !== null) {
      return;
    }
    if (isArrowKey(event.key)) {
      event.preventDefault();
      props.onSelect(moveSelection(selection, event.key, event.shiftKey));
      return;
    }
    if (event.key === "Enter" || event.key === "F2") {
      event.preventDefault();
      props.onStartEdit(null);
      return;
    }
    if (event.key === "Delete" || event.key === "Backspace") {
      event.preventDefault();
      props.onClear();
      return;
    }
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "d") {
      event.preventDefault();
      props.onFillDown();
      return;
    }
    if (event.key === "Tab") {
      event.preventDefault();
      props.onSelect(singleCell(moveAddress(selection.anchor, 0, event.shiftKey ? -1 : 1)));
      return;
    }
    if (event.key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) {
      event.preventDefault();
      props.onStartEdit(event.key);
    }
  };

  const handleEditorKey = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter") {
      event.preventDefault();
      props.onCommit([event.shiftKey ? -1 : 1, 0]);
    } else if (event.key === "Tab") {
      event.preventDefault();
      props.onCommit([0, event.shiftKey ? -1 : 1]);
    } else if (event.key === "Escape") {
      event.preventDefault();
      props.onCancel();
    }
  };

  const select = (address: CellAddress, extend: boolean) => {
    props.onSelect(extend ? { anchor: selection.anchor, focus: address } : singleCell(address));
  };

  const header = [];
  for (let col = 0; col < cols; col++) {
    header.push(
      <th key={col} scope="col">
        {columnLabel(col)}
      </th>,
    );
  }

  const body = [];
  for (let row = 0; row < rows; row++) {
    const cells = [];
    for (let col = 0; col < cols; col++) {
      const address = { row, col };
      const label = formatAddress(address);
      const active = selection.anchor.row === row && selection.anchor.col === col;
      const value = book.getValue(sheet, label);
      const classes = ["cell"];
      if (isSelected(selection, address)) {
        classes.push("selected");
      }
      if (active) {
        classes.push("active");
      }
      if (isNumeric(value)) {
        classes.push("number");
      }
      cells.push(
        <td
          key={col}
          className={classes.join(" ")}
          data-address={label}
          title={book.problem(sheet, label)}
          onMouseDown={(event) => select(address, event.shiftKey)}
          onDoubleClick={() => props.onStartEdit(null)}
        >
          {active && editing !== null ? (
            <input
              ref={editorRef}
              className="cell-editor"
              aria-label={`Edit ${label}`}
              value={editing}
              onChange={(event) => props.onEditChange(event.target.value)}
              onKeyDown={handleEditorKey}
              onBlur={() => props.onCommit([0, 0])}
            />
          ) : (
            book.display(sheet, label)
          )}
        </td>,
      );
    }
    body.push(
      <tr key={row}>
        <th scope="row">{row + 1}</th>
        {cells}
      </tr>,
    );
  }

  return (
    <div className="grid" ref={gridRef} tabIndex={0} onKeyDown={handleGridKey} role="grid" aria-label={sheet}>
      <table>
        <thead>
          <tr>
            <th className="corner" />
            {header}
          </tr>
        </thead>
        <tbody>{body}</tbody>
      </table>
    </div>
  );
}
