With size=3, GET /todos?page=2&size=3 starts with item 3, which was already
the last item on page 1. Every item must appear on exactly one page, in order.
The last page may be shorter; pages past the end should return [].

Omitting page defaults to page 1, and omitting size defaults to 10.
Keep the existing handling of invalid queries: non-numeric or non-positive
page or size values return HTTP 400.
