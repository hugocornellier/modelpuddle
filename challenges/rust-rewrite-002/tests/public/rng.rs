// Expected values come from the SimulationCraft C++ code (GPL-3.0). This file
// is GPL-3.0 too.

use simc_rng::{Engine, Rng, Timespan, TruncatedGauss, Xoshiro256Plus};

// Values printed by the C++ code.
const RAW: [u64; 4] = [
    0x096f380d81e8bd0e, 0x7b4c1213ec515db0, 0x8176611d5fe7aeb3, 0xac0e227069f57dee,
];
const REAL: [f64; 4] = [
    0.9511847567153526, 0.7544135314145528, 0.39870965445417705, 0.8834079875012963,
];
const DICE: [i32; 10] = [
    6, 5, 3, 6, 3, 2, 4, 1, 6, 3,
];
const GAUSS: [f64; 3] = [
    85.55684776105261, 86.49904244711637, 86.70790550660152,
];
const SPREAD: [i64; 5] = [
    1914, 1672, 1435, 1798, 1420,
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

#[test]
fn default_engine_stream() {
    let mut e = Xoshiro256Plus::default();
    e.seed(1234);
    assert_eq!(many(4, || e.next()), RAW);
}

#[test]
fn real_numbers() {
    let mut r = seeded(1234);
    assert_eq!(many(4, || r.real()), REAL);
}

#[test]
fn dice() {
    let mut r = seeded(1234);
    assert_eq!(many(10, || r.range_int(1, 7)), DICE);
}

#[test]
fn gauss_values() {
    let mut r = seeded(1234);
    // The same draws as in the C++ run: ten dice first.
    for _ in 0..10 {
        r.real();
    }
    all_close(&many(3, || r.gauss(100.0, 15.0)), &GAUSS);
}

#[test]
fn truncated_times() {
    let mut r = seeded(1234);
    let mut g = TruncatedGauss::new(Timespan::from_millis(1500), Timespan::from_millis(250));
    let got = many(5, || r.gauss_truncated(&mut g).to_native());
    assert_eq!(got, SPREAD);
}
