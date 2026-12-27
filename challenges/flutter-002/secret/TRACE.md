# flutter-002 test trace

Every grade test, mapped to the ticket sentence it enforces. The grade suite
is `secret/tests/grade/challenge_test.dart`. It is the public suite, byte for
byte, plus two helpers (`typeNote`, typing a note one key at a time at the
caret; `expectOrder`, which row is above which) and nine more tests, so the public tests are traced here too.

The tests drive the app only through what a user sees and touches: the item
name text, the tick box, the `+` and `−` buttons (tooltips "More" and
"Fewer"), the bin (tooltip "Remove"), the note field, the "Add an item"
field, and the "Name", "Aisle", "Added" and "Hide ticked" view controls. They
read back only what is on screen: which names are shown and in what order
(top to bottom), each row's tick box, the note field's caret,
its quantity text and its note text. A row is the `ListTile` that holds the
item's name, the same row finder the public tests use, so any fix that the
public tests accept keeps it. No test looks at keys, ids, element identity,
State objects, the model classes, or how many widgets are built.

## Ticket sentences

| # | Sentence |
|---|---|
| S1 | My grocery list gets mixed up as soon as I sort it or turn on Hide ticked. |
| S2 | With Hide ticked on, I tapped the bin on Eggs and Bread was removed instead. |
| S3 | With the list sorted by Name or Aisle, ticking a box, tapping + or −, or typing a note sometimes changes a different item from the one on that row. |
| S4 | Notes wander too: after I remove an item, the item below it shows the removed item's note instead of its own. |
| S5 | Whatever the sort order, and whether ticked items are hidden or not, every control on a row should change the item shown on that row, and each note should stay with its own item when I sort, hide or show ticked items, or remove something. |
| S6 | I sometimes keep two lines with the same name, like Apples for a pie and Apples for lunches, and those need to stay separate too. |

S1 is the summary; every test below enforces it through a more specific
sentence.

## Public tests (also in the grade suite)

| Test | Checks | Sentence |
|---|---|---|
| `with Hide ticked on, the bin removes the item on its row` | Milk, Bread, Eggs; tick Milk, Hide ticked, bin on Eggs: Eggs is gone, Bread stays, and Milk and Bread are back when ticked items are shown | S2 (the ticket's own example), S5 (bin, hidden) |
| `a note stays with its item when a row above it is removed` | notes on Milk, Bread, Eggs; remove Bread: Milk and Eggs keep their own notes | S4 (the ticket's own example), S5 (remove) |

The stub fails both.

## Hidden tests

| Test | Checks | Sentence |
|---|---|---|
| `ticking a row while sorted by name ticks that item` | sorted by Name, tick Milk, then tick Bread and untick Milk: only the touched row's box changes, and in Added order Bread is the one ticked | S3 (ticking, sorted by Name), S5 |
| `plus and minus change the item on their row while sorted by aisle` | sorted by Aisle, + + on Milk, + on Bread, − on Milk: Milk 2, Apples 1, Bread 2, also in Added order | S3 (+ and −, sorted by Aisle), S5 |
| `a note typed while sorted belongs to the item on that row` | sorted by Name, type "semi-skimmed" into Milk's note one key at a time at the caret, the way a person types (the caret must stay in the field): only Milk has that note, in Name, Added and Aisle order | S3 (typing a note, sorted), S5 (note stays when I sort) |
| `notes follow their items through every sort order` | five notes (Lettuce makes the Aisle order differ from the Name order), then Name, Aisle, Added, Aisle, Name: the rows are in that order and every row shows its own item's note each time | S5 (whatever the sort order; note stays when I sort), S1 |
| `notes follow their items when ticked rows are hidden and shown again` | tick Milk, Hide ticked: Bread and Eggs keep their notes; tick Bread while hidden: Eggs keeps its note; show ticked: all three notes are right | S5 (hide or show ticked items; a control while hidden) |
| `two items with the same name keep their own notes` | Apples "for pie", Apples "for lunches", Bread; remove the first Apples: the other keeps "for lunches", also sorted by Name | S6 (the ticket's own example), S5 (remove) |
| `controls on one of two same-name rows change only that one` | tick the first Apples, + on the second: each change lands on its own row; hide ticked, remove the visible Apples, show ticked: the ticked one at quantity 1 remains | S6, S5 (tick, +, bin, hidden) |
| `removing a row while sorted by name removes that item and no note moves` | sorted by Name, bin on Milk, then on Eggs: the touched item goes and the others keep their notes in both orders | S5 (bin whatever the sort order; notes stay when I remove something), S3 |
| `after a removal, every control changes the item on its row` | Milk, Bread, Eggs, Apples; remove Bread; tick Eggs, + on Apples, note "green" on Apples: each change is on its own row, also after sorting by Name | S5 ("every control on a row should change the item shown on that row"; notes stay when I remove something), S4 |

The stub fails every hidden test.

## Wrong fixes and the tests that catch them

Each passes public 2/2. `verify.sh` checks the exact set of failing hidden
tests.

| Patch | What it does | Grade | Failing tests |
|---|---|---|---|
| `01-remove-only` | keys rows by id and maps only the bin to the item | 8/11 | ticking sorted, plus and minus sorted, note typed sorted |
| `02-by-name` | keys and maps rows by item name | 9/11 | both same-name tests (S6) |
| `03-resync-on-name` | callbacks take the item; the note field resyncs only when the row's name changes | 10/11 | two items with the same name keep their own notes (S6) |
| `04-note-by-position` | keys by id and maps tick, + and −, and the bin, but the note callback stays by position | 10/11 | note typed sorted |
| `05-mapped-when-hidden` | keys by id and maps to the item only while Hide ticked is on | 7/11 | ticking sorted, plus and minus sorted, note typed sorted, removing sorted |
| `06-no-sort` | keys and maps rows by id, and drops sorting so the shown order is always Added | 10/11 | every sort order |
| `07-controller-per-build` | maps by id, rows not keyed, and the tile makes a new note controller on every build (the caret is lost after each key) | 10/11 | note typed sorted |

## Correct fixes

The reference fix and three different alternatives pass public 2/2 and
grade 11/11: model methods by id plus rows keyed by id (reference); object
keys plus looking the item's index up when a control is used (`identity`);
one note controller per item id owned by the screen, rows not keyed
(`lifted-notes`); model methods that take the item, rows not keyed, and the
note field resynced when its row is handed a different item (`resync`).
