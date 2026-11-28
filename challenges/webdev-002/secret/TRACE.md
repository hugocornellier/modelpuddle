# webdev-002 ticket-to-test trace

The ticket (`description.md`) has five sentences. Each is quoted below by number, then every
grade test is mapped to the sentence it enforces. Tests marked `[regression]` check behaviour
the buggy app already has; they pass on the untouched repo (verify.sh checks this).

| # | Ticket sentence |
|---|---|
| S1 | When I change or clear a cell in the budget sheet, some formulas that use it keep showing an old result. |
| S2 | Every formula that depends on the cell, directly or through other formulas, should show the up-to-date result right after the edit, whatever order the formulas were typed in and wherever they sit on the sheet. |
| S3 | That includes totals over a range, such as =SUM(B1:B5): they should update when any cell the range covers changes, whether the range spans one column or several, is written from either corner, or is on another sheet. |
| S4 | A saved workbook should also show correct results when it is opened. |
| S5 | Circular references, such as a total whose range includes its own cell, should show #CYCLE!, and show a result again once the loop is removed. |

(S1 is the symptom; S2 to S5 are the requirements.)

## Grade tests

| File | Test | Sentence | What it checks |
|---|---|---|---|
| basics.test.ts | `[regression] shows the results of typed formulas` | S2 | Formulas typed after their inputs show results (arithmetic, ROUND, IF). Existing behaviour. |
| formula-chain.test.ts | `updates a formula that reads another formula, whatever order they were typed in` | S2 "directly or through other formulas", "whatever order the formulas were typed in" | B3 reads B1 and B2, B2 reads B1, B3 was typed before B2; after changing B1 both are current. Same as the public test. |
| chain-long.test.ts | `updates a long chain of formulas typed from the end of the chain back` | S2 "through other formulas", "whatever order" | A twelve-formula chain B1 to B12 (B12 is =A1, each other B<row> is =B<row+1>+A1), typed B1 first so the chain is entered from its end back; after changing A1 to 2 every link is current (B<row> = 2*(13-row)). Twelve links rule out a fixed small number of passes in sheet order. |
| formula-above-data.test.ts | `updates formulas placed above and left of the formulas they read` | S2 "wherever they sit on the sheet" | A1 reads C5 and D8, C5 reads D8, D8 reads D9; after changing D9 all three are current. |
| range-edit.test.ts | `updates a SUM over a range when a cell inside the range changes` | S3 "any cell the range covers changes" | =SUM(B1:B5) after changing B3. Same as the public test. |
| range-2d.test.ts | `updates a total over a range of several columns when a middle cell changes` | S3 "spans ... several" columns; S1/S2 "change or clear" | =SUM(A1:C3) after changing B2, changing C1, clearing A3 and changing A1. |
| range-of-formulas.test.ts | `updates a total over a range that holds formulas` | S2 "through other formulas" + S3 "any cell the range covers" | =SUM(B1:C3) where C1:C3 are formulas over B1:B3; after changing B2 both C2 and the total are current. |
| range-reversed.test.ts | `updates a range written from the bottom corner up` | S3 "written from either corner" | =SUM(B5:B1) after changing B3, and =SUM(C3:A1) after changing A2. The test first asserts the initial B6 total (15), which the buggy app already computes, so the cells a reversed range covers are the app's own reading of it. |
| range-other-sheet.test.ts | `updates a total over a range on another sheet` | S3 "or is on another sheet" | Summary!B1 =SUM(Expenses!B1:B4) after changing Expenses!B2 and Expenses!B3. Summary!B2 holds a value so a range resolved on the wrong sheet cannot pass by accident. |
| open-saved.test.ts | `shows correct results when opening a saved workbook` | S4 | `Workbook.fromJSON` with formulas listed before the cells they read, across two sheets, including a cross-sheet range. `fromJSON` is the load path the app's own storage uses (`src/io/storage.ts`). |
| cycles.test.ts | `[regression] shows #CYCLE! in circular references` | S5 "should show #CYCLE!" | A two-cell loop and a self-reference show #CYCLE!, and keep it after an input of the loop changes. Existing behaviour. |
| cycle-range.test.ts | `shows #CYCLE! for a total whose range includes its own cell, and a result once it does not` | S5 "such as a total whose range includes its own cell, should show #CYCLE!", "show a result again once the loop is removed" | B3 =SUM(B1:B5) with B3 inside its own range shows #CYCLE! (the buggy app sees only the corners B1 and B5 and shows 12); changing B3 to =SUM(B1:B2) gives 3. Not a regression test. |
| cycle-broken.test.ts | `[regression] shows results again once a circular reference is removed` | S5 "show a result again once the loop is removed" | Replacing one formula of a loop with a number gives the other a result. Existing behaviour. |

## Public tests

| File | Test | Sentence |
|---|---|---|
| basics.test.ts | `[regression] shows the results of typed formulas` | S2 |
| formula-chain.test.ts | `updates a formula that reads another formula, whatever order they were typed in` | S2 |
| range-edit.test.ts | `updates a SUM over a range when a cell inside the range changes` | S3 |

## Behaviour the tests do not check

- No test checks how cells downstream of a cycle display, how fast recalculation is, the
  order in which cells are evaluated, undo, fill, CSV, or the UI. Only values read through
  `getValue` and `display` after an edit or a load are checked.
- No test checks the internal API (`collectReferences`, `DependencyGraph`); every test goes
  through the public `Workbook` methods (`setCell`, `getValue`, `display`, `fromJSON`), so
  any correct fix in `src/` passes.
- Expected values use only plain numbers, SUM, ROUND and IF, whose results the buggy app
  already computes correctly for freshly typed formulas.
