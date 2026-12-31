// Expected values come from the SimulationCraft C++ code (GPL-3.0), see
// secret/oracle. This file is GPL-3.0 too.

use simc_rng::{Rng, stdnormal_cdf, stdnormal_inv};

// Values printed by the C++ code.
const CDF_CENTER: [f64; 7] = [
    0.25462691467133625, 0.38208857781104744, 0.49999999960105773, 0.5, 0.5497382248301129,
    0.691462461274013, 0.7453730853286638,
];
const CDF_MIDDLE: [f64; 8] = [
    3.167124183311992e-05, 0.006209665325776135, 0.15865525393145705, 0.2514288950953101,
    0.7485711049046899, 0.8413447460685429, 0.9750021048517795, 0.9999669633523706,
];
const CDF_TAIL: [f64; 6] = [
    5.7255712225245764e-300, 2.753624118606234e-89, 6.220960574271784e-16,
    3.0359373926155856e-05, 0.9999696406260739, 0.9999999810104375,
];
const INV_CENTER: [f64; 7] = [
    -1.9599639854088817, -1.2815515647723783, -0.5244005130221405, -0.02506890827364301,
    0.2533471029841528, 1.2815515647723783, 1.9599639854088815,
];
const INV_TAIL: [f64; 6] = [
    -37.04709630133207, -9.262340090528479, -4.753424311579682, -2.053748909736247,
    2.0537489097362465, 3.7190164836244177,
];
const GAUSS: [f64; 11] = [
    8.5333679736232, 9.325582122798847, 8.312456480822451, 11.27169027243361,
    15.090683223066893, 11.90275122551044, 13.20824213647811, 12.160214718288444,
    5.946003773045428, 11.417675182192445, 6.79767058626163,
];
const GAUSS_AFTER: [f64; 2] = [
    0.8382469333314577, 0.2906830926286925,
];
const PAIR: [f64; 5] = [
    0.4504334125674249, 7.0, 115.5709097823504, -4.0, 0.36224294897114184,
];
const PAIR_SEED: [f64; 4] = [
    0.857585713624285, 0.5985020617113289, 0.857585713624285, 0.5985020617113289,
];
const PAIR_CLEARED: [f64; 4] = [
    0.5162914742179587, 1.0573669590730126, -0.21607110584182745, -0.22116060072154853,
];
const GAUSS_AB: [f64; 8] = [
    8.327980849564142, 2.180146943828891, 12.080743973877254, 2.202323156765023,
    13.196972441602957, 2.5596791831053447, 8.022770097456831, 2.1965376529423306,
];
const GAUSS_AB_AFTER: [f64; 1] = [
    0.6463459429923435,
];
const GAUSS_AB_PAIR: [f64; 3] = [
    -0.46644365382380526, 0.3060138913464627, -0.5072376400265046,
];
const GAUSS_ONE_SIDE: [f64; 8] = [
    4.97615884078296, -2.625299686853077, 5.679535316209757, 0.17278028785980803,
    2.7991020341517787, 0.16421568481655424, 1.5067148709081313, 0.35435908413186035,
];
const EXPONENTIAL: [f64; 8] = [
    3.006310427383819, 3.6420649041650037, 1.468993561554724, 0.11622508248513246,
    2.7464052785255455, 0.1458729113131555, 0.8648185117687005, 0.37478442677292817,
];
const EXPONENTIAL_AFTER: [f64; 1] = [
    0.38820903894489933,
];
const EXGAUSS: [f64; 7] = [
    5.434067383414677, 8.765145743077829, 8.032104442657946, 7.554999541661112,
    10.054800565408222, 5.8048008052519755, 4.608365993080072,
];
const EXGAUSS_AFTER: [f64; 1] = [
    0.015678963800794365,
];
const GAUSS_UINT: [u32; 16] = [
    6, 1, 4, 6, 6, 0, 7, 8, 3, 1, 3, 2, 7, 2, 8, 6,
];
const EXGAUSS_UINT: [u32; 24] = [
    5, 4, 17, 6, 8, 10, 8, 4, 10, 9, 15, 4, 9, 7, 6, 10, 7, 7, 8, 10, 13, 11, 9, 11,
];
// End of the C++ values.

// Values that go through log or exp may differ in the last digits.
fn close(got: f64, want: f64) -> bool {
    (got - want).abs() <= 1e-12 * want.abs().max(1.0)
}

fn all_close(got: &[f64], want: &[f64]) {
    assert_eq!(got.len(), want.len());
    for (i, (g, w)) in got.iter().zip(want).enumerate() {
        assert!(close(*g, *w), "value {i}: got {g:?}, C++ gives {w:?}");
    }
}

fn seeded(seed: u64) -> Rng {
    let mut r = Rng::new();
    r.seed(seed);
    r
}

fn many<T>(n: usize, mut f: impl FnMut() -> T) -> Vec<T> {
    (0..n).map(|_| f()).collect()
}

fn map(f: fn(f64) -> f64, inputs: &[f64]) -> Vec<f64> {
    inputs.iter().map(|x| f(*x)).collect()
}

#[test]
fn cdf_center() {
    all_close(&map(stdnormal_cdf, &[-0.66, -0.3, -1e-9, 0.0, 0.125, 0.5, 0.66]), &CDF_CENTER);
}

#[test]
fn cdf_middle() {
    let inputs = [-4.0, -2.5, -1.0, -0.67, 0.67, 1.0, 1.96, 3.99];
    all_close(&map(stdnormal_cdf, &inputs), &CDF_MIDDLE);
}

#[test]
fn cdf_tail() {
    let got = map(stdnormal_cdf, &[-37.0, -20.0, -8.0, -4.01, 4.01, 5.5]);
    for (g, w) in got.iter().zip(&CDF_TAIL) {
        assert!((g / w - 1.0).abs() < 1e-12, "got {g:?}, C++ gives {w:?}");
    }
    assert_eq!(stdnormal_cdf(f64::INFINITY), 1.0);
    assert_eq!(stdnormal_cdf(f64::NEG_INFINITY), 0.0);
}

#[test]
fn inverse_center() {
    all_close(&map(stdnormal_inv, &[0.025, 0.1, 0.3, 0.49, 0.6, 0.9, 0.975]), &INV_CENTER);
}

#[test]
fn inverse_tail() {
    all_close(&map(stdnormal_inv, &[1e-300, 1e-20, 1e-6, 0.02, 0.98, 0.9999]), &INV_TAIL);
    assert_eq!(stdnormal_inv(0.0), f64::NEG_INFINITY);
    assert_eq!(stdnormal_inv(1.0), f64::INFINITY);
}

#[test]
fn gauss_values() {
    let mut r = seeded(100);
    all_close(&many(11, || r.gauss(10.0, 2.5)), &GAUSS);
    assert_eq!(many(2, || r.real()), GAUSS_AFTER);
}

#[test]
fn gauss_saved_value_and_zero_stddev() {
    let mut r = seeded(101);
    let got = [
        r.gauss(0.0, 1.0),
        r.gauss(7.0, 0.0),
        r.gauss(100.0, 20.0),
        r.gauss(-4.0, 0.0),
        r.real(),
    ];
    all_close(&got, &PAIR);
}

#[test]
fn gauss_saved_value_after_seed() {
    let mut r = seeded(102);
    let mut got = vec![r.gauss(0.0, 1.0)];
    r.seed(102);
    got.extend(many(3, || r.gauss(0.0, 1.0)));
    all_close(&got, &PAIR_SEED);
}

#[test]
fn gauss_saved_value_after_reset_and_reseed() {
    let mut r = seeded(103);
    let mut got = vec![r.gauss(0.0, 1.0)];
    r.reset();
    got.push(r.gauss(0.0, 1.0));
    r.reseed();
    got.extend(many(2, || r.gauss(0.0, 1.0)));
    all_close(&got, &PAIR_CLEARED);
}

#[test]
fn gauss_ab_values() {
    let mut r = seeded(104);
    let mut got = Vec::new();
    for _ in 0..4 {
        got.push(r.gauss_ab(10.0, 3.0, 8.0, 15.0));
        got.push(r.gauss_ab(0.0, 1.0, 2.0, 3.0));
    }
    all_close(&got, &GAUSS_AB);
    // No draw when the answer is certain.
    assert_eq!(r.gauss_ab(3.0, 0.0, 1.0, 4.0), 3.0);
    assert_eq!(r.gauss_ab(3.0, 2.0, 7.0, 7.0), 7.0);
    assert_eq!(r.real(), GAUSS_AB_AFTER[0]);
}

#[test]
fn gauss_ab_leaves_saved_value() {
    let mut r = seeded(105);
    let got = [r.gauss(0.0, 1.0), r.gauss_ab(0.0, 1.0, -1.0, 1.0), r.gauss(0.0, 1.0)];
    all_close(&got, &GAUSS_AB_PAIR);
}

#[test]
fn gauss_with_one_bound() {
    let mut r = seeded(106);
    let mut got = Vec::new();
    for _ in 0..4 {
        got.push(r.gauss_a(1.0, 2.0, 0.5));
        got.push(r.gauss_b(1.0, 2.0, 0.5));
    }
    all_close(&got, &GAUSS_ONE_SIDE);
}

#[test]
fn exponential_values() {
    let mut r = seeded(107);
    all_close(&many(8, || r.exponential(3.5)), &EXPONENTIAL);
    assert_eq!(r.real(), EXPONENTIAL_AFTER[0]);
}

#[test]
fn exgauss_values() {
    let mut r = seeded(108);
    all_close(&many(7, || r.exgauss(5.0, 1.5, 2.0)), &EXGAUSS);
    assert_eq!(r.real(), EXGAUSS_AFTER[0]);
}

#[test]
fn unsigned_gauss_and_exgauss() {
    let mut r = seeded(109);
    assert_eq!(many(16, || r.gauss_uint(3u32, 4)), GAUSS_UINT);
    assert_eq!(many(24, || r.exgauss_uint(6u32, 2, 3)), EXGAUSS_UINT);
}
