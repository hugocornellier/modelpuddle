import type { Body } from "../dynamics/body";
import { boundsContain } from "../geometry/bounds";
import { cross, sub, type Vec } from "../math/vector";
import { collide } from "./narrowphase";
import type { Push } from "./separation";

/**
 * The shortest move that takes `a` out of `b`: moving `a` by
 * `normal * depth` leaves the two just touching. Null when they do not
 * overlap. Layers, masks and body kinds are ignored; the editor's snap tool
 * uses this to drop dragged pieces clear of the level.
 */
export function pushOut(a: Body, b: Body): Push | null {
  const contact = collide(a, b);
  return contact === null ? null : { normal: contact.normal, depth: contact.depth };
}

/** True when the two bodies overlap. */
export function overlaps(a: Body, b: Body): boolean {
  return collide(a, b) !== null;
}

/** True when the point is inside the body's outline or on its edge. */
export function containsPoint(body: Body, point: Vec): boolean {
  if (!boundsContain(body.bounds(), point)) {
    return false;
  }
  const points = body.worldPoints();
  for (let index = 0; index < points.length; index++) {
    const start = points[index];
    const end = points[(index + 1) % points.length];
    if (cross(sub(end, start), sub(point, start)) < -1e-9) {
      return false;
    }
  }
  return true;
}
