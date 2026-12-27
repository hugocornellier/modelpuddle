use rota::{Series, Span, duration};

#[test]
fn count_includes_slot_running_into_window() {
    let s = Series::new(0, 10, 4).unwrap();
    assert_eq!(s.count(Span::new(2, 12).unwrap()), 2);
}

#[test]
fn duration_without_last_unit() {
    assert_eq!(duration("90"), Ok(90));
    assert_eq!(duration("1h30"), Ok(3630));
}
