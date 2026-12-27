//! Declares which keys a config may set, of which kind, and in which range,
//! and reports every problem with a document at once.

use std::fmt;

use crate::document::{Document, split_path};
use crate::item::{Item, Kind};

#[derive(Debug, Clone, PartialEq)]
pub struct Field {
    pub path: String,
    pub kind: Kind,
    pub required: bool,
    pub min: Option<f64>,
    pub max: Option<f64>,
}

#[derive(Debug, Clone, PartialEq)]
pub enum Problem {
    Missing(String),
    WrongKind { path: String, expected: Kind, found: Kind },
    OutOfRange { path: String, value: String, min: Option<f64>, max: Option<f64> },
    Unknown(String),
}

impl Problem {
    pub fn path(&self) -> &str {
        match self {
            Problem::Missing(p) | Problem::Unknown(p) => p,
            Problem::WrongKind { path, .. } | Problem::OutOfRange { path, .. } => path,
        }
    }
}

fn bound(value: Option<f64>) -> String {
    value.map_or_else(|| "any".to_string(), |v| v.to_string())
}

impl fmt::Display for Problem {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Problem::Missing(p) => write!(f, "\"{}\" is required", p),
            Problem::WrongKind { path, expected, found } => {
                write!(f, "\"{}\" should be a {}, found a {}", path, expected, found)
            }
            Problem::OutOfRange { path, value, min, max } => {
                write!(f, "\"{}\" is {}, outside {} to {}", path, value, bound(*min), bound(*max))
            }
            Problem::Unknown(p) => write!(f, "\"{}\" is not a known setting", p),
        }
    }
}

#[derive(Debug, Clone, Default)]
pub struct Schema {
    fields: Vec<Field>,
    strict: bool,
}

impl Schema {
    pub fn new() -> Self {
        Schema::default()
    }

    fn add(mut self, path: &str, kind: Kind, required: bool) -> Self {
        assert!(split_path(path).is_some(), "schema path \"{}\" is not a key path", path);
        self.fields.push(Field { path: path.to_string(), kind, required, min: None, max: None });
        self
    }

    pub fn required(self, path: &str, kind: Kind) -> Self {
        self.add(path, kind, true)
    }

    pub fn optional(self, path: &str, kind: Kind) -> Self {
        self.add(path, kind, false)
    }

    /// Limits the field added last. Applies to integers, numbers, durations
    /// (in seconds) and sizes (in bytes).
    pub fn range(mut self, min: Option<f64>, max: Option<f64>) -> Self {
        let field = self.fields.last_mut().expect("range follows a field");
        field.min = min;
        field.max = max;
        self
    }

    /// Reports keys no field covers. A field of kind section covers
    /// everything under it.
    pub fn strict(mut self) -> Self {
        self.strict = true;
        self
    }

    pub fn fields(&self) -> &[Field] {
        &self.fields
    }

    pub fn check(&self, doc: &Document) -> Vec<Problem> {
        let mut problems = Vec::new();
        for field in &self.fields {
            match doc.get(&field.path) {
                None if field.required => problems.push(Problem::Missing(field.path.clone())),
                None => {}
                Some(item) => check_field(field, item, &mut problems),
            }
        }
        if self.strict {
            for path in doc.values().keys() {
                if !self.covers(path) {
                    problems.push(Problem::Unknown(path.clone()));
                }
            }
        }
        problems
    }

    fn covers(&self, path: &str) -> bool {
        let Some(keys) = split_path(path) else { return false };
        self.fields.iter().any(|field| {
            let Some(want) = split_path(&field.path) else { return false };
            if field.kind == Kind::Section {
                keys.starts_with(&want)
            } else {
                keys == want
            }
        })
    }
}

fn measure(item: &Item) -> Option<f64> {
    match item {
        Item::Int(n) => Some(*n as f64),
        Item::Float(x) => Some(*x),
        Item::Duration(d) => Some(d.as_secs_f64()),
        Item::Size(s) => Some(*s as f64),
        _ => None,
    }
}

fn check_field(field: &Field, item: &Item, problems: &mut Vec<Problem>) {
    let fits = item.kind() == field.kind || (field.kind == Kind::Float && item.kind() == Kind::Int);
    if !fits {
        problems.push(Problem::WrongKind { path: field.path.clone(), expected: field.kind, found: item.kind() });
        return;
    }
    let Some(value) = measure(item) else { return };
    let low = field.min.is_some_and(|min| value < min);
    let high = field.max.is_some_and(|max| value > max);
    if low || high {
        problems.push(Problem::OutOfRange {
            path: field.path.clone(),
            value: crate::printer::inline(item),
            min: field.min,
            max: field.max,
        });
    }
}
