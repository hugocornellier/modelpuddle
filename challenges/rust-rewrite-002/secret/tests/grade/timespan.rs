// Expected values come from the SimulationCraft C++ code (GPL-3.0), see
// secret/oracle. This file is GPL-3.0 too.

use simc_rng::{Rng, Timespan, TruncatedGauss};

// Values printed by the C++ code.
const RANGE_TIME: [i64; 16] = [
    -1, -4, 1, -2, 1, -2, -4, -2, 2, -3, 1, -1, 0, 0, -4, 1,
];
const RANGE_TIME_LONG: [i64; 6] = [
    12408, 36459, 39338, 17850, 83987, 1733,
];
const GAUSS_TIME: [i64; 20] = [
    725, 1135, 34, 274, 894, 1200, 125, 585, 359, 573, 117, 643, 393, 138, 707, 84, 786, 354,
    156, 403,
];
const GAUSS_TIME_AFTER: [f64; 1] = [
    0.41138337187042184,
];
const GAUSS_AB_TIME: [i64; 12] = [
    -60, -68, -28, -79, -48, -63, -57, -82, -64, -81, -88, -63,
];
const GAUSS_A_TIME: [i64; 12] = [
    -35, 35, -48, 11, 7, 29, -21, -39, 19, -19, 57, 41,
];
const GAUSS_B_TIME: [i64; 16] = [
    65, 12, 225, 141, 15, 243, 211, 114, 220, 158, 180, 30, 69, 237, 48, 12,
];
const EXPONENTIAL_TIME: [i64; 12] = [
    1770, 2532, 1106, 0, 1921, 1403, 2410, 153, 3858, 3577, 3944, 1794,
];
const EXGAUSS_TIME: [i64; 24] = [
    475, 458, 352, 182, 257, 443, 102, 332, 278, 396, 284, 240, 351, 173, 391, 306, 227, 133,
    256, 243, 263, 378, 385, 339,
];
const TRUNCATED: [i64; 16] = [
    80, 263, 295, 398, 19, 132, 195, 118, 258, 171, 179, 260, 70, 62, 278, 43,
];
const TRUNCATED_CDF: [f64; 2] = [
    0.25249253754692297, 1.0,
];
const TRUNCATED_BOUNDS: [i64; 16] = [
    -29, -17, -51, -75, 11, -1, 8, 36, -42, -78, -11, -30, 6, -55, -1, -72,
];
const TRUNCATED_BOUNDS_CDF: [f64; 2] = [
    0.09121121972586788, 0.8413447460685429,
];
const CACHED_FIRST: [i64; 3] = [
    1117, 1288, 1005,
];
const CACHED_CHANGED: [i64; 6] = [
    4513, 4879, 5725, 5910, 5220, 5312,
];
const TRUNCATED_EXGAUSS: [i64; 24] = [
    718, 724, 580, 605, 638, 869, 660, 624, 503, 619, 541, 496, 632, 597, 575, 621, 833, 643,
    634, 547, 725, 633, 575, 837,
];
const TRUNCATED_EXGAUSS_AFTER: [f64; 1] = [
    0.05674713221672656,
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

fn ms(millis: i64) -> Timespan {
    Timespan::from_millis(millis)
}

fn times(n: usize, mut f: impl FnMut() -> Timespan) -> Vec<i64> {
    many(n, || f().to_native())
}

#[test]
fn range_times() {
    let mut r = seeded(200);
    assert_eq!(times(16, || r.range_time(ms(-4), ms(3))), RANGE_TIME);
    assert_eq!(times(6, || r.range_time(ms(1500), ms(90000))), RANGE_TIME_LONG);
}

#[test]
fn gauss_times() {
    let mut r = seeded(201);
    assert_eq!(times(20, || r.gauss_time(ms(300), ms(400))), GAUSS_TIME);
    assert_eq!(r.gauss_time(ms(70), ms(0)), ms(70));
    assert_eq!(r.real(), GAUSS_TIME_AFTER[0]);
}

#[test]
fn gauss_ab_and_a_times() {
    let mut r = seeded(202);
    let ab = times(12, || r.gauss_ab_time(ms(-50), ms(30), ms(-90), ms(-20)));
    assert_eq!(ab, GAUSS_AB_TIME);
    assert_eq!(times(12, || r.gauss_a_time(ms(0), ms(40), ms(-60))), GAUSS_A_TIME);
}

#[test]
fn gauss_b_times() {
    let mut r = seeded(203);
    assert_eq!(times(16, || r.gauss_b_time(ms(100), ms(200), ms(250))), GAUSS_B_TIME);
}

#[test]
fn exponential_times() {
    let mut r = seeded(204);
    assert_eq!(times(12, || r.exponential_time(ms(1500))), EXPONENTIAL_TIME);
}

#[test]
fn exgauss_times() {
    let mut r = seeded(205);
    assert_eq!(times(24, || r.exgauss_time(ms(200), ms(50), ms(80))), EXGAUSS_TIME);
}

#[test]
fn truncated_default_bounds() {
    let mut r = seeded(206);
    let mut g = TruncatedGauss::new(ms(100), ms(150));
    assert_eq!((g.min_cdf(), g.max_cdf()), (0.0, 0.0));
    assert_eq!(times(16, || r.gauss_truncated(&mut g)), TRUNCATED);
    all_close(&[g.min_cdf(), g.max_cdf()], &TRUNCATED_CDF);
}

#[test]
fn truncated_with_bounds() {
    let mut r = seeded(206);
    // The same draws as in the C++ run, which goes on with one generator.
    for _ in 0..16 {
        r.real();
    }
    let mut g = TruncatedGauss::with_bounds(ms(-20), ms(60), ms(-100), ms(40));
    assert_eq!(times(16, || r.gauss_truncated(&mut g)), TRUNCATED_BOUNDS);
    all_close(&[g.min_cdf(), g.max_cdf()], &TRUNCATED_BOUNDS_CDF);
}

#[test]
fn truncated_changed_after_use() {
    let mut r = seeded(207);
    let mut g = TruncatedGauss::with_bounds(ms(1000), ms(200), ms(900), ms(1300));
    assert_eq!(times(3, || r.gauss_truncated(&mut g)), CACHED_FIRST);
    g.mean = ms(5000);
    g.stddev = ms(1000);
    g.min = ms(0);
    g.max = ms(4000);
    assert_eq!(times(6, || r.gauss_truncated(&mut g)), CACHED_CHANGED);
}

#[test]
fn truncated_exgauss() {
    let mut r = seeded(208);
    let mut g = TruncatedGauss::with_bounds(ms(500), ms(100), ms(450), Timespan::MIN);
    assert_eq!(times(24, || r.exgauss_truncated(&mut g, ms(70))), TRUNCATED_EXGAUSS);
    // No draw when the answer is certain.
    let mut fixed = TruncatedGauss::new(ms(-30), ms(0));
    assert_eq!(r.gauss_truncated(&mut fixed), ms(-30));
    let mut point = TruncatedGauss::with_bounds(ms(9), ms(5), ms(40), ms(40));
    assert_eq!(r.gauss_truncated(&mut point), ms(40));
    assert_eq!(r.real(), TRUNCATED_EXGAUSS_AFTER[0]);
}
