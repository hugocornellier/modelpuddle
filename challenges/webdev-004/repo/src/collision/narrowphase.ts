import type { Body } from "../dynamics/body";
import { boundsTouch } from "../geometry/bounds";
import { separatingPush } from "./separation";
import type { Vec } from "../math/vector";

/**
 * Two overlapping bodies. Moving `a` by `normal * depth` (or `b` by the
 * opposite) separates them.
 */
export interface Contact {
  readonly a: Body;
  readonly b: Body;
  readonly normal: Vec;
  readonly depth: number;
}

/** The contact between two bodies, or null when they do not overlap. */
export function collide(a: Body, b: Body): Contact | null {
  if (!boundsTouch(a.bounds(), b.bounds())) {
    return null;
  }
  const push = separatingPush(a.worldPoints(), b.worldPoints());
  if (push === null) {
    return null;
  }
  return { a, b, normal: push.normal, depth: push.depth };
}

/** The same contact seen from the other body. */
export function flipContact(contact: Contact): Contact {
  return {
    a: contact.b,
    b: contact.a,
    normal: { x: -contact.normal.x, y: -contact.normal.y },
    depth: contact.depth,
  };
}
