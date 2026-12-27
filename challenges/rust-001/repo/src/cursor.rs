//! Character-level reading of config text, keeping track of line and column.

use crate::error::{ConfigError, ErrorKind};

/// A position in the source text. Both numbers start at 1.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Pos {
    pub line: usize,
    pub column: usize,
}

pub(crate) struct Cursor<'a> {
    text: &'a str,
    offset: usize,
    line: usize,
    column: usize,
}

impl<'a> Cursor<'a> {
    pub(crate) fn new(text: &'a str) -> Self {
        Cursor { text, offset: 0, line: 1, column: 1 }
    }

    pub(crate) fn pos(&self) -> Pos {
        Pos { line: self.line, column: self.column }
    }

    pub(crate) fn rest(&self) -> &'a str {
        &self.text[self.offset..]
    }

    pub(crate) fn peek(&self) -> Option<char> {
        self.rest().chars().next()
    }

    pub(crate) fn at_end(&self) -> bool {
        self.offset >= self.text.len()
    }

    pub(crate) fn bump(&mut self) -> Option<char> {
        let c = self.peek()?;
        self.offset += c.len_utf8();
        if c == '\n' {
            self.line += 1;
            self.column = 1;
        } else {
            self.column += 1;
        }
        Some(c)
    }

    pub(crate) fn eat(&mut self, want: char) -> bool {
        if self.peek() == Some(want) {
            self.bump();
            true
        } else {
            false
        }
    }

    pub(crate) fn expect(&mut self, want: char) -> Result<(), ConfigError> {
        if self.eat(want) {
            return Ok(());
        }
        let kind = if self.at_end() { ErrorKind::UnexpectedEnd } else { ErrorKind::Expected(want) };
        Err(self.fail(kind))
    }

    pub(crate) fn take_while(&mut self, mut keep: impl FnMut(char) -> bool) -> &'a str {
        let start = self.offset;
        while let Some(c) = self.peek() {
            if !keep(c) {
                break;
            }
            self.bump();
        }
        &self.text[start..self.offset]
    }

    /// Skips spaces and tabs.
    pub(crate) fn skip_blanks(&mut self) {
        self.take_while(|c| c == ' ' || c == '\t');
    }

    /// Skips blanks and a comment, stopping in front of the line break.
    pub(crate) fn skip_to_line_end(&mut self) {
        self.skip_blanks();
        if self.peek() == Some('#') {
            self.take_while(|c| c != '\n' && c != '\r');
        }
    }

    fn eat_line_break(&mut self) -> bool {
        if self.rest().starts_with("\r\n") {
            self.bump();
            self.bump();
            true
        } else {
            self.eat('\n')
        }
    }

    /// Skips blanks, comments and line breaks. Used between statements and
    /// inside lists and groups, which may span lines.
    pub(crate) fn skip_space(&mut self) {
        loop {
            self.skip_to_line_end();
            if !self.eat_line_break() {
                break;
            }
        }
    }

    /// Finishes a statement: only blanks and a comment may follow it on its line.
    pub(crate) fn end_line(&mut self) -> Result<(), ConfigError> {
        self.skip_to_line_end();
        if self.at_end() || self.eat_line_break() {
            Ok(())
        } else {
            Err(self.fail(ErrorKind::TrailingText))
        }
    }

    pub(crate) fn fail(&self, kind: ErrorKind) -> ConfigError {
        ConfigError::at(kind, self.pos())
    }
}
