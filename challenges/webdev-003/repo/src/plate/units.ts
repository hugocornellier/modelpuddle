/** Lengths in a job file can be given in these units; the planner works in millimetres. */
export type LengthUnit = "mm" | "cm" | "m" | "in";

const MILLIMETRES_PER: Record<LengthUnit, number> = {
  mm: 1,
  cm: 10,
  m: 1000,
  in: 25.4,
};

export function isLengthUnit(text: string): text is LengthUnit {
  return Object.hasOwn(MILLIMETRES_PER, text);
}

export function toMillimetres(value: number, unit: LengthUnit): number {
  return value * MILLIMETRES_PER[unit];
}

export function fromMillimetres(value: number, unit: LengthUnit): number {
  return value / MILLIMETRES_PER[unit];
}

/**
 * Reads a length such as "12", "12.5mm", "3 in" or "0.25m". A bare number
 * is taken in `fallback` units. Returns null when the text is not a length.
 */
export function parseLength(text: string, fallback: LengthUnit = "mm"): number | null {
  const match = /^\s*(-?\d+(?:\.\d+)?|-?\.\d+)\s*([a-z]*)\s*$/i.exec(text);
  if (match === null) {
    return null;
  }
  const value = Number(match[1]);
  const unit = match[2].toLowerCase() || fallback;
  if (!isLengthUnit(unit) || !Number.isFinite(value)) {
    return null;
  }
  return toMillimetres(value, unit);
}

/** Square millimetres in one square metre. */
export const MM2_PER_M2 = 1_000_000;

/** Cubic millimetres in one cubic metre. */
export const MM3_PER_M3 = 1_000_000_000;

export function formatLength(millimetres: number, unit: LengthUnit = "mm", decimals = 1): string {
  return `${fromMillimetres(millimetres, unit).toFixed(decimals)} ${unit}`;
}

/** Areas under 0.01 m² are shown in cm², larger ones in m². */
export function formatArea(squareMillimetres: number): string {
  if (squareMillimetres < 10_000 * 10) {
    return `${(squareMillimetres / 100).toFixed(1)} cm²`;
  }
  return `${(squareMillimetres / MM2_PER_M2).toFixed(4)} m²`;
}

export function formatMass(kilograms: number): string {
  if (kilograms < 1) {
    return `${(kilograms * 1000).toFixed(0)} g`;
  }
  return `${kilograms.toFixed(2)} kg`;
}

export function formatMoney(amount: number, currency = "EUR"): string {
  return `${amount.toFixed(2)} ${currency}`;
}
