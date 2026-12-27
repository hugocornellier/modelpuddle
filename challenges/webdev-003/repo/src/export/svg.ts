import { boundsOf, boxHeight, boxWidth, type Ring } from "../geometry/polygon";
import { roundTo, type Vec } from "../geometry/vec";
import type { Triangle } from "../mesh/ears";

export interface SvgOptions {
  /** blank space around the plate, in mm */
  margin: number;
  /** draw the mesh's triangles under the cut paths */
  showMesh: boolean;
  /** width of the cut paths, in mm */
  stroke: number;
}

export const DEFAULT_SVG: SvgOptions = { margin: 5, showMesh: true, stroke: 0.4 };

/**
 * Draws a plate for the preview pane: the mesh, then the outline and the
 * cut-outs as paths. The plate's y axis points up, so the drawing is
 * flipped to match SVG's downward y.
 */
export function plateSvg(
  outline: Ring,
  cutouts: readonly Ring[],
  mesh: { vertices: readonly Vec[]; triangles: readonly Triangle[] } | null,
  options: SvgOptions = DEFAULT_SVG,
): string {
  const box = boundsOf(outline);
  const width = boxWidth(box) + 2 * options.margin;
  const height = boxHeight(box) + 2 * options.margin;
  const flip = (point: Vec): string =>
    `${roundTo(point.x - box.minX + options.margin, 3)},${roundTo(box.maxY - point.y + options.margin, 3)}`;

  const parts: string[] = [
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${roundTo(width, 3)} ${roundTo(height, 3)}"` +
      ` width="${roundTo(width, 3)}mm" height="${roundTo(height, 3)}mm">`,
  ];
  if (mesh !== null && options.showMesh) {
    parts.push(`<g class="mesh" fill="#dfe7ef" stroke="#9fb3c8" stroke-width="${options.stroke / 2}">`);
    for (const triangle of mesh.triangles) {
      const points = triangle.map((index) => flip(mesh.vertices[index])).join(" ");
      parts.push(`<polygon points="${points}"/>`);
    }
    parts.push("</g>");
  }
  parts.push(`<g class="cuts" fill="none" stroke="#c0392b" stroke-width="${options.stroke}">`);
  for (const ring of [outline, ...cutouts]) {
    parts.push(`<path d="${pathData(ring, flip)}"/>`);
  }
  parts.push("</g>", "</svg>");
  return parts.join("\n");
}

function pathData(ring: Ring, flip: (point: Vec) => string): string {
  return ring.map((point, index) => `${index === 0 ? "M" : "L"}${flip(point)}`).join(" ") + " Z";
}
