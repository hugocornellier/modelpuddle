//! Values a config file can hold.

use std::fmt;
use std::time::Duration;

use crate::section::Section;

#[derive(Debug, Clone, PartialEq)]
pub enum Item {
    Text(String),
    Int(i64),
    Float(f64),
    Bool(bool),
    Duration(Duration),
    /// A size in bytes.
    Size(u64),
    List(Vec<Item>),
    Section(Section),
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Kind {
    Text,
    Int,
    Float,
    Bool,
    Duration,
    Size,
    List,
    Section,
}

impl Kind {
    pub fn name(self) -> &'static str {
        match self {
            Kind::Text => "text",
            Kind::Int => "integer",
            Kind::Float => "number",
            Kind::Bool => "switch",
            Kind::Duration => "duration",
            Kind::Size => "size",
            Kind::List => "list",
            Kind::Section => "section",
        }
    }
}

impl fmt::Display for Kind {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.name())
    }
}

impl Item {
    pub fn kind(&self) -> Kind {
        match self {
            Item::Text(_) => Kind::Text,
            Item::Int(_) => Kind::Int,
            Item::Float(_) => Kind::Float,
            Item::Bool(_) => Kind::Bool,
            Item::Duration(_) => Kind::Duration,
            Item::Size(_) => Kind::Size,
            Item::List(_) => Kind::List,
            Item::Section(_) => Kind::Section,
        }
    }

    pub fn as_text(&self) -> Option<&str> {
        match self {
            Item::Text(t) => Some(t),
            _ => None,
        }
    }

    pub fn as_int(&self) -> Option<i64> {
        match self {
            Item::Int(n) => Some(*n),
            _ => None,
        }
    }

    /// Integers are accepted where a number is wanted.
    pub fn as_float(&self) -> Option<f64> {
        match self {
            Item::Float(x) => Some(*x),
            Item::Int(n) => Some(*n as f64),
            _ => None,
        }
    }

    pub fn as_bool(&self) -> Option<bool> {
        match self {
            Item::Bool(b) => Some(*b),
            _ => None,
        }
    }

    pub fn as_duration(&self) -> Option<Duration> {
        match self {
            Item::Duration(d) => Some(*d),
            _ => None,
        }
    }

    pub fn as_size(&self) -> Option<u64> {
        match self {
            Item::Size(s) => Some(*s),
            _ => None,
        }
    }

    pub fn as_list(&self) -> Option<&[Item]> {
        match self {
            Item::List(items) => Some(items),
            _ => None,
        }
    }

    pub fn as_section(&self) -> Option<&Section> {
        match self {
            Item::Section(s) => Some(s),
            _ => None,
        }
    }
}
