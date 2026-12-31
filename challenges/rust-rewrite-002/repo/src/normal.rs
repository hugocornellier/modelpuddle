//! The normal distribution functions and `truncated_gauss_t` from
//! `cpp/rng.cpp` and `cpp/rng.hpp`.
//!
//! Credits: the CDF is by W. J. Cody, its inverse by Peter John Acklam
//! (<http://home.online.no/~pjacklam/notes/invnorm/>).

use crate::Timespan;

/// `double stdnormal_cdf( double u )`
pub fn stdnormal_cdf(u: f64) -> f64 {
    todo!()
}

/// `double stdnormal_inv( double p )`
pub fn stdnormal_inv(p: f64) -> f64 {
    todo!()
}

/// `truncated_gauss_t`: a truncated normal distribution that keeps its CDF
/// values. As in C++, the four settings are public and may be changed at any
/// time.
#[derive(Clone, Debug)]
pub struct TruncatedGauss {
    pub mean: Timespan,
    pub stddev: Timespan,
    pub min: Timespan,
    pub max: Timespan,
    min_cdf: f64,
    max_cdf: f64,
    cdf_set: bool,
}

impl TruncatedGauss {
    /// The C++ constructor with its default `min` and `max`.
    pub fn new(mean: Timespan, stddev: Timespan) -> Self {
        todo!()
    }

    /// The C++ constructor with all four arguments.
    pub fn with_bounds(mean: Timespan, stddev: Timespan, min: Timespan, max: Timespan) -> Self {
        todo!()
    }

    pub fn min_cdf(&self) -> f64 {
        todo!()
    }

    pub fn max_cdf(&self) -> f64 {
        todo!()
    }

    /// `void truncated_gauss_t::calculate_cdf()`
    pub fn calculate_cdf(&mut self) {
        todo!()
    }
}
