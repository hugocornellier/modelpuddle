// Expected values come from the SimulationCraft C++ code (GPL-3.0), see
// secret/oracle. This file is GPL-3.0 too.

use simc_rng::{BasicRng, Engine, Rng, Xorshift128, Xorshift1024, Xoshiro256Plus};

// Values printed by the C++ code.
const REAL_XORSHIFT128: [f64; 6] = [
    0.9587366642201016, 0.5896014510706731, 0.6959094055907804, 0.5156657940550708,
    0.8122085612313625, 0.19395184790031017,
];
const REAL_XOSHIRO256PLUS: [f64; 6] = [
    0.2549183302081792, 0.4450768982216873, 0.2858252829251522, 0.2655775894448129,
    0.17595948743776568, 0.3555151052207344,
];
const REAL_XORSHIFT1024: [f64; 6] = [
    0.3799387999348518, 0.7231795940081625, 0.1384530795176897, 0.23901702546143277,
    0.5072055956591164, 0.11962839870833042,
];
const ROLL: [bool; 48] = [
    true, true, true, true, false, false, false, true, false, false, false, false, false, false,
    false, true, false, false, false, false, false, false, false, false, false, false, false,
    false, true, true, false, false, true, true, true, true, true, true, true, true, true, true,
    true, true, true, true, false, true,
];
const RANGE: [f64; 12] = [
    5.597487051439792, 5.0, 235464382.3188469, -0.34192346741760793, 5.254108379383984, 5.0,
    54442239.370995924, -0.7487575655710766, -1.1535210540081513, 5.0, 41017946.13568013,
    -0.72156639997287,
];
const RANGE_MAX: [f64; 6] = [
    0.15981987046319715, 0.04672446601582234, 0.04256065998675335, 0.2232514547452607,
    0.10202299022668927, 0.2542755552634766,
];
const INT_SMALL: [i32; 24] = [
    -1, 0, 0, 3, -2, 2, 2, -3, -2, 1, 3, -2, -1, 3, 3, 0, 1, -2, 0, 0, -2, 1, -2, -1,
];
const INT_NEGATIVE: [i64; 12] = [
    -992, -489, -221, -187, -94, -513, -639, -464, -304, -586, -113, -561,
];
const INT_WIDE: [i64; 6] = [
    504027868553420800, 2066159911118817280, 1381911624702222336, -4226175853650806784,
    4210914780575715328, 3758225782592858112,
];
const INT_ROUNDED: [u64; 6] = [
    0x1000000000000200, 0x1000000000000400, 0x1000000000000000, 0x1000000000000000,
    0x1000000000000100, 0x1000000000000400,
];
const INT_MAX_U8: [u8; 8] = [
    151, 233, 218, 183, 26, 214, 127, 207,
];
const INT_MAX_U64: [u64; 8] = [
    3, 0, 1, 8, 8, 5, 9, 8,
];
const INT_AFTER: [f64; 1] = [
    0.9007581921436048,
];
const PICK: [i32; 16] = [
    2, 0, 4, 3, 3, 0, 1, 1, 6, 1, 2, 6, 1, 5, 0, 3,
];
const SHUFFLE_10: [i32; 10] = [
    2, 7, 3, 0, 5, 9, 1, 6, 8, 4,
];
const SHUFFLE_5: [i32; 5] = [
    1, 4, 2, 3, 0,
];
const SHUFFLE_AFTER: [f64; 1] = [
    0.9980147410657418,
];
const RESEED: [u64; 4] = [
    0x7be381ff2ac4f8cc, 0x1340672736cf9783, 0xf44d699076400ce7, 0x6e4ac8d0537a815d,
];
const RESEED_AFTER: [f64; 3] = [
    0.4818974378366847, 0.8307034056062712, 0.8249650577776988,
];
const RESEED_1024: [u64; 3] = [
    0xebe354054800eeb5, 0xa25a37767ba5454a, 0x5508f973c12639f9,
];
const RESEED_1024_AFTER: [f64; 3] = [
    0.6127869451342614, 0.5633559647146267, 0.3913573413935929,
];
// End of the C++ values.

fn seeded(seed: u64) -> Rng {
    let mut r = Rng::new();
    r.seed(seed);
    r
}

fn many<T>(n: usize, mut f: impl FnMut() -> T) -> Vec<T> {
    (0..n).map(|_| f()).collect()
}

fn reals<E: Engine>(seed: u64) -> Vec<f64> {
    let mut r = BasicRng::<E>::new();
    r.seed(seed);
    many(6, || r.real())
}

#[test]
fn real_of_each_engine() {
    assert_eq!(reals::<Xorshift128>(42), REAL_XORSHIFT128);
    assert_eq!(reals::<Xoshiro256Plus>(42), REAL_XOSHIRO256PLUS);
    assert_eq!(reals::<Xorshift1024>(42), REAL_XORSHIFT1024);
}

#[test]
fn roll_results() {
    let mut r = seeded(5);
    let mut got = Vec::new();
    for chance in [0.5, 0.1, 0.9] {
        got.extend(many(16, || r.roll(chance)));
    }
    assert_eq!(got, ROLL);
}

#[test]
fn roll_certain_draws_nothing() {
    let mut r = seeded(42);
    assert!(!r.roll(0.0));
    assert!(!r.roll(-1.0));
    assert!(r.roll(1.0));
    assert!(r.roll(2.5));
    assert_eq!(r.real(), REAL_XOSHIRO256PLUS[0]);
}

#[test]
fn range_of_doubles() {
    let mut r = seeded(6);
    let mut got = Vec::new();
    for _ in 0..3 {
        got.push(r.range(-3.5, 12.25));
        got.push(r.range(5.0, 5.0));
        got.push(r.range(-1e-3, 1e9));
        got.push(r.range(-0.75, -0.25));
    }
    assert_eq!(got, RANGE);
    assert_eq!(many(6, || r.range_max(0.3)), RANGE_MAX);
}

#[test]
fn range_of_negative_integers() {
    let mut r = seeded(8);
    assert_eq!(many(24, || r.range_int(-3, 4)), INT_SMALL);
    assert_eq!(many(12, || r.range_int(-1000i64, -10)), INT_NEGATIVE);
}

#[test]
fn range_of_large_integers() {
    let mut r = seeded(9);
    let (q, u) = (1i64 << 62, 1u64 << 60);
    assert_eq!(many(6, || r.range_int(-q, q)), INT_WIDE);
    assert_eq!(many(6, || r.range_int(u + 1, u + 1027)), INT_ROUNDED);
    assert_eq!(many(8, || r.range_int_max(255u8)), INT_MAX_U8);
    assert_eq!(many(8, || r.range_int_max(10u64)), INT_MAX_U64);
    assert_eq!(r.real(), INT_AFTER[0]);
}

#[test]
fn pick_elements() {
    let mut r = seeded(10);
    let items = [0, 1, 2, 3, 4, 5, 6];
    assert_eq!(many(16, || *r.pick(&items)), PICK);
}

#[test]
fn shuffle_orders() {
    let mut r = seeded(11);
    let mut ten: Vec<i32> = (0..10).collect();
    r.shuffle(&mut ten);
    assert_eq!(ten, SHUFFLE_10);
    r.shuffle(&mut [1]);
    r.shuffle::<i32>(&mut []);
    let mut five: Vec<i32> = (0..5).collect();
    r.shuffle(&mut five);
    assert_eq!(five, SHUFFLE_5);
    assert_eq!(r.real(), SHUFFLE_AFTER[0]);
}

#[test]
fn reseed_default_engine() {
    let mut r = seeded(12);
    assert_eq!(many(4, || r.reseed()), RESEED);
    assert_eq!(many(3, || r.real()), RESEED_AFTER);
}

#[test]
fn reseed_xorshift1024() {
    let mut r = BasicRng::<Xorshift1024>::new();
    r.seed(12);
    r.real();
    assert_eq!(many(3, || r.reseed()), RESEED_1024);
    assert_eq!(many(3, || r.real()), RESEED_1024_AFTER);
}
