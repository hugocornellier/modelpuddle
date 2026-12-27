/**
 * Plain 2D vectors. World units are pixels and y points up, so a body with a
 * larger y sits higher on the screen. Vectors are never mutated: every helper
 * returns a new one.
 */
export interface Vec {
  readonly x: number;
  readonly y: number;
}

export const ZERO: Vec = Object.freeze({ x: 0, y: 0 });

export function vec(x: number, y: number): Vec {
  return { x, y };
}

export function add(a: Vec, b: Vec): Vec {
  return { x: a.x + b.x, y: a.y + b.y };
}

export function sub(a: Vec, b: Vec): Vec {
  return { x: a.x - b.x, y: a.y - b.y };
}

export function scale(v: Vec, factor: number): Vec {
  return { x: v.x * factor, y: v.y * factor };
}

/** a + b * factor, without building the intermediate vector. */
export function addScaled(a: Vec, b: Vec, factor: number): Vec {
  return { x: a.x + b.x * factor, y: a.y + b.y * factor };
}

export function neg(v: Vec): Vec {
  return { x: -v.x, y: -v.y };
}

export function dot(a: Vec, b: Vec): number {
  return a.x * b.x + a.y * b.y;
}

/** The z part of the 3D cross product; positive when b turns left from a. */
export function cross(a: Vec, b: Vec): number {
  return a.x * b.y - a.y * b.x;
}

/** The vector turned a quarter turn to the left. */
export function perpLeft(v: Vec): Vec {
  return { x: -v.y, y: v.x };
}

export function lengthSq(v: Vec): number {
  return v.x * v.x + v.y * v.y;
}

export function length(v: Vec): number {
  return Math.hypot(v.x, v.y);
}

/** The unit vector in the same direction, or zero for a zero vector. */
export function normalize(v: Vec): Vec {
  const size = length(v);
  return size === 0 ? ZERO : { x: v.x / size, y: v.y / size };
}

/** Rotates counter-clockwise by the angle, in radians. */
export function rotate(v: Vec, angle: number): Vec {
  if (angle === 0) {
    return v;
  }
  const cos = Math.cos(angle);
  const sin = Math.sin(angle);
  return { x: v.x * cos - v.y * sin, y: v.x * sin + v.y * cos };
}

/** The same direction, shortened to at most the given length. */
export function clampLength(v: Vec, maxLength: number): Vec {
  const size = length(v);
  return size <= maxLength || size === 0 ? v : scale(v, maxLength / size);
}
