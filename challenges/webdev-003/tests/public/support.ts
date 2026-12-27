import type { Vec } from "../src/geometry/vec";
import type { Mesh } from "../src/mesh/triangulate";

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

/** Net area of the gusset: the outline is 4,700 mm², each cut-out 50 mm². */
export const GUSSET_NET_AREA = 4600;

const turn = (a: Vec, b: Vec, c: Vec) => (b.x - a.x) * (c.y - a.y) - (b.y - a.y) * (c.x - a.x);

/** Pairs of triangles of the mesh whose insides overlap. */
export function overlappingPairs(mesh: Mesh): [number, number][] {
  const corners = mesh.triangles.map((triangle) => triangle.map((index) => mesh.vertices[index]));
  const apart = (a: Vec[], b: Vec[]) =>
    [
      [a, b],
      [b, a],
    ].some(([first, second]) =>
      [0, 1, 2].some((k) => second.every((point) => turn(first[k], first[(k + 1) % 3], point) * Math.sign(turn(first[0], first[1], first[2])) <= 0)),
    );
  const pairs: [number, number][] = [];
  for (let i = 0; i < corners.length; i++) {
    for (let j = i + 1; j < corners.length; j++) {
      if (!apart(corners[i], corners[j])) {
        pairs.push([i, j]);
      }
    }
  }
  return pairs;
}
