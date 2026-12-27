# Brief P2-12d: Enter while the play screen is still connecting to Ollama

Reviewer's live run of released 0.2.0 against modelpuddle.com (fresh HOME, plain `puddle`): setup and the play screen
worked, but the model was cold on the owner's external drive and the play screen stayed on `Connecting to Ollama…`
for about 7 minutes. The prompt typed during that time stayed in the input box and Enter did nothing: `playScreen`
returns early for every key while `m.busy && m.cancel == nil`. A player who presses Enter sees nothing happen.
Separately, since P2-12 the connecting state shows the text twice (`◐ Connecting to Ollama…` and the notice line).

While the play screen is connecting (busy, no request in flight yet):

- Enter with text queues it exactly like input typed while the model is working (same queue, same notice
  `Message queued for the next turn`), and the queued message is sent as the first turn as soon as the run is ready.
  `/done` and `/quit` behave as they do while the model is working (queued; the run ends or quits once ready, or
  immediately if nothing was sent yet).
- esc and ctrl+c behave as they do while the model is working (interrupt the connection attempt; ctrl+c twice quits).
- Show the connecting text once: `◐ Loading <model> in Ollama… A first load can take a few minutes.` (the chosen model
  only; name no other model).

Nothing the model sees changes: a queued first message produces the same `user.msg` and request as typing it after
the connection. Tests with a fake Ollama that delays readiness: Enter during connecting queues and the message is sent
once ready (one request, same text); `/done` during connecting; esc during connecting; single connecting line. Same
rules as P2-12 (no commits, never write `cli/build/puddle` or `~/.local/bin/puddle`, nothing that talks to a real
Ollama, no em dashes); clean-environment `go vet ./...` and `go test -count=1 ./...` from `cli/`; report changes per
file.
