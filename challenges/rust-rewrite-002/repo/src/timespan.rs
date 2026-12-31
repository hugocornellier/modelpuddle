//! `timespan_t` from `cpp/timespan.hpp`. Complete: nothing to do in this file.

use std::ops::{Add, AddAssign};

/// A time in whole milliseconds.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, PartialOrd, Ord)]
pub struct Timespan(i64);

impl Timespan {
    /// `timespan_t::min()`
    pub const MIN: Timespan = Timespan(i64::MIN);

    pub const fn from_millis(millis: i64) -> Self {
        Timespan(millis)
    }

    /// `timespan_t::to_native( t )`
    pub const fn to_native(self) -> i64 {
        self.0
    }

    /// `timespan_t::from_native( t )` with an integer.
    pub const fn from_native(value: i64) -> Self {
        Timespan(value)
    }

    /// `timespan_t::from_native( t )` with a double: drops the fraction
    /// (rounds toward zero).
    pub const fn from_native_f64(value: f64) -> Self {
        Timespan(value as i64)
    }
}

impl Add for Timespan {
    type Output = Timespan;
    fn add(self, right: Timespan) -> Timespan {
        Timespan(self.0 + right.0)
    }
}

impl AddAssign for Timespan {
    fn add_assign(&mut self, right: Timespan) {
        self.0 += right.0;
    }
}
