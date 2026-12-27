#!/usr/bin/env python3
"""Rewrite the leaderboard table in README.md from the live board on modelpuddle.com.

Usage: tools/update_readme_board.py [README.md]
Exits nonzero, and writes nothing, when the page does not look as expected.
"""
import re
import sys
import urllib.request
from html.parser import HTMLParser

BOARD = "https://modelpuddle.com/leaderboard"
HEAD = ["Place", "Model", "Score", "Solved", "Speed", "Compute", "Peak memory"]
START, END = "<!-- leaderboard:start -->", "<!-- leaderboard:end -->"
SAFE = re.compile(r"[\w .:/%+,\-]+")


class Board(HTMLParser):
    """Collects the table's cells. Text in <small> (notes) and aria-hidden badges is left out."""

    def __init__(self):
        super().__init__()
        self.rows, self.cell, self.small, self.links = [], None, 0, []

    def handle_starttag(self, tag, attrs):
        if tag == "tr":
            self.rows.append([])
        elif tag in ("td", "th"):
            self.cell = ""
        elif tag == "small":
            self.small += 1
        elif tag == "a" and "model-link" in (dict(attrs).get("class") or ""):
            self.cell = ""  # drops the letter badge before the name
            self.links.append(dict(attrs).get("href"))

    def handle_endtag(self, tag):
        if tag in ("td", "th") and self.cell is not None:
            self.rows[-1].append(" ".join(self.cell.split()))
            self.cell = None
        elif tag == "small":
            self.small -= 1

    def handle_data(self, data):
        if self.cell is not None and not self.small:
            self.cell += data


def table(html):
    board = Board()
    board.feed(html)
    if not board.rows or board.rows[0] != HEAD:
        raise SystemExit(f"unexpected table header: {board.rows[:1]}")
    rows = board.rows[1:]
    if len(rows) < 5:
        raise SystemExit(f"only {len(rows)} models on the board")
    if len(board.links) != len(rows):
        raise SystemExit("model links do not match the rows")
    for row, link in zip(rows, board.links):
        if not link or not link.startswith("/model/") or not SAFE.fullmatch(link):
            raise SystemExit(f"unexpected model link: {link} for {row}")
        if len(row) != len(HEAD) or not all(SAFE.fullmatch(c) for c in row):
            raise SystemExit(f"unexpected row: {row}")
        if not re.fullmatch(r"\d+(\.\d+)?", row[2]):
            raise SystemExit(f"unexpected score: {row}")
        row[1] = f"[{row[1]}](https://modelpuddle.com{link})"
    out = ["| # | " + " | ".join(HEAD[1:]) + " |", "|--:|---|--:|--:|--:|--:|--:|"]
    out += ["| " + " | ".join(row) + " |" for row in rows]
    out += ["", f"Top {len(rows)}, copied from the site automatically. [Full leaderboard]({BOARD})"]
    return "\n".join(out)


def main():
    path = sys.argv[1] if len(sys.argv) > 1 else "README.md"
    request = urllib.request.Request(BOARD, headers={"User-Agent": "modelpuddle-readme"})
    with urllib.request.urlopen(request, timeout=60) as reply:
        new = table(reply.read().decode())
    text = open(path, encoding="utf-8").read()
    if text.count(START) != 1 or text.count(END) != 1:
        raise SystemExit("leaderboard markers missing")
    before, rest = text.split(START)
    after = rest.split(END)[1]
    updated = f"{before}{START}\n{new}\n{END}{after}"
    if updated != text:
        open(path, "w", encoding="utf-8").write(updated)
        print("leaderboard updated")
    else:
        print("leaderboard unchanged")


if __name__ == "__main__":
    main()
