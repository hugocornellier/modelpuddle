import { edgeNormals } from "../geometry/axes";
import { project, sharedLength } from "../math/span";
import { neg, type Vec } from "../math/vector";

/**
 * How to get one outline clear of another: moving the first outline by
 * `normal * depth` leaves the two just touching. `normal` is a unit vector.
 */
export interface Push {
  readonly normal: Vec;
  readonly depth: number;
}

/**
 * Separating-axis test for two convex outlines given in world coordinates.
 * Returns null when some axis shows a gap between their shadows, otherwise
 * the push along the axis where the shapes are least tangled.
 */
export function separatingPush(first: readonly Vec[], second: readonly Vec[]): Push | null {
  const axes = edgeNormals(second, edgeNormals(first));
  let bestAxis: Vec | null = null;
  let bestOverlap = Infinity;
  let bestMove = 0;

  for (const axis of axes) {
    const a = project(first, axis);
    const b = project(second, axis);
    const overlap = sharedLength(a, b);
    if (overlap <= 0) {
      return null;
    }
    if (overlap < bestOverlap) {
      bestOverlap = overlap;
      const forward = b.max - a.min;
      const backward = a.max - b.min;
      if (forward < backward) {
        bestAxis = axis;
        bestMove = forward;
      } else {
        bestAxis = neg(axis);
        bestMove = backward;
      }
    }
  }

  if (bestAxis === null) {
    return null;
  }
  return { normal: bestAxis, depth: bestMove };
}
