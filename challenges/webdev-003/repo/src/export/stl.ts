import { cross, sub, type Vec } from "../geometry/vec";
import type { Triangle } from "../mesh/ears";

type Point3 = [number, number, number];

/**
 * Builds an ASCII STL of the plate as a solid of the given thickness: the
 * mesh on the bottom (facing down) and the top (facing up), and a wall
 * along every edge of the mesh's border.
 */
export function plateStl(
  name: string,
  mesh: { vertices: readonly Vec[]; triangles: readonly Triangle[] },
  thickness: number,
): string {
  const facets: Point3[][] = [];
  const lift = (point: Vec, z: number): Point3 => [point.x, point.y, z];

  for (const [a, b, c] of mesh.triangles) {
    const top = counterClockwise(mesh.vertices, [a, b, c]).map((index) => mesh.vertices[index]);
    facets.push(top.map((point) => lift(point, thickness)));
    facets.push([...top].reverse().map((point) => lift(point, 0)));
  }

  for (const [from, to] of borderEdges(mesh.vertices, mesh.triangles)) {
    facets.push([lift(from, 0), lift(to, 0), lift(to, thickness)]);
    facets.push([lift(from, 0), lift(to, thickness), lift(from, thickness)]);
  }

  const safeName = name.replace(/[^A-Za-z0-9_-]+/g, "_") || "plate";
  const lines = [`solid ${safeName}`];
  for (const facet of facets) {
    const normal = facetNormal(facet);
    lines.push(`  facet normal ${normal.map(format).join(" ")}`, "    outer loop");
    for (const point of facet) {
      lines.push(`      vertex ${point.map(format).join(" ")}`);
    }
    lines.push("    endloop", "  endfacet");
  }
  lines.push(`endsolid ${safeName}`);
  return lines.join("\n") + "\n";
}

function facetNormal([a, b, c]: Point3[]): Point3 {
  const u: Point3 = [b[0] - a[0], b[1] - a[1], b[2] - a[2]];
  const v: Point3 = [c[0] - a[0], c[1] - a[1], c[2] - a[2]];
  const n: Point3 = [u[1] * v[2] - u[2] * v[1], u[2] * v[0] - u[0] * v[2], u[0] * v[1] - u[1] * v[0]];
  const length = Math.hypot(n[0], n[1], n[2]) || 1;
  return [n[0] / length, n[1] / length, n[2] / length];
}

function format(value: number): string {
  const text = value.toFixed(6).replace(/\.?0+$/, "");
  return text === "-0" ? "0" : text;
}

function counterClockwise(vertices: readonly Vec[], [a, b, c]: Triangle): Triangle {
  return cross(sub(vertices[b], vertices[a]), sub(vertices[c], vertices[a])) > 0 ? [a, b, c] : [a, c, b];
}

/**
 * The edges that only one triangle uses, each running the way round its
 * triangle does (counter-clockwise), so the plate is on the edge's left.
 * Those are the outline and the cut-outs, split wherever a seam point was
 * added, so the walls meet the top and bottom faces edge for edge.
 */
function borderEdges(vertices: readonly Vec[], triangles: readonly Triangle[]): [Vec, Vec][] {
  const edges = new Map<string, [number, number]>();
  const shared = new Set<string>();
  for (const triangle of triangles) {
    const [a, b, c] = counterClockwise(vertices, triangle);
    for (const [from, to] of [
      [a, b],
      [b, c],
      [c, a],
    ]) {
      const key = from < to ? `${from}-${to}` : `${to}-${from}`;
      if (edges.has(key)) {
        shared.add(key);
      } else {
        edges.set(key, [from, to]);
      }
    }
  }
  const border: [Vec, Vec][] = [];
  for (const [key, [from, to]] of edges) {
    if (!shared.has(key)) {
      border.push([vertices[from], vertices[to]]);
    }
  }
  return border;
}
