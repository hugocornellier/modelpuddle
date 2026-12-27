import { cross, sub, vec, type Vec } from "../math/vector";

/**
 * Collision shapes in local coordinates, around the owning body's origin.
 * Every shape is a convex outline whose corners run counter-clockwise.
 */
export interface BoxShape {
  readonly kind: "box";
  readonly width: number;
  readonly height: number;
  readonly points: readonly Vec[];
}

export interface PolygonShape {
  readonly kind: "polygon";
  readonly points: readonly Vec[];
}

export type Shape = BoxShape | PolygonShape;

export class ShapeError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "ShapeError";
  }
}

/** A box centred on the body's origin. */
export function box(width: number, height: number): BoxShape {
  if (!(width > 0) || !(height > 0)) {
    throw new ShapeError(`A box needs a positive size, got ${width} x ${height}.`);
  }
  const halfWidth = width / 2;
  const halfHeight = height / 2;
  return {
    kind: "box",
    width,
    height,
    points: [
      vec(-halfWidth, -halfHeight),
      vec(halfWidth, -halfHeight),
      vec(halfWidth, halfHeight),
      vec(-halfWidth, halfHeight),
    ],
  };
}

/**
 * A convex polygon from its corners, in either winding. Repeated corners are
 * dropped; corners that make the outline cave in are refused.
 */
export function polygon(corners: readonly Vec[]): PolygonShape {
  const points: Vec[] = [];
  for (const corner of corners) {
    const last = points[points.length - 1];
    if (!Number.isFinite(corner.x) || !Number.isFinite(corner.y)) {
      throw new ShapeError("A polygon corner is not a finite number.");
    }
    if (last === undefined || last.x !== corner.x || last.y !== corner.y) {
      points.push(vec(corner.x, corner.y));
    }
  }
  if (points.length > 1 && points[0].x === points[points.length - 1].x && points[0].y === points[points.length - 1].y) {
    points.pop();
  }
  if (points.length < 3) {
    throw new ShapeError(`A polygon needs at least 3 distinct corners, got ${points.length}.`);
  }
  const area = signedArea(points);
  if (Math.abs(area) < 1e-9) {
    throw new ShapeError("A polygon's corners all lie on one line.");
  }
  if (area < 0) {
    points.reverse();
  }
  if (!isConvex(points)) {
    throw new ShapeError("Only convex polygons can collide; split this outline into convex parts.");
  }
  return { kind: "polygon", points };
}

/** Positive for counter-clockwise corners. */
export function signedArea(points: readonly Vec[]): number {
  let twice = 0;
  for (let index = 0; index < points.length; index++) {
    const current = points[index];
    const next = points[(index + 1) % points.length];
    twice += cross(current, next);
  }
  return twice / 2;
}

/** True for a counter-clockwise outline that never turns right. */
export function isConvex(points: readonly Vec[]): boolean {
  for (let index = 0; index < points.length; index++) {
    const a = points[index];
    const b = points[(index + 1) % points.length];
    const c = points[(index + 2) % points.length];
    if (cross(sub(b, a), sub(c, b)) < -1e-9) {
      return false;
    }
  }
  return true;
}

export function shapeArea(shape: Shape): number {
  return shape.kind === "box" ? shape.width * shape.height : signedArea(shape.points);
}
