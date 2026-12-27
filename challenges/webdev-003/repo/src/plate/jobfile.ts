import { vec, type Vec } from "../geometry/vec";
import type { Shape } from "./shapes";
import { isLengthUnit, parseLength, type LengthUnit } from "./units";

/**
 * A job file lists the plates of one order. Example:
 *
 *     units mm
 *     material steel-s235
 *     thickness 3
 *
 *     plate "Base plate" x4
 *       outline rect 0 0 120 80 r5
 *       cut circle 20 20 d8
 *       cut slot 30 60 90 60 w6
 *       cut polygon 10,70 20,70 15,75
 *     end
 *
 * Lengths may carry their own unit ("3in"); bare numbers use the file's
 * `units`. Lines starting with # are comments.
 */
export interface JobFile {
  units: LengthUnit;
  material: string | null;
  thickness: number | null;
  plates: PlateSpec[];
  errors: JobError[];
}

export interface PlateSpec {
  name: string;
  quantity: number;
  outline: Shape | null;
  cutouts: Shape[];
  material: string | null;
  thickness: number | null;
  /** 1-based line of the `plate` line */
  line: number;
}

export interface JobError {
  line: number;
  message: string;
}

class LineError extends Error {}

export function parseJobFile(text: string): JobFile {
  const job: JobFile = { units: "mm", material: null, thickness: null, plates: [], errors: [] };
  let plate: PlateSpec | null = null;
  const lines = text.split(/\r?\n/);

  lines.forEach((raw, index) => {
    const line = index + 1;
    const content = raw.replace(/#.*$/, "").trim();
    if (content === "") {
      return;
    }
    try {
      const words = splitWords(content);
      const keyword = words[0].toLowerCase();
      if (plate === null) {
        plate = topLevel(job, keyword, words, line);
        return;
      }
      if (keyword === "end") {
        if (plate.outline === null) {
          throw new LineError(`Plate "${plate.name}" has no outline.`);
        }
        job.plates.push(plate);
        plate = null;
        return;
      }
      insidePlate(job, plate, keyword, words);
    } catch (error) {
      if (!(error instanceof LineError)) {
        throw error;
      }
      job.errors.push({ line, message: error.message });
    }
  });

  if (plate !== null) {
    const open: PlateSpec = plate;
    job.errors.push({ line: open.line, message: `Plate "${open.name}" is missing its "end" line.` });
  }
  return job;
}

function topLevel(job: JobFile, keyword: string, words: string[], line: number): PlateSpec | null {
  switch (keyword) {
    case "units": {
      const unit = (words[1] ?? "").toLowerCase();
      if (!isLengthUnit(unit)) {
        throw new LineError(`Unknown unit "${words[1] ?? ""}"; use mm, cm, m or in.`);
      }
      job.units = unit;
      return null;
    }
    case "material":
      job.material = required(words, 1, "material name");
      return null;
    case "thickness":
      job.thickness = length(job, required(words, 1, "thickness"));
      return null;
    case "plate": {
      const name = required(words, 1, "plate name");
      let quantity = 1;
      if (words[2] !== undefined) {
        const match = /^x(\d+)$/i.exec(words[2]);
        if (match === null || Number(match[1]) < 1) {
          throw new LineError(`Quantity must look like x4, not "${words[2]}".`);
        }
        quantity = Number(match[1]);
      }
      return { name, quantity, outline: null, cutouts: [], material: null, thickness: null, line };
    }
    default:
      throw new LineError(`Expected units, material, thickness or plate, not "${words[0]}".`);
  }
}

function insidePlate(job: JobFile, plate: PlateSpec, keyword: string, words: string[]): void {
  switch (keyword) {
    case "outline":
      if (plate.outline !== null) {
        throw new LineError(`Plate "${plate.name}" already has an outline.`);
      }
      plate.outline = shape(job, words.slice(1));
      return;
    case "cut":
      plate.cutouts.push(shape(job, words.slice(1)));
      return;
    case "material":
      plate.material = required(words, 1, "material name");
      return;
    case "thickness":
      plate.thickness = length(job, required(words, 1, "thickness"));
      return;
    case "plate":
      throw new LineError(`Plate "${plate.name}" is still open; close it with "end" first.`);
    default:
      throw new LineError(`Expected outline, cut, material, thickness or end, not "${words[0]}".`);
  }
}

/** Reads the words after `outline` or `cut`. */
function shape(job: JobFile, words: string[]): Shape {
  const kind = (words[0] ?? "").toLowerCase();
  const args = words.slice(1);
  switch (kind) {
    case "rect": {
      const [x, y, width, height] = numbers(job, args.slice(0, 4), 4, "rect x y width height");
      const radius = option(job, args.slice(4), "r") ?? 0;
      if (width <= 0 || height <= 0) {
        throw new LineError("A rect needs a positive width and height.");
      }
      return { kind: "rect", x, y, width, height, radius };
    }
    case "circle": {
      const [cx, cy] = numbers(job, args.slice(0, 2), 2, "circle x y d<diameter>");
      const diameter = option(job, args.slice(2), "d");
      const radius = diameter === null ? option(job, args.slice(2), "r") : diameter / 2;
      if (radius === null || radius <= 0) {
        throw new LineError("A circle needs a size, such as d8 or r4.");
      }
      return { kind: "circle", center: vec(cx, cy), radius };
    }
    case "slot": {
      const [x1, y1, x2, y2] = numbers(job, args.slice(0, 4), 4, "slot x1 y1 x2 y2 w<width>");
      const width = option(job, args.slice(4), "w");
      if (width === null || width <= 0) {
        throw new LineError("A slot needs a width, such as w6.");
      }
      return { kind: "slot", from: vec(x1, y1), to: vec(x2, y2), width };
    }
    case "ngon": {
      const [cx, cy, radius] = numbers(job, args.slice(0, 3), 3, "ngon x y radius n<sides>");
      const sides = option(job, args.slice(3), "n", false);
      const rotation = option(job, args.slice(3), "a", false) ?? 0;
      if (sides === null || !Number.isInteger(sides) || sides < 3) {
        throw new LineError("An ngon needs at least three sides, such as n6.");
      }
      return { kind: "ngon", center: vec(cx, cy), radius, sides, rotation: (rotation * Math.PI) / 180 };
    }
    case "polygon": {
      if (args.length < 3) {
        throw new LineError("A polygon needs at least three points, written x,y.");
      }
      const points: Vec[] = args.map((word) => {
        const parts = word.split(",");
        if (parts.length !== 2) {
          throw new LineError(`Expected a point written x,y, not "${word}".`);
        }
        const [x, y] = numbers(job, parts, 2, "x,y");
        return vec(x, y);
      });
      return { kind: "polygon", points };
    }
    default:
      throw new LineError(`Unknown shape "${words[0] ?? ""}"; use rect, circle, slot, ngon or polygon.`);
  }
}

function numbers(job: JobFile, words: string[], count: number, usage: string): number[] {
  if (words.length < count) {
    throw new LineError(`Expected ${usage}.`);
  }
  return words.slice(0, count).map((word) => length(job, word));
}

/** Reads a tagged option such as "d8" or "w6" from the remaining words. */
function option(job: JobFile, words: string[], tag: string, isLength = true): number | null {
  for (const word of words) {
    if (word.toLowerCase().startsWith(tag) && word.length > tag.length) {
      const text = word.slice(tag.length);
      if (!isLength) {
        const value = Number(text);
        if (!Number.isFinite(value)) {
          throw new LineError(`"${word}" is not a number.`);
        }
        return value;
      }
      return length(job, text);
    }
  }
  return null;
}

function length(job: JobFile, word: string): number {
  const value = parseLength(word, job.units);
  if (value === null) {
    throw new LineError(`"${word}" is not a length.`);
  }
  return value;
}

function required(words: string[], index: number, what: string): string {
  const word = words[index];
  if (word === undefined || word === "") {
    throw new LineError(`Missing ${what}.`);
  }
  return word;
}

/** Splits on spaces, keeping "quoted names" together. */
export function splitWords(content: string): string[] {
  const words: string[] = [];
  const pattern = /"([^"]*)"|(\S+)/g;
  for (let match = pattern.exec(content); match !== null; match = pattern.exec(content)) {
    words.push(match[1] ?? match[2]);
  }
  return words;
}
