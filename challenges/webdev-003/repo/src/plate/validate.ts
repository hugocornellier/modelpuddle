import {
  boundsOf,
  boxContains,
  boxesOverlap,
  isSimple,
  placePoint,
  ringArea,
  ringsTouch,
  type Ring,
} from "../geometry/polygon";
import { distance, dot, sub, type Vec } from "../geometry/vec";

export type IssueLevel = "error" | "warning";

export interface Issue {
  level: IssueLevel;
  message: string;
}

export interface ValidationOptions {
  /** smallest web of material allowed between two cuts, in mm */
  minWeb: number;
  /** smallest cut-out area the machine can cut cleanly, in mm² */
  minCutoutArea: number;
}

export const DEFAULT_VALIDATION: ValidationOptions = {
  minWeb: 1,
  minCutoutArea: 0.5,
};

/**
 * Checks a plate before it is meshed and priced. Errors stop a plate from
 * being planned; warnings are shown on the quote.
 */
export function validatePlate(
  outline: Ring,
  cutouts: readonly Ring[],
  options: ValidationOptions = DEFAULT_VALIDATION,
): Issue[] {
  const issues: Issue[] = [];
  if (outline.length < 3 || ringArea(outline) === 0) {
    issues.push({ level: "error", message: "The outline needs at least three corners and some area." });
    return issues;
  }
  if (!isSimple(outline)) {
    issues.push({ level: "error", message: "The outline crosses itself." });
  }
  const outlineBox = boundsOf(outline);
  const boxes = cutouts.map((cutout) => boundsOf(cutout));

  cutouts.forEach((cutout, index) => {
    const label = `Cut-out ${index + 1}`;
    if (cutout.length < 3 || ringArea(cutout) === 0) {
      issues.push({ level: "error", message: `${label} needs at least three corners and some area.` });
      return;
    }
    if (!isSimple(cutout)) {
      issues.push({ level: "error", message: `${label} crosses itself.` });
    }
    if (
      !boxContains(outlineBox, boxes[index]) ||
      ringsTouch(outline, cutout) ||
      cutout.some((point) => placePoint(point, outline) !== "inside")
    ) {
      issues.push({ level: "error", message: `${label} is not inside the outline.` });
      return;
    }
    if (ringArea(cutout) < options.minCutoutArea) {
      issues.push({ level: "warning", message: `${label} is smaller than the machine can cut cleanly.` });
    }
    const web = gap(outline, cutout);
    if (web < options.minWeb) {
      issues.push({ level: "warning", message: `${label} is ${web.toFixed(2)} mm from the edge.` });
    }
  });

  for (let first = 0; first < cutouts.length; first++) {
    for (let second = first + 1; second < cutouts.length; second++) {
      if (!boxesOverlap(boxes[first], boxes[second]) && gap(cutouts[first], cutouts[second]) >= options.minWeb) {
        continue;
      }
      const a = cutouts[first];
      const b = cutouts[second];
      if (
        ringsTouch(a, b) ||
        a.some((point) => placePoint(point, b) !== "outside") ||
        b.some((point) => placePoint(point, a) !== "outside")
      ) {
        issues.push({
          level: "error",
          message: `Cut-outs ${first + 1} and ${second + 1} overlap; merge them into one cut-out.`,
        });
      } else if (gap(a, b) < options.minWeb) {
        issues.push({
          level: "warning",
          message: `Cut-outs ${first + 1} and ${second + 1} are ${gap(a, b).toFixed(2)} mm apart.`,
        });
      }
    }
  }
  return issues;
}

export function hasErrors(issues: readonly Issue[]): boolean {
  return issues.some((issue) => issue.level === "error");
}

/** Shortest distance from a point to the segment a-b. */
export function pointSegmentDistance(point: Vec, a: Vec, b: Vec): number {
  const along = sub(b, a);
  const lengthSquared = dot(along, along);
  if (lengthSquared === 0) {
    return distance(point, a);
  }
  const t = Math.max(0, Math.min(1, dot(sub(point, a), along) / lengthSquared));
  return distance(point, { x: a.x + along.x * t, y: a.y + along.y * t });
}

/** Shortest distance between the edges of two rings that do not cross. */
export function gap(first: Ring, second: Ring): number {
  let best = Infinity;
  for (const [from, to] of [
    [first, second],
    [second, first],
  ]) {
    for (const point of from) {
      for (let index = 0; index < to.length; index++) {
        best = Math.min(best, pointSegmentDistance(point, to[index], to[(index + 1) % to.length]));
      }
    }
  }
  return best;
}
