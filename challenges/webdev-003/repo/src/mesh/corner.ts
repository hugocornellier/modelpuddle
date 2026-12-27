import { samePoint, turn, type Vec } from "../geometry/vec";

/**
 * One corner of a ring that is being cut into triangles. Corners form a
 * circular doubly linked list, so clipping a corner off is O(1).
 */
export class Corner implements Vec {
  prev: Corner = this;
  next: Corner = this;

  constructor(
    /** Position of this corner in the mesh's vertex list. */
    readonly vertex: number,
    readonly x: number,
    readonly y: number,
  ) {}
}

/** Puts `corner` into a ring right after `after`, or starts a new ring. */
export function insertAfter(corner: Corner, after: Corner | null): Corner {
  if (after === null) {
    corner.prev = corner;
    corner.next = corner;
    return corner;
  }
  corner.next = after.next;
  corner.prev = after;
  after.next.prev = corner;
  after.next = corner;
  return corner;
}

/** Takes a corner out of its ring. Its own links are left as they were. */
export function unlink(corner: Corner): void {
  corner.next.prev = corner.prev;
  corner.prev.next = corner.next;
}

/** A copy of a corner (same vertex, same position) that is not in any ring yet. */
export function twin(corner: Corner): Corner {
  return new Corner(corner.vertex, corner.x, corner.y);
}

/**
 * Builds a ring from points whose mesh vertices start at `firstVertex`,
 * running counter-clockwise when `counterClockwise` is true and clockwise
 * otherwise. Returns the last corner added, or null for an empty list.
 */
export function buildRing(points: readonly Vec[], firstVertex: number, counterClockwise: boolean): Corner | null {
  let twiceArea = 0;
  for (let index = 0, previous = points.length - 1; index < points.length; previous = index++) {
    twiceArea += (points[previous].x - points[index].x) * (points[previous].y + points[index].y);
  }
  const forward = twiceArea > 0 === counterClockwise;
  let last: Corner | null = null;
  if (forward) {
    for (let index = 0; index < points.length; index++) {
      last = insertAfter(new Corner(firstVertex + index, points[index].x, points[index].y), last);
    }
  } else {
    for (let index = points.length - 1; index >= 0; index--) {
      last = insertAfter(new Corner(firstVertex + index, points[index].x, points[index].y), last);
    }
  }
  return last;
}

export function ringSize(start: Corner): number {
  let count = 0;
  let corner = start;
  do {
    count++;
    corner = corner.next;
  } while (corner !== start);
  return count;
}

export function ringCorners(start: Corner): Corner[] {
  const corners: Corner[] = [];
  let corner = start;
  do {
    corners.push(corner);
    corner = corner.next;
  } while (corner !== start);
  return corners;
}

/** How sharply the ring turns at a corner: positive for a left (convex) turn. */
export function bend(corner: Corner): number {
  return turn(corner.prev, corner, corner.next);
}

/** The corner of a ring furthest to the right; on a tie, the lowest of them. */
export function rightmost(start: Corner): Corner {
  let best = start;
  let corner = start.next;
  while (corner !== start) {
    if (corner.x > best.x || (corner.x === best.x && corner.y < best.y)) {
      best = corner;
    }
    corner = corner.next;
  }
  return best;
}

/** True when two corners sit at the same place, as the two copies at a seam point do. */
export function coincide(a: Vec, b: Vec): boolean {
  return samePoint(a, b);
}
