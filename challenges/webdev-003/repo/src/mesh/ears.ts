import { turn } from "../geometry/vec";
import { bend, coincide, unlink, type Corner } from "./corner";
import { withinTriangle } from "./cutouts";

export type Triangle = [number, number, number];

/** Counts of what the clipper had to do, for the planner's diagnostics. */
export interface ClipStats {
  /** Laps round the ring that found no ear. */
  stalls: number;
  /** Triangles clipped without a full ear test, to finish a ring that would not clip. */
  forced: number;
}

/**
 * A corner is an ear when its triangle (previous, corner, next) turns left
 * and no other corner of the ring lies inside it or on its border. Clipping
 * an ear leaves a smaller ring that still covers the same area minus the
 * triangle.
 *
 * A corner that turns left cannot poke into the triangle without one of the
 * ring's edges crossing it first, so only corners that turn right or go
 * straight on are looked at. Straight corners count: one lying on the
 * triangle's long side must keep its place in the mesh. Corners that sit
 * exactly on one of the triangle's own corners are seam copies and are
 * skipped.
 */
export function isEar(corner: Corner): boolean {
  const a = corner.prev;
  const b = corner.next;
  if (turn(a, corner, b) <= 0) {
    return false;
  }
  for (let other = b.next; other !== a; other = other.next) {
    if (bend(other) > 0) {
      continue;
    }
    if (coincide(other, a) || coincide(other, corner) || coincide(other, b)) {
      continue;
    }
    if (withinTriangle(a, corner, b, other)) {
      return false;
    }
  }
  return true;
}

/**
 * Cuts a ring into triangles by clipping ears until three corners are left.
 * A lap round the ring that finds no ear means the ring is broken; the next
 * corner that turns left is then clipped anyway, so the plate still gets a
 * mesh, and the stall is counted. When no corner turns left any more, what
 * is left has no area and clipping stops.
 */
export function clipEars(start: Corner, emit: (triangle: Triangle) => void): ClipStats {
  const stats: ClipStats = { stalls: 0, forced: 0 };
  let corner = start;
  let lapEnd = start;

  while (corner.prev !== corner.next) {
    let ear = corner;
    if (!isEar(corner)) {
      corner = corner.next;
      if (corner !== lapEnd) {
        continue;
      }
      const convex = firstConvex(corner);
      if (convex === null) {
        break;
      }
      stats.stalls++;
      stats.forced++;
      ear = convex;
    }
    emit([ear.prev.vertex, ear.vertex, ear.next.vertex]);
    const before = ear.prev;
    const after = ear.next;
    unlink(ear);
    corner = closeUp(before, after);
    lapEnd = corner;
  }
  return stats;
}

/**
 * After an ear between `before` and `after` is clipped, the two can end up
 * side by side at one place (the two ends of a seam whose cut-out is now
 * fully clipped). One of each such pair is dropped. Corners that merely
 * line up are kept: their edges are already in triangles, and dropping them
 * would leave a gap in the mesh. Returns where clipping goes on from.
 */
function closeUp(before: Corner, after: Corner): Corner {
  if (after.next !== after && coincide(after, after.next)) {
    unlink(after.next);
  }
  if (before.next !== before && coincide(before, before.next)) {
    const previous = before.prev;
    unlink(before);
    return previous;
  }
  return before;
}

function firstConvex(start: Corner): Corner | null {
  let corner = start;
  do {
    if (bend(corner) > 0) {
      return corner;
    }
    corner = corner.next;
  } while (corner !== start);
  return null;
}
