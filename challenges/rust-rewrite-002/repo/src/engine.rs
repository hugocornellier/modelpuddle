//! The engines from `cpp/rng.cpp`.
//!
//! Credits: SplitMix64, xorshift128 and xorshift1024 by Sebastiano Vigna,
//! xoshiro256+ by David Blackman and Sebastiano Vigna (<http://prng.di.unimi.it/>).

/// What `BasicRng` needs from an engine. `Default` gives an engine whose state
/// is all zero (in `Xorshift1024` the position `p` too).
pub trait Engine: Default {
    /// The next 64 random bits.
    fn next(&mut self) -> u64;
    /// Fills the state from `start` with SplitMix64.
    fn seed(&mut self, start: u64);
    /// The name that the C++ engine returns.
    fn name(&self) -> &'static str;
}

/// `xorshift128_t`
#[derive(Clone, Debug, Default)]
pub struct Xorshift128 {
    s: [u64; 2],
}

/// `xoshiro256plus_t`
#[derive(Clone, Debug, Default)]
pub struct Xoshiro256Plus {
    s: [u64; 4],
}

/// `xorshift1024_t`
#[derive(Clone, Debug, Default)]
pub struct Xorshift1024 {
    s: [u64; 16],
    p: usize,
}

impl Engine for Xorshift128 {
    fn next(&mut self) -> u64 {
        todo!()
    }

    fn seed(&mut self, start: u64) {
        todo!()
    }

    fn name(&self) -> &'static str {
        todo!()
    }
}

impl Engine for Xoshiro256Plus {
    fn next(&mut self) -> u64 {
        todo!()
    }

    fn seed(&mut self, start: u64) {
        todo!()
    }

    fn name(&self) -> &'static str {
        todo!()
    }
}

impl Engine for Xorshift1024 {
    fn next(&mut self) -> u64 {
        todo!()
    }

    fn seed(&mut self, start: u64) {
        todo!()
    }

    fn name(&self) -> &'static str {
        todo!()
    }
}
