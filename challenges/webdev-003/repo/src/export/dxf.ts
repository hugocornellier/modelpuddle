import type { Ring } from "../geometry/polygon";

/**
 * Writes the cut paths as a minimal DXF (R12 entities section) that laser
 * controllers import: one closed LWPOLYLINE per ring, the outline on layer
 * OUTLINE and the cut-outs on layer CUTOUTS, in millimetres.
 */
export function plateDxf(outline: Ring, cutouts: readonly Ring[]): string {
  const codes: (string | number)[] = ["0", "SECTION", "2", "HEADER", "9", "$INSUNITS", "70", 4, "0", "ENDSEC"];
  codes.push("0", "SECTION", "2", "ENTITIES");
  const polyline = (ring: Ring, layer: string): void => {
    codes.push("0", "LWPOLYLINE", "8", layer, "90", ring.length, "70", 1);
    for (const point of ring) {
      codes.push("10", number(point.x), "20", number(point.y));
    }
  };
  polyline(outline, "OUTLINE");
  for (const cutout of cutouts) {
    polyline(cutout, "CUTOUTS");
  }
  codes.push("0", "ENDSEC", "0", "EOF");
  return codes.join("\n") + "\n";
}

function number(value: number): string {
  return Number.isInteger(value) ? value.toFixed(1) : value.toFixed(6).replace(/0+$/, "");
}
