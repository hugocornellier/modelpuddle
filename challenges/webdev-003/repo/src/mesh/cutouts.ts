import { turn, type Vec } from "../geometry/vec";
import { coincide, insertAfter, rightmost, twin, unlink, Corner } from "./corner";

/**
 * Cut-outs are joined into the outline one at a time, each by a seam: two
 * overlapping edges between a corner of the cut-out and a point on the ring
 * that the corner can see. Once every cut-out is joined, the plate is a
 * single ring that ear clipping can work on.
 *
 * Each seam runs to the right from the cut-out's rightmost corner, so the
 * cut-outs are joined from the right-hand side of the plate to the left. A
 * cut-out's seam then only ever meets the outline or a cut-out that is
 * already part of the ring.
 *
 * Seam points that fall in the middle of an edge become new vertices,
 * appended to `vertices` after the outline's and the cut-outs'.
 */
export function joinCutouts(outline: Corner, cutouts: readonly Corner[], vertices: Vec[]): Corner {
  const entries = cutouts.map((ring) => rightmost(ring));
  entries.sort(rightToLeft);
  let ring = outline;
  for (const entry of entries) {
    ring = joinCutout(entry, ring, vertices);
  }
  return ring;
}

function rightToLeft(a: Corner, b: Corner): number {
  return b.x - a.x || a.y - b.y;
}

/** The four corners a seam puts into the ring. */
export interface Seam {
  /** Where the seam leaves the ring; its next corner is `entry`. */
  anchor: Corner;
  /** The cut-out corner the seam goes to. */
  entry: Corner;
  /** The copy of `entry` the ring passes on its way back out of the cut-out. */
  entryReturn: Corner;
  /** The copy of `anchor` the ring passes after `entryReturn`. */
  anchorReturn: Corner;
}

/**
 * Joins one cut-out, given by its rightmost corner, into the ring. Returns
 * a corner of the joined ring.
 */
export function joinCutout(entry: Corner, ring: Corner, vertices: Vec[]): Corner {
  const hit = findHit(entry, ring);
  if (hit === null) {
    return ring;
  }
  const anchor = seamPoint(hit.edge, { x: hit.x, y: entry.y }, vertices);
  const seam = stitch(anchor, entry);
  // A seam point that lands on a corner repeats it, so the ring now has two
  // corners at one place side by side. Clipping one of them would only give
  // a triangle with no area, so drop the repeat on the way in and on the
  // way back out.
  dropRepeat(seam.anchor.prev);
  dropRepeat(seam.anchorReturn.prev);
  return seam.anchor;
}

/** Takes `corner` out of the ring when its successor sits at the same place. */
function dropRepeat(corner: Corner): void {
  if (corner.next !== corner && coincide(corner, corner.next)) {
    unlink(corner);
  }
}

/**
 * Puts a corner for the seam's far end into the ring, right after the edge
 * that was hit. When the hit lands on one of the edge's ends, the new corner
 * is a copy of that end (same vertex); otherwise it is a new vertex.
 */
function seamPoint(edge: Corner, at: Vec, vertices: Vec[]): Corner {
  let point: Corner;
  if (coincide(at, edge)) {
    point = twin(edge);
  } else if (coincide(at, edge.next)) {
    point = twin(edge.next);
  } else {
    point = new Corner(vertices.length, at.x, at.y);
    vertices.push({ x: at.x, y: at.y });
  }
  insertAfter(point, edge);
  return point;
}

/**
 * Opens the ring at `anchor` and walks it round the cut-out that starts at
 * `entry`: anchor, entry, round the cut-out, entry', anchor', then the
 * corner that used to follow anchor. The two primed corners are new.
 */
export function stitch(anchor: Corner, entry: Corner): Seam {
  const anchorReturn = twin(anchor);
  const entryReturn = twin(entry);
  const afterAnchor = anchor.next;
  const beforeEntry = entry.prev;

  anchor.next = entry;
  entry.prev = anchor;

  beforeEntry.next = entryReturn;
  entryReturn.prev = beforeEntry;

  entryReturn.next = anchorReturn;
  anchorReturn.prev = entryReturn;

  anchorReturn.next = afterAnchor;
  afterAnchor.prev = anchorReturn;

  return { anchor, entry, entryReturn, anchorReturn };
}

/**
 * The first edge of the ring met by looking right from `entry` along the
 * line y = entry.y, and the x where it is met. The outline runs
 * counter-clockwise, so only edges that go up can face a point on their
 * left; the others are skipped. Nothing lies between `entry` and the hit,
 * so the seam crosses no edge. Two edges can only be met at the same x
 * where they share a corner, and then the seam goes to that corner
 * whichever of them is kept.
 */
export function findHit(entry: Vec, ring: Corner): { edge: Corner; x: number } | null {
  let hitX = Infinity;
  let hitEdge: Corner | null = null;
  let corner = ring;
  do {
    const next = corner.next;
    if (corner.y <= entry.y && next.y >= entry.y && corner.y !== next.y) {
      const x = corner.x + ((entry.y - corner.y) / (next.y - corner.y)) * (next.x - corner.x);
      if (x >= entry.x && x < hitX) {
        hitX = x;
        hitEdge = corner;
      }
    }
    corner = next;
  } while (corner !== ring);
  return hitEdge === null ? null : { edge: hitEdge, x: hitX };
}

/** True when `point` is inside the triangle a, b, c or on its border, in either winding. */
export function withinTriangle(a: Vec, b: Vec, c: Vec, point: Vec): boolean {
  const ab = turn(a, b, point);
  const bc = turn(b, c, point);
  const ca = turn(c, a, point);
  return (ab >= 0 && bc >= 0 && ca >= 0) || (ab <= 0 && bc <= 0 && ca <= 0);
}
