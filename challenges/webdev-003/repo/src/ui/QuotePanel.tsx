import type { PlatePlan } from "../planner";
import { formatArea, formatLength, formatMass, formatMoney } from "../plate/units";

interface QuotePanelProps {
  plate: PlatePlan;
}

/** The figures behind a plate's price, and anything the checks found. */
export function QuotePanel({ plate }: QuotePanelProps) {
  const estimate = plate.estimate;
  return (
    <section className="quote">
      <h2>Quote</h2>
      {plate.issues.length > 0 && (
        <ul className="issues">
          {plate.issues.map((issue, index) => (
            <li key={index} data-level={issue.level}>
              {issue.message}
            </li>
          ))}
        </ul>
      )}
      {estimate === null ? (
        <p className="empty">Not priced.</p>
      ) : (
        <dl>
          <dt>Material</dt>
          <dd>
            {plate.material?.name}, {plate.thickness} mm
          </dd>
          <dt>Net area</dt>
          <dd>{formatArea(estimate.netArea)}</dd>
          <dt>Mass per plate</dt>
          <dd>{formatMass(estimate.mass)}</dd>
          <dt>Cut length</dt>
          <dd>{formatLength(estimate.cutLength)}</dd>
          <dt>Pierces</dt>
          <dd>{estimate.pierces}</dd>
          <dt>Machine time</dt>
          <dd>{estimate.minutes.toFixed(2)} min</dd>
          <dt>Material cost</dt>
          <dd>{formatMoney(estimate.materialCost)}</dd>
          <dt>Machine cost</dt>
          <dd>{formatMoney(estimate.machineCost)}</dd>
          <dt>Per plate</dt>
          <dd>{formatMoney(estimate.pieceCost)}</dd>
          <dt>Line total (x{estimate.quantity}, set-up included)</dt>
          <dd className="total">{formatMoney(estimate.total)}</dd>
        </dl>
      )}
    </section>
  );
}
