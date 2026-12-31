// SPDX-License-Identifier: GPL-3.0-only
use timespan::Timespan;

fn ms(t: i64) -> Timespan {
    Timespan::from_millis(t)
}

#[test]
fn from_numbers() {
    assert_eq!(Timespan::from_millis(1500).total_millis(), 1500);
    assert_eq!(Timespan::from_seconds(90).total_millis(), 90000);
    assert_eq!(Timespan::from_seconds(1.9999).total_millis(), 1999);
    assert_eq!(Timespan::from_seconds(0.5_f32).total_millis(), 500);
    assert_eq!(Timespan::from_minutes(2_u32).total_millis(), 120000);
}

#[test]
fn totals() {
    assert_eq!(ms(1500).total_seconds(), 1.5);
    assert_eq!(ms(90000).total_minutes(), 1.5);
}

#[test]
fn constants() {
    assert_eq!(Timespan::zero(), Timespan::default());
    assert_eq!(Timespan::max().total_millis(), i64::MAX);
    assert_eq!(Timespan::to_native(Timespan::from_native(1500)), 1500);
}

#[test]
fn sums() {
    assert_eq!(ms(1) + ms(2), ms(3));
    assert_eq!(ms(-5) - ms(3), ms(-8));
    assert_eq!(ms(-7) % ms(3), ms(-1));
    assert_eq!(-ms(1500), ms(-1500));
}

#[test]
fn scaling() {
    assert_eq!(ms(1500) * 3, ms(4500));
    assert_eq!(0.5 * ms(1501), ms(750));
    assert_eq!(ms(-7) / 2, ms(-3));
    assert_eq!(ms(1500) / 1.3, ms(1153));
    let mut t = ms(1500);
    t *= 1.5_f32;
    assert_eq!(t, ms(2250));
}

#[test]
fn ratio() {
    assert_eq!(ms(3000) / ms(1500), 2.0);
}

#[test]
fn display() {
    assert_eq!(ms(61001).to_string(), "61.001");
}
