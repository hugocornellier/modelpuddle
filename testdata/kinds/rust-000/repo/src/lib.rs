/// Largest value of a non-empty slice.
pub fn max(values: &[i32]) -> i32 {
    let mut best = 0;
    for &value in &values[1..] {
        if value > best {
            best = value;
        }
    }
    best
}
