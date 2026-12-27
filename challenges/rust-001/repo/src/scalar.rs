//! Bare-word values: switches, integers, numbers, durations and sizes.

use crate::error::ErrorKind;
use crate::item::Item;
use crate::units;

/// Characters a bare value may contain.
pub(crate) fn word_char(c: char) -> bool {
    c.is_ascii_alphanumeric() || matches!(c, '_' | '-' | '+' | '.')
}

pub(crate) fn starts_word(c: char) -> bool {
    c.is_ascii_alphanumeric() || matches!(c, '-' | '+')
}

pub(crate) fn parse_word(word: &str) -> Result<Item, ErrorKind> {
    match word {
        "true" | "yes" | "on" => return Ok(Item::Bool(true)),
        "false" | "no" | "off" => return Ok(Item::Bool(false)),
        _ => {}
    }
    let numeric = word.starts_with(|c: char| c.is_ascii_digit() || c == '-' || c == '+');
    if !numeric {
        return Err(ErrorKind::BadWord(word.to_string()));
    }
    if let Some(n) = integer(word) {
        return Ok(Item::Int(n));
    }
    if let Some(x) = float(word) {
        return Ok(Item::Float(x));
    }
    if let Some(d) = units::parse_duration(word) {
        return Ok(Item::Duration(d));
    }
    if let Some(s) = units::parse_size(word) {
        return Ok(Item::Size(s));
    }
    Err(ErrorKind::BadNumber(word.to_string()))
}

/// Digits in `radix`, with single underscores allowed between digits.
fn clean_digits(text: &str, radix: u32) -> bool {
    !text.is_empty()
        && !text.starts_with('_')
        && !text.ends_with('_')
        && !text.contains("__")
        && text.chars().all(|c| c == '_' || c.is_digit(radix))
}

fn split_sign(word: &str) -> (bool, &str) {
    if let Some(rest) = word.strip_prefix('-') {
        (true, rest)
    } else if let Some(rest) = word.strip_prefix('+') {
        (false, rest)
    } else {
        (false, word)
    }
}

fn integer(word: &str) -> Option<i64> {
    let (negative, body) = split_sign(word);
    let (radix, digits) = if let Some(hex) = body.strip_prefix("0x") {
        (16, hex)
    } else if let Some(bin) = body.strip_prefix("0b") {
        (2, bin)
    } else {
        (10, body)
    };
    if !clean_digits(digits, radix) || digits.len() > 80 {
        return None;
    }
    let plain: String = digits.chars().filter(|&c| c != '_').collect();
    let magnitude = i128::from_str_radix(&plain, radix).ok()?;
    i64::try_from(if negative { -magnitude } else { magnitude }).ok()
}

fn float(word: &str) -> Option<f64> {
    let (_, body) = split_sign(word);
    let (mantissa, exponent) = match body.find(['e', 'E']) {
        Some(at) => (&body[..at], Some(&body[at + 1..])),
        None => (body, None),
    };
    let (whole, fraction) = match mantissa.split_once('.') {
        Some((whole, fraction)) => (whole, Some(fraction)),
        None => (mantissa, None),
    };
    if !clean_digits(whole, 10) {
        return None;
    }
    if fraction.is_some_and(|f| !clean_digits(f, 10)) {
        return None;
    }
    if let Some(e) = exponent {
        if !clean_digits(split_sign(e).1, 10) {
            return None;
        }
    }
    if fraction.is_none() && exponent.is_none() {
        return None;
    }
    let value: f64 = word.replace('_', "").parse().ok()?;
    value.is_finite().then_some(value)
}
