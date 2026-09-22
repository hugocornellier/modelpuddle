import pickle, sys, json
from render import *
from cornermeas import measure
B=pickle.load(open('built2.pkl','rb'))
for k,C in B.items():
    if C.get('tips'): print('tips',k,{j:[np.round(P,2).tolist() for P in v] for j,v in C['tips'].items()})
# 1) sharp version to measure the source's corner rounding against
pn=[to_path3(C) for k,C in B.items() if k[0]=='n']; pb=[to_path3(C) for k,C in B.items() if k[0]=='b']
sharp=make_svg(pn,pb); open('v4_sharp.svg','w').write(sharp)
R,_=compare(sharp,'v4 sharp'); Image.fromarray(R.astype(np.uint8)).save('v4_sharp.png')
for C in B.values():   # measure() expects point joints
    if C.get('tips'):
        for j in C['tips']: C['_tip_pts']=C['pts'][j]; C['pts'][j]=C['pts'][j][0]
M=measure(B,'v4_sharp.png')
for C in B.values():
    if C.get('tips'):
        for j in C['tips']: C['pts'][j]=[C['pts'][j]]+C['tips'][j]
# 2) radii
def is_stem_corner(k,i):
    E=B[k]['elems']; nE=len(E); a,b=E[(i-1)%nE],E[i]
    ax=lambda e: e.kind=='line' and (abs(e.line[1][0])==1 or abs(e.line[1][1])==1)
    return k[0]=='n' and ax(a) and ax(b) and M[(k,i)]['turn']*np.sign(area(B[k]['p']))>0
classA=[m['r'] for (k,i),m in M.items() if is_stem_corner(k,i)]
rA=float(np.median(classA)); print(f'navy square-corner radius: median of {len(classA)} = {rA:.2f}')
pairs=[(('n5',0),('n5',1)),(('b6',0),('b6',1)),(('b0',0),('b2',0)),(('b0',1),('b2',1))]
rest={key:m['r'] for key,m in M.items()}
for a,b in pairs:
    if a in rest and b in rest: rest[a]=rest[b]=(rest[a]+rest[b])/2
radii={}
for (k,i),m in M.items():
    if i in B[k].get('tipset',()): continue
    conv=m['turn']*np.sign(area(B[k]['p']))>0
    if is_stem_corner(k,i): r=rA
    elif rest[(k,i)]>=1.0: r=rest[(k,i)]
    else: continue
    radii.setdefault(k,{})[i]=r
for k,v in radii.items(): print(' fillets',k,{i:round(r,2) for i,r in v.items()})
json.dump({k:{str(i):r for i,r in v.items()} for k,v in radii.items()},open('radii.json','w'))
pn=[to_path3(C,radii.get(k)) for k,C in B.items() if k[0]=='n']; pb=[to_path3(C,radii.get(k)) for k,C in B.items() if k[0]=='b']
svg=make_svg(pn,pb); open('v4.svg','w').write(svg); print('svg bytes',len(svg))
R,_=compare(svg,'v4'); Image.fromarray(R.astype(np.uint8)).save('v4_render.png')
