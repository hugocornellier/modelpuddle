//! Durations (`90s`, `1h30m`, `250ms`) and byte sizes (`64KiB`, `10MB`).

use std::time::Duration;

/// Duration units from largest to smallest, in milliseconds. A duration lists
/// its parts largest first, each unit at most once: `1h30m` but not `30m1h`.
const TIME_UNITS: [(&str, u64); 5] = [
    ("d", 86_400_000),
    ("h", 3_600_000),
    ("m", 60_000),
    ("s", 1_000),
    ("ms", 1),
];

/// Size units. Binary ones (KiB) and decimal ones (KB) are both accepted.
const SIZE_UNITS: [(&str, u64); 7] = [
    ("GiB", 1 << 30),
    ("MiB", 1 << 20),
    ("KiB", 1 << 10),
    ("GB", 1_000_000_000),
    ("MB", 1_000_000),
    ("KB", 1_000),
    ("B", 1),
];

fn leading_digits(text: &str) -> usize {
    text.bytes().take_while(|b| b.is_ascii_digit()).count()
}

/// Matches the time unit at the start of `text`. `ms` is tried before `m`.
fn time_unit(text: &str) -> Option<(usize, &'static str, u64)> {
    if text.starts_with("ms") {
        return Some((4, "ms", 1));
    }
    TIME_UNITS
        .iter()
        .enumerate()
        .find(|(_, (name, _))| *name != "ms" && text.starts_with(name))
        .map(|(rank, (name, ms))| (rank, *name, *ms))
}

pub fn parse_duration(word: &str) -> Option<Duration> {
    let mut rest = word;
    let mut total: u64 = 0;
    let mut next_rank = 0;
    if rest.is_empty() {
        return None;
    }
    while !rest.is_empty() {
        let digits = leading_digits(rest);
        if digits == 0 || digits > 12 {
            return None;
        }
        let amount: u64 = rest[..digits].parse().ok()?;
        rest = &rest[digits..];
        let (rank, name, scale) = time_unit(rest)?;
        if rank < next_rank {
            return None;
        }
        next_rank = rank + 1;
        rest = &rest[name.len()..];
        total = total.checked_add(amount.checked_mul(scale)?)?;
    }
    Some(Duration::from_millis(total))
}

pub fn format_duration(value: Duration) -> String {
    let mut left = value.as_millis() as u64;
    if left == 0 {
        return "0s".to_string();
    }
    let mut out = String::new();
    for (name, scale) in TIME_UNITS {
        if left >= scale {
            out.push_str(&format!("{}{}", left / scale, name));
            left %= scale;
        }
    }
    out
}

pub fn parse_size(word: &str) -> Option<u64> {
    let digits = leading_digits(word);
    if digits == 0 || digits > 15 {
        return None;
    }
    let amount: u64 = word[..digits].parse().ok()?;
    let unit = &word[digits..];
    let (_, scale) = SIZE_UNITS.iter().find(|(name, _)| *name == unit)?;
    amount.checked_mul(*scale)
}

/// Writes a size with the largest unit that divides it exactly, binary first.
pub fn format_size(bytes: u64) -> String {
    if bytes == 0 {
        return "0B".to_string();
    }
    for (name, scale) in SIZE_UNITS {
        if bytes % scale == 0 {
            return format!("{}{}", bytes / scale, name);
        }
    }
    format!("{}B", bytes)
}
