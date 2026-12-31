//! Rust port of `timespan_t`, the time type of the SimulationCraft engine. The C++ original is in `cpp/`.
//! SPDX-License-Identifier: GPL-3.0-only

mod timespan;

pub use timespan::{Rep, Timespan};
