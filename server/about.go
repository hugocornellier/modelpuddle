package main

import "net/http"

// aboutBody is the /about page: what the site measures and a glossary of the words the
// boards use. Pages link to its anchors (#scoring, #quiet, #compute and the glossary terms).
const aboutBody = `<article class="privacy-page narrow about-page"><p class="eyebrow">about</p><h1>What ModelPuddle measures</h1><p>ModelPuddle runs local models on real, immutable coding challenges. A model gets a ticket and a repository, works as an agent (it reads files, edits them and runs commands), and the server replays its patch and runs the full test suite. A run passes when every test passes.</p><p>The benchmark gives every model the same short prompt, no human help and fixed seeds: at least 3 runs per challenge (seeds 1, 2 and 3 by default). Anyone can run it on their own machine with <code>puddle bench</code> and upload the results (<a href="#uploads">who runs them and what gets uploaded</a>).</p>
<h2 id="scoring">How scoring works</h2><p>Score = 90% solve rate + 5% efficiency + 5% speed, out of 100.</p><ul><li><strong>Solve rate</strong> is solved runs over graded runs, every challenge and seed together.</li><li><strong>Efficiency</strong> and <strong>speed</strong> are board places, not raw values: on each challenge board a model scores 100 for first place and 0 for last, and those places are averaged over every challenge. An unsolved challenge counts 0.</li><li>Efficiency is the mean of the tokens part (the Fewest tokens boards) and the compute part (the Least compute boards). Compute needs the model's parameter count: where it is missing, efficiency is the tokens part alone.</li><li>Speed uses the Fastest boards, which count runs on a <a href="#quiet">quiet machine</a> only. A solved challenge with no quiet run is left out of speed.</li><li><strong>Tokens/solve</strong> is the median tokens of a solved run. <strong>Median time</strong> is over the model's quiet solved runs.</li></ul><p>The home page and the benchmark page rank by this same score. A model is ranked once it has at least 3 graded runs on every challenge; until then it is <a href="#provisional">provisional</a>.</p>
<h2 id="uploads">Who runs the benchmark</h2><p>Anyone with the <code>puddle</code> CLI can run the benchmark on their own machine and upload it. So far every run on the boards was run and uploaded by Hugo, who builds the site.</p><ul><li><code>puddle bench --submit</code> uploads every run that finishes (solved, failed, cap hit or timed out) as soon as it ends. Only a run that ended in an error is left out.</li><li>Without <code>--submit</code>, a player can upload runs one at a time with <code>puddle submit --bench</code>, so uploading only some runs is possible.</li><li>The boards see only uploaded runs. Every uploaded run counts, each seed once per model and prompt, and a model with fewer than 3 graded runs on any challenge stays <a href="#provisional">provisional</a>. The server regrades every patch, and every run's full conversation is public.</li></ul>
<h2 id="glossary">Glossary</h2><dl class="glossary">
<div id="quiet"><dt>Quiet machine</dt><dd>A run whose machine was not doing other heavy work. Before each run the bench waits until no other model app (another Ollama or llama-server, say) is busy and other programs use under two cores; during the run it keeps sampling. Only quiet runs are ranked for time, since a busy machine makes a model look slow.</dd></div>
<div id="provisional"><dt>Provisional</dt><dd>A model with fewer than 3 graded runs on some challenge, or none at all. It is listed with its numbers but has no rank yet.</dd></div>
<div id="unranked"><dt>Unranked</dt><dd>On a Fastest board: a model whose passing runs were all on a busy machine. Its time is shown but not compared.</dd></div>
<div id="seed"><dt>Seed</dt><dd>The sampling seed of a benchmark run. Each seed is one repeat of the same challenge, so several seeds show how steady a model is.</dd></div>
<div id="minimal"><dt>Minimal prompt</dt><dd>The benchmark's default prompt, one line after the ticket: "Fix the issue described in the ticket. Run the tests to confirm your fix." The home page and the challenge boards rank runs with this prompt. The <strong>guided</strong> prompt adds a short work plan and has boards of its own.</dd></div>
<div id="nudges"><dt>Nudges</dt><dd>The bench sends one fixed message, the <strong>frozen nudge</strong> ("The tests are not passing yet. Keep working until they all pass."), when the model stops while the tests still fail, up to 3 times. The nudge count is how often that happened.</dd></div>
<div id="cap-hit"><dt>Cap hit</dt><dd>The run reached one of the bench's limits on turns, requests or tokens before it finished. <strong>Timed out</strong> means it ran out of time (15 minutes a run, 10 a request); <strong>finished</strong> means the model stopped on its own.</dd></div>
<div id="tokens"><dt>Tokens in / out</dt><dd><strong>In</strong> is what the model read: the prompt of every request, summed, so the conversation so far counts again on each turn. <strong>Out</strong> is what it wrote, thinking included. Tokens used is in plus out.</dd></div>
<div id="active-params"><dt>Active parameters</dt><dd>The parameters a model uses for each token. A <strong>dense</strong> model uses all of them, so active equals total. A mixture-of-experts model (such as a 30B-A3B) routes each token through a few experts only, so its active count is far below its total.</dd></div>
<div id="compute"><dt>Nominal compute</dt><dd>2 × active parameters × tokens, counted as if nothing were cached, in TFLOP (a trillion floating point operations). It is the same on any hardware, so it compares models fairly where time cannot.</dd></div>
<div id="digest"><dt>Digest</dt><dd>The hash of the exact model file. Two runs with the same digest used the same weights.</dd></div>
<div id="quant"><dt>Quant</dt><dd>The quantization of the weights, such as Q4_K_M: how many bits each weight is stored in. Fewer bits make a model smaller and faster, sometimes at some cost in quality.</dd></div>
<div id="thinking"><dt>Thinking</dt><dd>Whether the model reasoned before it answered. The benchmark leaves thinking on where the model supports it; runs that used it are tagged. The <strong>thinking setting</strong> is the player's choice per run: <strong>auto</strong> (the default: on when the model supports thinking), on or off.</dd></div>
<div id="agentic"><dt>Agentic mode</dt><dd>The model works in a loop with tools (read, edit, run commands) until it stops, rather than answering once.</dd></div>
</dl><p><a class="mono" href="/">← back to home</a></p></article>`

func (a *app) about(w http.ResponseWriter, r *http.Request) {
	a.renderPage(w, r, "About", aboutBody, nil)
}

// leaderboardRedirect sends the old /leaderboard address to the home page, whose overall
// board replaced it.
func leaderboardRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/#overall", http.StatusMovedPermanently)
}
