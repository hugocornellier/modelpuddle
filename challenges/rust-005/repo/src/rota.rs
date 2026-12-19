use crate::{Series, Span};

/// A list of series and a list of blackouts. A slot that overlaps a
/// blackout is cancelled.
pub struct Rota {
    series: Vec<Series>,
    blackouts: Vec<Span>,
}

impl Rota {
    /// The series keep their order: `series[i]` has the index `i`. The
    /// blackouts may come in any order.
    pub fn new(series: Vec<Series>, blackouts: Vec<Span>) -> Rota {
        let mut merged: Vec<Span> = Vec::with_capacity(blackouts.len());
        for b in blackouts {
            match merged.last_mut() {
                Some(m) if b.start <= m.end => m.end = m.end.max(b.end),
                _ => merged.push(b),
            }
        }
        Rota { series, blackouts: merged }
    }

    /// Adds the blackout `b`: from now on a slot that overlaps `b` is
    /// cancelled too.
    pub fn black_out(&mut self, b: Span) {
        let i = self.blackouts.partition_point(|x| x.end < b.start);
        match self.blackouts.get_mut(i) {
            Some(x) if x.start <= b.end => *x = Span { start: x.start.min(b.start), end: x.end.max(b.end) },
            _ => self.blackouts.insert(i, b),
        }
    }

    /// The blackout with the highest start among those that overlap `slot`.
    fn blocker(&self, slot: &Span) -> Option<&Span> {
        let n = self.blackouts.partition_point(|b| b.start < slot.end);
        self.blackouts[..n].last().filter(|b| b.end > slot.start)
    }

    /// Whether `slot` overlaps a blackout.
    pub fn cancelled(&self, slot: &Span) -> bool {
        self.blocker(slot).is_some()
    }

    /// The number of slots, of all series together, that overlap `within`
    /// and are not cancelled.
    pub fn count(&self, within: Span) -> u128 {
        let mut total = 0;
        for s in &self.series {
            let w = s.width() as i128;
            let (lo, hi) = (within.start as i128 - w + 1, within.end as i128);
            let mut gone = 0;
            for b in &self.blackouts {
                gone += s.starts_in((b.start as i128 - w + 1).max(lo), (b.end as i128).min(hi));
            }
            total += (s.starts_in(lo, hi) - gone) as u128;
        }
        total
    }

    /// Every slot of every series whose start is at or after `from`, with
    /// its series index, leaving out the cancelled ones. Each slot comes
    /// once, in order of start, and slots with the same start in order of
    /// series index. A call of `next` takes time that grows with the
    /// number of series and blackouts, not with the number of cancelled
    /// slots it passes over.
    pub fn agenda(&self, from: i64) -> Agenda<'_> {
        Agenda { rota: self, at: Some((from, 0)) }
    }
}

/// The iterator that [`Rota::agenda`] returns.
pub struct Agenda<'a> {
    rota: &'a Rota,
    at: Option<(i64, usize)>,
}

impl Iterator for Agenda<'_> {
    type Item = (usize, Span);

    fn next(&mut self) -> Option<(usize, Span)> {
        loop {
            let (t, n) = self.at?;
            let mut best: Option<(usize, Span)> = None;
            for (i, s) in self.rota.series.iter().enumerate() {
                let c = if i < n { t.checked_add(1).and_then(|u| s.next_from(u)) } else { s.next_from(t) };
                if let Some(c) = c.filter(|c| best.is_none_or(|(_, b)| c.start < b.start)) {
                    best = Some((i, c));
                }
            }
            let (i, b) = best?;
            match self.rota.blocker(&b) {
                Some(x) if x.start <= b.start => self.at = Some((x.end, 0)),
                Some(x) => self.at = Some((x.start, 0)),
                None => {
                    self.at = Some((b.start, i + 1));
                    return best;
                }
            }
        }
    }
}
