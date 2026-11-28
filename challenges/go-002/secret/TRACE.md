# go-002 hidden test trace

Every hidden test in `secret/tests/grade/sheetd_test.go`, each check in it,
and the ticket sentence (`description.md`) it enforces. Nothing is checked
that the ticket does not state. Values, function results and error codes
(SUM, MAX, SUMIF, AVERAGE, IF, &, unary minus, %) are computed by the
untouched evaluator and are the same before and after the fix whenever a
formula is first typed ("Formulas are right when I first type them").

Ticket sentences, numbered:

- T1 "Example: A1 is 10, A2 is 20, A3 is 30, B1 is =SUM(A1:A3) and C1 is =B1*2. C1 shows 120. Then I set A2 to 25: B1 still shows 60 and C1 still shows 120." (the bug; the fixed results 65 and 130 follow from T3)
- T2 "Changing A1 or A3 works. Formulas from our template, like =$B$1*A2, also keep their old result when B1 changes."
- T3 "After I set a cell, every formula that uses it must show the new result the next time I read it."
- T4 "That includes formulas that use it through other formulas,"
- T5 "through a range of any shape with its corners written in any order (=SUM(A1:C3) or =SUM(C3:A1) when B2 changes),"
- T6 "and through references with $ in them ($B$1, $B1 and B$1, also as range corners like =SUM($A$1:A3))."
- T7 "Please don't fix this by throwing the cache away ... After I change a cell and read the sheet, each formula that uses that cell should be computed exactly once more, and no other formula should be computed again."
- T8 "Reading cells again without a change must not compute anything."
- T9 "Circular references must still show #CYCLE!."

| Hidden test | Public | What it checks | Ticket |
| --- | --- | --- | --- |
| TestDirectReference | yes | B1 =A1+1 updates when A1 changes | T3 |
| TestTicketExample | yes | the ticket's exact example: after A2=25, B1 is 65 and C1 is 130 | T1, T3, T4 |
| TestEveryCellOfRange | no | 3x3 range A1:C3, 2x2 range B1:C2 (AVERAGE), the same 3x3 written C3:A1 and A3:C1, a row range A5:D5 and the same written D5:A5; every cell of every range is changed in turn, interior and corners, and every formula is re-read after each change | T3, T5 |
| TestDollarReferences | no | =$B$1*A2 (the ticket's template formula), =$B1+1 and =B$1+1 update when B1 changes; =$B$1*A2 also updates through its relative A2 | T2, T3, T6 |
| TestDollarRangeCorners | no | =SUM($A$1:A3), =SUM(A$1:$B3), =SUM($A1:B$2): interior, corner and second-column cells changed in turn | T5, T6 |
| TestChainedFormulas | no | cells read through =A1*10, =$A$2*10, =A$3*10, then MAX, SUMIF and & over those formulas, then =D1+1; also =-A1 and =A2% (references inside a unary minus and a percent) and =MAX(5,B3) (a reference that is not a function's first argument); each change shows at the end of the chain | T3, T4, T6 |
| TestOnlyAffectedFormulasRecomputed | no | after each change, reading the whole sheet (Workbook.Cells) computes exactly the formulas that use the changed cell directly or through other formulas, ranges or $, and reading again computes 0; unrelated cells (Q9, and A13 just below the range A1:A3) give 0 and a constant formula (=6*7) is never recomputed; after Y1 is rewritten from =X1*3 to =X2*3, a change to X1 no longer recomputes Y1; after D1 is cleared it is no longer computed | T3, T4, T6, T7, T8 |
| TestReadingAgainComputesNothing | no | three rounds of reading the whole sheet and single cells (range, $, AVERAGE over formulas, IF) compute 0 formulas; values stay right | T8 |
| TestCyclesStillReported | no | A1/B1 two-cell cycle, the formula C1 reading the cycle, the self-cycle D1 and a cycle through a range (E1 =SUM(E2:E3), E3 =E1) all show #CYCLE!; breaking a cycle by setting B1 to 5, or E3 to 4, makes the formulas on and after it show the new results; D1 stays #CYCLE! | T3, T4, T9 |

Counting notes for TestOnlyAffectedFormulasRecomputed (T7):

- set A2: B1 (range A1:A3) and C1 (through B1) = 2. D1 =$A$1+1 does not use A2.
- set A1: B1, C1, D1 ($A$1) = 3.
- set X2: Z1 (range X1:X2) = 1; Y1 =X1*3 does not use X2.
- set Q9: nothing uses Q9 = 0.
- set A13: nothing uses A13 = 0 (A1:A3 stops at row 3); A3 still shows 30.
- set X1: Y1, Z1 = 2.
- set Y1 to =X2*3: Y1 itself is new, so it is computed once = 1.
- set X1: only Z1 = 1 (Y1 no longer uses X1).
- clear D1: nothing used D1 = 0.
- set A1: B1, C1 = 2 (D1 is gone).

Formulas whose count could differ between a static reference list and
dynamic read tracking (IF with an untaken branch) are not counted after a
change; they appear only in TestReadingAgainComputesNothing, where no cell
changes.

Not checked, because the ticket does not ask for it: copy and fill, CSV,
HTTP, the order of Workbook.Cells, error codes other than #CYCLE!, and
behaviour while a cycle is still in place beyond it showing #CYCLE!.
