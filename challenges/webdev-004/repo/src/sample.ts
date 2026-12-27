import type { LevelFile } from "./editor/level";

/** The level the playtest panel opens with. */
export const SAMPLE_LEVEL: LevelFile = {
  name: "Quarry ledges",
  gravity: 980,
  spawn: [40, 120],
  pieces: [
    { type: "block", at: [160, -16], size: [320, 32], tag: "ground" },
    { type: "block", at: [80, 96], size: [160, 32] },
    { type: "block", at: [300, 150], size: [96, 16] },
    { type: "slope", at: [420, 24], corners: [[-60, -24], [60, -24], [60, 24]] },
    { type: "block", at: [540, 64], size: [120, 32], angle: 12 },
    { type: "crate", at: [220, 40], size: [24, 24] },
    { type: "hazard", at: [360, 4], size: [40, 8] },
    { type: "goal", at: [600, 120], size: [16, 32] },
  ],
};
