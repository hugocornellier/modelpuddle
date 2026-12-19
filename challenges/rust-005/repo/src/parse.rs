use crate::{Error, Series};
use std::num::IntErrorKind;

const UNITS: [(char, i64); 4] = [('d', 86400), ('h', 3600), ('m', 60), ('s', 1)];

/// Reads a number of ticks such as `90`, `1h30m` or `-2d`: an optional `-`,
/// then one or more parts, each one or more ASCII digits and a unit: `d`
/// (86400 ticks), `h` (3600), `m` (60) or `s` (1). Units come in that order,
/// each at most once. The last part may leave out its unit, which then is
/// `s`. The `-` negates the whole value. Returns `Error::Invalid` for any
/// other text, else `Error::Overflow` when the exact value is not an `i64`.
pub fn duration(text: &str) -> Result<i64, Error> {
    let (neg, mut rest) = match text.strip_prefix('-') {
        Some(r) => (true, r),
        None => (false, text),
    };
    if rest.is_empty() {
        return Err(Error::Invalid);
    }
    let (mut total, mut next, mut over) = (0i128, 0, false);
    while !rest.is_empty() {
        let n = rest.find(char::is_alphabetic).unwrap_or(rest.len());
        let (digits, tail) = rest.split_at(n);
        let mut chars = tail.chars();
        let unit = chars.next().ok_or(Error::Invalid)?;
        let i = UNITS.iter().position(|u| u.0 == unit).ok_or(Error::Invalid)?;
        if n == 0 || i < next {
            return Err(Error::Invalid);
        }
        next = i;
        rest = chars.as_str();
        let v = match digits.parse::<i128>() {
            Err(e) if *e.kind() != IntErrorKind::PosOverflow => return Err(Error::Invalid),
            v => v.ok().and_then(|v| v.checked_mul(UNITS[i].1 as i128)),
        };
        match v {
            Some(v) if v <= 1 << 63 => total += v,
            _ => over = true,
        }
        over |= total > 1 << 63;
    }
    match i64::try_from(if neg { -total } else { total }) {
        Ok(v) if !over => Ok(v),
        _ => Err(Error::Overflow),
    }
}

impl Series {
    /// Reads `anchor/period/width`, each part a [`duration`], and makes the
    /// series as [`Series::new`] does.
    pub fn parse(text: &str) -> Result<Series, Error> {
        let mut parts = text.split('/');
        let (Some(a), Some(p), Some(w), None) = (parts.next(), parts.next(), parts.next(), parts.next())
        else {
            return Err(Error::Invalid);
        };
        Series::new(duration(a)?, duration(p)?, duration(w)?)
    }
}
