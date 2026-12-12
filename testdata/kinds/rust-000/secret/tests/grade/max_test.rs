#[test]
fn max_first() {
    assert_eq!(stats::max(&[9, 1, 2]), 9);
}

#[test]
fn max_last() {
    assert_eq!(stats::max(&[1, 2, 7]), 7);
}

#[test]
fn max_negative() {
    assert_eq!(stats::max(&[-5, -3, -9]), -3);
}
