package main

import (
	"context"
	"fmt"
	"maps"
	"sync"
)

// The full boards are worked out from every benchmark run, which takes far longer than showing
// them, and a size, page or rows-per-page link asks for the same board again. So each board is
// kept, whole, until the database or a setting changes; a view of it (sized, paginateBoard) is
// cut from the kept rows without a query.

// boardState names what the boards were read from. Two equal states mean the same database
// content and settings: changes counts the rows this connection wrote, data moves when another
// connection (the grader, an admin command) commits, and both restart with a new connection.
type boardState struct {
	conn          any // the driver's connection
	changes, data int64
	settings      string
}

// boardState reads the current state. It costs one query that touches no table.
func (a *app) boardState() (boardState, error) {
	s := boardState{settings: fmt.Sprintf("%q|%q|%q|%q|%d|%t|%t|%#v", benchFloor, benchFloorMode, benchCeiling, v2Floor, benchMaxSeed, benchTimeAllSeeds, benchPartialCredit, v2Config)}
	ctx := context.Background()
	conn, e := a.db.Conn(ctx)
	if e != nil {
		return s, e
	}
	defer conn.Close()
	if e = conn.Raw(func(c any) error { s.conn = c; return nil }); e != nil {
		return s, e
	}
	return s, conn.QueryRowContext(ctx, "SELECT total_changes(),data_version FROM pragma_data_version").Scan(&s.changes, &s.data)
}

// fullBoard is one full board under Any size, on one page. It is shared between requests, so
// nothing in it may be changed: sized and paginateBoard copy the rows they cut.
type fullBoard struct {
	view     map[string]any
	unranked []unrankedModel
	sizes    map[string]int64 // boardModelSizes
}

// boardCache keeps the full boards of one state, by name (boardHome, boardQualifying, boardV2).
type boardCache struct {
	mu     sync.Mutex
	state  boardState
	boards map[string]*fullBoard
}

// fullBoardOf is the board from the cache, read again when the state changed. The lock is held
// while a board is read, so requests that arrive together read it once. The state is taken
// first: a write that lands while the board is read makes the next request read it again.
func (a *app) fullBoardOf(which string) (*fullBoard, error) {
	a.boards.mu.Lock()
	defer a.boards.mu.Unlock()
	state, e := a.boardState()
	if e != nil {
		return nil, e
	}
	if a.boards.state != state {
		a.boards.state, a.boards.boards = state, map[string]*fullBoard{}
	}
	if b := a.boards.boards[which]; b != nil {
		return b, nil
	}
	b := &fullBoard{}
	if which == boardHome {
		b.view, _, _, e = a.homeBoard()
	} else {
		b.view, _, _, e = a.overallBoardOf(which, "")
	}
	if e != nil {
		return nil, e
	}
	if b.unranked, e = a.unrankedModels(); e != nil {
		return nil, e
	}
	if b.sizes, e = a.boardModelSizes(); e != nil {
		return nil, e
	}
	a.boards.boards[which] = b
	return b, nil
}

// shown is the board's template data and "Tested, not ranked" list for one size (0 is Any
// size), in a map the caller may add to.
func (b *fullBoard) shown(size int64) (map[string]any, []unrankedModel) {
	if size == 0 {
		return maps.Clone(b.view), b.unranked
	}
	return b.sized(size)
}
