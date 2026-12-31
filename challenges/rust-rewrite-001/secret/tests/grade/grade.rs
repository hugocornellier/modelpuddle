// SPDX-License-Identifier: GPL-3.0-only
// Hidden tests: one behaviour each. The tables at the end were printed by the original C++.
use timespan::{Rep, Timespan};

fn ms(t: i64) -> Timespan {
    Timespan::from_native(t)
}

/// Checks a function of one number against its table.
fn one<A: Copy + std::fmt::Debug>(table: &[(A, i64)], f: impl Fn(A) -> Timespan) {
    for &(a, want) in table {
        assert_eq!(f(a).total_millis(), want, "input {a:?}");
    }
}

/// Checks a function of a time and a number (or two times) against its table.
fn two<B: Copy + std::fmt::Debug>(table: &[(i64, B, i64)], f: impl Fn(Timespan, B) -> Timespan) {
    for &(a, b, want) in table {
        assert_eq!(f(ms(a), b).total_millis(), want, "inputs {a} and {b:?}");
    }
}

/// Doubles are compared bit for bit.
fn same(got: f64, want: f64, input: &dyn std::fmt::Debug) {
    assert_eq!(got.to_bits(), want.to_bits(), "got {got:?}, want {want:?}, input {input:?}");
}

fn text(table: &[(i64, &str)]) {
    for &(t, want) in table {
        assert_eq!(ms(t).to_string(), want, "input {t}");
    }
}

// Making a time from a number.

#[test]
fn millis_from_integers() {
    one(MILLIS_I32, Timespan::from_millis);
    one(MILLIS_I64, Timespan::from_millis);
    one(MILLIS_U32, Timespan::from_millis);
}

#[test]
fn millis_from_doubles() {
    one(MILLIS_F64, Timespan::from_millis);
}

#[test]
fn millis_from_negative_doubles() {
    one(MILLIS_F64_NEGATIVE, Timespan::from_millis);
}

#[test]
fn millis_from_floats() {
    one(MILLIS_F32, Timespan::from_millis);
}

#[test]
fn seconds_from_integers() {
    one(SECONDS_I32, Timespan::from_seconds);
    one(SECONDS_I64, Timespan::from_seconds);
    one(SECONDS_U32, Timespan::from_seconds);
}

#[test]
fn seconds_from_doubles() {
    one(SECONDS_F64, Timespan::from_seconds);
}

#[test]
fn seconds_from_negative_doubles() {
    one(SECONDS_F64_NEGATIVE, Timespan::from_seconds);
}

#[test]
fn seconds_from_floats() {
    one(SECONDS_F32, Timespan::from_seconds);
}

#[test]
fn seconds_from_large_unsigned() {
    one(SECONDS_U32_WRAP, Timespan::from_seconds);
}

#[test]
fn minutes_from_integers() {
    one(MINUTES_I32, Timespan::from_minutes);
    one(MINUTES_I64, Timespan::from_minutes);
}

#[test]
fn minutes_from_doubles() {
    one(MINUTES_F64, Timespan::from_minutes);
}

#[test]
fn minutes_from_floats() {
    one(MINUTES_F32, Timespan::from_minutes);
}

#[test]
fn minutes_from_unsigned() {
    one(MINUTES_U32, Timespan::from_minutes);
}

#[test]
fn native_values() {
    one(MILLIS_I64, Timespan::from_native);
    one(MILLIS_F64, Timespan::from_native);
    one(MILLIS_F64_NEGATIVE, Timespan::from_native);
    for &(t, want) in MILLIS_I64 {
        assert_eq!(Timespan::to_native(Timespan::from_millis(t)), want);
    }
}

#[test]
fn constants() {
    assert_eq!(Timespan::zero().total_millis(), ZERO);
    assert_eq!(Timespan::max().total_millis(), MAX);
    assert_eq!(Timespan::min().total_millis(), MIN);
    assert_eq!(Timespan::default().total_millis(), DEFAULT);
    assert!(Timespan::min() < ms(-1) && ms(-1) < Timespan::zero() && ms(2) <= Timespan::max());
}

// Reading a time as seconds and minutes.

#[test]
fn total_seconds() {
    for &(t, want) in TOTAL_SECONDS.iter().chain(TOTAL_SECONDS_HUGE) {
        same(ms(t).total_seconds(), want, &t);
    }
}

#[test]
fn total_seconds_last_bit() {
    for &(t, want) in TOTAL_SECONDS_LAST_BIT {
        same(ms(t).total_seconds(), want, &t);
    }
}

#[test]
fn total_minutes() {
    for &(t, want) in TOTAL_MINUTES {
        same(ms(t).total_minutes(), want, &t);
    }
}

#[test]
fn total_minutes_last_bit() {
    for &(t, want) in TOTAL_MINUTES_LAST_BIT {
        same(ms(t).total_minutes(), want, &t);
    }
}

// Arithmetic on times.

#[test]
fn add_and_subtract() {
    two(ADD, |a, b| a + ms(b));
    two(SUB, |a, b| a - ms(b));
}

#[test]
fn negate() {
    one(NEG, |t| -ms(t));
}

#[test]
fn remainder() {
    two(REM, |a, b| a % ms(b));
}

#[test]
fn ratio() {
    for &(a, b, want) in RATIO.iter().chain(RATIO_HUGE) {
        same(ms(a) / ms(b), want, &(a, b));
    }
}

// Scaling by a number.

#[test]
fn multiply_by_integers() {
    two(MUL_I32, |t, x| t * x);
    two(MUL_I64, |t, x| t * x);
    two(MUL_U32, |t, x| t * x);
}

#[test]
fn multiply_by_doubles() {
    two(MUL_F64, |t, x| t * x);
}

#[test]
fn multiply_large_times_by_doubles() {
    two(MUL_F64_HUGE, |t, x| t * x);
}

#[test]
fn multiply_by_floats() {
    two(MUL_F32, |t, x| t * x);
}

#[test]
fn multiply_large_times_by_floats() {
    two(MUL_F32_BIG, |t, x| t * x);
}

#[test]
fn number_times_time() {
    two(MUL_I32, |t, x| x * t);
    two(MUL_I64, |t, x| x * t);
    two(MUL_U32, |t, x| x * t);
    two(MUL_F64, |t, x| x * t);
    two(MUL_F32, |t, x| x * t);
}

#[test]
fn divide_by_integers() {
    two(DIV_I32, |t, x| t / x);
    two(DIV_I64, |t, x| t / x);
    two(DIV_U32, |t, x| t / x);
}

#[test]
fn divide_by_doubles() {
    two(DIV_F64, |t, x| t / x);
}

#[test]
fn divide_large_times_by_doubles() {
    two(DIV_F64_HUGE, |t, x| t / x);
}

#[test]
fn divide_by_floats() {
    two(DIV_F32, |t, x| t / x);
}

// The assigning operators.

fn times<N: Rep>(mut t: Timespan, x: N) -> Timespan {
    t *= x;
    t
}

fn over<N: Rep>(mut t: Timespan, x: N) -> Timespan {
    t /= x;
    t
}

#[test]
fn assign_times() {
    two(ADD, |mut a, b| {
        a += ms(b);
        a
    });
    two(SUB, |mut a, b| {
        a -= ms(b);
        a
    });
    two(REM, |mut a, b| {
        a %= ms(b);
        a
    });
}

#[test]
fn assign_scaled() {
    two(MUL_I32, times);
    two(MUL_U32, times);
    two(MUL_F64, times);
    two(DIV_I64, over);
    two(DIV_U32, over);
    two(DIV_F64, over);
}

// Text.

#[test]
fn display() {
    text(DISPLAY);
}

#[test]
fn display_negative() {
    text(DISPLAY_NEGATIVE);
}

#[test]
fn display_huge() {
    text(DISPLAY_HUGE);
}

// The same few engine-style lines as in secret/oracle/oracle.cpp: everything together.
#[test]
fn cast_loop() {
    for &(base, haste, want) in CAST_LOOP {
        let mut now = Timespan::from_seconds(0.1 * haste);
        let gcd = (Timespan::from_millis(base) / haste).max(Timespan::from_millis(750));
        for i in 1..=9 {
            now += if i % 3 != 0 { gcd } else { gcd * 1.5_f32 };
            now -= (now % Timespan::from_seconds(1)) / 4;
        }
        now *= haste;
        now /= 3_u32;
        assert_eq!(now.total_millis(), want, "inputs {base} and {haste:?}");
    }
}

// ---- Expected values printed by secret/oracle/oracle.cpp. Do not edit: run secret/oracle/regenerate.sh. ----

const MILLIS_I32: &[(i32, i64)] = &[
    (0, 0),
    (1, 1),
    (-1, -1),
    (1500, 1500),
    (-86400000, -86400000),
    (2147483647, 2147483647),
    (-2147483648, -2147483648),
];

const MILLIS_I64: &[(i64, i64)] = &[
    (0, 0),
    (3000000000, 3000000000),
    (-3000000000, -3000000000),
    (9007199254740993, 9007199254740993),
    (-9007199254740993, -9007199254740993),
    (i64::MAX, i64::MAX),
    (i64::MIN, i64::MIN),
];

const MILLIS_U32: &[(u32, i64)] = &[
    (0, 0),
    (250, 250),
    (2147483648, 2147483648),
    (4294967295, 4294967295),
];

const MILLIS_F64: &[(f64, i64)] = &[
    (0.0, 0),
    (0.999, 0),
    (1.5, 1),
    (2.5, 2),
    (1999.9999, 1999),
    (9007199254740992.0, 9007199254740992),
    (1000000000000000.0, 1000000000000000),
    (0.49999, 0),
];

const MILLIS_F64_NEGATIVE: &[(f64, i64)] = &[
    (-0.999, 0),
    (-1.0, -1),
    (-1.5, -1),
    (-2.5, -2),
    (-1999.9999, -1999),
    (-0.0, 0),
];

const MILLIS_F32: &[(f32, i64)] = &[
    (0.75, 0),
    (1.5, 1),
    (-1.5, -1),
    (-0.9, 0),
    (1.6777216e+07, 16777216),
    (1e+10, 10000000000),
    (-1e+10, -10000000000),
];

const SECONDS_I32: &[(i32, i64)] = &[
    (0, 0),
    (1, 1000),
    (-1, -1000),
    (90, 90000),
    (-300, -300000),
    (2147483, 2147483000),
    (-2147483, -2147483000),
];

const SECONDS_I64: &[(i64, i64)] = &[
    (0, 0),
    (2147484, 2147484000),
    (-2147484, -2147484000),
    (4294968, 4294968000),
    (9007199254740993, 9007199254740993000),
    (-9007199254740993, -9007199254740993000),
    (9223372036854775, 9223372036854775000),
    (-9223372036854775, -9223372036854775000),
];

const SECONDS_F64: &[(f64, i64)] = &[
    (0.0, 0),
    (1.5, 1500),
    (0.0015, 1),
    (0.0009, 0),
    (1.9999, 1999),
    (12.3456, 12345),
    (1.001, 1000),
    (2.002, 2001),
    (4.004, 4003),
    (8.001, 8000),
    (16.002, 16001),
    (32.001, 32000),
    (64.002, 64001),
    (128.003, 128002),
];

const SECONDS_F64_NEGATIVE: &[(f64, i64)] = &[
    (-1.5, -1500),
    (-0.0015, -1),
    (-0.0009, 0),
    (-1.9999, -1999),
    (-12.3456, -12345),
    (-4.0001, -4000),
];

const SECONDS_F32: &[(f32, i64)] = &[
    (0.5, 500),
    (1.5, 1500),
    (-0.25, -250),
    (0.1, 100),
    (0.005, 5),
    (0.009, 9),
    (0.015, 15),
    (0.029, 29),
    (0.044, 44),
    (0.069, 69),
    (16777.217, 16777216),
    (123456.79, 123456792),
    (-123456.79, -123456792),
    (5000000.5, 5000000512),
];

const SECONDS_U32: &[(u32, i64)] = &[
    (0, 0),
    (1, 1000),
    (3600, 3600000),
    (2147484, 2147484000),
    (4294967, 4294967000),
];

const SECONDS_U32_WRAP: &[(u32, i64)] = &[
    (4294968, 704),
    (5000000, 705032704),
    (4294967295, 4294966296),
    (2147483655, 7000),
];

const MINUTES_I32: &[(i32, i64)] = &[
    (0, 0),
    (1, 60000),
    (-1, -60000),
    (15, 900000),
    (35791, 2147460000),
    (-35791, -2147460000),
];

const MINUTES_I64: &[(i64, i64)] = &[
    (35792, 2147520000),
    (-35792, -2147520000),
    (71583, 4294980000),
    (100000000001, 6000000000060000),
    (153722867280912, 9223372036854720000),
    (-153722867280912, -9223372036854720000),
];

const MINUTES_F64: &[(f64, i64)] = &[
    (0.0, 0),
    (0.5, 30000),
    (1.5, 90000),
    (-1.5, -90000),
    (1e-05, 0),
    (1.99999, 119999),
    (-1.99999, -119999),
    (0.0009833333333333332, 58),
    (0.0019666666666666665, 117),
    (0.003916666666666666, 234),
    (0.007833333333333333, 469),
    (0.015666666666666666, 939),
    (0.03133333333333333, 1879),
];

const MINUTES_F32: &[(f32, i64)] = &[
    (0.5, 30000),
    (-1.25, -75000),
    (0.1, 6000),
    (5e-05, 3),
    (8.333333e-05, 5),
    (0.00016666666, 10),
    (0.00028333333, 17),
    (0.00045, 27),
    (0.0006833333, 41),
    (1234.567, 74074024),
    (-98765.43, -5925925888),
];

const MINUTES_U32: &[(u32, i64)] = &[
    (0, 0),
    (2, 120000),
    (71582, 4294920000),
    (71583, 12704),
    (100000, 1705032704),
    (4294967295, 4294907296),
];

const TOTAL_SECONDS: &[(i64, f64)] = &[
    (0, 0.0),
    (1, 0.001),
    (1000, 1.0),
    (1500, 1.5),
    (-1500, -1.5),
    (60000, 60.0),
    (-250, -0.25),
];

const TOTAL_SECONDS_LAST_BIT: &[(i64, f64)] = &[
    (-9, -0.009000000000000001),
    (9, 0.009000000000000001),
    (18, 0.018000000000000002),
    (36, 0.036000000000000004),
    (59, 0.059000000000000004),
    (102, 0.10200000000000001),
    (172, 0.17200000000000001),
    (282, 0.28200000000000003),
    (469, 0.46900000000000003),
];

const TOTAL_SECONDS_HUGE: &[(i64, f64)] = &[
    (9007199254740993, 9007199254740.992),
    (9007199254740995, 9007199254740.996),
    (-9007199254740993, -9007199254740.992),
    (i64::MAX, 9223372036854776.0),
    (i64::MIN, -9223372036854776.0),
];

const TOTAL_MINUTES: &[(i64, f64)] = &[
    (0, 0.0),
    (60000, 1.0),
    (-60000, -1.0),
    (90000, 1.5),
    (1, 1.6666666666666667e-05),
    (i64::MAX, 153722867280912.94),
    (i64::MIN, -153722867280912.94),
];

const TOTAL_MINUTES_LAST_BIT: &[(i64, f64)] = &[
    (5, 8.333333333333334e-05),
    (9, 0.00015000000000000001),
    (18, 0.00030000000000000003),
    (36, 0.0006000000000000001),
    (55, 0.0009166666666666668),
    (87, 0.0014500000000000001),
    (131, 0.0021833333333333336),
    (199, 0.003316666666666667),
];

const ADD: &[(i64, i64, i64)] = &[
    (1, 2, 3),
    (-5, 3, -2),
    (1500, -1500, 0),
    (9007199254740992, 1, 9007199254740993),
    (9223372036854775806, 1, i64::MAX),
    (-9223372036854775807, -1, i64::MIN),
    (i64::MIN, i64::MAX, -1),
    (0, i64::MIN, i64::MIN),
];

const SUB: &[(i64, i64, i64)] = &[
    (1, 2, -1),
    (-5, 3, -8),
    (1500, 1500, 0),
    (9007199254740992, -1, 9007199254740993),
    (i64::MAX, i64::MAX, 0),
    (-9223372036854775807, 1, i64::MIN),
    (-1, i64::MIN, i64::MAX),
    (9223372036854775805, -2, i64::MAX),
];

const NEG: &[(i64, i64)] = &[
    (0, 0),
    (1, -1),
    (-1, 1),
    (1500, -1500),
    (9007199254740993, -9007199254740993),
    (i64::MAX, -9223372036854775807),
    (-9223372036854775807, i64::MAX),
];

const REM: &[(i64, i64, i64)] = &[
    (7, 3, 1),
    (-7, 3, -1),
    (7, -3, 1),
    (-7, -3, -1),
    (6, 3, 0),
    (100, 1500, 100),
    (9007199254740993, 2, 1),
    (i64::MIN, 1000, -808),
    (i64::MAX, i64::MIN, i64::MAX),
];

const MUL_I32: &[(i64, i32, i64)] = &[
    (1500, 3, 4500),
    (1500, -3, -4500),
    (-7, 0, 0),
    (3000000, 1000000, 3000000000000),
    (9007199254740993, 3, 27021597764222979),
    (i64::MAX, 1, i64::MAX),
    (i64::MAX, -1, -9223372036854775807),
];

const MUL_I64: &[(i64, i64, i64)] = &[
    (1500, 3, 4500),
    (-2, 3000000000, -6000000000),
    (3, 9007199254740993, 27021597764222979),
    (1, i64::MIN, i64::MIN),
    (-1, i64::MAX, -9223372036854775807),
];

const MUL_U32: &[(i64, u32, i64)] = &[
    (1500, 3, 4500),
    (-1500, 3, -4500),
    (-1, 4294967295, -4294967295),
    (2, 4294967295, 8589934590),
    (1000000, 3000000000, 3000000000000000),
];

const DIV_I32: &[(i64, i32, i64)] = &[
    (7, 2, 3),
    (-7, 2, -3),
    (7, -2, -3),
    (-7, -2, 3),
    (1, 1000, 0),
    (-999, 1000, 0),
    (9007199254740993, 1, 9007199254740993),
    (i64::MIN, 3, -3074457345618258602),
    (i64::MAX, 2, 4611686018427387903),
];

const DIV_I64: &[(i64, i64, i64)] = &[
    (10, 3, 3),
    (-10, 3, -3),
    (9007199254740995, 1, 9007199254740995),
    (i64::MAX, i64::MAX, 1),
    (i64::MIN, i64::MAX, -1),
    (5, i64::MIN, 0),
    (90000000000, 3000000000, 30),
];

const DIV_U32: &[(i64, u32, i64)] = &[
    (10, 3, 3),
    (-10, 3, -3),
    (-10, 4294967295, 0),
    (i64::MIN, 2, -4611686018427387904),
    (-9000000000, 3000000000, -3),
];

const MUL_F64: &[(i64, f64, i64)] = &[
    (1500, 1.0, 1500),
    (1500, 0.5, 750),
    (1501, 0.5, 750),
    (-1501, 0.5, -750),
    (1501, -0.5, -750),
    (1000, 1.1, 1100),
    (1500, 0.0, 0),
    (3, 0.9999, 2),
    (-3, 0.9999, -2),
    (1500, 0.7692307692307692, 1153),
    (100, 1.15, 114),
    (180, 1.15, 206),
    (200, 1.15, 229),
    (220, 1.15, 252),
    (340, 1.15, 390),
    (360, 1.15, 413),
];

const MUL_F64_HUGE: &[(i64, f64, i64)] = &[
    (9007199254740993, 1.0, 9007199254740992),
    (-9007199254740993, 1.0, -9007199254740992),
    (9007199254740995, 0.5, 4503599627370498),
    (i64::MAX, 0.5, 4611686018427387904),
    (i64::MIN, 1.0, i64::MIN),
    (i64::MIN, 0.75, -6917529027641081856),
];

const MUL_F32: &[(i64, f32, i64)] = &[
    (1500, 1.5, 2250),
    (1501, 0.5, 750),
    (-1501, 0.5, -750),
    (1000, 1.1, 1100),
    (10, 0.7, 7),
    (1000, 0.3, 300),
    (100000, 0.9, 90000),
    (123457, 1.3, 160494),
];

const MUL_F32_BIG: &[(i64, f32, i64)] = &[
    (16777217, 1.0, 16777216),
    (-16777217, 1.0, -16777216),
    (86400001, 0.5, 43200000),
    (3600000, 1.1, 3960000),
    (9007199254740992, 0.1, 900719938895872),
];

const DIV_F64: &[(i64, f64, i64)] = &[
    (1500, 2.0, 750),
    (1501, 2.0, 750),
    (-1501, 2.0, -750),
    (1500, 1.3, 1153),
    (1500, -1.3, -1153),
    (1, 0.001, 1000),
    (0, 5.0, 0),
    (-1999, 1000.0, -1),
    (33, 1.1, 29),
    (55, 1.1, 49),
    (66, 1.1, 59),
    (99, 1.1, 89),
    (110, 1.1, 99),
    (121, 1.1, 109),
];

const DIV_F64_HUGE: &[(i64, f64, i64)] = &[
    (9007199254740993, 1.0, 9007199254740992),
    (-9007199254740993, 1.0, -9007199254740992),
    (i64::MAX, 2.0, 4611686018427387904),
    (i64::MIN, 1.0, i64::MIN),
    (i64::MIN, -3.0, 3074457345618258432),
];

const DIV_F32: &[(i64, f32, i64)] = &[
    (1501, 2.0, 750),
    (-1501, 2.0, -750),
    (1500, 1.3, 1153),
    (1000, 0.1, 10000),
    (7, 0.7, 10),
    (9, 0.3, 29),
    (16777217, 1.0, 16777216),
    (3600001, 1.1, 3272728),
    (-86400001, 0.9, -96000000),
];

const RATIO: &[(i64, i64, f64)] = &[
    (3000, 1500, 2.0),
    (1000, 3000, 0.3333333333333333),
    (-1000, 3000, -0.3333333333333333),
    (1, 1000, 0.001),
    (7, 10, 0.7),
    (0, 5, 0.0),
    (0, -5, -0.0),
    (1500, 1300, 1.1538461538461537),
];

const RATIO_HUGE: &[(i64, i64, f64)] = &[
    (9007199254740993, 1, 9007199254740992.0),
    (1, 9007199254740993, 1.1102230246251565e-16),
    (9007199254740993, 9007199254740995, 0.9999999999999996),
    (i64::MAX, i64::MIN, -1.0),
    (i64::MAX, 3, 3.0744573456182584e+18),
    (i64::MIN, 7, -1.3176245766935393e+18),
];

const DISPLAY: &[(i64, &str)] = &[
    (0, "0.000"),
    (1, "0.001"),
    (10, "0.010"),
    (100, "0.100"),
    (1000, "1.000"),
    (1500, "1.500"),
    (61001, "61.001"),
    (3599999, "3599.999"),
    (86400000, "86400.000"),
];

const DISPLAY_NEGATIVE: &[(i64, &str)] = &[
    (-1, "-0.001"),
    (-10, "-0.010"),
    (-500, "-0.500"),
    (-999, "-0.999"),
    (-1000, "-1.000"),
    (-1500, "-1.500"),
    (-61001, "-61.001"),
];

const DISPLAY_HUGE: &[(i64, &str)] = &[
    (9007199254740993, "9007199254740.992"),
    (123456789012345678, "123456789012345.688"),
    (-123456789012345678, "-123456789012345.688"),
    (i64::MAX, "9223372036854776.000"),
    (i64::MIN, "-9223372036854776.000"),
];

const CAST_LOOP: &[(i32, f64, i64)] = &[
    (500, 1.0, 2213),
    (637, 1.07, 2368),
    (774, 1.1400000000000001, 2523),
    (911, 1.21, 2681),
    (1048, 1.28, 3257),
    (1185, 1.35, 3733),
    (1322, 1.42, 4295),
    (1459, 1.49, 4738),
    (1596, 1.56, 5038),
    (1733, 1.6300000000000001, 5709),
    (1870, 1.7000000000000002, 6024),
    (2007, 1.77, 6340),
];

const ZERO: i64 = 0;
const MAX: i64 = i64::MAX;
const MIN: i64 = i64::MIN;
const DEFAULT: i64 = 0;
