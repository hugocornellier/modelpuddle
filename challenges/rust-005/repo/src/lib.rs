//! Watering slots for the Lumen irrigation controller, on a line of
//! integer ticks.
//!
//! Rules that hold for the whole crate:
//!
//! - A tick is an `i64`, and every `i64` is a tick.
//! - A [`Span`] is the half-open range `start..end` with `start < end`: it
//!   holds `start` and not `end`. Two spans overlap when they share a tick.
//! - A [`Series`] with anchor `a`, period `p` and width `w` has the slot
//!   `a + k*p .. a + k*p + w` for each integer `k` for which both ends of
//!   that range, computed exactly, are ticks. There are no other slots: near
//!   the two ends of the tick line a series stops. Apart from the getters
//!   `anchor`, `period` and `width` and the `Debug` output, every operation
//!   on a series, `==` included, depends only on its slots.
//! - No function panics, and every result is exact.

mod parse;
mod rota;
mod series;

pub use parse::duration;
pub use rota::{Agenda, Rota};
pub use series::Series;

/// The half-open range of ticks `start..end`, with `start < end`.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub struct Span {
    pub start: i64,
    pub end: i64,
}

impl Span {
    /// The span `start..end`, or `None` unless `start < end`.
    pub fn new(start: i64, end: i64) -> Option<Span> {
        (start < end).then_some(Span { start, end })
    }

    /// The number of ticks in the span.
    pub fn len(&self) -> u64 {
        self.end.wrapping_sub(self.start) as u64
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Error {
    /// The input breaks a stated rule.
    Invalid,
    /// The exact result is not an `i64`.
    Overflow,
}
