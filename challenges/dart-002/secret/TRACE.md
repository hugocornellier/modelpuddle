# dart-002 ticket-to-test trace

Ticket sentences (description.md), numbered:

- **T1** "I keep my household budget in a tallysheet Sheet. B2:B13 holds what I spent each month and B14 is =SUM(B2:B13)."
- **T2** "When I change January (B2) or December (B13), B14 updates."
- **T3** "When I change or clear any month in between, B14 keeps the old total."
- **T4** "Sums over a row, like =SUM(C2:N2), and over a block, like =SUM(B2:D13), go stale the same way."
- **T5** "B1 is my income, B15 is =B1-B14 and B17 is =B15/B1. After I change B1, B15 shows the new amount but B17 is
  sometimes still worked out from the old B15. It does not happen on every sheet."
- **T6** "Saving the sheet to CSV and opening it again shows the right numbers."
- **T7** "Undo and redo have the same problems."
- **T8** "What I expect: after any edit, undo or redo, every formula shows the result for what the cells it uses hold
  now, whether it uses them directly or through other formulas, and wherever those cells are on the sheet."
- **T9** "Cells caught in a circular reference show #CYCLE!, and so do formulas that use them. That works today and
  should keep working."

All 16 hidden tests are in `secret/tests/grade/challenge_test.dart`. The grader also runs the 4 public tests.
The public "changing March" test is repeated in the grade suite; the public income and CSV tests are covered
there by the savings-rate and CSV oracle tests; the public display test (number formats) is kept out of the
grade suite because the ticket says nothing about formats. Every test drives the public `Sheet` API
(`set`, `clear`, `undo`, `redo`, `number`, `display`) and, for T6, `sheetToCsv` and `sheetFromCsv`. The budget
helper builds the ticket's sheet: income 52000 in B1, twelve months in B2:B13 (total 4885), B14, B15 and B17
as in T1 and T5. `budget(rateTypedFirst: true)` types B17 before B15, the "not on every sheet" case of T5.

| Hidden test | What it checks | Enforces |
|---|---|---|
| `formulas show their result when typed` | B14, B15, B17 right on the fresh budget | T1, T5 (baseline, passes on the stub) |
| `changing January or December updates the total` | B2 and B13 edits move B14 | T2 (what works today, passes on the stub) |
| `changing March updates the total` (also public) | B4 edit moves B14 and B15 | T3, T8 |
| `changing any month in between updates the total` | each of B3 to B12 changed in turn; B14 always equals the month sum | T3, T8 |
| `clearing a month updates the total` | clearing B7 then B10 lowers B14, and B15 through it | T3 ("or clear"), T8 |
| `row sums follow every cell in the row` | O2 =SUM(C2:N2): interior cells F2 changed and J2 cleared | T4 (row) |
| `block sums follow every cell in the block` | F1 =SUM(B2:D13): interior C7, corner-row D2, corner B13 and interior C12 | T4 (block) |
| `the savings rate uses the new amount left over` | after B1 changes, B17 equals new B15 / B1, with B15 typed before and after B17 | T5, T8 ("through other formulas") |
| `formulas reached through a longer chain of formulas` | D1 =A1+C1 where C1 reads B1 reads A1, typed first and last; A1 changed | T5 ("sometimes"), T8 ("directly or through other formulas") |
| `formulas above, left of or between the cells they use` | A1 reads A2 reads A3 reads A4, all above their inputs; E5 =SUM(F5:H5) with H5 =F5*3; C8 =B8+D8 between its inputs | T8 ("wherever those cells are on the sheet") |
| `sums over months that are formulas themselves` | B8 =B7*2 inside the summed range; B7 changed: B8, B14, B15, B17 | T3, T5, T8 |
| `undo and redo keep the total current` | undo/redo of a B4 edit and of clearing B9 | T7 with T3, T8 |
| `undo and redo keep the savings rate current` | undo/redo of the B1 change, both typing orders | T7 with T5, T8 |
| `circular references show #CYCLE! and so do formulas that use them` | A1, B1, C1 cycle plus D1 and E1 that use it; then C1 made a number: all show numbers | T9 (passes on the stub), T8 after the cycle is broken |
| `a sum that includes itself through a cell in its range is circular` | E1 =SUM(E2:E4) with E3 =E1/2: E1, E3 and F1 =E1+1 show #CYCLE!; then E3 made a number | T9 ("cells caught in a circular reference"), T4 |
| `every edit, undo and redo matches the sheet saved and opened again` | 17 mixed edits, clears, undos and redos; after each, every cell of A1:D20 displays what the CSV round trip of the same sheet displays | T6 (reopening is right), T7, T8 |

Notes on scope:

- The CSV oracle (last test) only uses T6's own claim: a sheet saved and opened again shows the right numbers.
  `Sheet.load` evaluates the whole sheet in dependency order, and with ranges fixed it is right by T8.
- The two circular-reference tests only use T9's two cases: cells in the cycle, and formulas that use them.
  The range case is a cycle by T4 and T8 (a range reads every cell in it).

Things the tests deliberately do not check, because the ticket does not state them: listener calls, number
formats beyond the public display test, CSV quoting, fill and copy, formulas that do not parse, `#REF!`,
batches and `clearRange` as undo steps, function results other than SUM and arithmetic, the order of
`dependentsOf`/`precedentsOf`, and performance.
