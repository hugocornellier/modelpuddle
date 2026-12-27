import { distance, samePoint, turn, type Vec } from "./vec";

/** A closed outline: the last point connects back to the first. */
export type Ring = readonly Vec[];

export interface Box {
  minX: number;
  minY: number;
  maxX: number;
  maxY: number;
}

/** Signed area of a ring: positive for counter-clockwise rings. */
export function signedArea(ring: Ring): number {
  let sum = 0;
  for (let index = 0, previous = ring.length - 1; index < ring.length; previous = index++) {
    sum += (ring[previous].x - ring[index].x) * (ring[previous].y + ring[index].y);
  }
  return sum / 2;
}

export function ringArea(ring: Ring): number {
  return Math.abs(signedArea(ring));
}

export function isCounterClockwise(ring: Ring): boolean {
  return signedArea(ring) > 0;
}

/** The same ring, running the given way round. */
export function oriented(ring: Ring, counterClockwise: boolean): Vec[] {
  const copy = [...ring];
  if (isCounterClockwise(copy) !== counterClockwise) {
    copy.reverse();
  }
  return copy;
}

export function perimeter(ring: Ring): number {
  let total = 0;
  for (let index = 0; index < ring.length; index++) {
    total += distance(ring[index], ring[(index + 1) % ring.length]);
  }
  return total;
}

export function boundsOf(points: Iterable<Vec>): Box {
  const box: Box = { minX: Infinity, minY: Infinity, maxX: -Infinity, maxY: -Infinity };
  for (const point of points) {
    box.minX = Math.min(box.minX, point.x);
    box.minY = Math.min(box.minY, point.y);
    box.maxX = Math.max(box.maxX, point.x);
    box.maxY = Math.max(box.maxY, point.y);
  }
  return box;
}

export function boxWidth(box: Box): number {
  return box.maxX - box.minX;
}

export function boxHeight(box: Box): number {
  return box.maxY - box.minY;
}

export function boxContains(outer: Box, inner: Box): boolean {
  return inner.minX >= outer.minX && inner.maxX <= outer.maxX && inner.minY >= outer.minY && inner.maxY <= outer.maxY;
}

export function boxesOverlap(a: Box, b: Box): boolean {
  return a.minX < b.maxX && b.minX < a.maxX && a.minY < b.maxY && b.minY < a.maxY;
}

/** Area-weighted centre of a ring. */
export function centroid(ring: Ring): Vec {
  let cx = 0;
  let cy = 0;
  let twiceArea = 0;
  for (let index = 0, previous = ring.length - 1; index < ring.length; previous = index++) {
    const a = ring[previous];
    const b = ring[index];
    const f = a.x * b.y - b.x * a.y;
    cx += (a.x + b.x) * f;
    cy += (a.y + b.y) * f;
    twiceArea += f;
  }
  if (twiceArea === 0) {
    const box = boundsOf(ring);
    return { x: (box.minX + box.maxX) / 2, y: (box.minY + box.maxY) / 2 };
  }
  return { x: cx / (3 * twiceArea), y: cy / (3 * twiceArea) };
}

/** True when `point` lies on the segment from a to b, ends included. */
export function onSegment(point: Vec, a: Vec, b: Vec): boolean {
  return (
    turn(a, b, point) === 0 &&
    point.x >= Math.min(a.x, b.x) &&
    point.x <= Math.max(a.x, b.x) &&
    point.y >= Math.min(a.y, b.y) &&
    point.y <= Math.max(a.y, b.y)
  );
}

/** Where a point sits relative to a ring. */
export type Placement = "inside" | "outside" | "edge";

export function placePoint(point: Vec, ring: Ring): Placement {
  let inside = false;
  for (let index = 0, previous = ring.length - 1; index < ring.length; previous = index++) {
    const a = ring[previous];
    const b = ring[index];
    if (onSegment(point, a, b)) {
      return "edge";
    }
    if (a.y > point.y !== b.y > point.y) {
      const x = a.x + ((point.y - a.y) * (b.x - a.x)) / (b.y - a.y);
      if (point.x < x) {
        inside = !inside;
      }
    }
  }
  return inside ? "inside" : "outside";
}

/** True when the two segments share any point. */
export function segmentsTouch(a: Vec, b: Vec, c: Vec, d: Vec): boolean {
  const d1 = Math.sign(turn(a, b, c));
  const d2 = Math.sign(turn(a, b, d));
  const d3 = Math.sign(turn(c, d, a));
  const d4 = Math.sign(turn(c, d, b));
  if (d1 !== d2 && d3 !== d4 && d1 !== 0 && d2 !== 0 && d3 !== 0 && d4 !== 0) {
    return true;
  }
  return onSegment(c, a, b) || onSegment(d, a, b) || onSegment(a, c, d) || onSegment(b, c, d);
}

/** Points that repeat the point before them, including the closing repeat. */
export function withoutRepeats(ring: Ring): Vec[] {
  const result: Vec[] = [];
  for (const point of ring) {
    if (result.length === 0 || !samePoint(result[result.length - 1], point)) {
      result.push(point);
    }
  }
  while (result.length > 1 && samePoint(result[0], result[result.length - 1])) {
    result.pop();
  }
  return result;
}

/** True when no two edges of the ring cross or touch, apart from neighbours at their shared corner. */
export function isSimple(ring: Ring): boolean {
  const count = ring.length;
  if (count < 3) {
    return false;
  }
  for (let i = 0; i < count; i++) {
    const a = ring[i];
    const b = ring[(i + 1) % count];
    for (let j = i + 1; j < count; j++) {
      const c = ring[j];
      const d = ring[(j + 1) % count];
      const neighbours = j === i + 1 || (i === 0 && j === count - 1);
      if (neighbours) {
        const shared = j === i + 1 ? b : a;
        const far = j === i + 1 ? d : c;
        const near = j === i + 1 ? a : b;
        if (turn(near, shared, far) === 0 && onSegment(far, near, shared)) {
          return false;
        }
        continue;
      }
      if (segmentsTouch(a, b, c, d)) {
        return false;
      }
    }
  }
  return true;
}

/** True when any edge of one ring touches any edge of the other. */
export function ringsTouch(first: Ring, second: Ring): boolean {
  for (let i = 0; i < first.length; i++) {
    const a = first[i];
    const b = first[(i + 1) % first.length];
    for (let j = 0; j < second.length; j++) {
      if (segmentsTouch(a, b, second[j], second[(j + 1) % second.length])) {
        return true;
      }
    }
  }
  return false;
}
