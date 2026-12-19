use crate::{Error, Span};

const MIN: i128 = i64::MIN as i128;
const MAX: i128 = i64::MAX as i128;

/// Recurring slots with an anchor, a period and a width (see the crate
/// rules).
#[derive(Clone, Copy, Debug, Hash)]
pub struct Series {
    anchor: i64,
    period: i64,
    width: i64,
}

impl Series {
    /// The series, or `Error::Invalid` unless `1 <= width <= period`.
    pub fn new(anchor: i64, period: i64, width: i64) -> Result<Series, Error> {
        if width < 1 || width >= period {
            return Err(Error::Invalid);
        }
        Ok(Series { anchor, period, width })
    }

    pub fn anchor(&self) -> i64 {
        self.anchor
    }

    pub fn period(&self) -> i64 {
        self.period
    }

    pub fn width(&self) -> i64 {
        self.width
    }

    fn slot(&self, k: i128) -> Option<Span> {
        let start = self.anchor as i128 + k * self.period as i128;
        let end = start + self.width as i128;
        if start < MIN || end > MAX {
            return None;
        }
        Some(Span { start: start as i64, end: end as i64 })
    }

    /// The slot that holds tick `t`, if there is one.
    pub fn slot_at(&self, t: i64) -> Option<Span> {
        let k = (t as i128 - self.anchor as i128).div_euclid(self.period as i128);
        self.slot(k).filter(|s| t < s.end)
    }

    /// The first slot whose start is at or after `t`, if there is one.
    pub fn next_from(&self, t: i64) -> Option<Span> {
        let k = -(self.anchor as i128 - t as i128).div_euclid(self.period as i128);
        self.slot(k)
    }

    /// The number of slots whose start lies in `lo..hi`.
    pub(crate) fn starts_in(&self, lo: i128, hi: i128) -> u64 {
        let (a, p) = (self.anchor as i128, self.period as i128);
        if lo >= hi {
            return 0;
        }
        let first = -(a - lo).div_euclid(p);
        let past = -(a - hi).div_euclid(p);
        (past - first) as u64
    }

    /// The number of slots that overlap `within`.
    pub fn count(&self, within: Span) -> u64 {
        self.starts_in(within.start as i128, within.end as i128)
    }

    /// The number of ticks of `within` that lie in a slot.
    pub fn busy(&self, within: Span) -> u64 {
        let (a, p, w) = (self.anchor as i128, self.period as i128, self.width as i128);
        let first = a - (a - MIN).div_euclid(p) * p;
        let last = a + (MAX - w - a).div_euclid(p) * p + w;
        let f = |x: i128| {
            let x = x.clamp(first, last) - a;
            x / p * w + (x % p).min(w)
        };
        (f(within.end as i128) - f(within.start as i128)) as u64
    }
}

impl PartialEq for Series {
    fn eq(&self, other: &Series) -> bool {
        // The same slots: the same period and width, and anchors that differ
        // by a whole number of periods.
        let phase = |s: &Series| s.anchor.rem_euclid(s.period);
        (self.period, self.width, phase(self)) == (other.period, other.width, phase(other))
    }
}

impl Eq for Series {}
