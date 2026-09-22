from fit import *
from corners import select_corners

# corner candidates rejected on inspection (notches, and tight-but-smooth turns)
REMOVE = {'n4': [(867, 659)], 'n5': [(860, 579)], 'b3': [(1159, 574), (1152, 572)],
          'b9': [(986, 727), (985, 736), (1130, 733), (1149, 743)], 'b10': [(1196, 747)]}
EX_CORNER = 1.5      # px of data ignored next to a corner (anti-alias rounding zone)
RUN_WIN = 40.0       # px window used to detect straight runs
RUN_TOL = 0.22       # px robust rms for a window to count as straight
AXIS_SNAP = 1.0      # degrees
NO_LINES = {'b9', 'b10'}   # ripples are pure curves
SHORT = 8.0          # px: pieces shorter than this between corners are straight

def circ(i, j, n):
    return np.arange(i, j + (n if j <= i else 0) + 1) % n

def piece_straight(q):
    mu, d, r = fit_line(q, c_rob=0.8)
    return len(q) * 0.25 > 30 and np.abs(r).max() < 2.0

def window_straight(q):
    mu, d, r = fit_line(q, c_rob=0.8)
    inl = np.abs(r) < 0.8
    return inl.mean() > 0.9 and np.sqrt(np.mean(r[inl] ** 2)) < RUN_TOL

def straight_runs(q, ds, closed):
    """runs of indices (into q) where the data is straight over >= RUN_WIN px"""
    n = len(q); w = int(RUN_WIN / ds); st = int(1 / ds)
    if n < w: return []
    starts = range(0, n if closed else n - w, st)
    ok = np.zeros(n, bool)
    for s in starts:
        idx = np.arange(s, s + w + 1) % n if closed else np.arange(s, s + w + 1)
        if window_straight(q[idx]): ok[idx] = True
    if not ok.any(): return []
    if closed and ok.all(): return [(0, n - 1)]
    runs = []; i = 0
    if closed:
        # rotate so that we start on a False
        off = int(np.argmin(ok)); okr = np.roll(ok, -off)
    else: off = 0; okr = ok
    while i < n:
        if okr[i]:
            j = i
            while j + 1 < n and okr[j + 1]: j += 1
            runs.append(((i + off) % n, (j + off) % n)); i = j + 1
        else: i += 1
    return runs

class Elem:
    def __init__(s, kind, idx): s.kind, s.idx = kind, idx; s.line = None; s.curve = None

def build(key, c):
    p, ds = resample(c); n = len(p)
    corners = select_corners(p, ds, remove=REMOVE.get(key, ()))
    elems, joints = [], []   # joints[k] sits between elems[k-1] and elems[k]
    pieces = [(corners[k], corners[(k + 1) % len(corners)]) for k in range(len(corners))] if corners else [None]
    for pc in pieces:
        if pc is None: idx = np.arange(n); closed = True
        else: idx = circ(pc[0], pc[1], n); closed = False
        q = p[idx]; Lp = len(idx) * ds
        ex = int(EX_CORNER / ds)
        if not closed and (Lp < SHORT or (key not in NO_LINES and len(idx) > 2 * ex + 8 and (window_straight(q[ex:-ex]) or piece_straight(q[ex:-ex])))):
            joints.append('corner'); elems.append(Elem('line', idx)); continue
        runs = [] if key in NO_LINES else straight_runs(q, ds, closed)
        if not closed: joints.append('corner')
        if not runs:
            elems.append(Elem('closed' if closed else 'curve', idx))
            if closed: joints.append(None)
            continue
        # snap runs that nearly reach a corner onto it; shrink the others (transition zone)
        sh = int(1.5 / ds); near = int(12.0 / ds); segs = []
        for (a, b) in runs:
            if closed: segs.append([a + sh, b - sh if b >= a else b - sh + len(q)]); continue
            a2 = 0 if a <= near else a + sh; b2 = len(q) - 1 if b >= len(q) - 1 - near else b - sh
            if b2 - a2 > int(8 / ds): segs.append([a2, b2])
        if not segs:
            elems.append(Elem('closed' if closed else 'curve', idx))
            if closed: joints.append(None)
            continue
        if closed:
            m = len(q); segs = [(a % m, b % m) for a, b in segs]
            # elements: line, curve, line, curve ... around the loop
            for k, (a, b) in enumerate(segs):
                a1, b1 = segs[(k + 1) % len(segs)]
                elems.append(Elem('line', idx[circ(a, b, m)])); joints.append('g1')
                elems.append(Elem('curve', idx[circ(b, a1, m)])); joints.append('g1')
            continue
        cur = 0; first = True
        for (a, b) in segs:
            if a > cur:
                if not first: joints.append('g1')
                elems.append(Elem('curve', idx[cur:a + 1])); first = False
            if not first: joints.append('g1')
            elems.append(Elem('line', idx[a:b + 1])); first = False
            cur = b
        if cur < len(q) - 1:
            joints.append('g1'); elems.append(Elem('curve', idx[cur:]))
    # joints list: for cornered contours joints[k] precedes elems[k]
    if corners:
        J = []; k = 0
        # rebuild: each piece started with a 'corner' joint followed by its elems joined by g1
        J = joints
    else:
        J = joints[-1:] + joints[:-1] if joints and joints[0] is not None else joints
    return dict(key=key, p=p, ds=ds, corners=corners, elems=elems, joints=J)

def elem_data(C, k):
    """data of element k with EX_CORNER trimmed next to corners"""
    e = C['elems'][k]; p, ds = C['p'], C['ds']; ex = int(EX_CORNER / ds)
    idx = e.idx; nE = len(C['elems'])
    j0 = C['joints'][k]; j1 = C['joints'][(k + 1) % nE]
    a = ex if j0 == 'corner' else 0; b = len(idx) - (ex if j1 == 'corner' else 0)
    if e.kind == 'line' and len(idx) * ds < SHORT:
        a, b = min(a, int(0.75 / ds)), max(b, len(idx) - int(0.75 / ds))
    return p[idx[a:b]] if b - a >= 4 else p[idx]

def fit_lines(C):
    for k, e in enumerate(C['elems']):
        if e.kind != 'line': continue
        q = elem_data(C, k); mu, d, r = fit_line(q)
        ang = np.degrees(np.arctan2(d[1], d[0])) % 180
        if min(ang, 180 - ang) < AXIS_SNAP: d = np.array([np.sign(d[0]) or 1.0, 0.0])
        elif abs(ang - 90) < AXIS_SNAP: d = np.array([0.0, np.sign(d[1]) or 1.0])
        e.line = [mu, d]

def ray_end(C, k, end):
    e = C['elems'][k]
    if e.kind == 'line': return e.line[0], e.line[1]
    cv = e.pre
    if end == 1: return cv(np.array([cv.L]))[0], cv(np.array([cv.L]), 1)[0]
    return cv(np.array([0.0]))[0], cv(np.array([0.0]), 1)[0]

def solve(C):
    E = C['elems']; nE = len(E); p = C['p']
    if nE == 1 and E[0].kind == 'closed':
        E[0].curve = fit_adaptive(p, periodic=True); return
    for k, e in enumerate(E):
        if e.kind == 'curve': e.pre = fit_adaptive(elem_data(C, k))
    # corner points
    C['pts'] = [None] * nE
    for k in range(nE):
        if C['joints'][k] != 'corner': continue
        P, d = ray_end(C, (k - 1) % nE, 1); Q, f = ray_end(C, k, 0)
        X = intersect(P, d / np.linalg.norm(d), Q, f / np.linalg.norm(f))
        guess = p[E[k].idx[0]]
        if X is None or np.linalg.norm(X - guess) > 6: X = guess
        C['pts'][k] = X
    for k, e in enumerate(E):
        if e.kind != 'curve': continue
        kw = {}
        j0, j1 = C['joints'][k], C['joints'][(k + 1) % nE]
        q = elem_data(C, k)
        if j0 == 'corner': kw['A'] = C['pts'][k]
        else:
            mu, d = E[(k - 1) % nE].line; kw['slideA'] = (mu + ((q[0] - mu) @ d) * d, d)
        if j1 == 'corner': kw['B'] = C['pts'][(k + 1) % nE]
        else:
            mu, d = E[(k + 1) % nE].line; kw['slideB'] = (mu + ((q[-1] - mu) @ d) * d, d)
        e.curve = fit_adaptive(q, **kw)
        e.kw = kw
    # g1 joint points come from the fitted curve ends
    for k in range(nE):
        if C['joints'][k] != 'g1': continue
        prev, nxt = E[(k - 1) % nE], E[k]
        if nxt.kind == 'curve': C['pts'][k] = nxt.curve(np.array([0.0]))[0]
        else: C['pts'][k] = prev.curve(np.array([prev.curve.L]))[0]

def curve_beziers(cv, closed=False, tol=0.04):
    u, S = cv.sample(0.25)
    T = cv(u, 1); T /= np.linalg.norm(T, axis=1)[:, None]
    if closed:
        S = np.vstack([S, S[:1]]); T = np.vstack([T, T[:1]])
    return to_beziers(S, T, tol)

def to_path(C, dx=0.0, dy=0.0, prec=2):
    f = lambda P: f'{P[0] + dx:.{prec}f} {P[1] + dy:.{prec}f}'
    E = C['elems']
    if len(E) == 1 and E[0].kind == 'closed':
        bs = curve_beziers(E[0].curve, closed=True)
        return 'M' + f(bs[0][0]) + ''.join('C' + f(b[1]) + ' ' + f(b[2]) + ' ' + f(b[3]) for b in bs) + 'Z'
    out = 'M' + f(C['pts'][0]); nE = len(E)
    for k, e in enumerate(E):
        end = C['pts'][(k + 1) % nE]
        if e.kind == 'line': out += 'L' + f(end)
        else:
            for b in curve_beziers(e.curve): out += 'C' + f(b[1]) + ' ' + f(b[2]) + ' ' + f(b[3])
    return out + 'Z'

# ====================================================================== arcs
from scipy.optimize import least_squares

def circle_free(q, c=1.0):
    w = np.ones(len(q))
    for _ in range(12):
        A = np.c_[2 * q, np.ones(len(q))]; b = (q ** 2).sum(1)
        sol = np.linalg.lstsq(A * np.sqrt(w[:, None]), b * np.sqrt(w), rcond=None)[0]
        cx, cy = sol[:2]; r = np.sqrt(sol[2] + cx ** 2 + cy ** 2)
        res = np.hypot(q[:, 0] - cx, q[:, 1] - cy) - r; w = tukey(np.abs(res), c) + 1e-6
    return np.array([cx, cy]), r, res

def circle_cap(q, la, lb):
    """semicircle joining antiparallel lines la -> lb (centre on the axis, r = half gap)"""
    (Pa, da), (Pb, db) = la, lb
    n = np.array([-da[1], da[0]]); gap = (Pb - Pa) @ n; r = abs(gap) / 2
    axis0 = Pa + n * gap / 2
    f = lambda t: np.hypot(*(q - (axis0 + t[0] * da)).T) - r
    t0 = ((q - axis0) @ da).mean()
    sol = least_squares(f, [t0], loss='soft_l1', f_scale=0.5)
    return axis0 + sol.x[0] * da, r, f(sol.x)

def circle_tangent(q, line, side_pt):
    """circle tangent to a line (free radius and position along it)"""
    P, d = line; n = np.array([-d[1], d[0]])
    if (side_pt - P) @ n < 0: n = -n
    def f(x):
        c = P + x[0] * d + x[1] * n; return np.hypot(*(q - c).T) - x[1]
    c0, r0, _ = circle_free(q)
    sol = least_squares(f, [(c0 - P) @ d, max(r0, 1.0)], loss='soft_l1', f_scale=0.5)
    return P + sol.x[0] * d + sol.x[1] * n, sol.x[1], f(sol.x)

def good_circle(res, inl_min=0.97, p95_max=0.95, max_max=1.15):
    inl = np.abs(res) < 1.25
    return inl.mean() >= inl_min and np.percentile(np.abs(res), 95) <= p95_max and np.abs(res[inl]).max() <= max_max

def line_circle(P, d, c, r, guess):
    f = P - c; b = f @ d; disc = b * b - (f @ f - r * r)
    if disc < 0: return None
    s = np.sqrt(disc); cands = [P + (-b - s) * d, P + (-b + s) * d]
    return min(cands, key=lambda X: np.linalg.norm(X - guess))

def circle_circle(c1, r1, c2, r2, guess):
    d = np.linalg.norm(c2 - c1)
    if d < 1e-9 or d > r1 + r2 or d < abs(r1 - r2): return None
    a = (r1 * r1 - r2 * r2 + d * d) / (2 * d); h = np.sqrt(max(r1 * r1 - a * a, 0))
    m = c1 + a * (c2 - c1) / d; perp = np.array([-(c2 - c1)[1], (c2 - c1)[0]]) / d
    return min([m + h * perp, m - h * perp], key=lambda X: np.linalg.norm(X - guess))

def prim(C, k, end):
    """geometric primitive of element k for intersection purposes"""
    e = C['elems'][k]
    if e.kind == 'line': return ('line', e.line[0], e.line[1])
    if e.kind == 'arc': return ('circle', e.center, e.r)
    P, d = ray_end(C, k, end); return ('line', P, d / np.linalg.norm(d))

def meet(a, b, guess):
    if a[0] == 'line' and b[0] == 'line': return intersect(a[1], a[2], b[1], b[2])
    if a[0] == 'line': return line_circle(a[1], a[2], b[1], b[2], guess)
    if b[0] == 'line': return line_circle(b[1], b[2], a[1], a[2], guess)
    return circle_circle(a[1], a[2], b[1], b[2], guess)

def solve_prims(C, log=None):
    """phase 1: pre-fit splines, then snap curve elements to circles where the data allows"""
    E = C['elems']; nE = len(E); p = C['p']
    if nE == 1 and E[0].kind == 'closed':
        c, r, res = circle_free(p)
        ok = good_circle(res)
        if ok: E[0].kind = 'circle'; E[0].center, E[0].r = c, r
        else: E[0].curve = fit_adaptive(p, periodic=True)
        if log is not None: log.append((C['key'], 0, 'closed', r, np.percentile(np.abs(res), 95), ok))
        return
    for k, e in enumerate(E):
        if e.kind != 'curve': continue
        q = elem_data(C, k); e.pre = fit_adaptive(q)
        j0, j1 = C['joints'][k], C['joints'][(k + 1) % nE]
        a, b = E[(k - 1) % nE], E[(k + 1) % nE]
        fit = None
        if j0 == 'g1' and j1 == 'g1' and a.kind == 'line' and b.kind == 'line' and a.line[1] @ b.line[1] < -0.9999:
            fit = circle_cap(q, a.line, b.line); mode = 'cap'
        elif j0 == 'g1' and j1 == 'corner' and a.kind == 'line':
            fit = circle_tangent(q, a.line, q[len(q) // 2]); mode = 'tan0'
        elif j0 == 'corner' and j1 == 'g1' and b.kind == 'line':
            fit = circle_tangent(q, b.line, q[len(q) // 2]); mode = 'tan1'
        elif j0 == 'corner' and j1 == 'corner':
            fit = circle_free(q); mode = 'free'
        if fit is not None:
            c, r, res = fit; ok = good_circle(res)
            if log is not None: log.append((C['key'], k, mode, r, np.percentile(np.abs(res), 95), ok))
            e.mode = mode
            if ok: e.kind = 'arc'; e.center, e.r = c, r; e.mode = mode

def solve_joints(C):
    """phase 2: corner points by exact intersection, then splines with fixed/sliding ends"""
    E = C['elems']; nE = len(E); p = C['p']
    if nE == 1 and E[0].kind in ('closed', 'circle'): return
    C['pts'] = [None] * nE
    for k in range(nE):
        if C['joints'][k] != 'corner': continue
        guess = p[E[k].idx[0]]
        X = meet(prim(C, (k - 1) % nE, 1), prim(C, k, 0), guess)
        if X is None or np.linalg.norm(X - guess) > 6: X = guess
        C['pts'][k] = X
    # tangent points between lines and arcs
    for k in range(nE):
        if C['joints'][k] != 'g1': continue
        a, b = E[(k - 1) % nE], E[k]
        la, arc = (a, b) if a.kind == 'line' else (b, a)
        if arc.kind == 'arc':
            P, d = la.line; C['pts'][k] = P + ((arc.center - P) @ d) * d
    # tips: sharp convex turns between two curves are fitted with free ends and cut later
    orient = np.sign(area(p)); tips = set()
    for k in range(nE):
        if C['joints'][k] != 'corner': continue
        a, b = E[(k - 1) % nE], E[k]
        if a.kind != 'curve' or b.kind != 'curve': continue
        _, t1 = ray_end(C, (k - 1) % nE, 1); _, t2 = ray_end(C, k, 0)
        t1 = t1 / np.linalg.norm(t1); t2 = t2 / np.linalg.norm(t2)
        al = np.degrees(np.arccos(np.clip(t1 @ t2, -1, 1))); cr = t1[0] * t2[1] - t1[1] * t2[0]
        if al > TIP_TURN and cr * orient > 0: tips.add(k)
    C['tipset'] = tips
    for k, e in enumerate(E):
        if e.kind != 'curve': continue
        kw = {}; j0, j1 = C['joints'][k], C['joints'][(k + 1) % nE]; q = elem_data(C, k)
        if k in tips: pass
        elif j0 == 'corner': kw['A'] = C['pts'][k]
        else:
            mu, d = E[(k - 1) % nE].line; kw['slideA'] = (mu + ((q[0] - mu) @ d) * d, d)
        if (k + 1) % nE in tips: pass
        elif j1 == 'corner': kw['B'] = C['pts'][(k + 1) % nE]
        else:
            mu, d = E[(k + 1) % nE].line; kw['slideB'] = (mu + ((q[-1] - mu) @ d) * d, d)
        e.curve = fit_adaptive(q, **kw)
    C['tips'] = {}
    for k in tips:
        a, b = E[(k - 1) % nE], E[k]; X = C['pts'][k]
        E1 = a.curve(np.array([a.curve.L]))[0]; t1 = a.curve(np.array([a.curve.L]), 1)[0]; t1 /= np.linalg.norm(t1)
        S2 = b.curve(np.array([0.0]))[0]; t2 = b.curve(np.array([0.0]), 1)[0]; t2 /= np.linalg.norm(t2)
        bo = t1 - t2; bo /= np.linalg.norm(bo)
        near = p[np.linalg.norm(p - X, axis=1) < 10]; es = ((near - X) @ bo).max()
        s1 = (es - (E1 - X) @ bo) / max(t1 @ bo, 0.05); s2 = (es - (S2 - X) @ bo) / max(-t2 @ bo, 0.05)
        P1 = E1 + max(s1, 0) * t1; P2 = S2 - max(s2, 0) * t2
        I = intersect(E1, t1, S2, -t2)
        if I is not None and (I - X) @ bo < es and (I - E1) @ t1 > 0 and (I - S2) @ (-t2) > 0: pts = [I, S2]
        else: pts = [P1, P2, S2]
        C['tips'][k] = pts; C['pts'][k] = [E1] + pts
    for k in range(nE):
        if C['joints'][k] != 'g1' or C['pts'][k] is not None: continue
        prev, nxt = E[(k - 1) % nE], E[k]
        if nxt.kind == 'curve': C['pts'][k] = nxt.curve(np.array([0.0]))[0]
        else: C['pts'][k] = prev.curve(np.array([prev.curve.L]))[0]

def arc_cmds(c, r, P, Q, data_mid, f):
    """SVG arc(s) from P to Q around c, passing on the side of data_mid"""
    ang = lambda X: np.arctan2(X[1] - c[1], X[0] - c[0])
    a0, a1, am = ang(P), ang(Q), ang(data_mid)
    ccw = np.mod(a1 - a0, 2 * np.pi)                 # span going in +angle direction
    pos = np.mod(am - a0, 2 * np.pi) < ccw           # does +angle direction pass data_mid?
    span = ccw if pos else 2 * np.pi - ccw
    sweep = 1 if pos else 0
    n = int(np.ceil(span / np.deg2rad(120))); out = ''
    for i in range(1, n + 1):
        t = a0 + (span * i / n) * (1 if pos else -1)
        X = Q if i == n else c + r * np.array([np.cos(t), np.sin(t)])
        out += f'A{r:.3f} {r:.3f} 0 0 {sweep} ' + f(X)
    return out

def to_path2(C, dx=0.0, dy=0.0, prec=2):
    f = lambda P: f'{P[0] + dx:.{prec}f} {P[1] + dy:.{prec}f}'
    E = C['elems']
    if len(E) == 1 and E[0].kind == 'circle':
        c, r = E[0].center, E[0].r
        # keep orientation of the data (holes vs outer) irrelevant under evenodd
        P = c + [r, 0]; Q = c - [r, 0]
        return 'M' + f(P) + f'A{r:.3f} {r:.3f} 0 0 1 ' + f(Q) + f'A{r:.3f} {r:.3f} 0 0 1 ' + f(P) + 'Z'
    if len(E) == 1 and E[0].kind == 'closed':
        bs = curve_beziers(E[0].curve, closed=True)
        return 'M' + f(bs[0][0]) + ''.join('C' + f(b[1]) + ' ' + f(b[2]) + ' ' + f(b[3]) for b in bs) + 'Z'
    out = 'M' + f(C['pts'][0]); nE = len(E)
    for k, e in enumerate(E):
        P, Q = C['pts'][k], C['pts'][(k + 1) % nE]
        if e.kind == 'line': out += 'L' + f(Q)
        elif e.kind == 'arc': out += arc_cmds(e.center, e.r, P, Q, C['p'][e.idx[len(e.idx) // 2]], f)
        else:
            for b in curve_beziers(e.curve): out += 'C' + f(b[1]) + ' ' + f(b[2]) + ' ' + f(b[3])
    return out + 'Z'

# ====================================================================== corner treatments
TIP_TURN = 125.0

def elem_geom(C, k):
    """start/end points and a sampler for element k (after solve_joints)"""
    E = C['elems']; nE = len(E); e = E[k]
    P = C['pts'][k]; Q = C['pts'][(k + 1) % nE]
    if isinstance(P, list): P = P[-1]
    if isinstance(Q, list): Q = Q[0]
    return e, P, Q

def elem_samples(C, k, step=0.1):
    """dense samples of element k from its start joint to its end joint, with unit tangents"""
    e, P, Q = elem_geom(C, k)
    if e.kind == 'line':
        L = np.linalg.norm(Q - P); n = max(2, int(L / step)); t = np.linspace(0, 1, n)[:, None]
        S = P + t * (Q - P); T = np.repeat(((Q - P) / L)[None], n, 0); return S, T
    if e.kind == 'arc':
        c, r = e.center, e.r; mid = C['p'][e.idx[len(e.idx) // 2]]
        ang = lambda X: np.arctan2(X[1] - c[1], X[0] - c[0])
        a0, a1, am = ang(P), ang(Q), ang(mid); ccw = np.mod(a1 - a0, 2 * np.pi)
        pos = np.mod(am - a0, 2 * np.pi) < ccw; span = ccw if pos else 2 * np.pi - ccw
        sgn = 1 if pos else -1; n = max(8, int(span * r / step)); th = a0 + sgn * span * np.linspace(0, 1, n)
        S = c + r * np.stack([np.cos(th), np.sin(th)], 1); T = sgn * np.stack([-np.sin(th), np.cos(th)], 1)
        S[0], S[-1] = P, Q; return S, T
    cv = e.curve; u, S = cv.sample(step); T = cv(u, 1); T /= np.linalg.norm(T, axis=1)[:, None]
    return S, T

def arclen(S): return np.r_[0, np.cumsum(np.linalg.norm(np.diff(S, axis=0), axis=1))]

def fillet_bez(T1, t1, T2, t2):
    a = np.arccos(np.clip(t1 @ t2, -1, 1)); chord = np.linalg.norm(T2 - T1)
    if a < 1e-4: return np.array([T1, T1 + (T2 - T1) / 3, T2 - (T2 - T1) / 3, T2])
    r = chord / (2 * np.sin(a / 2)); h = 4 / 3 * np.tan(a / 4) * r
    return np.array([T1, T1 + h * t1, T2 - h * t2, T2])

def finalize(C, radii):
    """radii: {corner joint index: r}. Returns path ops (list of ('M'|'L'|'C'|'A', data))."""
    E = C['elems']; nE = len(E)
    S = [elem_samples(C, k) for k in range(nE)]
    trim0 = [0.0] * nE; trim1 = [0.0] * nE; joins = [None] * nE
    for k, r in radii.items():
        a, b = (k - 1) % nE, k
        ta, tb = S[a][1][-1], S[b][1][0]
        al = np.arccos(np.clip(ta @ tb, -1, 1)); t = r * np.tan(al / 2)
        La, Lb = arclen(S[a][0])[-1], arclen(S[b][0])[-1]
        t = min(t, 0.45 * La, 0.45 * Lb)
        trim1[a] = t; trim0[b] = t; joins[k] = ('fillet', r)
    for k in range(nE):
        if joins[k] is None and C.get('tips', {}).get(k) is not None: joins[k] = ('tip', C['tips'][k])
    # cut the samples
    segs = []
    for k in range(nE):
        s, T = S[k]; L = arclen(s); m = (L >= trim0[k] - 1e-9) & (L <= L[-1] - trim1[k] + 1e-9)
        s2, T2 = s[m], T[m]
        if trim0[k] > 0:
            x = np.interp(trim0[k], L, s[:, 0]); y = np.interp(trim0[k], L, s[:, 1]); s2 = np.vstack([[x, y], s2]); T2 = np.vstack([T[m][:1], T2])
        if trim1[k] > 0:
            x = np.interp(L[-1] - trim1[k], L, s[:, 0]); y = np.interp(L[-1] - trim1[k], L, s[:, 1]); s2 = np.vstack([s2, [x, y]]); T2 = np.vstack([T2, T[m][-1:]])
        segs.append((s2, T2))
    ops = []
    def join_ops(k):
        j = joins[k]
        if j is None: return []
        a, b = (k - 1) % nE, k
        if j[0] == 'fillet':
            B = fillet_bez(segs[a][0][-1], segs[a][1][-1], segs[b][0][0], segs[b][1][0]); return [('C', B)]
        return [('L', P) for P in j[1]]
    start = segs[0][0][0]
    ops.append(('M', start))
    for k in range(nE):
        if k > 0: ops += join_ops(k)
        e = E[k]; s, T = segs[k]
        if e.kind == 'line': ops.append(('L', s[-1]))
        elif e.kind == 'arc':
            # emit as exact arc from trimmed start to trimmed end (same circle)
            ops.append(('A', (e.center, e.r, s[0], s[-1], s[len(s) // 2])))
        else:
            for B in to_beziers(s, T, 0.04): ops.append(('C', B))
    ops += join_ops(0)
    return ops

def ops_to_d(ops, dx=0.0, dy=0.0, prec=2):
    f = lambda P: f'{P[0] + dx:.{prec}f} {P[1] + dy:.{prec}f}'
    out = ''
    for op, v in ops:
        if op == 'M': out += 'M' + f(v)
        elif op == 'L': out += 'L' + f(v)
        elif op == 'C': out += 'C' + f(v[1]) + ' ' + f(v[2]) + ' ' + f(v[3])
        elif op == 'A': c, r, P, Q, mid = v; out += arc_cmds(c, r, P, Q, mid, f)
    return out + 'Z'

def to_path3(C, radii=None, dx=0.0, dy=0.0):
    E = C['elems']
    if len(E) == 1 and E[0].kind in ('circle', 'closed'): return to_path2(C, dx, dy)
    return ops_to_d(finalize(C, radii or {}), dx, dy)
