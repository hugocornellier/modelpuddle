//! Integer types for the generic functions of `BasicRng`. Complete: nothing to
//! do in this file.

/// A primitive integer. The conversions are the same as `static_cast` in C++
/// (for values that fit).
pub trait Integer: Copy {
    const ZERO: Self;
    fn to_f64(self) -> f64;
    /// Drops the fraction (rounds toward zero).
    fn from_f64(value: f64) -> Self;
}

/// An integer type without a sign.
pub trait Unsigned: Integer {}

macro_rules! integers {
    ($($t:ty)*) => {$(
        impl Integer for $t {
            const ZERO: Self = 0;
            fn to_f64(self) -> f64 {
                self as f64
            }
            fn from_f64(value: f64) -> Self {
                value as $t
            }
        }
    )*};
}

integers!(i8 i16 i32 i64 isize u8 u16 u32 u64 usize);

impl Unsigned for u8 {}
impl Unsigned for u16 {}
impl Unsigned for u32 {}
impl Unsigned for u64 {}
impl Unsigned for usize {}
