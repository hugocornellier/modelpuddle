I keep my household budget in a tallysheet Sheet. B2:B13 holds what I spent each month and B14 is =SUM(B2:B13). When I change January (B2) or December (B13), B14 updates. When I change or clear any month in between, B14 keeps the old total. Sums over a row, like =SUM(C2:N2), and over a block, like =SUM(B2:D13), go stale the same way.

There is a second problem. B1 is my income, B15 is =B1-B14 and B17 is =B15/B1. After I change B1, B15 shows the new amount but B17 is sometimes still worked out from the old B15. It does not happen on every sheet. Saving the sheet to CSV and opening it again shows the right numbers. Undo and redo have the same problems.

What I expect: after any edit, undo or redo, every formula shows the result for what the cells it uses hold now, whether it uses them directly or through other formulas, and wherever those cells are on the sheet. Cells caught in a circular reference show #CYCLE!, and so do formulas that use them. That works today and should keep working.
