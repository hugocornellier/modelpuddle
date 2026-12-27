import { plateDxf } from "../export/dxf";
import { plateStl } from "../export/stl";
import { plateSvg } from "../export/svg";
import type { PlatePlan } from "../planner";
import { download, fileNameFor } from "./storage";

interface ExportBarProps {
  plate: PlatePlan;
}

/** Downloads for the selected plate: DXF for the laser, STL for the 3D view, SVG for the drawing. */
export function ExportBar({ plate }: ExportBarProps) {
  const ready = plate.mesh !== null;
  return (
    <div className="export-bar">
      <button
        type="button"
        disabled={!ready}
        onClick={() => download(fileNameFor(plate.name, "dxf"), plateDxf(plate.outline, plate.cutouts), "application/dxf")}
      >
        DXF
      </button>
      <button
        type="button"
        disabled={!ready || plate.thickness === null}
        onClick={() =>
          download(
            fileNameFor(plate.name, "stl"),
            plateStl(plate.name, plate.mesh!, plate.thickness!),
            "model/stl",
          )
        }
      >
        STL
      </button>
      <button
        type="button"
        disabled={!ready}
        onClick={() =>
          download(fileNameFor(plate.name, "svg"), plateSvg(plate.outline, plate.cutouts, plate.mesh), "image/svg+xml")
        }
      >
        SVG
      </button>
    </div>
  );
}
