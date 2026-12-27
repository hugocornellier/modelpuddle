import type { PlatePlan } from "../planner";
import { formatMoney } from "../plate/units";

interface PlateListProps {
  plates: readonly PlatePlan[];
  selected: number;
  onSelect: (index: number) => void;
}

function status(plate: PlatePlan): string {
  if (plate.issues.some((issue) => issue.level === "error")) {
    return "error";
  }
  return plate.issues.length > 0 ? "warning" : "ok";
}

/** One row per plate of the job, with its line total. */
export function PlateList({ plates, selected, onSelect }: PlateListProps) {
  if (plates.length === 0) {
    return <p className="empty">No plates in this job yet.</p>;
  }
  return (
    <ul className="plate-list">
      {plates.map((plate, index) => (
        <li key={`${index}:${plate.name}`}>
          <button
            type="button"
            className={index === selected ? "selected" : undefined}
            data-status={status(plate)}
            onClick={() => onSelect(index)}
          >
            <span className="plate-name">{plate.name}</span>
            <span className="plate-quantity">x{plate.quantity}</span>
            <span className="plate-total">{plate.estimate ? formatMoney(plate.estimate.total) : "not priced"}</span>
          </button>
        </li>
      ))}
    </ul>
  );
}
