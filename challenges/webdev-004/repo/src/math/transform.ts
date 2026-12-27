import { add, rotate, type Vec } from "./vector";

/** Where a shape sits in the world: its local origin's position and its turn. */
export interface Placement {
  readonly position: Vec;
  /** Counter-clockwise, in radians. */
  readonly angle: number;
}

/** Local shape coordinates to world coordinates. */
export function toWorld(placement: Placement, local: Vec): Vec {
  return add(placement.position, rotate(local, placement.angle));
}

export function placeAll(placement: Placement, points: readonly Vec[]): Vec[] {
  return points.map((point) => toWorld(placement, point));
}

/** A key that changes whenever the placement does, for caching world points. */
export function placementKey(placement: Placement): string {
  return `${placement.position.x},${placement.position.y},${placement.angle}`;
}

export function radians(degreesValue: number): number {
  return (degreesValue * Math.PI) / 180;
}
