// Package unidiff renders line-based unified diffs, for git hosts whose API reports which
// files changed but not the patch text. It uses Myers' O(ND) algorithm after trimming the
// common prefix and suffix, which keeps typical source edits cheap.
package unidiff

import (
	"strconv"
	"strings"
)

// DefaultContext is git's default number of context lines around a change.
const DefaultContext = 3

// maxEdits bounds Myers' search. Past it the changed middle is shown as fully replaced,
// which is still a correct diff, just not a minimal one, and keeps memory at a few MB.
const maxEdits = 1500

const noNewline = "\\ No newline at end of file\n"

// Result is the diff of two texts.
type Result struct {
	// Hunks holds the "@@" sections, without file headers. Empty when the texts are equal.
	Hunks   string
	Added   int
	Removed int
}

type line struct {
	text  string
	noEOL bool
}

func (l line) equal(o line) bool { return l.text == o.text && l.noEOL == o.noEOL }

func split(s string) []line {
	if s == "" {
		return nil
	}
	parts := strings.SplitAfter(s, "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	out := make([]line, len(parts))
	for i, p := range parts {
		out[i] = line{text: strings.TrimSuffix(p, "\n"), noEOL: !strings.HasSuffix(p, "\n")}
	}
	return out
}

type op byte

const (
	opEqual  op = ' '
	opDelete op = '-'
	opInsert op = '+'
)

type edit struct {
	op   op
	a, b int // index into a for equal and delete, into b for equal and insert
}

// Diff compares old with new and returns unified hunks with ctx lines of context.
func Diff(old, new string, ctx int) Result {
	if ctx < 0 {
		ctx = DefaultContext
	}
	a, b := split(old), split(new)
	edits := script(a, b)

	var res Result
	for _, e := range edits {
		switch e.op {
		case opInsert:
			res.Added++
		case opDelete:
			res.Removed++
		}
	}
	if res.Added == 0 && res.Removed == 0 {
		return res
	}
	res.Hunks = hunks(edits, a, b, ctx)
	return res
}

// script returns the full edit script from a to b.
func script(a, b []line) []edit {
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre].equal(b[pre]) {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf].equal(b[len(b)-1-suf]) {
		suf++
	}

	out := make([]edit, 0, len(a)+len(b))
	for i := 0; i < pre; i++ {
		out = append(out, edit{op: opEqual, a: i, b: i})
	}
	am, bm := a[pre:len(a)-suf], b[pre:len(b)-suf]
	mid, ok := myers(am, bm)
	if !ok {
		mid = mid[:0]
		for i := range am {
			mid = append(mid, edit{op: opDelete, a: i})
		}
		for j := range bm {
			mid = append(mid, edit{op: opInsert, b: j})
		}
	}
	for _, e := range mid {
		e.a += pre
		e.b += pre
		out = append(out, e)
	}
	for i := 0; i < suf; i++ {
		out = append(out, edit{op: opEqual, a: len(a) - suf + i, b: len(b) - suf + i})
	}
	return out
}

// myers finds a shortest edit script. It keeps the frontier of every step for the
// backtrack, so it gives up past maxEdits steps.
func myers(a, b []line) ([]edit, bool) {
	n, m := len(a), len(b)
	if n == 0 || m == 0 {
		out := make([]edit, 0, n+m)
		for i := range a {
			out = append(out, edit{op: opDelete, a: i})
		}
		for j := range b {
			out = append(out, edit{op: opInsert, b: j})
		}
		return out, true
	}

	limit := min(n+m, maxEdits)
	off := limit + 1
	v := make([]int, 2*limit+3)
	var trace [][]int // trace[d][k+d] is the frontier before step d, for k in [-d, d]
	found := -1
	for d := 0; d <= limit && found < 0; d++ {
		snap := make([]int, 2*d+1)
		copy(snap, v[off-d:off+d+1])
		trace = append(trace, snap)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x].equal(b[y]) {
				x++
				y++
			}
			v[off+k] = x
			if x >= n && y >= m {
				found = d
				break
			}
		}
	}
	if found < 0 {
		return nil, false
	}

	rev := make([]edit, 0, n+m)
	x, y := n, m
	for d := found; d >= 0; d-- {
		snap := trace[d]
		at := func(k int) int { return snap[k+d] }
		k := x - y
		var prevK int
		if k == -d || (k != d && at(k-1) < at(k+1)) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := 0
		if d > 0 {
			prevX = at(prevK)
		}
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			x--
			y--
			rev = append(rev, edit{op: opEqual, a: x, b: y})
		}
		if d > 0 {
			if x == prevX {
				rev = append(rev, edit{op: opInsert, b: prevY})
			} else {
				rev = append(rev, edit{op: opDelete, a: prevX})
			}
		}
		x, y = prevX, prevY
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev, true
}

// hunks groups changes that are at most 2*ctx equal lines apart into "@@" sections.
func hunks(edits []edit, a, b []line, ctx int) string {
	// aPos[i] and bPos[i] count the old and new lines before edits[i].
	aPos := make([]int, len(edits)+1)
	bPos := make([]int, len(edits)+1)
	for i, e := range edits {
		aPos[i+1], bPos[i+1] = aPos[i], bPos[i]
		if e.op != opInsert {
			aPos[i+1]++
		}
		if e.op != opDelete {
			bPos[i+1]++
		}
	}

	var sb strings.Builder
	i := 0
	for i < len(edits) {
		for i < len(edits) && edits[i].op == opEqual {
			i++
		}
		if i == len(edits) {
			break
		}
		start := max(0, i-ctx)
		end := i // one past the last change in this hunk
		for j := i; j < len(edits); j++ {
			if edits[j].op != opEqual {
				end = j + 1
				continue
			}
			if j-end >= 2*ctx {
				break
			}
		}
		stop := min(len(edits), end+ctx)

		oldN, newN := aPos[stop]-aPos[start], bPos[stop]-bPos[start]
		sb.WriteString("@@ -" + rangeOf(aPos[start], oldN) + " +" + rangeOf(bPos[start], newN) + " @@\n")
		for _, e := range edits[start:stop] {
			var l line
			if e.op == opInsert {
				l = b[e.b]
			} else {
				l = a[e.a]
			}
			sb.WriteByte(byte(e.op))
			sb.WriteString(l.text)
			sb.WriteByte('\n')
			if l.noEOL {
				sb.WriteString(noNewline)
			}
		}
		i = stop
	}
	return sb.String()
}

// rangeOf formats a hunk range the way git does: "start,count", or "start" for one line,
// and the line before the hunk when count is 0.
func rangeOf(before, count int) string {
	switch count {
	case 0:
		return strconv.Itoa(before) + ",0"
	case 1:
		return strconv.Itoa(before + 1)
	default:
		return strconv.Itoa(before+1) + "," + strconv.Itoa(count)
	}
}
