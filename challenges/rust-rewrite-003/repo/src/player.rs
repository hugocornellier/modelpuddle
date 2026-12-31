//! The variables an expression can read. This file is complete: do not change it.

use std::cell::Cell;
use std::collections::BTreeMap;

#[derive(Debug, Default)]
pub struct Variable {
    value: Cell<f64>,
    reads: Cell<u32>,
    constant: Cell<bool>,
}

impl Variable {
    /// The current value. Every call counts as one read.
    pub fn evaluate(&self) -> f64 {
        self.reads.set(self.reads.get() + 1);
        self.value.get()
    }

    /// Whether the value is known not to change any more. The answer may differ from one call to the next.
    pub fn is_constant(&self) -> bool {
        self.constant.get()
    }

    pub fn set(&self, value: f64) {
        self.value.set(value);
    }

    pub fn set_constant(&self, constant: bool) {
        self.constant.set(constant);
    }

    /// The number of reads since the last call of this function.
    pub fn take_reads(&self) -> u32 {
        self.reads.take()
    }
}

#[derive(Debug, Default)]
pub struct Player {
    variables: BTreeMap<String, Variable>,
}

impl Player {
    /// A player with these variables, all 0 and not constant.
    pub fn new(names: &[&str]) -> Player {
        let variables = names.iter().map(|n| (n.to_string(), Variable::default()));
        Player { variables: variables.collect() }
    }

    /// The variable with exactly this name.
    pub fn variable(&self, name: &str) -> Option<&Variable> {
        self.variables.get(name)
    }
}
