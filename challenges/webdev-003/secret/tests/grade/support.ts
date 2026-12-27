import { triangulate, type Mesh } from "../src/mesh/triangulate";

export interface P {
  x: number;
  y: number;
}

const turn = (a: P, b: P, c: P) => (b.x - a.x) * (c.y - a.y) - (b.y - a.y) * (c.x - a.x);

export function ringArea(ring: readonly P[]): number {
  let twice = 0;
  for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) {
    twice += (ring[j].x - ring[i].x) * (ring[j].y + ring[i].y);
  }
  return Math.abs(twice / 2);
}

function ringLength(ring: readonly P[]): number {
  return ring.reduce((sum, p, i) => sum + Math.hypot(p.x - ring[(i + 1) % ring.length].x, p.y - ring[(i + 1) % ring.length].y), 0);
}

export function netArea(outline: readonly P[], holes: readonly (readonly P[])[]): number {
  return ringArea(outline) - holes.reduce((sum, hole) => sum + ringArea(hole), 0);
}

function onSegment(p: P, a: P, b: P): boolean {
  return (
    turn(a, b, p) === 0 &&
    p.x >= Math.min(a.x, b.x) &&
    p.x <= Math.max(a.x, b.x) &&
    p.y >= Math.min(a.y, b.y) &&
    p.y <= Math.max(a.y, b.y)
  );
}

function strictlyInside(p: P, ring: readonly P[]): boolean {
  let inside = false;
  for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) {
    const a = ring[j];
    const b = ring[i];
    if (onSegment(p, a, b)) {
      return false;
    }
    if (a.y > p.y !== b.y > p.y && p.x < a.x + ((p.y - a.y) * (b.x - a.x)) / (b.y - a.y)) {
      inside = !inside;
    }
  }
  return inside;
}

/**
 * Everything that is wrong with a mesh of the plate, as short messages; an
 * empty list means the mesh covers exactly the plate. Either winding is
 * accepted (each triangle is turned counter-clockwise first). Checked: every
 * triangle has some area, the areas add up to the
 * plate's, no two triangles overlap, every triangle lies in the plate, the
 * mesh's open edges are exactly the outline and the cut-outs (every inner
 * edge is shared by two triangles), and the triangle count is the one any
 * triangulation of the plate's corners has.
 */
export function meshProblems(outline: readonly P[], holes: readonly (readonly P[])[], mesh: Mesh): string[] {
  const problems: string[] = [];
  const triangles = mesh.triangles.map((t) => {
    const corners = t.map((index) => mesh.vertices[index]);
    return turn(corners[0], corners[1], corners[2]) < 0 ? [corners[0], corners[2], corners[1]] : corners;
  });

  let total = 0;
  triangles.forEach((t, index) => {
    const twice = turn(t[0], t[1], t[2]);
    total += twice / 2;
    if (!(twice > 0)) {
      problems.push(`triangle ${index} has no area`);
    }
  });
  const want = netArea(outline, holes);
  if (Math.abs(total - want) > 1e-9 * Math.max(1, want)) {
    problems.push(`triangles cover ${total}, the plate is ${want}`);
  }

  overlap: for (let i = 0; i < triangles.length; i++) {
    for (let j = i + 1; j < triangles.length; j++) {
      if (!separated(triangles[i], triangles[j])) {
        problems.push(`triangles ${i} and ${j} overlap`);
        break overlap;
      }
    }
  }

  for (const [index, t] of triangles.entries()) {
    const centre = { x: (t[0].x + t[1].x + t[2].x) / 3, y: (t[0].y + t[1].y + t[2].y) / 3 };
    if (!strictlyInside(centre, outline) || holes.some((hole) => strictlyInside(centre, hole))) {
      problems.push(`triangle ${index} is outside the plate`);
      break;
    }
  }

  const key = (p: P) => `${p.x},${p.y}`;
  const used = new Set<string>();
  const uses = new Map<string, { count: number; length: number }>();
  for (const t of triangles) {
    for (let k = 0; k < 3; k++) {
      const a = t[k];
      const b = t[(k + 1) % 3];
      used.add(key(a));
      const edge = [key(a), key(b)].sort().join("|");
      const entry = uses.get(edge) ?? { count: 0, length: Math.hypot(a.x - b.x, a.y - b.y) };
      entry.count++;
      uses.set(edge, entry);
    }
  }
  let open = 0;
  for (const [edge, entry] of uses) {
    if (entry.count > 2) {
      problems.push(`edge ${edge} is used by ${entry.count} triangles`);
    }
    if (entry.count === 1) {
      open += entry.length;
    }
  }
  const border = ringLength(outline) + holes.reduce((sum, hole) => sum + ringLength(hole), 0);
  if (Math.abs(open - border) > 1e-6 * border) {
    problems.push(`open edges are ${open.toFixed(4)} long, the outline and cut-outs ${border.toFixed(4)}`);
  }
  const expected = used.size + 2 * holes.length - 2;
  if (triangles.length !== expected) {
    problems.push(`${triangles.length} triangles over ${used.size} corners, expected ${expected}`);
  }
  return problems;
}

function separated(a: P[], b: P[]): boolean {
  for (const [first, second] of [
    [a, b],
    [b, a],
  ]) {
    for (let k = 0; k < 3; k++) {
      const p = first[k];
      const q = first[(k + 1) % 3];
      if (second.every((point) => turn(p, q, point) <= 0)) {
        return true;
      }
    }
  }
  return false;
}

/** Meshes a plate and returns the problems found. */
export function problemsOf(outline: readonly P[], holes: readonly (readonly P[])[]): string[] {
  return meshProblems(outline, holes, triangulate(outline, holes));
}

export const pts = (...coords: number[][]): P[] => coords.map(([x, y]) => ({ x, y }));

/** Small seeded random number generator, so every run sees the same shapes. */
export function seeded(seed: number): () => number {
  let state = seed >>> 0;
  return () => {
    state = (state + 0x6d2b79f5) >>> 0;
    let t = state;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function segmentsTouch(a: P, b: P, c: P, d: P): boolean {
  const d1 = Math.sign(turn(a, b, c));
  const d2 = Math.sign(turn(a, b, d));
  const d3 = Math.sign(turn(c, d, a));
  const d4 = Math.sign(turn(c, d, b));
  if (d1 * d2 < 0 && d3 * d4 < 0) {
    return true;
  }
  return onSegment(c, a, b) || onSegment(d, a, b) || onSegment(a, c, d) || onSegment(b, c, d);
}

function simple(ring: P[]): boolean {
  const n = ring.length;
  for (let i = 0; i < n; i++) {
    if (turn(ring[(i + n - 1) % n], ring[i], ring[(i + 1) % n]) === 0) {
      return false;
    }
    for (let j = i + 2; j < n; j++) {
      if (i === 0 && j === n - 1) {
        continue;
      }
      if (segmentsTouch(ring[i], ring[(i + 1) % n], ring[j], ring[(j + 1) % n])) {
        return false;
      }
    }
  }
  return true;
}

function ringsTouch(a: P[], b: P[]): boolean {
  for (let i = 0; i < a.length; i++) {
    for (let j = 0; j < b.length; j++) {
      if (segmentsTouch(a[i], a[(i + 1) % a.length], b[j], b[(j + 1) % b.length])) {
        return true;
      }
    }
  }
  return false;
}

/** A star-shaped polygon with `n` corners on the integer grid inside the given box. */
function starPolygon(random: () => number, n: number, x0: number, y0: number, size: number): P[] {
  const points: P[] = [];
  for (let i = 0; i < n; i++) {
    points.push({ x: x0 + Math.floor(random() * (size + 1)), y: y0 + Math.floor(random() * (size + 1)) });
  }
  const cx = points.reduce((s, p) => s + p.x, 0) / n + 0.001;
  const cy = points.reduce((s, p) => s + p.y, 0) / n + 0.0007;
  points.sort((a, b) => Math.atan2(a.y - cy, a.x - cx) - Math.atan2(b.y - cy, b.x - cx));
  return points;
}

export interface Plate {
  outline: P[];
  holes: P[][];
}

export interface PlateShape {
  /** the outline fits in a size x size box */
  size: number;
  /** outline corners, smallest and largest */
  outlineCorners: [number, number];
  /** cut-outs per plate, smallest and largest */
  holes: [number, number];
  /** cut-out corners, smallest and largest */
  holeCorners: [number, number];
  /** cut-outs fit in a holeSize x holeSize box */
  holeSize: number;
}

/**
 * A random plate on the integer grid: a simple outline and cut-outs that
 * lie strictly inside it and do not touch it or each other. Rings run
 * either way round. Returns null when no plate was found for this seed.
 */
export function randomPlate(seed: number, shape: PlateShape): Plate | null {
  const random = seeded(seed);
  const between = ([low, high]: [number, number]) => low + Math.floor(random() * (high - low + 1));
  for (let attempt = 0; attempt < 1000; attempt++) {
    let outline = starPolygon(random, between(shape.outlineCorners), 0, 0, shape.size);
    if (!simple(outline) || ringArea(outline) === 0) {
      continue;
    }
    if (random() < 0.5) {
      outline = outline.reverse();
    }
    const holes: P[][] = [];
    const want = between(shape.holes);
    for (let tries = 0; tries < want * 20 && holes.length < want; tries++) {
      const corners = between(shape.holeCorners);
      let hole = starPolygon(
        random,
        corners,
        Math.floor(random() * shape.size),
        Math.floor(random() * shape.size),
        shape.holeSize,
      );
      if (
        !simple(hole) ||
        !hole.every((p) => strictlyInside(p, outline)) ||
        ringsTouch(hole, outline) ||
        holes.some((o) => ringsTouch(o, hole) || hole.some((p) => strictlyInside(p, o)) || o.some((p) => strictlyInside(p, hole)))
      ) {
        continue;
      }
      if (random() < 0.5) {
        hole = hole.reverse();
      }
      holes.push(hole);
    }
    if (holes.length === want) {
      return { outline, holes };
    }
  }
  return null;
}

/**
 * Meshes the random plates of seeds 1..count and returns the seeds whose
 * mesh has problems, with the first problem of each (at most `limit`).
 */
export function failingSeeds(count: number, shape: PlateShape, limit = 5): { plates: number; failing: string[] } {
  const failing: string[] = [];
  let plates = 0;
  for (let seed = 1; seed <= count; seed++) {
    const plate = randomPlate(seed, shape);
    if (plate === null) {
      continue;
    }
    plates++;
    const problems = problemsOf(plate.outline, plate.holes);
    if (problems.length > 0 && failing.length < limit) {
      failing.push(`seed ${seed}: ${problems[0]}`);
    }
  }
  return { plates, failing };
}

/**
 * What keeps an ASCII STL from being a clean closed solid: an edge not used
 * by exactly two facets (once each way round), or wall area (facets
 * standing upright) other than the cut length times the thickness.
 */
export function stlProblems(stl: string, cutLength: number, thickness: number): string[] {
  const facets: number[][][] = [];
  let current: number[][] = [];
  for (const line of stl.split("\n")) {
    const words = line.trim().split(/\s+/);
    if (words[0] === "vertex") {
      current.push(words.slice(1).map(Number));
    } else if (words[0] === "endloop") {
      facets.push(current);
      current = [];
    }
  }
  const problems: string[] = [];
  const directed = new Map<string, number>();
  const key = (p: number[]) => p.map((v) => v.toFixed(4)).join(",");
  let wallArea = 0;
  for (const facet of facets) {
    if (facet.length !== 3) {
      problems.push(`a facet has ${facet.length} corners`);
      continue;
    }
    for (let k = 0; k < 3; k++) {
      const edge = `${key(facet[k])}>${key(facet[(k + 1) % 3])}`;
      directed.set(edge, (directed.get(edge) ?? 0) + 1);
    }
    const [a, b, c] = facet;
    const u = [b[0] - a[0], b[1] - a[1], b[2] - a[2]];
    const v = [c[0] - a[0], c[1] - a[1], c[2] - a[2]];
    const n = [u[1] * v[2] - u[2] * v[1], u[2] * v[0] - u[0] * v[2], u[0] * v[1] - u[1] * v[0]];
    if (Math.abs(n[2]) < 1e-9) {
      wallArea += Math.hypot(n[0], n[1], n[2]) / 2;
    }
  }
  let unmatched = 0;
  for (const [edge, count] of directed) {
    const [from, to] = edge.split(">");
    if (count !== 1 || directed.get(`${to}>${from}`) !== 1) {
      unmatched++;
    }
  }
  if (unmatched > 0) {
    problems.push(`${unmatched} facet edges are not shared by exactly two facets`);
  }
  if (Math.abs(wallArea - cutLength * thickness) > 1e-3) {
    problems.push(`walls cover ${wallArea.toFixed(3)} mm², the cut length times the thickness is ${(cutLength * thickness).toFixed(3)} mm²`);
  }
  return problems;
}

/** The job from the ticket. */
export const GUSSET_JOB = `units mm
material steel-s235
thickness 3

plate "Corner gusset" x6
  outline polygon 10,0 60,10 90,20 80,60 100,100 40,80
  cut polygon 30,30 50,60 40,50
  cut polygon 50,10 60,20 50,20
end
`;
