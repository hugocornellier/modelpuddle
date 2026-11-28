export interface SheetTabsProps {
  sheets: string[];
  active: string;
  onSelect(sheet: string): void;
  onAdd(): void;
}

export function SheetTabs({ sheets, active, onSelect, onAdd }: SheetTabsProps) {
  return (
    <nav className="sheet-tabs" aria-label="Sheets">
      {sheets.map((sheet) => (
        <button
          key={sheet}
          type="button"
          className={sheet === active ? "tab active" : "tab"}
          aria-current={sheet === active ? "page" : undefined}
          onClick={() => onSelect(sheet)}
        >
          {sheet}
        </button>
      ))}
      <button type="button" className="tab add" aria-label="Add sheet" onClick={onAdd}>
        +
      </button>
    </nav>
  );
}
