import { boundsOf, type Box } from "../geometry/polygon";
import { turn, type Vec } from "../geometry/vec";
import type { Triangle } from "./ears";

/** Area of one triangle of a mesh, positive when its corners run counter-clockwise. */
export function triangleArea(vertices: readonly Vec[], triangle: Triangle): number {
  return turn(vertices[triangle[0]], vertices[triangle[1]], vertices[triangle[2]]) / 2;
}

/** Total area covered by a mesh's triangles. */
export function meshArea(vertices: readonly Vec[], triangles: readonly Triangle[]): number {
  let total = 0;
  for (const triangle of triangles) {
    total += Math.abs(triangleArea(vertices, triangle));
  }
  return total;
}

/** The box around the vertices the triangles use. */
export function meshBounds(vertices: readonly Vec[], triangles: readonly Triangle[]): Box {
  const used = new Set<number>();
  for (const triangle of triangles) {
    for (const index of triangle) {
      used.add(index);
    }
  }
  return boundsOf([...used].map((index) => vertices[index]));
}

/** Triangles whose area is below `tolerance` mm²; the clipper should never make them. */
export function slivers(vertices: readonly Vec[], triangles: readonly Triangle[], tolerance = 1e-9): number[] {
  const found: number[] = [];
  triangles.forEach((triangle, index) => {
    if (Math.abs(triangleArea(vertices, triangle)) <= tolerance) {
      found.push(index);
    }
  });
  return found;
}

/** Each undirected edge with the number of triangles that use it. */
export function edgeUse(triangles: readonly Triangle[]): Map<string, number> {
  const uses = new Map<string, number>();
  for (const [a, b, c] of triangles) {
    for (const [from, to] of [
      [a, b],
      [b, c],
      [c, a],
    ]) {
      const key = from < to ? `${from}-${to}` : `${to}-${from}`;
      uses.set(key, (uses.get(key) ?? 0) + 1);
    }
  }
  return uses;
}
