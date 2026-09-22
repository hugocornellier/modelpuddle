import pickle
from pipeline import *
from scipy.spatial import cKDTree
def tang_at(C, k, end, X):
    e=C['elems'][k]
    if e.kind=='line': return e.line[1]
    if e.kind=='arc':
        v=X-e.center; t=np.array([-v[1],v[0]])/np.linalg.norm(v)
        # orient along travel: compare with data direction
        idx=e.idx; d=C['p'][idx[min(len(idx)-1,8)]]-C['p'][idx[0]] if end==0 else C['p'][idx[-1]]-C['p'][idx[-9]]
        return t if t@d>0 else -t
    cv=e.curve; u=np.array([0.0 if end==0 else cv.L]); d=cv(u,1)[0]; return d/np.linalg.norm(d)
def measure(B, render_png):
    im=load(); R=np.array(Image.open(render_png).convert('RGB')).astype(float)
    Ab,An=alphas(im); Rb,Rn=alphas(R)
    ts=cKDTree(np.vstack(contours(An)+contours(Ab))); tr=cKDTree(np.vstack(contours(Rn)+contours(Rb)))
    out={}
    for k,C in B.items():
        if 'pts' not in C: continue
        E=C['elems']; nE=len(E)
        for i in range(nE):
            if C['joints'][i]!='corner': continue
            X=C['pts'][i]; t1=tang_at(C,(i-1)%nE,1,X); t2=tang_at(C,i,0,X)
            alpha=np.degrees(np.arccos(np.clip(t1@t2,-1,1)))
            conv=(t1[0]*t2[1]-t1[1]*t2[0])  # sign of turn (y-down)
            ds_,_=ts.query(X); dr,_=tr.query(X); extra=ds_-dr
            den=1/np.cos(np.radians(alpha)/2)-1
            r=extra/den if den>1e-3 else 0
            out[(k,i)]=dict(X=X,alpha=alpha,turn=np.sign(conv),extra=extra,r=r)
    return out
if __name__=='__main__':
    B=pickle.load(open('built2.pkl','rb')); M=measure(B,'v3_render.png')
    for (k,i),m in M.items():
        orient=np.sign(area(B[k]['p']))
        print(f"{k:4s}#{i:<2d} ({m['X'][0]:7.1f},{m['X'][1]:6.1f}) turn {m['alpha']:6.1f} {'convex ' if m['turn']*orient>0 else 'concave'} extra {m['extra']:+.2f} r_est {m['r']:.2f}")
