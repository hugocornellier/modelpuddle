"""Write the final ModelPuddle logo SVGs from the fitted geometry (built2.pkl + radii.json)."""
import pickle, json, sys, os
from render import *
OUT = sys.argv[1] if len(sys.argv) > 1 else '.'
B = pickle.load(open('built2.pkl', 'rb'))
radii = {k: {int(i): r for i, r in v.items()} for k, v in json.load(open('radii.json')).items()}
d = {k: to_path3(C, radii.get(k)) for k, C in B.items()}
GLYPHS = [  # (id, gradient, contours) in reading order
    ('m', 'navy', ['n3']), ('o', 'navy', ['n2', 'n6']), ('d', 'navy', ['n0', 'n7']), ('e', 'navy', ['n4', 'n5']), ('l', 'navy', ['n1']),
    ('p', 'teal', ['b3']), ('ripples', 'teal', ['b9', 'b10']), ('u', 'teal', ['b5']), ('d-1', 'teal', ['b2', 'b7']),
    ('d-2', 'teal', ['b0', 'b8']), ('l-2', 'teal', ['b1']), ('e-2', 'teal', ['b4', 'b6'])]
assert sorted(sum((g[2] for g in GLYPHS), [])) == sorted(B.keys())
cx = [np.mean([B[k]['p'][:, 0].mean() for k in g[2]]) for g in GLYPHS]
assert cx[:5] == sorted(cx[:5]) and [cx[5]] + cx[7:] == sorted([cx[5]] + cx[7:]), cx
def svg(vb, bg):
    x, y, w, h = vb
    s = [f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{x:g} {y:g} {w:g} {h:g}" width="{w:g}" height="{h:g}" role="img" aria-label="ModelPuddle">',
         '<defs>' + grad('navy', NAVY0, NAVY1, 456, 712) + grad('teal', BLUE0, BLUE1, 462, 811) + '</defs>']
    if bg: s.append(f'<rect x="{x:g}" y="{y:g}" width="{w:g}" height="{h:g}" fill="#ffffff"/>')
    for col in ('navy', 'teal'):
        s.append(f'<g id="{"model" if col == "navy" else "puddle"}" fill="url(#{col})" fill-rule="evenodd">')
        for gid, c, ks in GLYPHS:
            if c == col: s.append(f'<path id="{gid}" d="{"".join(d[k] for k in ks)}"/>')
        s.append('</g>')
    return '\n'.join(s + ['</svg>']) + '\n'
full = svg((0, 0, 2062, 1310), True)
# tight bounds from a 4x render of the ink
R = raster(svg((0, 0, 2062, 1310), True).replace('fill="url(#navy)"', 'fill="#000"').replace('fill="url(#teal)"', 'fill="#000"'), 4)
ys, xs = np.where(R.mean(-1) < 250)
x0, x1, y0, y1 = xs.min() / 4, (xs.max() + 1) / 4, ys.min() / 4, (ys.max() + 1) / 4
x0, y0, x1, y1 = np.floor(x0), np.floor(y0), np.ceil(x1), np.ceil(y1)
tight = svg((x0, y0, x1 - x0, y1 - y0), False)
os.makedirs(OUT, exist_ok=True)
open(os.path.join(OUT, 'modelpuddle-logo.svg'), 'w').write(tight)
open(os.path.join(OUT, 'modelpuddle-logo-canvas.svg'), 'w').write(full)
print('tight viewBox', x0, y0, x1 - x0, y1 - y0, ' bytes', len(tight), len(full))
compare(full, 'final canvas')
