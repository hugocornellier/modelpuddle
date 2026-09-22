import pickle, os, sys
os.environ.setdefault('DYLD_FALLBACK_LIBRARY_PATH','/opt/homebrew/lib')
from pipeline import *
import cairosvg, io
def hexc(c): return '#%02x%02x%02x'%tuple(int(round(v)) for v in np.clip(c,0,255))
def grad(id,C0,C1,y0,y1):
    return (f'<linearGradient id="{id}" gradientUnits="userSpaceOnUse" x1="0" y1="{y0}" x2="0" y2="{y1}">'
            f'<stop offset="0" stop-color="{hexc(C0+C1*(y0-0.5))}"/><stop offset="1" stop-color="{hexc(C0+C1*(y1-0.5))}"/></linearGradient>')
def make_svg(paths_n, paths_b, vb=(0,0,2062,1310), bg=True):
    x,y,w,h=vb
    s=[f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{x} {y} {w} {h}" width="{w}" height="{h}">',
       '<defs>'+grad('navy',NAVY0,NAVY1,456,712)+grad('teal',BLUE0,BLUE1,462,811)+'</defs>']
    if bg: s.append(f'<rect x="{x}" y="{y}" width="{w}" height="{h}" fill="#ffffff"/>')
    s.append(f'<path fill="url(#navy)" fill-rule="evenodd" d="{"".join(paths_n)}"/>')
    s.append(f'<path fill="url(#teal)" fill-rule="evenodd" d="{"".join(paths_b)}"/>')
    s.append('</svg>')
    return '\n'.join(s)
def raster(svg, scale=1):
    png=cairosvg.svg2png(bytestring=svg.encode(),scale=scale)
    return np.array(Image.open(io.BytesIO(png)).convert('RGB')).astype(float)
def compare(svg, tag):
    im=load(); R=raster(svg)
    d=np.abs(R-im).max(-1)
    Ab,An=alphas(im); Rb,Rn=alphas(R)
    print(f'[{tag}] mean abs diff {np.abs(R-im).mean():.3f}  px>16: {(d>16).sum()}  px>64: {(d>64).sum()}  px>128: {(d>128).sum()}  max {d.max():.0f}')
    for nm,A,B in [('navy',An,Rn),('teal',Ab,Rb)]:
        a=A>=0.5; b=B>=0.5
        print(f'   {nm}: IoU {(a&b).sum()/(a|b).sum():.5f}  coverage diff {np.abs(A-B).sum():.0f} px-equiv of {A.sum():.0f}')
    return R,d
if __name__=='__main__':
    built=pickle.load(open('built.pkl','rb'))
    pn=[to_path(C) for k,C in built.items() if k[0]=='n']; pb=[to_path(C) for k,C in built.items() if k[0]=='b']
    svg=make_svg(pn,pb); open('v1.svg','w').write(svg)
    print('svg bytes',len(svg))
    R,d=compare(svg,'v1')
    Image.fromarray(np.clip(d*4,0,255).astype(np.uint8)).save('v1_diff.png')
    Image.fromarray(R.astype(np.uint8)).save('v1_render.png')
