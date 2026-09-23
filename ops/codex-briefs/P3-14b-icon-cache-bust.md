# Brief P3-14b: the old icon is cached for a year

Review of P3-14: routes, bytes, headers and head links are right. But production served the old placeholder
`/static/icon.svg` with `Cache-Control: public, max-age=31536000, immutable`, so every browser that visited keeps the
old icon at that URL for a year (the review's own Chrome showed it). Change the head link to
`<link rel="icon" type="image/svg+xml" href="/static/icon.svg?v=2">` (the route keeps matching the path; the query only
makes a new cache key). Leave the other two links as they are. Update the tests that assert the head links. Same rules;
clean-environment `go vet ./...` and `go test -count=1 ./...`; report changes per file.
