Formulas show old results after I edit cells.

We keep our team budget in sheetd. Formulas are right when I first type them,
but after I change a number some of them keep showing the old result.

Example: A1 is 10, A2 is 20, A3 is 30, B1 is =SUM(A1:A3) and C1 is =B1*2.
C1 shows 120. Then I set A2 to 25: B1 still shows 60 and C1 still shows 120.
Changing A1 or A3 works. Formulas from our template, like =$B$1*A2, also keep
their old result when B1 changes.

After I set a cell, every formula that uses it must show the new result the
next time I read it. That includes formulas that use it through other
formulas, through a range of any shape with its corners written in any order
(=SUM(A1:C3) or =SUM(C3:A1) when B2 changes), and through references with $
in them ($B$1, $B1 and B$1, also as range corners like =SUM($A$1:A3)).

Please don't fix this by throwing the cache away: our sheets are big. We
watch Stats().Evaluations. After I change a cell and read the sheet, each
formula that uses that cell should be computed exactly once more, and no
other formula should be computed again. Reading cells again without a change
must not compute anything. Circular references must still show #CYCLE!.
