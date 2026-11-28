package main

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"sort"
	"strings"
	"sync"
)

// The Score's error bars. A model's score is the mean over challenges of its pass rate on
// each, so the score varies with which challenges are on the board and with which seeds the
// model happened to pass. A two-level bootstrap estimates both: each resample draws the
// challenges with replacement (the same draw for every ranked model, so their ranks are
// comparable), then, within each drawn challenge, the model's graded seeds with replacement,
// and recomputes every score and rank. The 2.5th and 97.5th percentiles of those give the
// 95% interval and the rank range. A plain binomial interval over all runs would be too
// narrow: challenge-to-challenge variation is the larger noise source.
//
// Resampling the seeds of a challenge where the model passed s of n is the same as counting
// the passes in n draws of a seed index below n, so the counts are all the bootstrap needs.
// The RNG seeds are fixed, so a page shows the same interval until its runs change, and each
// model draws its seeds from its own stream, so adding a model leaves the others' intervals.
const (
	bootstrapResamples = 2000
	bootstrapSeed      = 20261127
)

// scoreStats is one model's bootstrap result.
type scoreStats struct {
	Low, High         float64 // 95% interval of the score, 0 to 100
	RankLow, RankHigh int     // 95% range of its rank among the ranked models; 0 when not ranked
}

// passRateScore is the Score: 100 × the mean over the challenges the model has graded runs on
// of its pass rate there, each challenge weighing the same whatever its seed count, and how
// many challenges that is.
func passRateScore(counts map[string]overallCount, challenges []string) (float64, int) {
	sum, n := 0.0, 0
	for _, c := range challenges {
		if x := counts[c]; x.Graded > 0 {
			sum += float64(x.Solved) / float64(x.Graded)
			n++
		}
	}
	if n == 0 {
		return 0, 0
	}
	return 100 * sum / float64(n), n
}

// resampledRate draws n seeds with replacement from s passes in n and returns the pass rate.
func resampledRate(rng *rand.Rand, x overallCount) float64 {
	if x.Solved == 0 || x.Solved == x.Graded {
		return float64(x.Solved) / float64(x.Graded)
	}
	passed := 0
	for range x.Graded {
		if rng.IntN(x.Graded) < x.Solved {
			passed++
		}
	}
	return float64(passed) / float64(x.Graded)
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
func bootstrapScores(challenges []string, counts map[string]map[string]overallCount, ranked map[string]bool) map[string]scoreStats {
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
	k := len(challenges)
	if k == 0 {
		return out
	}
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
			sum := 0.0
			for _, p := range picks {
				sum += resampledRate(streams[i], counts[m][challenges[p]])
			}
			scores[i][b] = 100 * sum / float64(k)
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
		for _, c := range challenges {
			if x := counts[m][c]; x.Graded > 0 {
				covered = append(covered, x)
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
				sum += resampledRate(rng, covered[rng.IntN(len(covered))])
			}
			samples[b] = 100 * sum / float64(len(covered))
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
func cachedBootstrapScores(challenges []string, counts map[string]map[string]overallCount, ranked map[string]bool) map[string]scoreStats {
	var key strings.Builder
	fmt.Fprintf(&key, "%q", challenges)
	models := make([]string, 0, len(counts))
	for m := range counts {
		models = append(models, m)
	}
	sort.Strings(models)
	for _, m := range models {
		fmt.Fprintf(&key, "\x00%q %t", m, ranked[m])
		for _, c := range challenges {
			x := counts[m][c]
			fmt.Fprintf(&key, " %d/%d", x.Solved, x.Graded)
		}
	}
	k := key.String()
	bootstrapCache.Lock()
	hit, ok := bootstrapCache.m[k]
	bootstrapCache.Unlock()
	if ok {
		return hit
	}
	stats := bootstrapScores(challenges, counts, ranked)
	bootstrapCache.Lock()
	if bootstrapCache.m == nil || len(bootstrapCache.m) >= bootstrapCacheSize {
		bootstrapCache.m = map[string]map[string]scoreStats{}
	}
	bootstrapCache.m[k] = stats
	bootstrapCache.Unlock()
	return stats
}

// placeSpan is one board row's 95% interval.
type placeSpan struct {
	Low, High float64
	Ranked    bool
}

// intervalPlaces gives each ranked row its place, as Chatbot Arena does: 1 + the number of
// ranked rows whose whole interval is above its own (their low end strictly above its high
// end). A model is placed below another only when the runs show it is worse, so models the
// runs cannot tell apart share a place. Each row's place is its own, never chained through a
// neighbour, and need not follow the board order. shared is true when another ranked row has
// the same place; provisional rows get place 0.
func intervalPlaces(spans []placeSpan) (place []int, shared []bool) {
	place, shared = make([]int, len(spans)), make([]bool, len(spans))
	for i, s := range spans {
		if !s.Ranked {
			continue
		}
		place[i] = 1
		for _, o := range spans {
			if o.Ranked && o.Low > s.High {
				place[i]++
			}
		}
	}
	for i := range spans {
		for j := range spans {
			if i != j && place[i] > 0 && place[i] == place[j] {
				shared[i] = true
			}
		}
	}
	return place, shared
}

// intervalText shows a 95% interval in whole points: "82 to 94".
func intervalText(low, high float64) string {
	return fmt.Sprintf("%.0f to %.0f", low, high)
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
