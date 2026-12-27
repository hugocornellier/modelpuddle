package main

import (
	"net/url"
	"strconv"
)

// /leaderboard lists every model. Past boardPageMin rows it pages (Hugo, Dec 12): ?per= picks
// 10, 25, 50 or all rows a page, ?page= the page. The home page shows the top homeBoardRows
// and a "See more" link here.

const boardPageMin = 10

var boardPageSizes = []int{10, 25, 50, 0} // 0 is all

type boardPageSize struct {
	Label, URL string
	Current    bool
}

type boardPager struct {
	Page, Pages, Total, First, Last int
	Prev, Next                      string
	Sizes                           []boardPageSize
}

func boardPageURL(path string, page, per int, size int64) string {
	q := url.Values{}
	if size != 0 {
		q.Set("size", strconv.FormatInt(size, 10))
	}
	if per != boardPageMin {
		if per == 0 {
			q.Set("per", "all")
		} else {
			q.Set("per", strconv.Itoa(per))
		}
	}
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	if len(q) == 0 {
		return path
	}
	return path + "?" + q.Encode()
}

// paginateBoard cuts the board's rows to the asked page. A board of boardPageMin rows or fewer is
// returned whole with no pager. A page that starts inside the provisional group keeps its divider.
func paginateBoard(rows []overallRow, path string, q url.Values) ([]overallRow, *boardPager) {
	total := len(rows)
	if total <= boardPageMin {
		return rows, nil
	}
	per := boardPageMin
	switch v := q.Get("per"); v {
	case "all":
		per = 0
	case "":
	default:
		if n, e := strconv.Atoi(v); e == nil {
			for _, s := range boardPageSizes {
				if s == n && s != 0 {
					per = n
				}
			}
		}
	}
	limit := modelSizeClass(q.Get("size")) // a size view's pages keep its size
	size := per
	if size == 0 {
		size = total
	}
	pages := (total + size - 1) / size
	page, _ := strconv.Atoi(q.Get("page"))
	page = max(1, min(page, pages))
	start, end := (page-1)*size, min(page*size, total)
	out := append([]overallRow(nil), rows[start:end]...)
	if out[0].Divider == "" {
		for i := start - 1; i >= 0; i-- {
			if rows[i].Divider != "" {
				out[0].Divider = rows[i].Divider
				break
			}
		}
	}
	pg := &boardPager{Page: page, Pages: pages, Total: total, First: start + 1, Last: end}
	if page > 1 {
		pg.Prev = boardPageURL(path, page-1, per, limit)
	}
	if page < pages {
		pg.Next = boardPageURL(path, page+1, per, limit)
	}
	for _, s := range boardPageSizes {
		label := strconv.Itoa(s)
		if s == 0 {
			label = "All"
		}
		pg.Sizes = append(pg.Sizes, boardPageSize{Label: label, URL: boardPageURL(path, 1, s, limit), Current: s == per})
	}
	return out, pg
}
