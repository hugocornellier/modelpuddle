I use daybook to import our team calendars (.ics files) with parseCalendar and print them with formatAgenda. Some events come out wrong.

Long lines lose spaces. The calendar server wraps long lines, and when a wrap falls just before a space, the two words get glued together: "Bring your laptop and charger." shows as "Bring yourlaptop and charger." This happens in titles, locations and descriptions. A wrap in the middle of a word has to keep joining the word, like it does now.

Our office calendar export wraps lines with a tab instead of a space. Those events lose the rest of the text after the wrap, and parseCalendar gives me a warning about a line it cannot read. A line that starts with a space or a tab continues the line before it, and there should be no warning.

Only the one space or tab at the start of a wrapped line marks the wrap. Everything after it, including another space, is part of the text. Files with Windows line endings and files with Unix line endings should both work.

Backslashes come out wrong too. Our onboarding event links to the share `\\fs01\new-hires`, which the file stores with every backslash doubled (`\\\\fs01\\new-hires`). The description shows `\fs01` and then `ew-hires` on a new line. Titles, locations and descriptions should show exactly the text that was saved: a doubled backslash is one backslash, even when an n, a comma or a semicolon comes right after it. A `\n` or `\N` is a line break, and `\,` and `\;` are a comma and a semicolon, in all three alike.

Categories have a similar problem. `CATEGORIES:Lee\, Sam,Planning` should give two categories, "Lee, Sam" and "Planning", not three. A comma without a backslash in front separates categories.

Last, if I export a calendar with writeCalendar and import the file again with parseCalendar, I should get back the same titles, locations, descriptions and categories.
