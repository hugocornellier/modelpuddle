import { expect } from "vitest";

import { pushOut } from "../src/collision/query";
import { Body, type BodyKind } from "../src/dynamics/body";
import { box, polygon } from "../src/geometry/shapes";
import { vec, type Vec } from "../src/math/vector";

/** A box body given by its left and bottom edges and its size (y points up). */
export function boxAt(left: number, bottom: number, width: number, height: number, kind: BodyKind = "static"): Body {
  return new Body({
    shape: box(width, height),
    position: vec(left + width / 2, bottom + height / 2),
    kind,
  });
}

/** The left, bottom, right and top edges of a body. */
export function edges(body: Body): { left: number; bottom: number; right: number; top: number } {
  return body.bounds();
}

/** A static body whose outline is the given corners, in world coordinates. */
export function outline(corners: Vec[]): Body {
  return new Body({ shape: polygon(corners), position: vec(0, 0) });
}

/** The corners of a box with the given centre and size, turned by `angle` radians about its centre. */
export function turnedBoxCorners(centre: Vec, width: number, height: number, angle: number): Vec[] {
  const cos = Math.cos(angle);
  const sin = Math.sin(angle);
  return [
    [-width / 2, -height / 2],
    [width / 2, -height / 2],
    [width / 2, height / 2],
    [-width / 2, height / 2],
  ].map(([x, y]) => vec(centre.x + x * cos - y * sin, centre.y + x * sin + y * cos));
}

/** Deterministic pseudo-random numbers in [0, 1). */
export function randomSource(seed: number): () => number {
  let state = seed >>> 0;
  return () => {
    state = (state + 0x6d2b79f5) >>> 0;
    let t = state;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/** Counter-clockwise convex hull without collinear corners (monotone chain). */
export function convexHull(points: Vec[]): Vec[] {
  const sorted = [...points].sort((p, q) => p.x - q.x || p.y - q.y);
  const turn = (o: Vec, a: Vec, b: Vec) => (a.x - o.x) * (b.y - o.y) - (a.y - o.y) * (b.x - o.x);
  const lower: Vec[] = [];
  for (const point of sorted) {
    while (lower.length >= 2 && turn(lower[lower.length - 2], lower[lower.length - 1], point) <= 0) {
      lower.pop();
    }
    lower.push(point);
  }
  const upper: Vec[] = [];
  for (const point of [...sorted].reverse()) {
    while (upper.length >= 2 && turn(upper[upper.length - 2], upper[upper.length - 1], point) <= 0) {
      upper.pop();
    }
    upper.push(point);
  }
  return lower.slice(0, -1).concat(upper.slice(0, -1));
}

export interface ShortestMove {
  /** The length of the shortest move of the first shape that separates the two. */
  depth: number;
  /** Every unit direction that achieves it (more than one only on exact ties). */
  directions: Vec[];
}

/**
 * Brute force: the set of moves t that leave first + t overlapping second is
 * the convex hull of all differences b - a. The shortest move that separates
 * them goes from the origin straight to the nearest edge of that hull, along
 * the edge's outward normal. Returns null when the shapes do not overlap (the
 * origin is outside the hull or on its edge).
 */
export function shortestSeparatingMove(first: Vec[], second: Vec[]): ShortestMove | null {
  const differences: Vec[] = [];
  for (const b of second) {
    for (const a of first) {
      differences.push(vec(b.x - a.x, b.y - a.y));
    }
  }
  const hull = convexHull(differences);
  const candidates: { distance: number; direction: Vec }[] = [];
  for (let index = 0; index < hull.length; index++) {
    const p = hull[index];
    const q = hull[(index + 1) % hull.length];
    const ex = q.x - p.x;
    const ey = q.y - p.y;
    const size = Math.hypot(ex, ey);
    const outward = vec(ey / size, -ex / size);
    const distance = outward.x * p.x + outward.y * p.y;
    if (distance <= 0) {
      return null;
    }
    candidates.push({ distance, direction: outward });
  }
  candidates.sort((left, right) => left.distance - right.distance);
  const depth = candidates[0].distance;
  const tolerance = 1e-7 * Math.max(1, depth);
  const directions = candidates.filter((c) => c.distance - depth <= tolerance).map((c) => c.direction);
  return { depth, directions };
}

/** Checks pushOut(a, b) against the brute-force shortest move of a's corners out of b's. */
export function expectShortestPush(a: Body, b: Body, label: string): void {
  const expected = shortestSeparatingMove([...a.worldPoints()], [...b.worldPoints()]);
  const push = pushOut(a, b);
  if (expected === null) {
    expect(push, `${label}: shapes are apart, so no push`).toBeNull();
    return;
  }
  expect(push, `${label}: shapes overlap, so a push`).not.toBeNull();
  const tolerance = 1e-6 * Math.max(1, expected.depth);
  expect(Math.abs(push!.depth - expected.depth), `${label}: depth ${push!.depth}, shortest ${expected.depth}`).toBeLessThan(
    tolerance,
  );
  const matches = expected.directions.some(
    (direction) => Math.abs(direction.x - push!.normal.x) < 1e-6 && Math.abs(direction.y - push!.normal.y) < 1e-6,
  );
  expect(
    matches,
    `${label}: direction (${push!.normal.x}, ${push!.normal.y}), shortest ${expected.directions
      .map((d) => `(${d.x}, ${d.y})`)
      .join(" or ")}`,
  ).toBe(true);
}

/** Checks a push against an expected direction and distance. */
export function expectPush(push: { normal: Vec; depth: number } | null, normal: Vec, depth: number, label: string): void {
  expect(push, `${label}: a push`).not.toBeNull();
  expect(push!.depth, `${label}: distance`).toBeCloseTo(depth, 6);
  expect(push!.normal.x, `${label}: direction x`).toBeCloseTo(normal.x, 6);
  expect(push!.normal.y, `${label}: direction y`).toBeCloseTo(normal.y, 6);
}
