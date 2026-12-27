//! Sections: ordered sets of keys, each holding a value or a nested section.
//!
//! A section can come into being in four ways, recorded as its `Origin`.
//! Each section is defined once: by its own header, by dotted names, or by an
//! inline group. A header or dotted name that reaches a section which already
//! exists goes through `Section::admit`, which decides whether that is allowed.

use crate::item::Item;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Origin {
    /// Only named on the way to a deeper header: `world` in `[world.spawn]`.
    Implied,
    /// Opened by its own `[header]`.
    Header,
    /// Made by dotted names such as `spawn.x = 1`.
    Dotted,
    /// Written inline as `{ ... }`. Complete as written.
    Group,
}

/// How a statement reaches a section that already exists.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Via {
    /// The section is the one a header names: `[world.spawn]` reaching `world.spawn`.
    Header,
    /// The section lies on the way to a deeper header: `[world.spawn]` reaching `world`.
    Passing,
    /// A dotted name continues into the section: `spawn.x = 1` reaching `spawn`.
    Dots,
}

/// Why a statement may not reach a section the way it tries to.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Clash {
    /// The section is already defined, and this would define it again.
    Defined,
    /// The section was made one way and this statement adds to it another way.
    Mixed,
    /// The section is an inline group.
    Closed,
}

#[derive(Debug, Clone, PartialEq)]
pub struct Entry {
    pub key: String,
    pub item: Item,
    /// Line of the statement that set this key.
    pub line: usize,
}

#[derive(Debug, Clone, PartialEq)]
pub struct Section {
    origin: Origin,
    entries: Vec<Entry>,
}

impl Section {
    pub(crate) fn new(origin: Origin) -> Self {
        Section { origin, entries: Vec::new() }
    }

    pub fn origin(&self) -> Origin {
        self.origin
    }

    pub fn len(&self) -> usize {
        self.entries.len()
    }

    pub fn is_empty(&self) -> bool {
        self.entries.is_empty()
    }

    pub fn entries(&self) -> &[Entry] {
        &self.entries
    }

    pub fn keys(&self) -> impl Iterator<Item = &str> {
        self.entries.iter().map(|e| e.key.as_str())
    }

    pub fn get(&self, key: &str) -> Option<&Item> {
        self.entries.iter().find(|e| e.key == key).map(|e| &e.item)
    }

    /// The entry for `key`, if any.
    pub fn entry(&self, key: &str) -> Option<&Entry> {
        self.entries.iter().find(|e| e.key == key)
    }

    pub fn section(&self, key: &str) -> Option<&Section> {
        self.get(key).and_then(Item::as_section)
    }

    pub(crate) fn find(&self, key: &str) -> Option<usize> {
        self.entries.iter().position(|e| e.key == key)
    }

    /// Adds a key that is not yet present and returns its index.
    pub(crate) fn push(&mut self, key: &str, item: Item, line: usize) -> usize {
        debug_assert!(self.find(key).is_none());
        self.entries.push(Entry { key: key.to_string(), item, line });
        self.entries.len() - 1
    }

    pub(crate) fn item_mut(&mut self, index: usize) -> &mut Item {
        &mut self.entries[index].item
    }

    /// Checks that a statement may reach this existing section `via` the given
    /// route, and records what it defines.
    pub(crate) fn admit(&mut self, via: Via) -> Result<(), Clash> {
        match (via, self.origin) {
            (_, Origin::Group) => Err(Clash::Closed),
            (Via::Passing, _) => Ok(()),
            (Via::Header, Origin::Implied) => {
                self.origin = Origin::Header;
                Ok(())
            }
            (Via::Header, _) => Err(Clash::Defined),
            (Via::Dots, Origin::Dotted) => Ok(()),
            (Via::Dots, _) => Err(Clash::Mixed),
        }
    }
}
