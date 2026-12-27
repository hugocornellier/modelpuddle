import type { Body } from "./body";

export type ContactPhase = "begin" | "end";

export interface ContactEvent {
  readonly phase: ContactPhase;
  readonly a: Body;
  readonly b: Body;
}

export type ContactListener = (event: ContactEvent) => void;

/**
 * Remembers which pairs touched in the previous step, so listeners hear about
 * a pair once when it starts touching and once when it stops.
 */
export class ContactTracker {
  private touching = new Map<string, readonly [Body, Body]>();
  private listeners = new Set<ContactListener>();

  listen(listener: ContactListener): () => void {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  }

  /** Reports begins and ends against the pairs touching after this step. */
  update(pairs: Iterable<readonly [Body, Body]>): void {
    const now = new Map<string, readonly [Body, Body]>();
    for (const pair of pairs) {
      now.set(pairKey(pair[0], pair[1]), pair);
    }
    for (const [key, pair] of now) {
      if (!this.touching.has(key)) {
        this.emit({ phase: "begin", a: pair[0], b: pair[1] });
      }
    }
    for (const [key, pair] of this.touching) {
      if (!now.has(key)) {
        this.emit({ phase: "end", a: pair[0], b: pair[1] });
      }
    }
    this.touching = now;
  }

  forget(body: Body): void {
    for (const [key, pair] of this.touching) {
      if (pair[0] === body || pair[1] === body) {
        this.touching.delete(key);
      }
    }
  }

  isTouching(a: Body, b: Body): boolean {
    return this.touching.has(pairKey(a, b));
  }

  private emit(event: ContactEvent): void {
    for (const listener of this.listeners) {
      listener(event);
    }
  }
}

function pairKey(a: Body, b: Body): string {
  return a.id < b.id ? `${a.id}:${b.id}` : `${b.id}:${a.id}`;
}
