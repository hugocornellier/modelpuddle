import { Body } from "../dynamics/body";
import { World, type WorldOptions } from "../dynamics/world";
import { box, polygon, ShapeError, type Shape } from "../geometry/shapes";
import { radians } from "../math/transform";
import { vec, type Vec } from "../math/vector";

/**
 * The level file the editor saves. Pieces are placed by their centre, angles
 * are in degrees counter-clockwise, and y points up with the floor near 0.
 */
export interface LevelFile {
  name: string;
  gravity?: number;
  spawn: [number, number];
  player?: { width: number; height: number };
  pieces: LevelPiece[];
}

export type LevelPiece =
  | { type: "block"; at: [number, number]; size: [number, number]; angle?: number; tag?: string }
  | { type: "slope"; at: [number, number]; corners: [number, number][]; angle?: number; tag?: string }
  | { type: "crate"; at: [number, number]; size: [number, number]; tag?: string }
  | { type: "goal" | "hazard"; at: [number, number]; size: [number, number] };

export class LevelError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "LevelError";
  }
}

export interface LoadedLevel {
  readonly name: string;
  readonly world: World;
  readonly player: Body;
  readonly spawn: Vec;
}

export const PLAYER_SIZE = { width: 16, height: 16 };

/** Builds a playtest world from a level file. */
export function loadLevel(file: LevelFile, options: WorldOptions = {}): LoadedLevel {
  if (typeof file.name !== "string" || !Array.isArray(file.pieces)) {
    throw new LevelError("A level needs a name and a list of pieces.");
  }
  const world = new World({
    ...options,
    gravity: file.gravity === undefined ? options.gravity : vec(0, -Math.abs(file.gravity)),
  });
  file.pieces.forEach((piece, index) => {
    world.add(buildPiece(piece, index));
  });
  const spawn = point(file.spawn, "spawn");
  const size = file.player ?? PLAYER_SIZE;
  const player = world.add(
    new Body({ shape: box(size.width, size.height), position: spawn, kind: "dynamic", friction: 0, tag: "player" }),
  );
  return { name: file.name, world, player, spawn };
}

function buildPiece(piece: LevelPiece, index: number): Body {
  const where = `piece ${index + 1} (${piece.type})`;
  const position = point(piece.at, `${where} position`);
  try {
    switch (piece.type) {
      case "block":
        return new Body({
          shape: sized(piece.size, where),
          position,
          angle: radians(piece.angle ?? 0),
          tag: piece.tag ?? "block",
        });
      case "slope":
        return new Body({
          shape: polygon(piece.corners.map((corner) => point(corner, `${where} corner`))),
          position,
          angle: radians(piece.angle ?? 0),
          tag: piece.tag ?? "slope",
        });
      case "crate":
        return new Body({
          shape: sized(piece.size, where),
          position,
          kind: "dynamic",
          friction: 0.6,
          tag: piece.tag ?? "crate",
        });
      case "goal":
      case "hazard":
        return new Body({ shape: sized(piece.size, where), position, kind: "sensor", tag: piece.type });
    }
  } catch (error) {
    if (error instanceof ShapeError) {
      throw new LevelError(`${where}: ${error.message}`);
    }
    throw error;
  }
  throw new LevelError(`${where}: unknown piece type.`);
}

function sized(size: [number, number], where: string): Shape {
  if (!Array.isArray(size) || size.length !== 2) {
    throw new LevelError(`${where}: size must be [width, height].`);
  }
  return box(size[0], size[1]);
}

function point(value: [number, number], where: string): Vec {
  if (!Array.isArray(value) || value.length !== 2 || !value.every(Number.isFinite)) {
    throw new LevelError(`${where} must be [x, y] numbers.`);
  }
  return vec(value[0], value[1]);
}
