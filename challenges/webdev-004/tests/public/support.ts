import { Body, type BodyKind } from "../src/dynamics/body";
import { box } from "../src/geometry/shapes";
import { vec } from "../src/math/vector";

/** A box body given by its left and bottom edges and its size (y points up). */
export function boxAt(left: number, bottom: number, width: number, height: number, kind: BodyKind = "static"): Body {
  return new Body({
    shape: box(width, height),
    position: vec(left + width / 2, bottom + height / 2),
    kind,
  });
}

/** The left, bottom, right and top edges of a body. */
export function edges(body: Body): { left: number; bottom: number; right: number; top: number } {
  return body.bounds();
}
