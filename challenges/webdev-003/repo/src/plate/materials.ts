/** Sheet stock the shop keeps, with what it costs to buy and to cut. */
export interface Material {
  id: string;
  name: string;
  /** kg per cubic metre */
  density: number;
  /** price per kg of finished part, in the shop's currency */
  pricePerKg: number;
  /** thicknesses in stock, in mm */
  thicknesses: number[];
  /** cutting speed in mm per minute at 1 mm thickness; thicker sheet cuts slower */
  baseCutSpeed: number;
  /** width of material the beam burns away, in mm */
  kerf: number;
}

export const MATERIALS: readonly Material[] = [
  {
    id: "steel-s235",
    name: "Mild steel S235",
    density: 7850,
    pricePerKg: 1.9,
    thicknesses: [1, 1.5, 2, 3, 4, 5, 6, 8, 10],
    baseCutSpeed: 9000,
    kerf: 0.2,
  },
  {
    id: "stainless-304",
    name: "Stainless steel 304",
    density: 8000,
    pricePerKg: 5.4,
    thicknesses: [0.8, 1, 1.5, 2, 3, 4, 5, 6],
    baseCutSpeed: 7000,
    kerf: 0.2,
  },
  {
    id: "alu-5083",
    name: "Aluminium 5083",
    density: 2660,
    pricePerKg: 6.8,
    thicknesses: [1, 1.5, 2, 3, 4, 5, 6, 8],
    baseCutSpeed: 12000,
    kerf: 0.25,
  },
  {
    id: "acrylic",
    name: "Cast acrylic",
    density: 1190,
    pricePerKg: 8.5,
    thicknesses: [2, 3, 4, 5, 6, 8, 10],
    baseCutSpeed: 2500,
    kerf: 0.15,
  },
  {
    id: "birch-ply",
    name: "Birch plywood",
    density: 680,
    pricePerKg: 4.2,
    thicknesses: [3, 4, 6, 9, 12],
    baseCutSpeed: 3500,
    kerf: 0.15,
  },
];

export function findMaterial(id: string): Material | undefined {
  return MATERIALS.find((material) => material.id === id.toLowerCase());
}

export function stocksThickness(material: Material, thickness: number): boolean {
  return material.thicknesses.some((stocked) => Math.abs(stocked - thickness) < 1e-9);
}

/** Cutting speed in mm per minute for a sheet of `thickness` mm. */
export function cutSpeed(material: Material, thickness: number): number {
  return material.baseCutSpeed / Math.max(1, thickness) ** 1.2;
}
