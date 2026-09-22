from geo import *
def net_turn(a, w, tot):
    n=len(a); s=np.sign(tot)
    ext=np.r_[a[-w:]-2*np.pi*s, a, a[:w]+2*np.pi*s]
    return (ext[2*w:]-ext[:-2*w])*s
def corner_candidates(p, ds, sig=0.5):
    ps=smooth_closed(p, sig/ds)
    a=tangent_angle(ps); tot=a[-1]-a[0]
    t15=net_turn(a,int(1.5/ds),tot); t3=net_turn(a,int(3/ds),tot); t8=net_turn(a,int(8/ds),tot)
    n=len(p); w=int(3/ds); cand=[]
    for i in range(n):
        if abs(t3[i])>=np.deg2rad(35) and abs(t3[i])==np.abs(t3[np.arange(i-w,i+w+1)%n]).max():
            conc=abs(t15[i])/abs(t3[i]); keep=abs(t8[i])/abs(t3[i])
            if conc>0.62 and keep>0.75 and np.sign(t8[i])==np.sign(t3[i]):
                if not cand or (i-cand[-1])>w: cand.append(i)
    return cand, t3

def perm_candidates(p,ds,thr=25):
    ps=smooth_closed(p,0.5/ds); a=tangent_angle(ps); tot=a[-1]-a[0]
    t3=net_turn(a,int(3/ds),tot); t8=net_turn(a,int(8/ds),tot)
    n=len(p); w=int(3/ds); cand=[]
    for i in range(n):
        if abs(t3[i])>=np.deg2rad(thr) and abs(t3[i])==np.abs(t3[np.arange(i-w,i+w+1)%n]).max():
            if not cand or (i-cand[-1])>w: cand.append(i)
    return cand,t3,t8
def select_corners(p,ds,t8min=60,merge=6,remove=()):
    cand,t3,t8=perm_candidates(p,ds)
    sel=[i for i in cand if abs(t8[i])>=np.deg2rad(t8min)]
    n=len(p); groups=[]
    for i in sel:
        if groups and (i-groups[-1][-1])*ds<merge: groups[-1].append(i)
        else: groups.append([i])
    if len(groups)>1 and (groups[0][0]+n-groups[-1][-1])*ds<merge: groups[0]=groups[-1]+groups[0]; groups.pop()
    out=[]
    for g in groups:
        i=max(g,key=lambda j:abs(t8[j]))
        if any(np.hypot(*(p[i]-np.array(r)))<4 for r in remove): continue
        out.append(i)
    return sorted(out)
