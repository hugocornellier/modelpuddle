//! `basic_rng_t` from `cpp/rng.hpp` and `cpp/rng_impl.hpp`.
//!
//! C++ has several functions with the same name. The comment on each function
//! here names the C++ one it ports.

use crate::{Engine, Integer, Timespan, TruncatedGauss, Unsigned, stdnormal_cdf, stdnormal_inv};

/// Random number generator around an engine.
#[derive(Debug, Default)]
pub struct BasicRng<E: Engine> {
    engine: E,
    gauss_pair_value: f64,
    gauss_pair_use: bool,
}

impl<E: Engine> BasicRng<E> {
    /// A generator with an all-zero engine and no saved gauss value. Call
    /// `seed` before use.
    pub fn new() -> Self {
        Self::default()
    }

    /// `const char* name() const`
    pub fn name(&self) -> &'static str {
        todo!()
    }

    /// `void seed( uint64_t s )`
    pub fn seed(&mut self, s: u64) {
        todo!()
    }

    /// `uint64_t reseed()`
    pub fn reseed(&mut self) -> u64 {
        todo!()
    }

    /// `void reset()`
    pub fn reset(&mut self) {
        todo!()
    }

    /// `double real()`
    pub fn real(&mut self) -> f64 {
        todo!()
    }

    /// `bool roll( double chance )`
    pub fn roll(&mut self, chance: f64) -> bool {
        todo!()
    }

    /// `double range( double min, double max )`
    pub fn range(&mut self, min: f64, max: f64) -> f64 {
        todo!()
    }

    /// `double range( double max )`
    pub fn range_max(&mut self, max: f64) -> f64 {
        todo!()
    }

    /// `T range( T min, T max )` for integers
    pub fn range_int<T: Integer>(&mut self, min: T, max: T) -> T {
        todo!()
    }

    /// `T range( T max )` for integers
    pub fn range_int_max<T: Integer>(&mut self, max: T) -> T {
        todo!()
    }

    /// `U& range( T& container )`: one element of `items`, which is not empty
    pub fn pick<'a, T>(&mut self, items: &'a [T]) -> &'a T {
        todo!()
    }

    /// `void shuffle( T first, T last )`
    pub fn shuffle<T>(&mut self, items: &mut [T]) {
        todo!()
    }

    /// `double gauss( double mean, double stddev )`
    ///
    /// Polar Box-Muller, adapted in C++ from code (c) Copyright 1994, Everett
    /// F. Carter Jr. Permission is granted by the author to use this software
    /// for any application provided this copyright notice is preserved.
    pub fn gauss(&mut self, mean: f64, stddev: f64) -> f64 {
        todo!()
    }

    /// `double gauss_ab( double mean, double stddev, double min, double max )`
    pub fn gauss_ab(&mut self, mean: f64, stddev: f64, min: f64, max: f64) -> f64 {
        todo!()
    }

    /// `double gauss_a( double mean, double stddev, double min )`
    pub fn gauss_a(&mut self, mean: f64, stddev: f64, min: f64) -> f64 {
        todo!()
    }

    /// `double gauss_b( double mean, double stddev, double max )`
    pub fn gauss_b(&mut self, mean: f64, stddev: f64, max: f64) -> f64 {
        todo!()
    }

    /// `double exponential( double nu )`
    pub fn exponential(&mut self, nu: f64) -> f64 {
        todo!()
    }

    /// `double exgauss( double gauss_mean, double gauss_stddev, double exp_nu )`
    pub fn exgauss(&mut self, gauss_mean: f64, gauss_stddev: f64, exp_nu: f64) -> f64 {
        todo!()
    }

    /// `T gauss( T mean, T stddev )` for unsigned integers
    pub fn gauss_uint<T: Unsigned>(&mut self, mean: T, stddev: T) -> T {
        todo!()
    }

    /// `T exgauss( T gauss_mean, T gauss_stddev, T exp_nu )` for unsigned integers
    pub fn exgauss_uint<T: Unsigned>(&mut self, gauss_mean: T, gauss_stddev: T, exp_nu: T) -> T {
        todo!()
    }

    /// `timespan_t range( timespan_t min, timespan_t max )`
    pub fn range_time(&mut self, min: Timespan, max: Timespan) -> Timespan {
        todo!()
    }

    /// `timespan_t gauss( timespan_t mean, timespan_t stddev )`
    pub fn gauss_time(&mut self, mean: Timespan, stddev: Timespan) -> Timespan {
        todo!()
    }

    /// `timespan_t gauss_ab( timespan_t mean, timespan_t stddev, timespan_t min, timespan_t max )`
    pub fn gauss_ab_time(
        &mut self,
        mean: Timespan,
        stddev: Timespan,
        min: Timespan,
        max: Timespan,
    ) -> Timespan {
        todo!()
    }

    /// `timespan_t gauss_a( timespan_t mean, timespan_t stddev, timespan_t min )`
    pub fn gauss_a_time(&mut self, mean: Timespan, stddev: Timespan, min: Timespan) -> Timespan {
        todo!()
    }

    /// `timespan_t gauss_b( timespan_t mean, timespan_t stddev, timespan_t max )`
    pub fn gauss_b_time(&mut self, mean: Timespan, stddev: Timespan, max: Timespan) -> Timespan {
        todo!()
    }

    /// `timespan_t exponential( timespan_t nu )`
    pub fn exponential_time(&mut self, nu: Timespan) -> Timespan {
        todo!()
    }

    /// `timespan_t exgauss( timespan_t mean, timespan_t stddev, timespan_t nu )`
    pub fn exgauss_time(&mut self, mean: Timespan, stddev: Timespan, nu: Timespan) -> Timespan {
        todo!()
    }

    /// `timespan_t gauss( truncated_gauss_t& g )`
    pub fn gauss_truncated(&mut self, g: &mut TruncatedGauss) -> Timespan {
        todo!()
    }

    /// `timespan_t exgauss( truncated_gauss_t& g, timespan_t nu )`
    pub fn exgauss_truncated(&mut self, g: &mut TruncatedGauss, nu: Timespan) -> Timespan {
        todo!()
    }
}
