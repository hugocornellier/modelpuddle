# ModelPuddle logo (vector)

| File | What it is |
| --- | --- |
| `modelpuddle-logo.svg` | The logo, tight bounds (2004 x 355), transparent background. Use this one. |
| `modelpuddle-logo-canvas.svg` | Same artwork on the original 2062 x 1310 white canvas, pixel-aligned with the source screenshot. |
| `vectorize/` | The scripts that produced both files, plus the source raster (`src.png`). |
| `modelpuddle-mark.svg` | The favicon mark (2026-09-23, owner's call): the teal `p` and the ripples under it, copied unchanged from the logo, centered in a square viewBox `905.80 501.40 330 330` (mark bounds 918.70..1222.90 x 522.10..810.70, about 4% padding), transparent. Source of `server/static/icon.svg`, `favicon.ico` (16/32/48 PNG frames rendered per size with cairosvg) and `apple-touch-icon.png` (180 px, mark at 140 px on `#12141d`). At 16 px the ripples blur; 32 px and up read clearly. |
| `server/static/avatar-mark.svg` | The same mark in white for default avatars, padded so it is 60% of a circle's diameter (viewBox `817.30 418.67 507.00 507.00`). Avatar colours (white mark at least 4.3:1 on each, circle at least 3.1:1 on both page backgrounds): `#c93a3a #c2570c #a16207 #5f7d12 #2f8a4c #0f8177 #0e7490 #2f6fd0 #5155d6 #7a4fd6 #9d3fb8 #c0357a`. |

Source raster: `~/Downloads/Screenshot_2026-09-20_at_3.55.03_PM.png` (copied to `vectorize/src.png`).
Vectorized 2026-09-22.

## What was measured in the source

- **Colors are two vertical linear gradients**, not flat fills. A linear fit in y leaves only 8-bit
  quantization noise (residual std 0.5 levels):
  - "model": `#2d3044` at y=456 to `#36384d` at y=712 (gets lighter going down)
  - "puddle" and ripples: `#4da5c6` at y=462 to `#4698b9` at y=811 (gets darker going down)
- The source is itself a degraded trace: polygon facets, 1 to 3 px notches, and 1 px jogs. No off-the-shelf
  font matched the letters (best overlap was about 95%), so the geometry was fitted to the image instead.

## Geometry decisions

- Edges are robust, curvature-adaptive smoothing splines between detected corners, so notches and facets are
  ignored but tight turns (the p hook, ripple ends) are kept.
- Snapped to exact primitives wherever the data agreed within the source's noise (95% of points within 0.95 px):
  - straight stems and bars (axis-aligned when within 1 degree); shared baseline y=706.61 and ascender y=456.25 for "model"
  - circles: both teal d counters (r=39.50), teal d bowls (r=87.43), the u bowls, the m counters, one m arch, the teal e counter top
  - semicircular stem caps on the teal u, d, d, l
- The two teal d's are the same drawing in the source (they match within 0.26 px median), so they share one geometry.
- Corner rounding measured from the source: the square stem corners of "model" all use r=3.38 px (median of 15
  corners); the e corners use their individually measured radii; the ripple tips are blunt cuts like the source.

## Accuracy vs the source (rendered at 1x)

- Shape overlap (IoU at 50% coverage): navy 0.993, teal 0.990. The difference is the notches and jaggies that were removed.
- Fill color error inside the letters: mean 0.4 levels, max 2 levels (out of 255). Background identical.
- Renders the same in cairo and resvg (mean difference 0.03 levels).

## Rebuild

Needs Python 3.11+ with `numpy scipy scikit-image opencv-python-headless pillow cairosvg`, and Homebrew
`cairo` (the scripts set `DYLD_FALLBACK_LIBRARY_PATH=/opt/homebrew/lib`).

```sh
cd vectorize
python run2.py          # contours, corners, lines, circles, splines -> built2.pkl
python render3.py       # measures corner rounding against the source -> radii.json
python final.py ..      # writes the two SVGs one level up
```

The output is deterministic (a rebuild reproduced both SVGs byte for byte). Tunables live at the top of
`pipeline.py` (corner rejections, straight-run thresholds) and in `fit.py` (`LAM0`, `R0`: smoothing strength).
