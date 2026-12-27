import { bend, coincide, unlink, type Corner } from "./corner";

/**
 * A corner adds nothing to the outline when it sits on its successor or on
 * the straight line through its two neighbours. Such corners would only give
 * zero-area triangles, so they are dropped from the outline and the cut-outs
 * before the rings are joined and clipped.
 */
export function isRedundant(corner: Corner): boolean {
  return coincide(corner, corner.next) || bend(corner) === 0;
}

/**
 * Drops redundant corners, starting at `start` and walking forward until
 * `stop` comes round again with nothing dropped since. Dropping a corner can
 * make the one before it redundant, so the walk steps back after each drop
 * and goes on from there.
 *
 * Without stop the whole ring is swept; with it, the walk ends at stop.
 * Returns a corner still in the ring.
 */
export function tidy(start: Corner, stop: Corner = start): Corner {
  let corner = start;
  let end = stop;
  for (;;) {
    if (corner.next === corner.prev) {
      return corner;
    }
    if (isRedundant(corner)) {
      const before = corner.prev;
      unlink(corner);
      corner = before;
      end = before;
      continue;
    }
    corner = corner.next;
    if (corner === end) {
      return end;
    }
  }
}
