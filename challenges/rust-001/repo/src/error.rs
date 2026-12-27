//! Errors from reading a config file. Every error carries the line and column
//! where the problem was found, counted from 1.

use std::fmt;

use crate::cursor::Pos;

#[derive(Debug, Clone, PartialEq)]
pub enum ErrorKind {
    /// The text ended in the middle of a statement.
    UnexpectedEnd,
    /// A specific character was required here.
    Expected(char),
    /// A key (bare word or quoted) was required here.
    ExpectedKey,
    /// A value was required here.
    ExpectedValue,
    /// Something other than a comment followed a complete statement.
    TrailingText,
    /// A string was not closed before the end of its line.
    UnterminatedString,
    /// A backslash escape the format does not know.
    BadEscape(String),
    /// A word that starts like a number but is not one.
    BadNumber(String),
    /// A bare word that is not a value (strings need quotes).
    BadWord(String),
    /// A key that is already set in its section.
    DuplicateKey(String),
    /// A header for a section that is already defined.
    SectionDefined(String),
    /// A path that runs through something that is not a section.
    NotASection(String),
    /// An attempt to add to a group written inline with `{ }`.
    ClosedGroup(String),
}

impl fmt::Display for ErrorKind {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            ErrorKind::UnexpectedEnd => write!(f, "unexpected end of file"),
            ErrorKind::Expected(c) => write!(f, "expected \"{}\"", c),
            ErrorKind::ExpectedKey => write!(f, "expected a key"),
            ErrorKind::ExpectedValue => write!(f, "expected a value"),
            ErrorKind::TrailingText => write!(f, "unexpected text after the statement"),
            ErrorKind::UnterminatedString => write!(f, "string is not closed on its line"),
            ErrorKind::BadEscape(e) => write!(f, "unknown escape \"\\{}\"", e),
            ErrorKind::BadNumber(w) => write!(f, "\"{}\" is not a valid number, duration or size", w),
            ErrorKind::BadWord(w) => write!(f, "\"{}\" is not a value (put text in quotes)", w),
            ErrorKind::DuplicateKey(k) => write!(f, "duplicate key \"{}\"", k),
            ErrorKind::SectionDefined(p) => write!(f, "section \"{}\" is already defined", p),
            ErrorKind::NotASection(p) => write!(f, "\"{}\" is a value, not a section", p),
            ErrorKind::ClosedGroup(p) => write!(f, "\"{}\" is an inline group and cannot be extended", p),
        }
    }
}

#[derive(Debug, Clone, PartialEq)]
pub struct ConfigError {
    kind: ErrorKind,
    line: usize,
    column: usize,
}

impl ConfigError {
    pub(crate) fn at(kind: ErrorKind, pos: Pos) -> Self {
        ConfigError { kind, line: pos.line, column: pos.column }
    }

    pub fn kind(&self) -> &ErrorKind {
        &self.kind
    }

    pub fn line(&self) -> usize {
        self.line
    }

    pub fn column(&self) -> usize {
        self.column
    }
}

impl fmt::Display for ConfigError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "line {}, column {}: {}", self.line, self.column, self.kind)
    }
}

impl std::error::Error for ConfigError {}
