//! Assembles parsed statements into the section tree.
//!
//! Headers switch the section that following pairs are written into. A header
//! creates any missing sections on its path; the ones before the last are
//! `Implied`, the last one is `Header`. A pair's dotted name creates missing
//! sections as `Dotted`. Sections that already exist are checked with
//! `Section::admit`.

use crate::cursor::Pos;
use crate::error::{ConfigError, ErrorKind};
use crate::item::Item;
use crate::parser::{Key, Pair, Raw, Statement};
use crate::section::{Clash, Origin, Section, Via};

pub(crate) fn build(statements: Vec<Statement>) -> Result<Section, ConfigError> {
    let mut root = Section::new(Origin::Header);
    let mut current: Vec<String> = Vec::new();
    for statement in statements {
        match statement {
            Statement::Header { path, pos } => {
                open_header(&mut root, &path, pos)?;
                current = path.into_iter().map(|key| key.name).collect();
            }
            Statement::Pair(pair) => assign(descend(&mut root, &current), pair)?,
        }
    }
    Ok(root)
}

/// Shows a key path the way it would be written in a file.
pub(crate) fn show_path<'k>(keys: impl IntoIterator<Item = &'k str>) -> String {
    keys.into_iter().map(crate::printer::key_text).collect::<Vec<_>>().join(".")
}

fn shown(path: &[Key], upto: usize) -> String {
    show_path(path[..=upto].iter().map(|key| key.name.as_str()))
}

fn clash_error(clash: Clash, path: &[Key], at: usize, pos: Pos) -> ConfigError {
    let kind = match clash {
        Clash::Defined => ErrorKind::SectionDefined(shown(path, at)),
        Clash::Closed => ErrorKind::ClosedGroup(shown(path, at)),
        Clash::Mixed => ErrorKind::DuplicateKey(path[at].name.clone()),
    };
    ConfigError::at(kind, pos)
}

/// The section the current header opened. Its path was checked when the
/// header was read, so every step exists and is a section.
fn descend<'s>(mut section: &'s mut Section, path: &[String]) -> &'s mut Section {
    for name in path {
        let index = section.find(name).expect("header path was created");
        section = match section.item_mut(index) {
            Item::Section(child) => child,
            _ => unreachable!("header path holds only sections"),
        };
    }
    section
}

fn open_header(root: &mut Section, path: &[Key], pos: Pos) -> Result<(), ConfigError> {
    let mut section = root;
    for (at, key) in path.iter().enumerate() {
        let last = at + 1 == path.len();
        let (index, existed) = match section.find(&key.name) {
            Some(index) => (index, true),
            None => {
                let origin = if last { Origin::Header } else { Origin::Implied };
                (section.push(&key.name, Item::Section(Section::new(origin)), pos.line), false)
            }
        };
        section = match section.item_mut(index) {
            Item::Section(child) => child,
            _ => return Err(ConfigError::at(ErrorKind::NotASection(shown(path, at)), pos)),
        };
        if existed {
            let via = if last { Via::Header } else { Via::Passing };
            section.admit(via).map_err(|clash| clash_error(clash, path, at, pos))?;
        }
    }
    Ok(())
}

/// Writes one pair into `base`, following its dotted name.
fn assign(base: &mut Section, pair: Pair) -> Result<(), ConfigError> {
    let Pair { path, value, pos } = pair;
    let (leaf, _) = path.split_last().expect("a key path is never empty");
    let mut section = base;
    for (at, key) in path[..path.len() - 1].iter().enumerate() {
        let (index, existed) = match section.find(&key.name) {
            Some(index) => (index, true),
            None => (section.push(&key.name, Item::Section(Section::new(Origin::Dotted)), pos.line), false),
        };
        section = match section.item_mut(index) {
            Item::Section(child) => child,
            _ => return Err(ConfigError::at(ErrorKind::NotASection(shown(&path, at)), pos)),
        };
        if existed {
            section.admit(Via::Dots).map_err(|clash| clash_error(clash, &path, at, pos))?;
        }
    }
    if section.find(&leaf.name).is_some() {
        return Err(ConfigError::at(ErrorKind::DuplicateKey(leaf.name.clone()), pos));
    }
    let item = realize(value)?;
    section.push(&leaf.name, item, pos.line);
    Ok(())
}

/// Turns a parsed value into an item. Inline groups become `Group` sections
/// whose own dotted names are assembled like any other.
fn realize(value: Raw) -> Result<Item, ConfigError> {
    Ok(match value {
        Raw::Scalar(item) => item,
        Raw::List(values) => Item::List(values.into_iter().map(realize).collect::<Result<_, _>>()?),
        Raw::Group(pairs) => {
            let mut group = Section::new(Origin::Group);
            for pair in pairs {
                assign(&mut group, pair)?;
            }
            Item::Section(group)
        }
    })
}
