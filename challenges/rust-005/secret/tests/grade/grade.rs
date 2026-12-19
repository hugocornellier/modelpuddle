use rota::{Error, Rota, Series, Span, duration};
use std::hash::{DefaultHasher, Hash, Hasher};

const MIN: i64 = i64::MIN;
const MAX: i64 = i64::MAX;

fn series(a: i64, p: i64, w: i64) -> Series {
    Series::new(a, p, w).expect("a valid series")
}

fn span(start: i64, end: i64) -> Span {
    Span::new(start, end).expect("a valid span")
}

fn parts(s: Result<Series, Error>) -> Result<(i64, i64, i64), Error> {
    s.map(|s| (s.anchor(), s.period(), s.width()))
}

// R1: Series::count counts the slots that overlap the window.
#[test]
fn count_slot_started_before_window() {
    assert_eq!(series(100, 50, 40).count(span(120, 121)), 1);
    assert_eq!(series(0, 10, 4).count(span(3, 4)), 1);
    assert_eq!(series(0, 10, 4).count(span(4, 10)), 0);
}

#[test]
fn count_window_with_negative_anchor() {
    assert_eq!(series(-3, 7, 5).count(span(0, 20)), 4);
}

// R2: the last part may leave out its unit.
#[test]
fn duration_last_part_without_unit() {
    assert_eq!(duration("2m5"), Ok(125));
}

#[test]
fn duration_negative_without_unit() {
    assert_eq!(duration("-45"), Ok(-45));
}

// M1: width may equal period.
#[test]
fn series_width_equal_to_period() {
    assert!(Series::new(5, 10, 10).is_ok());
    assert!(Series::new(5, 10, 0).is_err() && Series::new(5, 10, 11).is_err());
}

#[test]
fn parse_width_equal_to_period() {
    assert_eq!(parts(Series::parse("0s/1h/1h")), Ok((0, 3600, 3600)));
}

// M2: each unit at most once.
#[test]
fn duration_repeated_unit() {
    assert_eq!(duration("1h2h"), Err(Error::Invalid));
}

#[test]
fn duration_repeated_later_unit() {
    assert_eq!(duration("2d3m4m"), Err(Error::Invalid));
}

// M3: blackouts in any order.
#[test]
fn cancelled_with_unsorted_blackouts() {
    let r = Rota::new(vec![], vec![span(60, 65), span(40, 45), span(20, 25)]);
    assert!(r.cancelled(&span(21, 22)));
    assert!(!r.cancelled(&span(15, 20)) && !r.cancelled(&span(25, 40)));
    let n = Rota::new(vec![], vec![span(10, 20), span(0, 100)]);
    assert!(n.cancelled(&span(5, 6)) && n.cancelled(&span(50, 51)));
}

#[test]
fn agenda_with_unsorted_blackouts() {
    let r = Rota::new(vec![series(0, 10, 2)], vec![span(60, 65), span(40, 45), span(20, 25)]);
    let got: Vec<i64> = r.agenda(0).take(5).map(|(_, s)| s.start).collect();
    assert_eq!(got, [0, 10, 30, 50, 70]);
}

// H1: busy before the anchor.
#[test]
fn busy_window_before_anchor() {
    assert_eq!(series(0, 10, 3).busy(span(-15, -1)), 3);
}

#[test]
fn busy_window_across_anchor() {
    assert_eq!(series(-7, 5, 2).busy(span(-20, -1)), 7);
}

// H2: a series stops near the ends of the tick line.
#[test]
fn count_near_max() {
    assert_eq!(series(MAX - 15, 10, 9).count(span(MAX - 5, MAX)), 0);
}

#[test]
fn rota_count_near_min() {
    let r = Rota::new(vec![series(MIN + 5, 10, 8)], vec![]);
    assert_eq!(r.count(span(MIN, MIN + 20)), 2);
    let r = Rota::new(vec![series(MAX - 19, 10, 9)], vec![]);
    assert_eq!(r.count(span(MAX - 1, MAX)), 1);
}

// H3: a part is digits only.
#[test]
fn duration_plus_sign() {
    assert_eq!(duration("+30m"), Err(Error::Invalid));
    assert_eq!(duration("1hm"), Err(Error::Invalid));
}

#[test]
fn duration_sign_inside() {
    assert_eq!(duration("1h-30m"), Err(Error::Invalid));
    assert_eq!(duration("\u{663}s"), Err(Error::Invalid));
}

// E1: a slot that overlaps two blackouts is cancelled once.
#[test]
fn rota_count_one_tick_gap() {
    let r = Rota::new(vec![series(0, 10, 5)], vec![span(10, 11), span(12, 14)]);
    assert_eq!(r.count(span(0, 30)), 2);
    let r = Rota::new(vec![series(0, 10, 5)], vec![span(5, 10), span(40, 41), span(60, 61)]);
    assert_eq!(r.count(span(0, 12)), 2);
    let r = Rota::new(vec![series(0, 10, 5)], vec![span(0, 1)]);
    assert_eq!(r.count(span(20, 32)), 2);
}

#[test]
fn rota_count_two_blackouts_in_one_slot() {
    let r = Rota::new(vec![series(0, 10, 5)], vec![span(11, 12), span(13, 14)]);
    assert_eq!(r.count(span(0, 30)), 2);
    let one = |b: Vec<Span>, w: Span| Rota::new(vec![series(0, 10, 5)], b).count(w);
    assert_eq!((one(vec![span(25, 40)], span(0, 30)), one(vec![span(5, 10)], span(0, 10))), (3, 1));
    assert_eq!((one(vec![], span(5, 10)), one(vec![span(12, 13)], span(0, 30))), (0, 2));
}

// E2: slots of another series that start before the blackout still come, in order.
#[test]
fn agenda_narrow_slots_before_blackout() {
    let r = Rota::new(vec![series(1, 2, 1), series(0, 10, 6)], vec![span(5, 7)]);
    let got: Vec<(usize, i64)> = r.agenda(0).take(6).map(|(i, s)| (i, s.start)).collect();
    assert_eq!(got, [(0, 1), (0, 3), (0, 7), (0, 9), (1, 10), (0, 11)]);
    let r = Rota::new(vec![series(0, 4, 1), series(0, 2, 1)], vec![]);
    let got: Vec<(usize, i64)> = r.agenda(0).take(5).map(|(i, s)| (i, s.start)).collect();
    assert_eq!(got, [(0, 0), (1, 0), (1, 2), (0, 4), (1, 4)]);
}

// E3: equal when the slots are equal.
#[test]
fn equal_single_slot_series() {
    assert!(series(-3, MAX, 5) == series(-3, MAX - 1, 5));
    assert!(series(0, 10, 3) != series(0, 20, 3));
}

#[test]
fn equal_series_with_huge_periods() {
    assert!(series(-10, MAX, 12) == series(-10, MAX - 1, 12));
    assert!(series(0, MAX, 1) != series(0, MAX - 1, 1));
    assert!(series(-4, MAX, 5) != series(-3, MAX, 5));
}

// E4: a blackout added later that covers two others.
#[test]
fn black_out_across_two_blackouts() {
    let mut r = Rota::new(vec![series(0, 3, 1)], vec![span(10, 12), span(14, 16), span(21, 24)]);
    r.black_out(span(9, 20));
    assert!(r.cancelled(&span(9, 10)) && r.cancelled(&span(17, 18)));
    assert!(!r.cancelled(&span(8, 9)) && !r.cancelled(&span(20, 21)));
    r.black_out(span(19, 22));
    r.black_out(span(30, 31));
    assert!(r.cancelled(&span(9, 10)) && r.cancelled(&span(23, 24)) && r.cancelled(&span(30, 31)));
    assert!(!r.cancelled(&span(24, 25)) && !r.cancelled(&span(29, 30)));
}

#[test]
fn count_after_black_out() {
    let mut r = Rota::new(vec![series(0, 3, 1)], vec![span(10, 12), span(14, 16)]);
    r.black_out(span(9, 20));
    assert_eq!(r.count(span(0, 30)), 6);
}

// E5: equal series hash the same.
fn hash_of(s: Series) -> u64 {
    let mut h = DefaultHasher::new();
    s.hash(&mut h);
    h.finish()
}

#[test]
fn hash_equal_series() {
    assert_eq!(hash_of(series(0, 10, 3)), hash_of(series(10, 10, 3)));
    assert_eq!(hash_of(series(-7, 5, 4)), hash_of(series(13, 5, 4)));
}

#[test]
fn hash_single_slot_series() {
    assert_eq!(hash_of(series(-3, MAX, 5)), hash_of(series(-3, MAX - 1, 5)));
}

// Guards for code that is right as it is.
#[test]
fn span_len_full_line() {
    assert_eq!(span(MIN, MAX).len(), u64::MAX);
    assert_eq!(span(-3, 4).len(), 7);
}

#[test]
fn duration_lowest_tick() {
    assert_eq!(duration("-106751991167300d15h30m8s"), Ok(MIN));
    assert_eq!(duration("-9223372036854775808s"), Ok(MIN));
}
