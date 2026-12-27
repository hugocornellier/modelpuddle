import type { Contact } from "../collision/narrowphase";
import { addScaled, dot, perpLeft, scale, sub, type Vec } from "../math/vector";
import type { Body } from "./body";

/** A contact normal at least this close to straight up counts as standing. */
const STANDING_NORMAL_Y = 0.7;

/**
 * Moves two touching bodies apart so they no longer overlap, sharing the move
 * by inverse mass (a static body never moves), then removes the speed that
 * drove them together and applies bounce and friction.
 */
export function resolveContact(contact: Contact): void {
  const { a, b, normal, depth } = contact;
  const totalInverseMass = a.inverseMass + b.inverseMass;
  if (totalInverseMass === 0 || depth <= 0) {
    return;
  }

  a.position = addScaled(a.position, normal, depth * (a.inverseMass / totalInverseMass));
  b.position = addScaled(b.position, normal, -depth * (b.inverseMass / totalInverseMass));

  markStanding(a, b, normal);

  const closing = dot(sub(a.velocity, b.velocity), normal);
  if (closing >= 0) {
    return;
  }
  const bounce = Math.max(a.bounce, b.bounce);
  const impulse = (-(1 + bounce) * closing) / totalInverseMass;
  applyImpulse(a, b, scale(normal, impulse));

  const tangent = perpLeft(normal);
  const sliding = dot(sub(a.velocity, b.velocity), tangent);
  const friction = Math.sqrt(a.friction * b.friction);
  const frictionImpulse = clamp(-sliding / totalInverseMass, -friction * impulse, friction * impulse);
  applyImpulse(a, b, scale(tangent, frictionImpulse));
}

function applyImpulse(a: Body, b: Body, impulse: Vec): void {
  a.velocity = addScaled(a.velocity, impulse, a.inverseMass);
  b.velocity = addScaled(b.velocity, impulse, -b.inverseMass);
}

function markStanding(a: Body, b: Body, normal: Vec): void {
  if (normal.y >= STANDING_NORMAL_Y) {
    a.standing = true;
    a.standingOn = b;
  } else if (normal.y <= -STANDING_NORMAL_Y) {
    b.standing = true;
    b.standingOn = a;
  }
}

function clamp(value: number, low: number, high: number): number {
  return Math.min(high, Math.max(low, value));
}
