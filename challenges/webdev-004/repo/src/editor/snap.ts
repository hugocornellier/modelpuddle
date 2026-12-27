import { pushOut } from "../collision/query";
import type { Body } from "../dynamics/body";
import { addScaled } from "../math/vector";

export interface SnapResult {
  /** True when the piece ended clear of every other piece. */
  readonly clear: boolean;
  /** How many pushes it took. */
  readonly moves: number;
}

/**
 * Drops a dragged piece clear of the level: while it overlaps a fixed piece,
 * it is pushed out of the deepest one. Gives up after `maxMoves` pushes (a
 * piece wedged into a gap too small for it).
 */
export function snapClear(piece: Body, level: readonly Body[], maxMoves = 8): SnapResult {
  for (let moves = 0; moves < maxMoves; moves++) {
    let deepest: { normal: { x: number; y: number }; depth: number } | null = null;
    for (const other of level) {
      if (other === piece || other.isSensor) {
        continue;
      }
      const push = pushOut(piece, other);
      if (push !== null && push.depth > 1e-9 && (deepest === null || push.depth > deepest.depth)) {
        deepest = push;
      }
    }
    if (deepest === null) {
      return { clear: true, moves };
    }
    piece.position = addScaled(piece.position, deepest.normal, deepest.depth);
  }
  return { clear: false, moves: maxMoves };
}
