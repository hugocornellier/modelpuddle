import { oriented, type Ring } from "../geometry/polygon";
import { polar, rotateAbout, sub, vec, type Vec } from "../geometry/vec";

/** A closed shape as written in a job file, before it is turned into straight edges. */
export type Shape =
  | { kind: "polygon"; points: Vec[] }
  | { kind: "rect"; x: number; y: number; width: number; height: number; radius: number }
  | { kind: "circle"; center: Vec; radius: number }
  | { kind: "slot"; from: Vec; to: Vec; width: number }
  | { kind: "ngon"; center: Vec; radius: number; sides: number; rotation: number };

/** The largest distance allowed between an arc and the straight edges that stand in for it. */
export const DEFAULT_CHORD_TOLERANCE = 0.05;

/** How many straight edges a full circle of `radius` needs to stay within `tolerance` of the arc. */
export function circleSegments(radius: number, tolerance: number = DEFAULT_CHORD_TOLERANCE): number {
  if (radius <= tolerance) {
    return 8;
  }
  const step = 2 * Math.acos(1 - tolerance / radius);
  const count = Math.ceil((2 * Math.PI) / step);
  return Math.min(720, Math.max(8, count + (count % 4 === 0 ? 0 : 4 - (count % 4))));
}

/**
 * Turns a shape into a counter-clockwise ring of straight edges. Arcs are
 * split finely enough to stay within `tolerance` millimetres of the true
 * curve.
 */
export function shapeToRing(shape: Shape, tolerance: number = DEFAULT_CHORD_TOLERANCE): Vec[] {
  switch (shape.kind) {
    case "polygon":
      return oriented(shape.points, true);
    case "rect":
      return rectRing(shape.x, shape.y, shape.width, shape.height, shape.radius, tolerance);
    case "circle":
      return arc(shape.center, shape.radius, 0, 2 * Math.PI, circleSegments(shape.radius, tolerance), false);
    case "slot":
      return slotRing(shape.from, shape.to, shape.width, tolerance);
    case "ngon": {
      const points: Vec[] = [];
      for (let side = 0; side < shape.sides; side++) {
        points.push(polar(shape.center, shape.radius, shape.rotation + (2 * Math.PI * side) / shape.sides));
      }
      return points;
    }
  }
}

/** Points along an arc, counter-clockwise from `start` radians, `count` steps long. */
function arc(center: Vec, radius: number, start: number, sweep: number, count: number, closed: boolean): Vec[] {
  const points: Vec[] = [];
  const last = closed ? count : count - 1;
  for (let step = 0; step <= last; step++) {
    points.push(polar(center, radius, start + (sweep * step) / count));
  }
  return points;
}

function rectRing(x: number, y: number, width: number, height: number, radius: number, tolerance: number): Vec[] {
  const r = Math.max(0, Math.min(radius, width / 2, height / 2));
  if (r === 0) {
    return [vec(x, y), vec(x + width, y), vec(x + width, y + height), vec(x, y + height)];
  }
  const quarter = Math.max(2, circleSegments(r, tolerance) / 4);
  const corners: [Vec, number][] = [
    [vec(x + width - r, y + r), -Math.PI / 2],
    [vec(x + width - r, y + height - r), 0],
    [vec(x + r, y + height - r), Math.PI / 2],
    [vec(x + r, y + r), Math.PI],
  ];
  const points: Vec[] = [];
  for (const [center, start] of corners) {
    points.push(...arc(center, r, start, Math.PI / 2, quarter, true));
  }
  return dropRepeats(points);
}

/** A stadium: a straight slot of `width` with round ends centred on `from` and `to`. */
function slotRing(from: Vec, to: Vec, width: number, tolerance: number): Vec[] {
  const r = width / 2;
  const half = Math.max(2, circleSegments(r, tolerance) / 2);
  const along = sub(to, from);
  const angle = Math.atan2(along.y, along.x);
  const points = [
    ...arc(to, r, angle - Math.PI / 2, Math.PI, half, true),
    ...arc(from, r, angle + Math.PI / 2, Math.PI, half, true),
  ];
  return dropRepeats(points);
}

function dropRepeats(points: Vec[]): Vec[] {
  const result: Vec[] = [];
  for (const point of points) {
    const last = result[result.length - 1];
    if (last === undefined || Math.abs(last.x - point.x) > 1e-12 || Math.abs(last.y - point.y) > 1e-12) {
      result.push(point);
    }
  }
  return result;
}

/** Moves every point of a ring. */
export function translateRing(ring: Ring, dx: number, dy: number): Vec[] {
  return ring.map((point) => vec(point.x + dx, point.y + dy));
}

/** Turns a ring about a pivot, counter-clockwise by `degrees`. */
export function rotateRing(ring: Ring, pivot: Vec, degrees: number): Vec[] {
  const radians = (degrees * Math.PI) / 180;
  return ring.map((point) => rotateAbout(point, pivot, radians));
}

/** Mirrors a ring left to right about x = `axis`, keeping its winding. */
export function mirrorRing(ring: Ring, axis: number): Vec[] {
  return oriented(
    ring.map((point) => vec(2 * axis - point.x, point.y)),
    true,
  );
}

export function describeShape(shape: Shape): string {
  switch (shape.kind) {
    case "polygon":
      return `polygon of ${shape.points.length} corners`;
    case "rect":
      return shape.radius > 0
        ? `${shape.width} x ${shape.height} rectangle, radius ${shape.radius}`
        : `${shape.width} x ${shape.height} rectangle`;
    case "circle":
      return `circle of diameter ${shape.radius * 2}`;
    case "slot":
      return `slot ${shape.width} wide`;
    case "ngon":
      return `${shape.sides}-sided polygon`;
  }
}
