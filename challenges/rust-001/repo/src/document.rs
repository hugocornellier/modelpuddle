//! A parsed config file and typed lookups by dotted path.

use std::collections::BTreeMap;
use std::fmt;
use std::time::Duration;

use crate::builder;
use crate::cursor::Cursor;
use crate::error::ConfigError;
use crate::item::{Item, Kind};
use crate::parser;
use crate::section::Section;

#[derive(Debug, Clone, PartialEq)]
pub struct Document {
    root: Section,
}

/// Why a typed lookup found nothing usable.
#[derive(Debug, Clone, PartialEq)]
pub enum LookupError {
    /// The path is not written like a key path.
    BadPath(String),
    /// Nothing is set at the path.
    Missing(String),
    /// Something is set, but of another kind.
    WrongKind { path: String, expected: Kind, found: Kind },
}

impl fmt::Display for LookupError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            LookupError::BadPath(p) => write!(f, "\"{}\" is not a key path", p),
            LookupError::Missing(p) => write!(f, "\"{}\" is not set", p),
            LookupError::WrongKind { path, expected, found } => {
                write!(f, "\"{}\" should be a {} but is a {}", path, expected, found)
            }
        }
    }
}

impl std::error::Error for LookupError {}

/// Types a lookup can return.
pub trait FromItem: Sized {
    const KIND: Kind;
    fn from_item(item: &Item) -> Option<Self>;
}

impl FromItem for String {
    const KIND: Kind = Kind::Text;
    fn from_item(item: &Item) -> Option<Self> {
        item.as_text().map(str::to_string)
    }
}

impl FromItem for i64 {
    const KIND: Kind = Kind::Int;
    fn from_item(item: &Item) -> Option<Self> {
        item.as_int()
    }
}

impl FromItem for f64 {
    const KIND: Kind = Kind::Float;
    fn from_item(item: &Item) -> Option<Self> {
        item.as_float()
    }
}

impl FromItem for bool {
    const KIND: Kind = Kind::Bool;
    fn from_item(item: &Item) -> Option<Self> {
        item.as_bool()
    }
}

impl FromItem for Duration {
    const KIND: Kind = Kind::Duration;
    fn from_item(item: &Item) -> Option<Self> {
        item.as_duration()
    }
}

impl FromItem for Vec<String> {
    const KIND: Kind = Kind::List;
    fn from_item(item: &Item) -> Option<Self> {
        item.as_list()?.iter().map(|i| i.as_text().map(str::to_string)).collect()
    }
}

/// Splits a lookup path such as `world.spawn."safe zone".radius` into keys.
pub fn split_path(path: &str) -> Option<Vec<String>> {
    let mut cur = Cursor::new(path);
    let keys = parser::key_path(&mut cur).ok()?;
    cur.skip_blanks();
    if !cur.at_end() {
        return None;
    }
    Some(keys.into_iter().map(|k| k.name).collect())
}

impl Document {
    pub fn parse(text: &str) -> Result<Document, ConfigError> {
        let statements = parser::statements(text)?;
        Ok(Document { root: builder::build(statements)? })
    }

    pub fn root(&self) -> &Section {
        &self.root
    }

    /// The item at a dotted path. Inline groups are looked into like sections.
    pub fn get(&self, path: &str) -> Option<&Item> {
        let keys = split_path(path)?;
        let (last, parents) = keys.split_last()?;
        let mut section = &self.root;
        for key in parents {
            section = section.section(key)?;
        }
        section.get(last)
    }

    pub fn contains(&self, path: &str) -> bool {
        self.get(path).is_some()
    }

    pub fn section(&self, path: &str) -> Option<&Section> {
        self.get(path).and_then(Item::as_section)
    }

    /// The line that set the key at `path`.
    pub fn line_of(&self, path: &str) -> Option<usize> {
        let keys = split_path(path)?;
        let (last, parents) = keys.split_last()?;
        let mut section = &self.root;
        for key in parents {
            section = section.section(key)?;
        }
        section.entry(last).map(|e| e.line)
    }

    pub fn text(&self, path: &str) -> Option<&str> {
        self.get(path).and_then(Item::as_text)
    }

    pub fn int(&self, path: &str) -> Option<i64> {
        self.get(path).and_then(Item::as_int)
    }

    pub fn float(&self, path: &str) -> Option<f64> {
        self.get(path).and_then(Item::as_float)
    }

    pub fn switch(&self, path: &str) -> Option<bool> {
        self.get(path).and_then(Item::as_bool)
    }

    pub fn duration(&self, path: &str) -> Option<Duration> {
        self.get(path).and_then(Item::as_duration)
    }

    pub fn size(&self, path: &str) -> Option<u64> {
        self.get(path).and_then(Item::as_size)
    }

    pub fn list(&self, path: &str) -> Option<&[Item]> {
        self.get(path).and_then(Item::as_list)
    }

    /// A typed lookup that says why it failed.
    pub fn require<T: FromItem>(&self, path: &str) -> Result<T, LookupError> {
        if split_path(path).is_none() {
            return Err(LookupError::BadPath(path.to_string()));
        }
        let item = self.get(path).ok_or_else(|| LookupError::Missing(path.to_string()))?;
        T::from_item(item).ok_or_else(|| LookupError::WrongKind {
            path: path.to_string(),
            expected: T::KIND,
            found: item.kind(),
        })
    }

    /// A typed lookup with a fallback for a missing key. A key of the wrong
    /// kind is still an error.
    pub fn or<T: FromItem>(&self, path: &str, fallback: T) -> Result<T, LookupError> {
        match self.require(path) {
            Err(LookupError::Missing(_)) => Ok(fallback),
            other => other,
        }
    }

    /// Every value in the file by its full dotted path, sections flattened.
    /// Two files that set the same values give the same map, however their
    /// sections were written.
    pub fn values(&self) -> BTreeMap<String, Item> {
        let mut out = BTreeMap::new();
        flatten(&self.root, &mut Vec::new(), &mut out);
        out
    }
}

fn flatten<'d>(section: &'d Section, prefix: &mut Vec<&'d str>, out: &mut BTreeMap<String, Item>) {
    for entry in section.entries() {
        prefix.push(&entry.key);
        match &entry.item {
            Item::Section(child) if !child.is_empty() => flatten(child, prefix, out),
            item => {
                let item = match item {
                    Item::Section(_) => Item::Section(Section::new(crate::section::Origin::Group)),
                    other => other.clone(),
                };
                out.insert(builder::show_path(prefix.iter().copied()), item);
            }
        }
        prefix.pop();
    }
}

impl fmt::Display for Document {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&crate::printer::render(&self.root))
    }
}

impl std::str::FromStr for Document {
    type Err = ConfigError;
    fn from_str(text: &str) -> Result<Self, Self::Err> {
        Document::parse(text)
    }
}
