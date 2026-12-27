import { oriented, perimeter, ringArea, type Ring } from "./geometry/polygon";
import type { Vec } from "./geometry/vec";
import { meshArea } from "./mesh/measure";
import { triangulate, type Mesh } from "./mesh/triangulate";
import { estimate, DEFAULT_RATES, type Estimate, type ShopRates } from "./plate/estimate";
import { parseJobFile, type JobError, type PlateSpec } from "./plate/jobfile";
import { findMaterial, stocksThickness, type Material } from "./plate/materials";
import { DEFAULT_CHORD_TOLERANCE, shapeToRing } from "./plate/shapes";
import { DEFAULT_VALIDATION, hasErrors, validatePlate, type Issue, type ValidationOptions } from "./plate/validate";

export interface PlanOptions {
  chordTolerance: number;
  validation: ValidationOptions;
  rates: ShopRates;
}

export const DEFAULT_PLAN_OPTIONS: PlanOptions = {
  chordTolerance: DEFAULT_CHORD_TOLERANCE,
  validation: DEFAULT_VALIDATION,
  rates: DEFAULT_RATES,
};

/** Everything the shop needs to cut and price one plate design. */
export interface PlatePlan {
  name: string;
  quantity: number;
  outline: Vec[];
  cutouts: Vec[][];
  issues: Issue[];
  /** null when the plate has errors */
  mesh: Mesh | null;
  material: Material | null;
  thickness: number | null;
  /** null when the plate has errors or no known material */
  estimate: Estimate | null;
}

export interface JobPlan {
  plates: PlatePlan[];
  errors: JobError[];
  /** sum of every plate line's total; null when any line could not be priced */
  total: number | null;
}

/**
 * Plans a plate given as straight-edged rings: checks it, meshes it, and
 * prices it when a material and thickness are known. The net area comes
 * from the mesh, the same triangles the preview and the STL export show, so
 * the price always matches what the customer sees.
 */
export function planRings(
  name: string,
  outlineRing: Ring,
  cutoutRings: readonly Ring[],
  stock: { material: string | null; thickness: number | null; quantity?: number },
  options: PlanOptions = DEFAULT_PLAN_OPTIONS,
): PlatePlan {
  const outline = oriented(outlineRing, true);
  const cutouts = cutoutRings.map((ring) => oriented(ring, true));
  const quantity = stock.quantity ?? 1;
  const plan: PlatePlan = {
    name,
    quantity,
    outline,
    cutouts,
    issues: validatePlate(outline, cutouts, options.validation),
    mesh: null,
    material: null,
    thickness: stock.thickness,
    estimate: null,
  };

  if (stock.material === null) {
    plan.issues.push({ level: "warning", message: "No material given; the plate is not priced." });
  } else {
    plan.material = findMaterial(stock.material) ?? null;
    if (plan.material === null) {
      plan.issues.push({ level: "error", message: `Unknown material "${stock.material}".` });
    }
  }
  if (stock.thickness === null) {
    plan.issues.push({ level: "warning", message: "No thickness given; the plate is not priced." });
  } else if (plan.material !== null && !stocksThickness(plan.material, stock.thickness)) {
    plan.issues.push({
      level: "warning",
      message: `${plan.material.name} is not stocked at ${stock.thickness} mm; price is indicative.`,
    });
  }
  if (hasErrors(plan.issues)) {
    return plan;
  }

  plan.mesh = triangulate(outline, cutouts);
  if (plan.mesh.stats.stalls > 0) {
    plan.issues.push({ level: "warning", message: "The plate's mesh needed repairs; check the preview." });
  }
  if (plan.material !== null && plan.thickness !== null) {
    plan.estimate = estimate(
      {
        netArea: meshArea(plan.mesh.vertices, plan.mesh.triangles),
        cutLength: perimeter(outline) + cutouts.reduce((sum, ring) => sum + perimeter(ring), 0),
        pierces: 1 + cutouts.length,
        material: plan.material,
        thickness: plan.thickness,
        quantity,
      },
      options.rates,
    );
  }
  return plan;
}

/** Plans a plate as written in a job file. */
export function planPlate(
  spec: PlateSpec,
  defaults: { material: string | null; thickness: number | null },
  options: PlanOptions = DEFAULT_PLAN_OPTIONS,
): PlatePlan {
  const outline = spec.outline === null ? [] : shapeToRing(spec.outline, options.chordTolerance);
  const cutouts = spec.cutouts.map((shape) => shapeToRing(shape, options.chordTolerance));
  return planRings(
    spec.name,
    outline,
    cutouts,
    {
      material: spec.material ?? defaults.material,
      thickness: spec.thickness ?? defaults.thickness,
      quantity: spec.quantity,
    },
    options,
  );
}

/** Reads and plans a whole job file. */
export function planJob(text: string, options: PlanOptions = DEFAULT_PLAN_OPTIONS): JobPlan {
  const job = parseJobFile(text);
  const plates = job.plates.map((spec) =>
    planPlate(spec, { material: job.material, thickness: job.thickness }, options),
  );
  const priced = plates.every((plate) => plate.estimate !== null);
  return {
    plates,
    errors: job.errors,
    total: priced && plates.length > 0 ? plates.reduce((sum, plate) => sum + plate.estimate!.total, 0) : null,
  };
}

/** Area of the finished plate worked out from the rings alone, for the quote's cross-check column. */
export function outlineArea(plan: PlatePlan): number {
  return ringArea(plan.outline) - plan.cutouts.reduce((sum, ring) => sum + ringArea(ring), 0);
}
