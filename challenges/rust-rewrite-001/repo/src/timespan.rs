//! Port of `cpp/timespan.hpp` and `cpp/timespan.cpp`. Every `todo!()` is a function to write.
//! SPDX-License-Identifier: GPL-3.0-only

// Remove this line once the functions are written.
#![allow(dead_code, unused_variables)]

use std::fmt;
use std::ops::{Add, AddAssign, Div, DivAssign, Mul, MulAssign, Neg, Rem, RemAssign, Sub, SubAssign};

/// The number types that the C++ templates are used with (their `Rep` parameter):
/// `i32` is `int`, `i64` is `int64_t`, `u32` is `unsigned`, `f32` is `float` and `f64` is `double`.
/// Add the methods you need to this trait and its impls.
pub trait Rep: Copy {}

impl Rep for i32 {}
impl Rep for i64 {}
impl Rep for u32 {}
impl Rep for f32 {}
impl Rep for f64 {}

/// `timespan_t`: a time in whole milliseconds.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, PartialOrd, Ord)]
pub struct Timespan {
    time: i64,
}

impl Timespan {
    pub fn from_millis<N: Rep>(millis: N) -> Timespan {
        todo!()
    }

    pub fn from_seconds<N: Rep>(seconds: N) -> Timespan {
        todo!()
    }

    pub fn from_minutes<N: Rep>(minutes: N) -> Timespan {
        todo!()
    }

    pub fn from_native<N: Rep>(t: N) -> Timespan {
        todo!()
    }

    pub fn to_native(t: Timespan) -> i64 {
        todo!()
    }

    pub fn total_millis(self) -> i64 {
        todo!()
    }

    pub fn total_seconds(self) -> f64 {
        todo!()
    }

    pub fn total_minutes(self) -> f64 {
        todo!()
    }

    pub fn zero() -> Timespan {
        todo!()
    }

    pub fn max() -> Timespan {
        todo!()
    }

    pub fn min() -> Timespan {
        todo!()
    }
}

/// `sc_format_to` in `cpp/timespan.cpp`.
impl fmt::Display for Timespan {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        todo!()
    }
}

impl AddAssign for Timespan {
    fn add_assign(&mut self, right: Timespan) {
        todo!()
    }
}

impl SubAssign for Timespan {
    fn sub_assign(&mut self, right: Timespan) {
        todo!()
    }
}

impl RemAssign for Timespan {
    fn rem_assign(&mut self, right: Timespan) {
        todo!()
    }
}

impl<N: Rep> MulAssign<N> for Timespan {
    fn mul_assign(&mut self, right: N) {
        todo!()
    }
}

impl<N: Rep> DivAssign<N> for Timespan {
    fn div_assign(&mut self, right: N) {
        todo!()
    }
}

impl Neg for Timespan {
    type Output = Timespan;
    fn neg(self) -> Timespan {
        todo!()
    }
}

impl Add for Timespan {
    type Output = Timespan;
    fn add(self, right: Timespan) -> Timespan {
        todo!()
    }
}

impl Sub for Timespan {
    type Output = Timespan;
    fn sub(self, right: Timespan) -> Timespan {
        todo!()
    }
}

impl Rem for Timespan {
    type Output = Timespan;
    fn rem(self, right: Timespan) -> Timespan {
        todo!()
    }
}

/// `timespan * number`.
impl<N: Rep> Mul<N> for Timespan {
    type Output = Timespan;
    fn mul(self, right: N) -> Timespan {
        todo!()
    }
}

/// `number * timespan`, for each number type.
macro_rules! number_times_timespan {
    ($($number:ty),*) => {$(
        impl Mul<Timespan> for $number {
            type Output = Timespan;
            fn mul(self, right: Timespan) -> Timespan {
                todo!()
            }
        }
    )*};
}
number_times_timespan!(i32, i64, u32, f32, f64);

/// `timespan / number`.
impl<N: Rep> Div<N> for Timespan {
    type Output = Timespan;
    fn div(self, right: N) -> Timespan {
        todo!()
    }
}

/// `timespan / timespan`: how many times `right` fits in `self`, as a number.
impl Div<Timespan> for Timespan {
    type Output = f64;
    fn div(self, right: Timespan) -> f64 {
        todo!()
    }
}
