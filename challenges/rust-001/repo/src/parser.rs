//! Reads config text into a flat list of statements. Nothing here knows about
//! sections that already exist; `builder` assembles the statements into a tree.
//!
//! ```text
//! file      = { blank | comment | statement }
//! statement = header | pair
//! header    = "[" path "]"
//! pair      = path "=" value
//! path      = key { "." key }
//! key       = bare | "\"text\"" | "'text'"
//! value     = text | word | list | group
//! list      = "[" [ value { "," value } [ "," ] ] "]"
//! group     = "{" [ pair { "," pair } [ "," ] ] "}"
//! ```

use crate::cursor::{Cursor, Pos};
use crate::error::{ConfigError, ErrorKind};
use crate::item::Item;
use crate::scalar;
use crate::strings;

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Key {
    pub name: String,
    pub pos: Pos,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) enum Raw {
    Scalar(Item),
    List(Vec<Raw>),
    Group(Vec<Pair>),
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Pair {
    pub path: Vec<Key>,
    pub value: Raw,
    pub pos: Pos,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) enum Statement {
    Header { path: Vec<Key>, pos: Pos },
    Pair(Pair),
}

/// Characters allowed in a key without quotes.
pub(crate) fn bare_key_char(c: char) -> bool {
    c.is_ascii_alphanumeric() || c == '_' || c == '-'
}

pub(crate) fn statements(text: &str) -> Result<Vec<Statement>, ConfigError> {
    let text = text.strip_prefix('\u{feff}').unwrap_or(text);
    let mut cur = Cursor::new(text);
    let mut out = Vec::new();
    loop {
        cur.skip_space();
        if cur.at_end() {
            return Ok(out);
        }
        let pos = cur.pos();
        if cur.eat('[') {
            cur.skip_blanks();
            let path = key_path(&mut cur)?;
            cur.skip_blanks();
            cur.expect(']')?;
            out.push(Statement::Header { path, pos });
        } else {
            out.push(Statement::Pair(pair(&mut cur)?));
        }
        cur.end_line()?;
    }
}

pub(crate) fn key_path(cur: &mut Cursor) -> Result<Vec<Key>, ConfigError> {
    let mut path = vec![key(cur)?];
    loop {
        cur.skip_blanks();
        if !cur.eat('.') {
            return Ok(path);
        }
        cur.skip_blanks();
        path.push(key(cur)?);
    }
}

fn key(cur: &mut Cursor) -> Result<Key, ConfigError> {
    let pos = cur.pos();
    let name = match cur.peek() {
        Some('"') => strings::quoted(cur)?,
        Some('\'') => strings::literal(cur)?,
        Some(c) if bare_key_char(c) => cur.take_while(bare_key_char).to_string(),
        None => return Err(cur.fail(ErrorKind::UnexpectedEnd)),
        Some(_) => return Err(cur.fail(ErrorKind::ExpectedKey)),
    };
    Ok(Key { name, pos })
}

fn pair(cur: &mut Cursor) -> Result<Pair, ConfigError> {
    let pos = cur.pos();
    let path = key_path(cur)?;
    cur.skip_blanks();
    cur.expect('=')?;
    cur.skip_blanks();
    let value = value(cur)?;
    Ok(Pair { path, value, pos })
}

fn value(cur: &mut Cursor) -> Result<Raw, ConfigError> {
    match cur.peek() {
        Some('"') => Ok(Raw::Scalar(Item::Text(strings::quoted(cur)?))),
        Some('\'') => Ok(Raw::Scalar(Item::Text(strings::literal(cur)?))),
        Some('[') => list(cur),
        Some('{') => group(cur),
        Some(c) if scalar::starts_word(c) => {
            let pos = cur.pos();
            let word = cur.take_while(scalar::word_char);
            scalar::parse_word(word).map(Raw::Scalar).map_err(|kind| ConfigError::at(kind, pos))
        }
        None => Err(cur.fail(ErrorKind::UnexpectedEnd)),
        Some(_) => Err(cur.fail(ErrorKind::ExpectedValue)),
    }
}

fn list(cur: &mut Cursor) -> Result<Raw, ConfigError> {
    cur.expect('[')?;
    let mut items = Vec::new();
    loop {
        cur.skip_space();
        if cur.eat(']') {
            return Ok(Raw::List(items));
        }
        items.push(value(cur)?);
        cur.skip_space();
        if !cur.eat(',') {
            cur.expect(']')?;
            return Ok(Raw::List(items));
        }
    }
}

fn group(cur: &mut Cursor) -> Result<Raw, ConfigError> {
    cur.expect('{')?;
    let mut pairs = Vec::new();
    loop {
        cur.skip_space();
        if cur.eat('}') {
            return Ok(Raw::Group(pairs));
        }
        pairs.push(pair(cur)?);
        cur.skip_space();
        if !cur.eat(',') {
            cur.expect('}')?;
            return Ok(Raw::Group(pairs));
        }
    }
}
