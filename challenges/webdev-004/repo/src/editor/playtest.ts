import type { Body } from "../dynamics/body";
import { vec } from "../math/vector";
import { loadLevel, type LevelFile, type LoadedLevel } from "./level";

export interface PlayerInput {
  left: boolean;
  right: boolean;
  jump: boolean;
}

export interface MoveTuning {
  runSpeed: number;
  groundAcceleration: number;
  airAcceleration: number;
  jumpSpeed: number;
  /** Seconds after walking off a ledge during which a jump still works. */
  coyoteTime: number;
  /** Seconds a jump press is remembered before landing. */
  jumpBuffer: number;
}

export const DEFAULT_TUNING: MoveTuning = {
  runSpeed: 160,
  groundAcceleration: 1800,
  airAcceleration: 900,
  jumpSpeed: 420,
  coyoteTime: 0.1,
  jumpBuffer: 0.12,
};

export type PlaytestState = "playing" | "won" | "lost";

const FRAME = 1 / 60;

/** Runs a level in the editor's playtest panel, one fixed frame at a time. */
export class Playtest {
  readonly level: LoadedLevel;
  readonly tuning: MoveTuning;
  state: PlaytestState = "playing";
  private sinceGround = Infinity;
  private sinceJumpPress = Infinity;
  private jumpHeld = false;
  private carry = 0;
  private readonly unsubscribe: () => void;

  constructor(file: LevelFile, tuning: Partial<MoveTuning> = {}) {
    this.level = loadLevel(file);
    this.tuning = { ...DEFAULT_TUNING, ...tuning };
    this.unsubscribe = this.level.world.onContact((event) => {
      if (event.phase !== "begin") {
        return;
      }
      const other = event.a === this.player ? event.b : event.b === this.player ? event.a : null;
      if (other?.tag === "goal" && this.state === "playing") {
        this.state = "won";
      } else if (other?.tag === "hazard" && this.state === "playing") {
        this.state = "lost";
      }
    });
  }

  get player(): Body {
    return this.level.player;
  }

  /** Advances by real elapsed time, in whole fixed frames. */
  advance(seconds: number, input: PlayerInput): number {
    this.carry += Math.min(seconds, 0.25);
    let frames = 0;
    while (this.carry >= FRAME) {
      this.carry -= FRAME;
      this.frame(input);
      frames++;
    }
    return frames;
  }

  /** One fixed frame: steer, jump, then step the world. */
  frame(input: PlayerInput): void {
    if (this.state !== "playing") {
      return;
    }
    const player = this.player;
    this.sinceGround = player.standing ? 0 : this.sinceGround + FRAME;
    this.sinceJumpPress = input.jump && !this.jumpHeld ? 0 : this.sinceJumpPress + FRAME;
    this.jumpHeld = input.jump;

    const wanted = (input.right ? 1 : 0) - (input.left ? 1 : 0);
    const acceleration = player.standing ? this.tuning.groundAcceleration : this.tuning.airAcceleration;
    const target = wanted * this.tuning.runSpeed;
    const change = clampTo(target - player.velocity.x, acceleration * FRAME);
    let velocity = vec(player.velocity.x + change, player.velocity.y);

    if (this.sinceJumpPress <= this.tuning.jumpBuffer && this.sinceGround <= this.tuning.coyoteTime) {
      velocity = vec(velocity.x, this.tuning.jumpSpeed);
      this.sinceJumpPress = Infinity;
      this.sinceGround = Infinity;
    } else if (!input.jump && velocity.y > 0) {
      velocity = vec(velocity.x, velocity.y * 0.85);
    }
    player.velocity = velocity;
    this.level.world.step(FRAME);

    if (player.position.y < -500) {
      this.state = "lost";
    }
  }

  restart(): void {
    const player = this.player;
    player.position = this.level.spawn;
    player.velocity = vec(0, 0);
    this.state = "playing";
    this.sinceGround = Infinity;
    this.sinceJumpPress = Infinity;
  }

  dispose(): void {
    this.unsubscribe();
  }
}

function clampTo(value: number, limit: number): number {
  return Math.max(-limit, Math.min(limit, value));
}
