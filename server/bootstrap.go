package main

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
	"sync"
)

// The Score's error bars, shown on the model profile only (they never decide a place). A model's score is the mean over challenges of its pass rate on
// each, so the score varies with which challenges are on the board and with which seeds the
// model happened to pass. A two-level bootstrap estimates both: each resample draws the
// challenges with replacement (the same draw for every ranked model, so their ranks are
// comparable), then, within each drawn challenge, the model's graded seeds with replacement,
// and recomputes every score and rank. The 2.5th and 97.5th percentiles of those give the
// 95% interval and the rank range. A plain binomial interval over all runs would be too
// narrow: challenge-to-challenge variation is the larger noise source.
//
// Resampling the seeds of a challenge where the model passed s of n is the same as counting
// the passes in n draws of a seed index below n, so the counts are all the bootstrap needs; a
// solve after the repair round is drawn the same way and counts repairCredit (passRateScore).
// With partial credit (PUDDLE_BENCH_PARTIAL_CREDIT) the failed runs that earned some are drawn
// the same way too, each with its own credit (resampledCredit).
// The RNG seeds are fixed, so a page shows the same interval until its runs change, and each
// model draws its seeds from its own stream, so adding a model leaves the others' intervals.
// The efficiency is not redrawn: each resampled solve rate is multiplied by the model's
// efficiency factor (efficiencyFactor), as its score is.
const (
	bootstrapResamples = 2000
	bootstrapSeed      = 20261127
)

// scoreStats is one model's bootstrap result.
type scoreStats struct {
	Low, High         float64 // 95% interval of the score, 0 to 100
	RankLow, RankHigh int     // 95% range of its rank among the ranked models; 0 when not ranked
}

// passRateScore is the Score's base: 100 × the mean over the challenges the model has graded
// runs on of its mean credit per run there (overallCount.CreditRate: a first-try solve 1, a
// solve after the repair round repairCredit, no solve 0), each challenge weighing the same
// whatever its seed count, and how many challenges that is. On a harness without a repair
// round the credit rate is the pass rate.
func passRateScore(counts map[string]overallCount, challenges []string) (float64, int) {
	return creditScore(counts, nil, challenges)
}

// creditScore is passRateScore with each challenge's failed runs' partial credits (challenge
// -> credits; nil without partial credit) added to its credit.
func creditScore(counts map[string]overallCount, partials map[string][]float64, challenges []string) (float64, int) {
	sum, n := 0.0, 0
	for _, c := range challenges {
		if x := counts[c]; x.Graded > 0 {
			sum += creditRate(x, partials[c])
			n++
		}
	}
	if n == 0 {
		return 0, 0
	}
	return 100 * sum / float64(n), n
}

// resampledRate draws n seeds with replacement from the n graded runs and returns their mean
// credit: seeds below Solved-Repaired are first-try solves (1), the next Repaired are solves
// after the repair round (repairCredit), the rest unsolved (0). A run set of one kind only
// always resamples to itself, so it draws nothing.
func resampledRate(rng *rand.Rand, x overallCount) float64 {
	return resampledCredit(rng, x, nil)
}

// resampledCredit is resampledRate with the failed runs' partial credits (each above 0): the
// seeds after the solved ones are those failed runs with their credits, the rest 0. With
// partial credits it always draws, since the runs differ.
func resampledCredit(rng *rand.Rand, x overallCount, partials []float64) float64 {
	if len(partials) > 0 {
		sum := 0.0
		for range x.Graded {
			switch i := rng.IntN(x.Graded); {
			case i < x.Solved-x.Repaired:
				sum++
			case i < x.Solved:
				sum += repairCredit
			case i-x.Solved < len(partials):
				sum += partials[i-x.Solved]
			}
		}
		return sum / float64(x.Graded)
	}
	first := x.Solved - x.Repaired
	if first == x.Graded || x.Repaired == x.Graded || x.Solved == 0 {
		return x.CreditRate()
	}
	sum := 0.0
	for range x.Graded {
		switch i := rng.IntN(x.Graded); {
		case i < first:
			sum++
		case i < x.Solved:
			sum += repairCredit
		}
	}
	return sum / float64(x.Graded)
}

// percentile is the nearest-rank q-th percentile of sorted values.
func percentile[T int | float64](sorted []T, q float64) T {
	return sorted[int(math.Round(q*float64(len(sorted)-1)))]
}

func modelStream(model string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(model))
	return h.Sum64()
}

// bootstrapScores runs the bootstrap for every model in counts over challenges. Ranked models
// (all of which have graded runs on every challenge) share each resample's challenge draw and
// get a rank range; the others resample only the challenges they cover and get no rank.
// factor is each model's efficiency factor; a model with none is scored on its pass rate alone.
// extra is each model's counted extra challenges (overallInput.Extra): a resample draws from
// challenges and every model's extras together, and each model averages the draws in its own
// scope, so a model's range follows the challenges its Score counts.
func bootstrapScores(challenges []string, counts map[string]map[string]overallCount, ranked map[string]bool, factor map[string]float64, extra map[string][]string) map[string]scoreStats {
	return bootstrapCredits(challenges, counts, ranked, factor, extra, nil)
}

// bootstrapCredits is bootstrapScores with the failed runs' partial credits (model ->
// challenge -> credits, overallInput.Partials; nil without partial credit).
func bootstrapCredits(challenges []string, counts map[string]map[string]overallCount, ranked map[string]bool, factor map[string]float64, extra map[string][]string, partials map[string]map[string][]float64) map[string]scoreStats {
	scale := func(m string) float64 {
		if f, ok := factor[m]; ok {
			return f
		}
		return 1
	}
	var rankedModels, others []string
	for m := range counts {
		if ranked[m] {
			rankedModels = append(rankedModels, m)
		} else {
			others = append(others, m)
		}
	}
	sort.Strings(rankedModels)
	sort.Strings(others)
	out := map[string]scoreStats{}
	if len(challenges) == 0 {
		return out
	}
	pool := slices.Clone(challenges) // challenges, then every model's extras
	for _, x := range extra {
		for _, id := range x {
			if !slices.Contains(pool, id) {
				pool = append(pool, id)
			}
		}
	}
	slices.Sort(pool[len(challenges):])
	k := len(pool)
	in := func(m string, c int) bool { return c < len(challenges) || slices.Contains(extra[m], pool[c]) }
	scores := make([][]float64, len(rankedModels))
	ranks := make([][]int, len(rankedModels))
	streams := make([]*rand.Rand, len(rankedModels))
	for i, m := range rankedModels {
		scores[i], ranks[i] = make([]float64, bootstrapResamples), make([]int, bootstrapResamples)
		streams[i] = rand.New(rand.NewPCG(bootstrapSeed, modelStream(m)))
	}
	draw := rand.New(rand.NewPCG(bootstrapSeed, 0))
	picks := make([]int, k)
	for b := range bootstrapResamples {
		for j := range picks {
			picks[j] = draw.IntN(k)
		}
		for i, m := range rankedModels {
			sum, n := 0.0, 0
			for _, p := range picks {
				if in(m, p) {
					sum += resampledCredit(streams[i], counts[m][pool[p]], partials[m][pool[p]])
					n++
				}
			}
			if n > 0 {
				scores[i][b] = 100 * sum / float64(n) * scale(m)
			}
		}
		for i := range rankedModels {
			rank := 1
			for j := range rankedModels {
				if scores[j][b] > scores[i][b] {
					rank++
				}
			}
			ranks[i][b] = rank
		}
	}
	for i, m := range rankedModels {
		sort.Float64s(scores[i])
		sort.Ints(ranks[i])
		out[m] = scoreStats{Low: percentile(scores[i], 0.025), High: percentile(scores[i], 0.975), RankLow: percentile(ranks[i], 0.025), RankHigh: percentile(ranks[i], 0.975)}
	}
	for _, m := range others {
		var covered []overallCount
		var coveredPartials [][]float64
		for _, c := range append(slices.Clone(challenges), extra[m]...) {
			if x := counts[m][c]; x.Graded > 0 {
				covered = append(covered, x)
				coveredPartials = append(coveredPartials, partials[m][c])
			}
		}
		if len(covered) == 0 {
			continue
		}
		rng := rand.New(rand.NewPCG(bootstrapSeed, modelStream(m)))
		samples := make([]float64, bootstrapResamples)
		for b := range samples {
			sum := 0.0
			for range covered {
				j := rng.IntN(len(covered))
				sum += resampledCredit(rng, covered[j], coveredPartials[j])
			}
			samples[b] = 100 * sum / float64(len(covered)) * scale(m)
		}
		sort.Float64s(samples)
		out[m] = scoreStats{Low: percentile(samples, 0.025), High: percentile(samples, 0.975)}
	}
	return out
}

// The bootstrap is cached by its whole input, so a page reuses it until a run changes the
// counts, and then recomputes. The cache is small: one entry per board state in use.
var bootstrapCache struct {
	sync.Mutex
	m map[string]map[string]scoreStats
}

const bootstrapCacheSize = 64

// cachedBootstrapScores is bootstrapScores, cached. Callers must not change the result.
func cachedBootstrapScores(challenges []string, counts map[string]map[string]overallCount, ranked map[string]bool, factor map[string]float64, extra map[string][]string) map[string]scoreStats {
	return cachedBootstrapCredits(challenges, counts, ranked, factor, extra, nil)
}

// cachedBootstrapCredits is bootstrapCredits, cached. A challenge's partial credits join its
// key only when it has some, so the key without partial credit is as before.
func cachedBootstrapCredits(challenges []string, counts map[string]map[string]overallCount, ranked map[string]bool, factor map[string]float64, extra map[string][]string, partials map[string]map[string][]float64) map[string]scoreStats {
	var key strings.Builder
	fmt.Fprintf(&key, "%q", challenges)
	models := make([]string, 0, len(counts))
	for m := range counts {
		models = append(models, m)
	}
	sort.Strings(models)
	for _, m := range models {
		f, ok := factor[m]
		fmt.Fprintf(&key, "\x00%q %t %t %v %q", m, ranked[m], ok, f, extra[m])
		for _, c := range append(slices.Clone(challenges), extra[m]...) {
			x := counts[m][c]
			fmt.Fprintf(&key, " %d/%d/%d", x.Solved, x.Repaired, x.Graded)
			if p := partials[m][c]; len(p) > 0 {
				fmt.Fprintf(&key, "+%v", p)
			}
		}
	}
	k := key.String()
	bootstrapCache.Lock()
	hit, ok := bootstrapCache.m[k]
	bootstrapCache.Unlock()
	if ok {
		return hit
	}
	stats := bootstrapCredits(challenges, counts, ranked, factor, extra, partials)
	bootstrapCache.Lock()
	if bootstrapCache.m == nil || len(bootstrapCache.m) >= bootstrapCacheSize {
		bootstrapCache.m = map[string]map[string]scoreStats{}
	}
	bootstrapCache.m[k] = stats
	bootstrapCache.Unlock()
	return stats
}

// intervalText shows a 95% interval with two decimals, as the score: "81.04 to 97.91".
func intervalText(low, high float64) string {
	return scoreText(low) + " to " + scoreText(high)
}

// rankRangeText shows a rank range: "rank in redraws #2 to #4", or "rank in redraws #1"
// when it is one rank. It says "in redraws" so it never reads as a second place.
func rankRangeText(low, high int) string {
	if low == 0 {
		return ""
	}
	if low == high {
		return fmt.Sprintf("rank in redraws #%d", low)
	}
	return fmt.Sprintf("rank in redraws #%d to #%d", low, high)
}
