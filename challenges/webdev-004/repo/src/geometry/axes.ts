import { cross, lengthSq, normalize, sub, vec, type Vec } from "../math/vector";

const DIRECTION_TOLERANCE = 1e-9;

/**
 * The unit normals of an outline's edges, added to `into` unless a parallel
 * one is already there. A normal and its opposite cast the same shadows, so
 * each is folded to point right (or straight up): a box adds only two axes.
 */
export function edgeNormals(points: readonly Vec[], into: Vec[] = []): Vec[] {
  let previous = points[points.length - 1];
  for (const point of points) {
    const edge = sub(point, previous);
    previous = point;
    if (lengthSq(edge) < 1e-18) {
      continue;
    }
    let normal = normalize(vec(edge.y, -edge.x));
    if (normal.x < -DIRECTION_TOLERANCE || (Math.abs(normal.x) <= DIRECTION_TOLERANCE && normal.y < 0)) {
      normal = vec(-normal.x, -normal.y);
    }
    if (!into.some((known) => Math.abs(cross(known, normal)) < DIRECTION_TOLERANCE)) {
      into.push(normal);
    }
  }
  return into;
}
