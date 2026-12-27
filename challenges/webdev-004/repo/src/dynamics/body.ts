import { boundsOf, type Bounds } from "../geometry/bounds";
import { shapeArea, type Shape } from "../geometry/shapes";
import { placeAll, placementKey, type Placement } from "../math/transform";
import { add, vec, ZERO, type Vec } from "../math/vector";

/**
 * "static" bodies never move (level geometry); "dynamic" bodies fall and get
 * pushed; "sensor" bodies never push or get pushed but report overlaps
 * (checkpoints, hazards, goal flags).
 */
export type BodyKind = "static" | "dynamic" | "sensor";

export interface BodyOptions {
  shape: Shape;
  position?: Vec;
  angle?: number;
  velocity?: Vec;
  kind?: BodyKind;
  /** Mass per square pixel; only dynamic bodies use it. */
  density?: number;
  /** 0 is ice, 1 stops sliding at once. */
  friction?: number;
  /** 0 never bounces, 1 bounces back at full speed. */
  bounce?: number;
  /** Bit mask of the layers this body is on. */
  layer?: number;
  /** Bit mask of the layers this body collides with. */
  mask?: number;
  tag?: string;
}

let nextBodyId = 1;

export class Body implements Placement {
  readonly id: number;
  readonly shape: Shape;
  readonly kind: BodyKind;
  position: Vec;
  angle: number;
  velocity: Vec;
  friction: number;
  bounce: number;
  layer: number;
  mask: number;
  tag: string;
  /** Set by the world step when something below holds this body up. */
  standing = false;
  /** The body holding this one up after the last step, if any. */
  standingOn: Body | null = null;
  readonly mass: number;
  readonly inverseMass: number;

  private cachedKey = "";
  private cachedPoints: Vec[] = [];
  private cachedBounds: Bounds | null = null;

  constructor(options: BodyOptions) {
    this.id = nextBodyId++;
    this.shape = options.shape;
    this.kind = options.kind ?? "static";
    this.position = options.position ?? ZERO;
    this.angle = options.angle ?? 0;
    this.velocity = options.velocity ?? ZERO;
    this.friction = options.friction ?? 0.8;
    this.bounce = options.bounce ?? 0;
    this.layer = options.layer ?? 1;
    this.mask = options.mask ?? 0xffff;
    this.tag = options.tag ?? "";
    if (this.kind === "dynamic") {
      this.mass = shapeArea(this.shape) * (options.density ?? 0.001);
      this.inverseMass = this.mass > 0 ? 1 / this.mass : 0;
    } else {
      this.mass = Infinity;
      this.inverseMass = 0;
    }
  }

  get isDynamic(): boolean {
    return this.kind === "dynamic";
  }

  get isSensor(): boolean {
    return this.kind === "sensor";
  }

  /** The shape's corners where the body is now, counter-clockwise. */
  worldPoints(): readonly Vec[] {
    this.refresh();
    return this.cachedPoints;
  }

  bounds(): Bounds {
    this.refresh();
    return this.cachedBounds!;
  }

  moveBy(delta: Vec): void {
    this.position = add(this.position, delta);
  }

  moveTo(x: number, y: number): void {
    this.position = vec(x, y);
  }

  /** True when the two bodies' layers and masks let them interact. */
  interactsWith(other: Body): boolean {
    return (this.layer & other.mask) !== 0 && (other.layer & this.mask) !== 0;
  }

  private refresh(): void {
    const key = placementKey(this);
    if (key !== this.cachedKey || this.cachedBounds === null) {
      this.cachedKey = key;
      this.cachedPoints = placeAll(this, this.shape.points);
      this.cachedBounds = boundsOf(this.cachedPoints);
    }
  }
}
