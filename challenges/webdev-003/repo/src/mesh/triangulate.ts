import type { Ring } from "../geometry/polygon";
import type { Vec } from "../geometry/vec";
import { buildRing, ringSize, type Corner } from "./corner";
import { joinCutouts } from "./cutouts";
import { clipEars, type ClipStats, type Triangle } from "./ears";
import { tidy } from "./tidy";

/** Triangles over a list of vertices; each triangle lists three vertex positions. */
export interface Mesh {
  vertices: Vec[];
  triangles: Triangle[];
  stats: ClipStats;
}

/**
 * Cuts a plate outline with cut-outs into triangles. The outline and the
 * cut-outs may run either way round; vertices are numbered outline first,
 * then each cut-out in order, then any points the seams add. Corners that do
 * not change the shape (repeats and corners on a straight edge) are dropped
 * before meshing and get no triangle of their own.
 */
export function triangulate(outline: Ring, cutouts: readonly Ring[] = []): Mesh {
  const vertices: Vec[] = [...outline];
  for (const cutout of cutouts) {
    vertices.push(...cutout);
  }
  const mesh: Mesh = { vertices, triangles: [], stats: { stalls: 0, forced: 0 } };

  const outer = buildRing(outline, 0, true);
  if (outer === null) {
    return mesh;
  }
  let ring: Corner = tidy(outer);

  const rings: Corner[] = [];
  let offset = outline.length;
  for (const cutout of cutouts) {
    const start = buildRing(cutout, offset, false);
    offset += cutout.length;
    if (start === null) {
      continue;
    }
    const tidied = tidy(start);
    if (ringSize(tidied) >= 3) {
      rings.push(tidied);
    }
  }
  if (ringSize(ring) < 3) {
    return mesh;
  }
  if (rings.length > 0) {
    ring = joinCutouts(ring, rings, vertices);
  }

  mesh.stats = clipEars(ring, (triangle) => mesh.triangles.push(triangle));
  return mesh;
}
