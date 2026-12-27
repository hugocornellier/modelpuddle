use rota::{Rota, Series, Span};

// E2: a long blackout after a wide slot that starts before it, with a tie.
#[test]
fn agenda_long_blackout() {
    let far = 1 << 55;
    let wide = Series::new(0, 1 << 60, 10).unwrap();
    let r = Rota::new(vec![wide, Series::new(0, 2, 1).unwrap()], vec![Span::new(5, far).unwrap()]);
    let got: Vec<(usize, i64)> = r.agenda(0).take(4).map(|(i, s)| (i, s.start)).collect();
    assert_eq!(got, [(1, 0), (1, 2), (1, 4), (1, far)]);
    let r = Rota::new(vec![Series::new(0, 2, 1).unwrap()], vec![Span::new(4, far).unwrap()]);
    let got: Vec<i64> = r.agenda(0).take(3).map(|(_, s)| s.start).collect();
    assert_eq!(got, [0, 2, far]);
}
