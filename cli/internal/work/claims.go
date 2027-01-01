package work

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ollama/ollama/api"
)

// When the brief numbers its requirements, the model is asked once, at the end, what it did
// for each. The answers are the model's own words: nothing checks them, and they never change
// the status.
const (
	claimsTime  = 2 * time.Minute
	claimsReply = 4096 // tokens, thinking included
	claimsMax   = 20   // requirements
	claimBytes  = 160
)

// Claim is what the model says it did for one numbered line of the brief.
type Claim struct {
	Requirement int    `json:"requirement"`
	ModelSays   string `json:"model_says"`
}

var (
	numberedLine = regexp.MustCompile(`(?m)^[ \t]*(\d{1,3})[.)][ \t]+\S`)
	claimLine    = regexp.MustCompile(`^[\s*#(-]*(\d{1,3})[\s*]*[.):-][\s*:]*(.+?)[\s*]*$`)
)

// requirements are the numbers of the brief's numbered lines.
func requirements(brief string) []int {
	var numbers []int
	for _, m := range numberedLine.FindAllStringSubmatch(brief, -1) {
		if n, _ := strconv.Atoi(m[1]); !slices.Contains(numbers, n) && len(numbers) < claimsMax {
			numbers = append(numbers, n)
		}
	}
	return numbers
}

// readClaims finds one line for each number in the model's answer.
func readClaims(answer string, numbers []int) []Claim {
	var claims []Claim
	for _, n := range numbers {
		for _, line := range strings.Split(answer, "\n") {
			if m := claimLine.FindStringSubmatch(line); m != nil && m[1] == strconv.Itoa(n) {
				claims = append(claims, Claim{n, cutText(m[2], claimBytes)})
				break
			}
		}
	}
	return claims
}

// claims asks the model for them. A failure only leaves them out.
func (r *jobRun) claims(ctx context.Context) {
	numbers := requirements(r.Brief)
	left := min(claimsTime, timeLeft(ctx)-5*time.Second)
	if r.NoClaims || len(numbers) == 0 || !r.any || left < 10*time.Second || r.stuck() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, left)
	defer cancel()
	var list []string
	for _, n := range numbers {
		list = append(list, strconv.Itoa(n))
	}
	ask := api.Message{Role: "user", Content: "The task has numbered requirements: " + strings.Join(list, ", ") + ". For each one write one line: its number, a colon, and in at most 15 words what you did for it, or \"not done\". Write nothing else."}
	req, _, err := r.client.SummaryRequest(append(slices.Clone(r.s.Messages), ask), claimsReply)
	if err != nil {
		return
	}
	req.KeepAlive = keepAlive
	resp, _, _, err := r.client.Chat(ctx, req, nil)
	if err != nil {
		r.logf("no claims: %v", err)
		return
	}
	r.requests++
	r.count(resp)
	r.s.add(ask)
	r.s.add(resp.Message)
	r.res.Claims = readClaims(resp.Message.Content, numbers)
}
