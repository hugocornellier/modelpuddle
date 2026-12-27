import { dot, type Vec } from "./vector";

/** The stretch of an axis a shape's shadow covers. */
export interface Span {
  readonly min: number;
  readonly max: number;
}

/** The shadow of a set of points on a unit axis. */
export function project(points: readonly Vec[], axis: Vec): Span {
  let min = Infinity;
  let max = -Infinity;
  for (const point of points) {
    const along = dot(point, axis);
    if (along < min) {
      min = along;
    }
    if (along > max) {
      max = along;
    }
  }
  return { min, max };
}

/** How much of the axis both spans cover; zero or less when they are apart. */
export function sharedLength(a: Span, b: Span): number {
  return Math.min(a.max, b.max) - Math.max(a.min, b.min);
}

export function spanLength(span: Span): number {
  return span.max - span.min;
}

export function spanCentre(span: Span): number {
  return (span.min + span.max) / 2;
}
