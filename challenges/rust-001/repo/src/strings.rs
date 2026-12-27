//! Quoted text: `"..."` with backslash escapes, and `'...'` taken literally.
//! Both kinds end on the line they start on.

use crate::cursor::Cursor;
use crate::error::{ConfigError, ErrorKind};

/// Reads a double-quoted string. The cursor is on the opening quote.
pub(crate) fn quoted(cur: &mut Cursor) -> Result<String, ConfigError> {
    cur.expect('"')?;
    let mut out = String::new();
    loop {
        match cur.peek() {
            None | Some('\n') | Some('\r') => return Err(cur.fail(ErrorKind::UnterminatedString)),
            Some('"') => {
                cur.bump();
                return Ok(out);
            }
            Some('\\') => {
                let at = cur.pos();
                cur.bump();
                out.push(escape(cur).map_err(|kind| ConfigError::at(kind, at))?);
            }
            Some(c) => {
                cur.bump();
                out.push(c);
            }
        }
    }
}

/// Reads a single-quoted string, where a backslash is just a backslash.
pub(crate) fn literal(cur: &mut Cursor) -> Result<String, ConfigError> {
    cur.expect('\'')?;
    let body = cur.take_while(|c| c != '\'' && c != '\n' && c != '\r').to_string();
    if !cur.eat('\'') {
        return Err(cur.fail(ErrorKind::UnterminatedString));
    }
    Ok(body)
}

fn escape(cur: &mut Cursor) -> Result<char, ErrorKind> {
    let c = cur.bump().ok_or(ErrorKind::UnterminatedString)?;
    Ok(match c {
        'n' => '\n',
        't' => '\t',
        'r' => '\r',
        '0' => '\0',
        '"' => '"',
        '\'' => '\'',
        '\\' => '\\',
        'u' => return unicode(cur),
        other => return Err(ErrorKind::BadEscape(other.to_string())),
    })
}

/// `\u{1F3B2}`: one to six hex digits in braces.
fn unicode(cur: &mut Cursor) -> Result<char, ErrorKind> {
    if !cur.eat('{') {
        return Err(ErrorKind::BadEscape("u".to_string()));
    }
    let digits = cur.take_while(|c| c.is_ascii_hexdigit()).to_string();
    let bad = || ErrorKind::BadEscape(format!("u{{{}", digits));
    if !cur.eat('}') || digits.is_empty() || digits.len() > 6 {
        return Err(bad());
    }
    let code = u32::from_str_radix(&digits, 16).map_err(|_| bad())?;
    char::from_u32(code).ok_or_else(bad)
}

/// Writes `text` as a double-quoted string that `quoted` reads back unchanged.
pub(crate) fn quote(text: &str) -> String {
    let mut out = String::with_capacity(text.len() + 2);
    out.push('"');
    for c in text.chars() {
        match c {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\n' => out.push_str("\\n"),
            '\t' => out.push_str("\\t"),
            '\r' => out.push_str("\\r"),
            '\0' => out.push_str("\\0"),
            c if c.is_control() => out.push_str(&format!("\\u{{{:x}}}", c as u32)),
            c => out.push(c),
        }
    }
    out.push('"');
    out
}
