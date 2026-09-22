from pipeline import *
import pickle, time
im=load(); Ab,An=alphas(im); CS={'n':contours(An),'b':contours(Ab)}
keys=[f'n{i}' for i in range(len(CS['n']))]+[f'b{i}' for i in range(len(CS['b']))]
t0=time.time(); built={}
for k in keys:
    C=build(k,CS[k[0]][int(k[1:])]); fit_lines(C); built[k]=C
    print(k,''.join({'line':'L','curve':'C','closed':'O'}[e.kind] for e in C['elems']), ''.join({'corner':'x','g1':'~',None:'.'}[j] for j in C['joints']))
for col in 'nb':
    H=[(C,e) for k,C in built.items() if k[0]==col for e in C['elems'] if e.kind=='line' and e.line[1][1]==0]
    ys=sorted(H,key=lambda t:t[1].line[0][1]); groups=[]
    for C,e in ys:
        if groups and e.line[0][1]-groups[-1][-1][1].line[0][1]<0.6: groups[-1].append((C,e))
        else: groups.append([(C,e)])
    for g in groups:
        if len(g)<2: continue
        wts=np.array([len(e.idx) for _,e in g]); y=np.array([e.line[0][1] for _,e in g]); ym=(wts*y).sum()/wts.sum()
        for _,e in g: e.line[0]=np.array([e.line[0][0],ym])
log=[]
for k in keys: solve_prims(built[k],log)
for l in log: print('  arc test',l[0],'#',l[1],l[2],f'r={l[3]:.2f} p95={l[4]:.3f}', 'ARC' if l[5] else 'spline')
# the two teal d's are the same drawing: average their primitives
SH=np.array([190.89,0.0])
for a,b in [('b2','b0'),('b7','b8')]:
    A,B=built[a],built[b]; ka=[e.kind for e in A['elems']]; kb=[e.kind for e in B['elems']]
    # align element order by rotation
    rot=None
    for r in range(len(kb)):
        if kb[r:]+kb[:r]==ka and all(np.allclose(A['joints'][i]=='corner',B['joints'][(i+r)%len(kb)]=='corner') for i in range(len(ka))):
            # check geometric correspondence of first element
            ea,eb=A['elems'][0],B['elems'][r]
            if np.linalg.norm(A['p'][ea.idx].mean(0)+SH-B['p'][eb.idx].mean(0))<15: rot=r; break
    print('copy pair',a,b,ka,kb,'rot',rot)
    if rot is None:
        # structures differ only by arc/curve choice: refit those elements on the pooled data
        kinds=lambda K:['x' if k in('arc','curve') else k for k in K]
        for r_ in range(len(kb)):
            if kinds(kb[r_:]+kb[:r_])==kinds(ka): rot=r_; break
        if rot is not None:
            nA=len(ka)
            for i,ea in enumerate(A['elems']):
                eb=B['elems'][(i+rot)%nA]
                if ea.kind==eb.kind and ea.kind!='curve': continue
                q=np.vstack([elem_data(A,i),elem_data(B,(i+rot)%nA)-SH])
                la,lb=A['elems'][(i-1)%nA],A['elems'][(i+1)%nA]
                mode=getattr(ea,'mode',None) or getattr(eb,'mode',None)
                if mode=='cap': fit=circle_cap(q,la.line,lb.line)
                elif mode=='tan0': fit=circle_tangent(q,la.line,q[len(q)//2])
                elif mode=='tan1': fit=circle_tangent(q,lb.line,q[len(q)//2])
                else: fit=circle_free(q)
                ok=(ea.kind=='arc' or eb.kind=='arc') and np.mean(np.abs(fit[2])<1.25)>=0.9; print('   pooled circle elem',i,mode,f'r={fit[1]:.2f}','inl',round(np.mean(np.abs(fit[2])<1.25),3),ok)
                if ok:
                    for e_,sh in((ea,0),(eb,SH)): e_.kind='arc'; e_.center=fit[0]+sh; e_.r=fit[1]
            ka=[e.kind for e in A['elems']]; kb=[e.kind for e in B['elems']]
            print('   now',ka,kb)
    if rot is None or any(k=='curve' for k in ka): print('  !! not averaged'); continue
    for i,ea in enumerate(A['elems']):
        eb=B['elems'][(i+rot)%len(kb)]
        if ea.kind=='line':
            m=(ea.line[0]+eb.line[0]-SH)/2
            # project both onto common direction
            d=ea.line[1]; ea.line=[m,d]; eb.line=[m+SH,d]
        elif ea.kind in('arc','circle'):
            c=(ea.center+eb.center-SH)/2; r=(ea.r+eb.r)/2
            print(f'   {ea.kind} r {ea.r:.2f}/{eb.r:.2f} -> {r:.2f}; centre diff {np.round(ea.center+SH-eb.center,2)}')
            ea.center,ea.r=c,r; eb.center,eb.r=c+SH,r
for k in keys: solve_joints(built[k])
print('time',round(time.time()-t0,1))
pickle.dump(built,open('built2.pkl','wb'))
