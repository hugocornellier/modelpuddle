import { formatNumber } from "../engine/format";
import type { SelectionSummary } from "./selection";

export interface StatusBarProps {
  summary: SelectionSummary;
  message: string | null;
}

export function StatusBar({ summary, message }: StatusBarProps) {
  return (
    <footer className="status-bar">
      <span className="status-message" role="status">
        {message ?? ""}
      </span>
      {summary.count > 1 && (
        <span className="status-summary">
          {summary.average !== null && <span>Average: {formatNumber(summary.average)}</span>}
          <span>Count: {summary.count}</span>
          {summary.numbers > 0 && <span>Sum: {formatNumber(summary.sum)}</span>}
        </span>
      )}
    </footer>
  );
}
