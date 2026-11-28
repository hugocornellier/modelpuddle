import { useRef } from "react";

export interface ToolbarProps {
  canUndo: boolean;
  canRedo: boolean;
  onUndo(): void;
  onRedo(): void;
  onSave(): void;
  onImport(text: string, fileName: string): void;
  onExport(): void;
}

export function Toolbar(props: ToolbarProps) {
  const fileRef = useRef<HTMLInputElement>(null);

  const readFile = async (files: FileList | null) => {
    const file = files?.[0];
    if (!file) {
      return;
    }
    props.onImport(await file.text(), file.name);
    if (fileRef.current) {
      fileRef.current.value = "";
    }
  };

  return (
    <div className="toolbar" role="toolbar" aria-label="Workbook">
      <button type="button" onClick={props.onUndo} disabled={!props.canUndo}>
        Undo
      </button>
      <button type="button" onClick={props.onRedo} disabled={!props.canRedo}>
        Redo
      </button>
      <span className="toolbar-gap" />
      <button type="button" onClick={props.onSave}>
        Save
      </button>
      <button type="button" onClick={() => fileRef.current?.click()}>
        Import CSV
      </button>
      <button type="button" onClick={props.onExport}>
        Export CSV
      </button>
      <input
        ref={fileRef}
        type="file"
        accept=".csv,text/csv"
        hidden
        onChange={(event) => void readFile(event.target.files)}
      />
    </div>
  );
}
