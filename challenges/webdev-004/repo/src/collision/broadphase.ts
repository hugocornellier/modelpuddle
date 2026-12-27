import type { Body } from "../dynamics/body";

export type BodyPair = readonly [Body, Body];

/**
 * Sweep and prune along x: sorts the bodies by their left edge and pairs each
 * with the bodies that start before it ends. Pairs of two non-dynamic bodies,
 * and pairs whose layers do not interact, are left out. Each pair lists the
 * older body (lower id) first, so results do not depend on where bodies sit.
 */
export function candidatePairs(bodies: readonly Body[]): BodyPair[] {
  const sorted = [...bodies].sort((left, right) => left.bounds().left - right.bounds().left);
  const pairs: BodyPair[] = [];
  for (let index = 0; index < sorted.length; index++) {
    const current = sorted[index];
    const reach = current.bounds().right;
    for (let other = index + 1; other < sorted.length; other++) {
      const next = sorted[other];
      if (next.bounds().left > reach) {
        break;
      }
      if (!current.isDynamic && !next.isDynamic) {
        continue;
      }
      if (!current.interactsWith(next)) {
        continue;
      }
      pairs.push(current.id < next.id ? [current, next] : [next, current]);
    }
  }
  pairs.sort((left, right) => left[0].id - right[0].id || left[1].id - right[1].id);
  return pairs;
}
