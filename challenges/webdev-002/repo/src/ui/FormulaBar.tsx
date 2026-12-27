import type { KeyboardEvent } from "react";

export interface FormulaBarProps {
  label: string;
  input: string;
  editing: string | null;
  onStartEdit(initial: string | null): void;
  onEditChange(text: string): void;
  onCommit(): void;
  onCancel(): void;
}

export function FormulaBar(props: FormulaBarProps) {
  const handleKey = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter") {
      event.preventDefault();
      props.onCommit();
    } else if (event.key === "Escape") {
      event.preventDefault();
      props.onCancel();
    }
  };

  return (
    <div className="formula-bar">
      <span className="formula-address" aria-label="Selected cell">
        {props.label}
      </span>
      <span className="formula-fx" aria-hidden="true">
        fx
      </span>
      <input
        aria-label="Cell contents"
        value={props.editing ?? props.input}
        onFocus={() => {
          if (props.editing === null) {
            props.onStartEdit(props.input);
          }
        }}
        onChange={(event) => props.onEditChange(event.target.value)}
        onKeyDown={handleKey}
      />
    </div>
  );
}
