import numpy as np
from scipy.interpolate import BSpline
from scipy.spatial import cKDTree
from geo import *

# ---------------------------------------------------------------- B-spline design
def open_knots(L, h):
    M = max(1, int(np.ceil(L / h))); hh = L / M
    return np.r_[[0.0] * 3, np.linspace(0, L, M + 1), [L] * 3], M + 3

def periodic_knots(L, h):
    M = max(4, int(np.ceil(L / h))); hh = L / M
    return np.arange(-3, M + 4) * hh, M

def design(u, knots, m, periodic=False, M=None):
    B = BSpline.design_matrix(u, knots, 3).toarray()
    if periodic:
        B[:, :3] += B[:, M:M + 3]; B = B[:, :M]
    return B

def diffmat(m, order=3, periodic=False):
    D = np.eye(m)
    for _ in range(order):
        D = (np.roll(D, -1, 0) - D) if periodic else (D[1:] - D[:-1])
    return D

class Curve:
    """cubic B-spline curve, open (clamped) or periodic"""
    def __init__(self, knots, cx, cy, L, periodic=False, M=None):
        self.knots, self.L, self.periodic, self.M = knots, L, periodic, M
        if periodic:
            cx = np.r_[cx, cx[:3]]; cy = np.r_[cy, cy[:3]]
        self.sx = BSpline(knots, cx, 3); self.sy = BSpline(knots, cy, 3)
    def __call__(self, u, nu=0):
        if self.periodic: u = np.mod(u, self.L)
        return np.stack([self.sx(u, nu), self.sy(u, nu)], -1)
    def sample(self, step=0.05):
        n = max(8, int(np.ceil(self.L / step)))
        u = np.linspace(0, self.L, n + (0 if self.periodic else 1), endpoint=not self.periodic)
        return u, self(u)

def project(curve, q, step=0.05):
    u, S = curve.sample(step)
    d, idx = cKDTree(S).query(q)
    return u[idx], d

def tukey(r, c):
    w = (1 - (r / c) ** 2) ** 2; w[r >= c] = 0; return w

# ---------------------------------------------------------------- constrained robust P-spline
def coef_pos(knots, m, periodic, L):
    # Greville abscissae: parameter location of each coefficient
    g = np.array([knots[i + 1:i + 4].mean() for i in range(len(knots) - 4)])
    return np.mod(g, L)[:m] if periodic else g[:m]

def lam_rows(lam, knots, m, nrows, periodic, L):
    if np.isscalar(lam): return np.full(nrows, float(lam))
    g = coef_pos(knots, m, periodic, L)
    # row k of the 3rd difference couples coefs k..k+3: evaluate lam at their centre
    idx = (np.arange(nrows)[:, None] + np.arange(4)[None]) % m
    return lam(np.mod(g[idx].mean(1), L) if not periodic else circ_mean(g[idx], L))

def circ_mean(g, L):
    a = g / L * 2 * np.pi
    return np.mod(np.arctan2(np.sin(a).mean(1), np.cos(a).mean(1)) / (2 * np.pi) * L, L)

def fit_curve(q, h=1.0, lam=50.0, periodic=False, A=None, B=None, slideA=None, slideB=None,
              iters=8, c_rob=1.0, u0=None, L=None):
    """q: data points (ordered). A/B: fixed end points. slideX=(P0, d): end slides on the
    line P0 + s d with tangent d (G1 joint to a straight piece)."""
    if u0 is None:
        seg = np.linalg.norm(np.diff(q, axis=0), axis=1); u0 = np.r_[0, np.cumsum(seg)]
        if periodic: L = u0[-1] + np.linalg.norm(q[-1] - q[0])
        else:
            pad0 = np.linalg.norm(q[0] - A) if A is not None else 0
            pad1 = np.linalg.norm(q[-1] - B) if B is not None else 0
            u0 = u0 + pad0; L = u0[-1] + pad1
    u = u0.copy(); w = np.ones(len(q))
    if periodic:
        knots, M = periodic_knots(L, h); m = M
    else:
        knots, m = open_knots(L, h); M = None
    D = diffmat(m, 3, periodic)
    # affine parametrisation c = T z + c0 over stacked [cx; cy]
    free = np.ones(2 * m, bool); cols = []; c0 = np.zeros(2 * m); extra = []
    def fix(i, P):
        free[i] = False; free[m + i] = False; c0[i] = P[0]; c0[m + i] = P[1]
    if not periodic:
        if A is not None: fix(0, A)
        if B is not None: fix(m - 1, B)
        for (end, sl) in ((0, slideA), (1, slideB)):
            if sl is None: continue
            P0, d = np.asarray(sl[0], float), np.asarray(sl[1], float)
            i0, i1 = (0, 1) if end == 0 else (m - 1, m - 2)
            s = 1.0 if end == 0 else -1.0
            free[[i0, m + i0, i1, m + i1]] = False
            c0[i0] = P0[0]; c0[m + i0] = P0[1]; c0[i1] = P0[0]; c0[m + i1] = P0[1]
            v1 = np.zeros(2 * m); v1[[i0, i1]] = d[0]; v1[[m + i0, m + i1]] = d[1]  # slide
            v2 = np.zeros(2 * m); v2[i1] = s * d[0]; v2[m + i1] = s * d[1]           # tangent length
            extra += [v1, v2]
    T = np.eye(2 * m)[:, free]
    if extra: T = np.hstack([T, np.stack(extra, 1)])
    curve = None
    for it in range(iters):
        Bm = design(u, knots, m, periodic, M)
        BB = np.zeros((2 * len(q), 2 * m)); BB[:len(q), :m] = Bm; BB[len(q):, m:] = Bm
        DD = np.zeros((2 * D.shape[0], 2 * m)); DD[:D.shape[0], :m] = D; DD[D.shape[0]:, m:] = D
        ww = np.r_[w, w]; y = np.r_[q[:, 0], q[:, 1]]
        Aw = BB @ T; rhs = y - BB @ c0
        lr = lam_rows(lam, knots, m, D.shape[0], periodic, L)
        lr = np.r_[lr, lr]
        DT = DD @ T
        H = Aw.T @ (ww[:, None] * Aw) + DT.T @ (lr[:, None] * DT) + 1e-9 * np.eye(T.shape[1])
        g = Aw.T @ (ww * rhs) - DT.T @ (lr * (DD @ c0))
        z = np.linalg.solve(H, g); c = T @ z + c0
        curve = Curve(knots, c[:m], c[m:], L, periodic, M)
        un, r = project(curve, q)
        if not periodic: un = np.clip(un, 0, L)
        u = un
        if it >= 2: w = tukey(r, c_rob)
    curve.resid = r; curve.w = w; curve.u = u
    return curve

# ---------------------------------------------------------------- lines
def fit_line(q, c_rob=0.8, iters=8):
    w = np.ones(len(q))
    for _ in range(iters):
        mu = (w[:, None] * q).sum(0) / w.sum(); X = (q - mu) * np.sqrt(w[:, None])
        _, _, vt = np.linalg.svd(X, full_matrices=False); d = vt[0]; nrm = np.array([-d[1], d[0]])
        r = (q - mu) @ nrm; w = tukey(np.abs(r), c_rob) + 1e-6
    if (q[-1] - q[0]) @ d < 0: d = -d
    return mu, d, r

def intersect(P, d, Q, e):
    M = np.array([d, -e]).T
    if abs(np.linalg.det(M)) < 1e-6: return None
    s, t = np.linalg.solve(M, Q - P); return P + s * d

# ---------------------------------------------------------------- Bezier conversion (Schneider)
def bez(P, t):
    t = t[:, None]; return ((1 - t) ** 3) * P[0] + 3 * ((1 - t) ** 2) * t * P[1] + 3 * (1 - t) * t * t * P[2] + t ** 3 * P[3]
def bez_d(P, t):
    t = t[:, None]; return 3 * ((1 - t) ** 2) * (P[1] - P[0]) + 6 * (1 - t) * t * (P[2] - P[1]) + 3 * t * t * (P[3] - P[2])
def bez_dd(P, t):
    t = t[:, None]; return 6 * (1 - t) * (P[2] - 2 * P[1] + P[0]) + 6 * t * (P[3] - 2 * P[2] + P[1])

def fit_bez_seg(pts, t1, t2, u):
    P0, P3 = pts[0], pts[-1]
    b = lambda k: None
    A1 = (3 * (1 - u) ** 2 * u)[:, None] * t1; A2 = (3 * (1 - u) * u ** 2)[:, None] * t2
    C = np.array([[np.sum(A1 * A1), np.sum(A1 * A2)], [np.sum(A1 * A2), np.sum(A2 * A2)]])
    base = bez(np.array([P0, P0, P3, P3]), u); X = np.array([np.sum(A1 * (pts - base)), np.sum(A2 * (pts - base))])
    try: a1, a2 = np.linalg.solve(C, X)
    except np.linalg.LinAlgError: a1 = a2 = -1
    dist = np.linalg.norm(P3 - P0)
    if a1 < 1e-3 * dist or a2 < 1e-3 * dist: a1 = a2 = dist / 3
    return np.array([P0, P0 + a1 * t1, P3 + a2 * t2, P3])

def reparam(P, pts, u):
    for _ in range(2):
        d = bez(P, u) - pts; d1 = bez_d(P, u); d2 = bez_dd(P, u)
        num = np.sum(d * d1, 1); den = np.sum(d1 * d1 + d * d2, 1)
        u = np.clip(u - np.where(np.abs(den) > 1e-12, num / den, 0), 0, 1)
    u[0], u[-1] = 0, 1
    return u

def to_beziers(S, tangents, tol=0.04):
    """S: dense samples of a smooth curve; tangents: unit tangent at every sample."""
    out = []
    def rec(i, j):
        pts = S[i:j + 1]; seg = np.linalg.norm(np.diff(pts, axis=0), axis=1)
        u = np.r_[0, np.cumsum(seg)]; u /= u[-1]
        t1 = tangents[i]; t2 = -tangents[j]
        for _ in range(6):
            P = fit_bez_seg(pts, t1, t2, u); u = reparam(P, pts, u)
        # error measured as distance from samples to the curve
        B = bez(P, np.linspace(0, 1, 400)); err, _ = cKDTree(B).query(pts)
        k = int(np.argmax(err))
        if err[k] <= tol or j - i < 6:
            out.append(P); return
        k = min(max(k, 3), len(pts) - 4)
        rec(i, i + k); rec(i + k, j)
    rec(0, len(S) - 1)
    return out

def curvature(cv, u):
    d1 = cv(u, 1); d2 = cv(u, 2)
    return (d1[:, 0] * d2[:, 1] - d1[:, 1] * d2[:, 0]) / np.linalg.norm(d1, axis=1) ** 3

LAM0, R0, RMIN, RMAX = 3e6, 95.0, 3.0, 200.0
def adaptive_lam(cv, periodic, lam0=None, win=4.0):
    lam0 = LAM0 if lam0 is None else lam0
    u = np.linspace(0, cv.L, max(16, int(cv.L / 0.25)), endpoint=not periodic)
    k = np.abs(curvature(cv, u)); du = u[1] - u[0]
    n = max(1, int(win / du)); ker = np.ones(2 * n + 1) / (2 * n + 1)
    kk = np.convolve(np.r_[k[-n:], k, k[:n]], ker, 'valid') if periodic else np.convolve(np.pad(k, n, mode='edge'), ker, 'valid')
    # use the max over a neighbourhood so tight turns are not over-smoothed at their edges
    kmax = np.array([kk[max(0, i - n):i + n + 1].max() for i in range(len(kk))]) if not periodic else \
        np.array([np.take(kk, range(i - n, i + n + 1), mode='wrap').max() for i in range(len(kk))])
    r = np.clip(1 / np.maximum(kmax, 1e-9), RMIN, RMAX)
    lamv = lam0 * (r / R0) ** 3
    return lambda x: np.interp(x, u, lamv, period=cv.L if periodic else None)

def fit_adaptive(q, periodic=False, lam0=None, **kw):
    cv = fit_curve(q, lam=1e4, periodic=periodic, c_rob=1.5, **kw)
    for _ in range(2):
        lam = adaptive_lam(cv, periodic, lam0)
        cv = fit_curve(q, lam=lam, periodic=periodic, **kw)
    return cv
