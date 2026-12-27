package main

import (
	"fmt"
	"net/url"
	"strconv"
)

// The full boards (/leaderboard, /leaderboard/qualifying, /leaderboard/v2) take the challenge
// page's size row: ?size=N shows only the models up to N GB (modelSizeClasses). It is a view:
// every Score, the v2 cut and the effort picks are worked out over all models first, then the
// rows are cut to the size and placed again from 1.

// sizeTab is one link in a board's size row.
type sizeTab struct {
	Name, URL string
	Selected  bool
}

// boardSizeTabs is a full board's size row: the same page with each size, keeping ?per= and
// going back to the first page.
func boardSizeTabs(path string, q url.Values, size int64) []sizeTab {
	link := func(limit int64) string {
		v := url.Values{}
		if per := q.Get("per"); per != "" {
			v.Set("per", per)
		}
		if limit != 0 {
			v.Set("size", strconv.FormatInt(limit, 10))
		}
		if len(v) == 0 {
			return path
		}
		return path + "?" + v.Encode()
	}
	tabs := []sizeTab{{Name: "Any size", URL: link(0), Selected: size == 0}}
	for _, limit := range modelSizeClasses {
		tabs = append(tabs, sizeTab{Name: fmt.Sprintf("≤ %d GB", limit), URL: link(limit), Selected: size == limit})
	}
	return tabs
}

// sizeExplanation is the line under the size row when a size is chosen, as on a challenge page.
func sizeExplanation(size int64) string {
	if size == 0 {
		return ""
	}
	return fmt.Sprintf("Models up to %d GB, the model files as Ollama stores them. The context cache is not included.", size)
}

// boardModelSizes is each model's size as its profile shows it (Size on disk, modelFacts): the
// model files' bytes of its newest graded benchmark run. A model whose newest run has no size
// is not in the map.
func (a *app) boardModelSizes() (map[string]int64, error) {
	rows, e := a.db.Query(`SELECT model_name,model_bytes FROM (SELECT model_name,model_bytes,ROW_NUMBER() OVER (PARTITION BY model_name ORDER BY submitted_at DESC,id DESC) AS n FROM runs WHERE track='benchmark' AND status IN ('passed','failed')) WHERE n=1 AND model_bytes>0`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	sizes := map[string]int64{}
	for rows.Next() {
		var model string
		var size int64
		if e = rows.Scan(&model, &size); e != nil {
			return nil, e
		}
		sizes[model] = size
	}
	return sizes, rows.Err()
}

// withinSize says whether a model of a known size is at most limit GB, as the challenge page's
// filter counts it (modelSizeFilter). An unknown size is only shown under Any size.
func withinSize(sizes map[string]int64, model string, limit int64) bool {
	size, ok := sizes[model]
	return ok && size <= limit*1e9
}

// sizeBoardRows cuts a full board's rows to the models up to limit GB. The rows keep every
// figure. The placed rows are placed again among the rows kept (1 + the kept models with a
// higher place), and a v2 board's qualifying places among the kept models of the qualifying
// round (qualRank: model -> qualifying place, over all models). A section's divider moves to
// the first row kept under it, and says the cut is over all sizes.
func sizeBoardRows(rows []overallRow, sizes map[string]int64, limit int64, qualRank map[string]int) []overallRow {
	var kept []overallRow
	divider, first := "", false
	for _, x := range rows {
		if x.Divider != "" {
			divider, first = x.Divider, x.FirstProvisional
		}
		if !withinSize(sizes, x.Model, limit) {
			continue
		}
		x.Divider, x.FirstProvisional = sizeDivider(divider), first
		divider, first = "", false
		kept = append(kept, x)
	}
	old := make([]int, len(kept))
	for i := range kept {
		old[i] = kept[i].Rank
	}
	for i := range kept {
		if old[i] == 0 {
			continue
		}
		place, tied := 1, false
		for j := range kept {
			switch {
			case j == i || old[j] == 0:
			case old[j] < old[i]:
				place++
			case old[j] == old[i]:
				tied = true
			}
		}
		kept[i].Rank, kept[i].Tied = place, tied
	}
	for i := range kept {
		x := &kept[i]
		if !x.Qualifying || x.QualPlace == 0 {
			continue
		}
		place := 1
		for model, rank := range qualRank {
			if rank > 0 && rank < x.QualPlace && withinSize(sizes, model, limit) {
				place++
			}
		}
		x.QualPlace = place
	}
	return kept
}

// sizeDivider is a board divider as a size view shows it: the v2 cut is the top
// PUDDLE_V2_CUT of all sizes, not of the models shown.
func sizeDivider(divider string) string {
	cut := v2Config.Cut
	switch divider {
	case fmt.Sprintf("Below the top %d: did not qualify for v2", cut):
		return fmt.Sprintf("Below the top %d of all sizes: did not qualify for v2", cut)
	case fmt.Sprintf("v2 in progress: in the top %d of the qualifying round, shown with their qualifying results", cut):
		return fmt.Sprintf("v2 in progress: in the top %d of the qualifying round (all sizes), shown with their qualifying results", cut)
	case fmt.Sprintf("Did not qualify for v2: below the top %d of the qualifying round, shown with their qualifying results", cut):
		return fmt.Sprintf("Did not qualify for v2: below the top %d of the qualifying round (all sizes), shown with their qualifying results", cut)
	}
	return divider
}

// sizeUnranked cuts the "Tested, not ranked" list to the models up to limit GB: the size of a
// model's newest graded benchmark run when it has one, else the known-model table's.
func sizeUnranked(list []unrankedModel, sizes map[string]int64, limit int64) []unrankedModel {
	var kept []unrankedModel
	for _, u := range list {
		size, ok := sizes[u.Model]
		if !ok {
			if m, known := knownParams("", u.Model); known && m.SizeBytes > 0 {
				size, ok = m.SizeBytes, true
			}
		}
		if ok && size <= limit*1e9 {
			kept = append(kept, u)
		}
	}
	return kept
}

// sizeBoard is a full board's view cut to the models up to limit GB (sizeBoardRows), with the
// notes under the board worked out again for the rows kept, the links between the boards
// keeping the size, and the "Tested, not ranked" list cut the same way. Empty is the line shown
// in place of a table with no row.
func (a *app) sizeBoard(view map[string]any, unranked []unrankedModel, limit int64) (map[string]any, []unrankedModel, error) {
	sizes, e := a.boardModelSizes()
	if e != nil {
		return nil, nil, e
	}
	var qualRank map[string]int
	if notes, _ := view["Rounds"].(map[string]any); notes != nil {
		if notes["Round"] == boardV2 {
			qual, _, _, e := a.roundBoard(boardQualifying, false)
			if e != nil {
				return nil, nil, e
			}
			qualRank = map[string]int{}
			for _, x := range qual {
				qualRank[x.Model] = x.Rank
			}
		}
		notes["SizeQuery"] = "?size=" + strconv.FormatInt(limit, 10)
	}
	rows, _ := view["Rows"].([]overallRow)
	rows = sizeBoardRows(rows, sizes, limit, qualRank)
	challenges, _ := view["Challenges"].(int)
	out := overallView(rows, challenges)
	for k, v := range view {
		if _, ok := out[k]; !ok {
			out[k] = v
		}
	}
	if len(rows) == 0 {
		out["Empty"] = fmt.Sprintf("No model up to %d GB is ranked yet.", limit)
	}
	return out, sizeUnranked(unranked, sizes, limit), nil
}
