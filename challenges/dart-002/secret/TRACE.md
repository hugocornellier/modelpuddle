# dart-002 ticket-to-test trace

Ticket sentences (description.md), numbered:

- **T1** "I use daybook to import our team calendars (.ics files) with parseCalendar and print them with formatAgenda."
- **T2** "Long lines lose spaces. The calendar server wraps long lines, and when a wrap falls just before a space, the
  two words get glued together: "Bring your laptop and charger." shows as "Bring yourlaptop and charger." This
  happens in titles, locations and descriptions."
- **T3** "A wrap in the middle of a word has to keep joining the word, like it does now."
- **T4** "Our office calendar export wraps lines with a tab instead of a space. Those events lose the rest of the text
  after the wrap, and parseCalendar gives me a warning about a line it cannot read. A line that starts with a space
  or a tab continues the line before it, and there should be no warning."
- **T5** "Only the one space or tab at the start of a wrapped line marks the wrap. Everything after it, including
  another space, is part of the text."
- **T6** "Files with Windows line endings and files with Unix line endings should both work."
- **T7** "Our onboarding event links to the share `\\fs01\new-hires`, which the file stores with every backslash
  doubled (`\\\\fs01\\new-hires`). The description shows `\fs01` and then `ew-hires` on a new line."
- **T8** "Titles, locations and descriptions should show exactly the text that was saved: a doubled backslash is one
  backslash, even when an n, a comma or a semicolon comes right after it."
- **T9** "A `\n` or `\N` is a line break, and `\,` and `\;` are a comma and a semicolon, in all three alike."
- **T10** "`CATEGORIES:Lee\, Sam,Planning` should give two categories, "Lee, Sam" and "Planning", not three. A comma
  without a backslash in front separates categories."
- **T11** "If I export a calendar with writeCalendar and import the file again with parseCalendar, I should get back
  the same titles, locations, descriptions and categories."

All 16 hidden tests are in `secret/tests/grade/challenge_test.dart`. The grader also runs the 4 public tests: the
public agenda and "wrap just before a space" tests are repeated in the grade suite, the public categories test is
covered by the plain categories test, and the public line break test by the `\n` and `\N` test. Every test drives
the public API only (`parseCalendar`, `writeCalendar`, `buildAgenda`, `formatAgenda`, `titleLine`, `Event`,
`Calendar`, `CalDate`, `CalTime`, `CalDateTime`). The `teamFile` helper builds one VEVENT in a calendar file with
Windows line endings, or Unix ones with `eol: '\n'`; `onlyEvent` also checks that there are no warnings.

| Hidden test | What it checks | Enforces |
|---|---|---|
| `an event shows in the agenda` | agenda text for one event, description wrapped mid-word | T1, T3 (baseline, passes on the stub) |
| `a wrap just before a space keeps the space` (also public) | the ticket's "Bring your laptop" description | T2 |
| `a wrap before a space keeps it in titles and locations` | title and location wrapped before a space; agenda line | T2 ("titles, locations"), T9 (`\,`) |
| `a wrap inside a word joins the word` | title and description wrapped mid-word | T3 (passes on the stub) |
| `a line wrapped several times keeps every space` | five wraps, before spaces, after a trailing space, mid-word, and a wrap followed by two spaces of text | T2, T3, T5 |
| `a tab-wrapped description is complete, with no warning` | a tab wrap mid-word; no warning | T4 |
| `after a tab wrap, a space is part of the text` | tab then space in a title and a description | T4, T5 |
| `wrapped lines work with Unix line endings` | space and tab wraps in an LF-only file; no warning | T6 with T2, T4, T5 |
| `a share path in a description keeps its backslashes` | the ticket's share path; agenda text | T7, T8 |
| `a backslash before n, a comma or a semicolon stays a backslash` | `\\n`, `\\,` and `\\;` in a description | T8 ("even when an n, a comma or a semicolon comes right after it") |
| `\n and \N in a description are line breaks` | both escapes | T9 (passes on the stub) |
| `escaped commas and semicolons show in titles, locations and descriptions` | `\,` and `\;` in all three | T9 ("in all three alike", passes on the stub) |
| `a share path in a title or location keeps its backslashes` | doubled backslashes in a title and a location | T8 ("titles, locations", passes on the stub) |
| `a category with an escaped comma stays whole` | the ticket's `Lee\, Sam,Planning` | T10 |
| `commas without a backslash separate categories` | `Ops,Planning,Q3` | T10 (passes on the stub) |
| `exporting and importing gives back the same text` | writeCalendar then parseCalendar of an event whose title, location and description are longer than one line, with a share path, a literal backslash-n, commas, semicolons, a line break, a category with a comma, and categories with a semicolon and a backslash; no warning | T11 with T2, T8, T10 |

No hidden test checks anything the ticket does not state: line lengths, where the writer wraps, unknown escapes,
trailing backslashes, blank lines and trailing spaces in descriptions, line numbers in warnings, alarms,
recurrence, attendees and the agenda's other layout options are all left untested. In the round trip test the
title is long enough that the writer's wrap falls just before a space ("with a| lunch"), so the export also
exercises T2: a fix of only the escaping bugs fails it (checked at authoring). The test does not check where the
writer wraps.
