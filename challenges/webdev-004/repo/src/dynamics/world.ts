import { candidatePairs } from "../collision/broadphase";
import { collide } from "../collision/narrowphase";
import { addScaled, clampLength, vec, type Vec } from "../math/vector";
import { Body } from "./body";
import { ContactTracker, type ContactListener } from "./events";
import { resolveContact } from "./solver";

export interface WorldOptions {
  /** Pixels per second squared; y points up, so the default pulls down. */
  gravity?: Vec;
  /** Each step is split into this many equal parts. */
  substeps?: number;
  /** Contact passes per substep; more passes settle stacks better. */
  iterations?: number;
  /** No dynamic body moves faster than this, in pixels per second. */
  maxSpeed?: number;
}

export class World {
  gravity: Vec;
  readonly substeps: number;
  readonly iterations: number;
  readonly maxSpeed: number;
  private readonly members: Body[] = [];
  private readonly contacts = new ContactTracker();
  private elapsed = 0;

  constructor(options: WorldOptions = {}) {
    this.gravity = options.gravity ?? vec(0, -980);
    this.substeps = Math.max(1, Math.floor(options.substeps ?? 1));
    this.iterations = Math.max(1, Math.floor(options.iterations ?? 2));
    this.maxSpeed = options.maxSpeed ?? 4000;
  }

  get bodies(): readonly Body[] {
    return this.members;
  }

  get time(): number {
    return this.elapsed;
  }

  add<T extends Body>(body: T): T {
    if (!this.members.includes(body)) {
      this.members.push(body);
    }
    return body;
  }

  remove(body: Body): void {
    const index = this.members.indexOf(body);
    if (index >= 0) {
      this.members.splice(index, 1);
      this.contacts.forget(body);
    }
  }

  clear(): void {
    for (const body of [...this.members]) {
      this.remove(body);
    }
  }

  findByTag(tag: string): Body[] {
    return this.members.filter((body) => body.tag === tag);
  }

  onContact(listener: ContactListener): () => void {
    return this.contacts.listen(listener);
  }

  /** Advances the simulation by `seconds`. */
  step(seconds: number): void {
    if (!(seconds > 0)) {
      return;
    }
    const slice = seconds / this.substeps;
    const touching = new Map<string, readonly [Body, Body]>();
    for (let part = 0; part < this.substeps; part++) {
      this.integrate(slice);
      for (let pass = 0; pass < this.iterations; pass++) {
        this.resolve(touching);
      }
    }
    this.elapsed += seconds;
    this.contacts.update(touching.values());
  }

  private integrate(seconds: number): void {
    for (const body of this.members) {
      if (!body.isDynamic) {
        continue;
      }
      body.standing = false;
      body.standingOn = null;
      body.velocity = clampLength(addScaled(body.velocity, this.gravity, seconds), this.maxSpeed);
      body.position = addScaled(body.position, body.velocity, seconds);
    }
  }

  private resolve(touching: Map<string, readonly [Body, Body]>): void {
    for (const [a, b] of candidatePairs(this.members)) {
      const contact = collide(a, b);
      if (contact === null) {
        continue;
      }
      touching.set(`${a.id}:${b.id}`, [a, b]);
      if (a.isSensor || b.isSensor) {
        continue;
      }
      resolveContact(contact);
    }
  }
}
