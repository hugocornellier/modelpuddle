//! Rust port of the SimulationCraft random number code in `cpp/`.
//!
//! The C++ code is GPL-3.0, so this port is GPL-3.0 too. Project:
//! <https://github.com/simulationcraft/simc>
//!
//! The C++ files are the specification: with the same seed and the same calls,
//! every function returns what the C++ returns and draws as many numbers from
//! the engine as the C++ draws.

// No warnings about the arguments of functions that are still `todo!()`.
#![allow(unused)]

mod engine;
mod normal;
mod number;
mod rng;
mod timespan;

pub use engine::{Engine, Xorshift128, Xorshift1024, Xoshiro256Plus};
pub use normal::{TruncatedGauss, stdnormal_cdf, stdnormal_inv};
pub use number::{Integer, Unsigned};
pub use rng::BasicRng;
pub use timespan::Timespan;

/// The default generator.
pub type Rng = BasicRng<Xoshiro256Plus>;
