import { MM3_PER_M3 } from "./units";
import { cutSpeed, type Material } from "./materials";

/** Shop rates that do not depend on the material. */
export interface ShopRates {
  /** cost of one minute of machine time */
  machinePerMinute: number;
  /** extra machine time for each pierce, in seconds */
  pierceSeconds: number;
  /** flat set-up cost per job line */
  setup: number;
}

export const DEFAULT_RATES: ShopRates = {
  machinePerMinute: 1.6,
  pierceSeconds: 1.5,
  setup: 12,
};

/** What one plate design costs to make, per piece and for the whole quantity. */
export interface Estimate {
  /** area of the finished plate (outline minus cut-outs), mm² */
  netArea: number;
  /** mass of one finished plate, kg */
  mass: number;
  /** length the head travels while cutting one plate, mm */
  cutLength: number;
  /** pierces per plate: one per closed path */
  pierces: number;
  /** machine minutes per plate */
  minutes: number;
  materialCost: number;
  machineCost: number;
  /** cost of one plate, set-up not included */
  pieceCost: number;
  quantity: number;
  /** cost of the whole job line, set-up included */
  total: number;
}

export interface EstimateInput {
  netArea: number;
  cutLength: number;
  pierces: number;
  material: Material;
  thickness: number;
  quantity: number;
}

/** Prices one job line. Mass comes from the net area, so cut-outs are not charged as material. */
export function estimate(input: EstimateInput, rates: ShopRates = DEFAULT_RATES): Estimate {
  const volume = input.netArea * input.thickness;
  const mass = (volume / MM3_PER_M3) * input.material.density;
  const minutes =
    input.cutLength / cutSpeed(input.material, input.thickness) + (input.pierces * rates.pierceSeconds) / 60;
  const materialCost = mass * input.material.pricePerKg;
  const machineCost = minutes * rates.machinePerMinute;
  const pieceCost = materialCost + machineCost;
  return {
    netArea: input.netArea,
    mass,
    cutLength: input.cutLength,
    pierces: input.pierces,
    minutes,
    materialCost,
    machineCost,
    pieceCost,
    quantity: input.quantity,
    total: pieceCost * input.quantity + rates.setup,
  };
}

/** Rounds money to cents the way the quote prints it. */
export function cents(amount: number): number {
  return Math.round(amount * 100) / 100;
}
