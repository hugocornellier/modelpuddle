import { useMemo, useState } from "react";

import { plateSvg } from "../export/svg";
import type { PlatePlan } from "../planner";

interface PreviewProps {
  plate: PlatePlan;
}

/** The plate drawn to scale, optionally with the mesh the price and the STL come from. */
export function Preview({ plate }: PreviewProps) {
  const [showMesh, setShowMesh] = useState(true);
  const svg = useMemo(
    () => plateSvg(plate.outline, plate.cutouts, plate.mesh, { margin: 5, showMesh, stroke: 0.4 }),
    [plate, showMesh],
  );
  return (
    <section className="preview">
      <header>
        <h2>{plate.name}</h2>
        <label>
          <input type="checkbox" checked={showMesh} onChange={(event) => setShowMesh(event.target.checked)} />
          Show mesh
        </label>
      </header>
      {plate.outline.length >= 3 ? (
        <div className="preview-canvas" dangerouslySetInnerHTML={{ __html: svg }} />
      ) : (
        <p className="empty">This plate has no outline.</p>
      )}
    </section>
  );
}
