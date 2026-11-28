// Package graph records which cells each formula reads, and answers the
// reverse question: which formulas are affected when a cell changes.
// Cells are identified by name; the graph does not interpret names.
package graph

import "sort"

type Graph struct {
	reads   map[string]map[string]bool // formula -> cells it reads
	readers map[string]map[string]bool // cell -> formulas reading it
}

func New() *Graph {
	return &Graph{reads: map[string]map[string]bool{}, readers: map[string]map[string]bool{}}
}

// SetReads replaces what a formula reads. An empty list removes the formula
// from the graph, as when its cell is cleared or set to a plain value.
func (g *Graph) SetReads(formula string, cells []string) {
	for c := range g.reads[formula] {
		delete(g.readers[c], formula)
		if len(g.readers[c]) == 0 {
			delete(g.readers, c)
		}
	}
	delete(g.reads, formula)
	if len(cells) == 0 {
		return
	}
	set := make(map[string]bool, len(cells))
	for _, c := range cells {
		set[c] = true
		if g.readers[c] == nil {
			g.readers[c] = map[string]bool{}
		}
		g.readers[c][formula] = true
	}
	g.reads[formula] = set
}

// Reads lists the cells a formula reads, sorted.
func (g *Graph) Reads(formula string) []string {
	return sorted(g.reads[formula])
}

// Readers lists the formulas that read a cell directly, sorted.
func (g *Graph) Readers(c string) []string {
	return sorted(g.readers[c])
}

// Affected lists every formula whose result can depend on the cell, directly
// or through other formulas, sorted. The cell itself is included only when
// it sits on a cycle. Each formula is visited once, so cycles terminate.
func (g *Graph) Affected(c string) []string {
	seen := map[string]bool{}
	queue := []string{c}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		for f := range g.readers[next] {
			if !seen[f] {
				seen[f] = true
				queue = append(queue, f)
			}
		}
	}
	return sorted(seen)
}

// Formulas is the number of formulas that read at least one cell.
func (g *Graph) Formulas() int { return len(g.reads) }

func sorted(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
