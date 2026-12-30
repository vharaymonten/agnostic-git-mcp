package unidiff

import (
	"math/rand"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiff(t *testing.T) {
	tests := []struct {
		name        string
		old, new    string
		want        string
		add, remove int
	}{
		{name: "equal", old: "a\nb\n", new: "a\nb\n"},
		{name: "both empty"},
		{name: "added file", old: "", new: "a\nb\n", want: "@@ -0,0 +1,2 @@\n+a\n+b\n", add: 2},
		{name: "removed file", old: "a\n", new: "", want: "@@ -1 +0,0 @@\n-a\n", remove: 1},
		{
			name: "one line changed in the middle",
			old:  "1\n2\n3\n4\n5\n6\n7\n8\n9\n",
			new:  "1\n2\n3\n4\nfive\n6\n7\n8\n9\n",
			want: "@@ -2,7 +2,7 @@\n 2\n 3\n 4\n-5\n+five\n 6\n 7\n 8\n",
			add:  1, remove: 1,
		},
		{
			name: "far apart changes make two hunks",
			old:  "a\n1\n2\n3\n4\n5\n6\n7\n8\nb\n",
			new:  "A\n1\n2\n3\n4\n5\n6\n7\n8\nB\n",
			want: "@@ -1,4 +1,4 @@\n-a\n+A\n 1\n 2\n 3\n@@ -7,4 +7,4 @@\n 6\n 7\n 8\n-b\n+B\n",
			add:  2, remove: 2,
		},
		{
			name: "missing final newline",
			old:  "a\nb",
			new:  "a\nb\n",
			want: "@@ -1,2 +1,2 @@\n a\n-b\n\\ No newline at end of file\n+b\n",
			add:  1, remove: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Diff(tt.old, tt.new, DefaultContext)
			assert.Equal(t, tt.want, got.Hunks)
			assert.Equal(t, tt.add, got.Added)
			assert.Equal(t, tt.remove, got.Removed)
		})
	}
}

// TestDiff_RoundTrip applies every generated diff to the old text and checks it gives the
// new text, over random edits, including ones past the Myers limit.
func TestDiff_RoundTrip(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for i := 0; i < 300; i++ {
		n := r.Intn(60)
		if i%50 == 0 {
			n = 2000
		}
		old := randomLines(r, n)
		new := mutate(r, old)
		if i%50 == 0 {
			new = randomLines(r, 1800) // mostly different: exceeds maxEdits
		}
		oldText, newText := strings.Join(old, ""), strings.Join(new, "")
		res := Diff(oldText, newText, r.Intn(4))
		got, err := apply(oldText, res.Hunks)
		require.NoError(t, err, "case %d", i)
		require.Equal(t, newText, got, "case %d", i)
	}
}

func randomLines(r *rand.Rand, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = strconv.Itoa(r.Intn(8)) + "\n"
	}
	if n > 0 && r.Intn(4) == 0 {
		out[n-1] = strings.TrimSuffix(out[n-1], "\n")
	}
	return out
}

func mutate(r *rand.Rand, in []string) []string {
	out := append([]string(nil), in...)
	for k := r.Intn(6); k > 0; k-- {
		switch pos := r.Intn(len(out) + 1); r.Intn(3) {
		case 0:
			out = append(out[:pos], append([]string{"new" + strconv.Itoa(r.Intn(9)) + "\n"}, out[pos:]...)...)
		case 1:
			if pos < len(out) {
				out = append(out[:pos], out[pos+1:]...)
			}
		default:
			if pos < len(out) {
				out[pos] = "chg\n"
			}
		}
	}
	for i := 0; i < len(out)-1; i++ {
		if !strings.HasSuffix(out[i], "\n") {
			out[i] += "\n"
		}
	}
	return out
}

// apply is a minimal patch applier for the round-trip test.
func apply(old, hunks string) (string, error) {
	a := split(old)
	var out []line
	pos := 0
	lines := strings.SplitAfter(hunks, "\n")
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if l == "" {
			continue
		}
		if strings.HasPrefix(l, "@@ -") {
			spec := strings.Fields(l)[1][1:]
			start, _, _ := strings.Cut(spec, ",")
			s, _ := strconv.Atoi(start)
			if strings.HasSuffix(spec, ",0") {
				s++ // a 0-count range names the line before the hunk
			}
			for pos < s-1 {
				out = append(out, a[pos])
				pos++
			}
			continue
		}
		text := strings.TrimSuffix(l[1:], "\n")
		noEOL := i+1 < len(lines) && lines[i+1] == noNewline
		switch l[0] {
		case ' ':
			out = append(out, a[pos])
			pos++
		case '-':
			pos++
		case '+':
			out = append(out, line{text: text, noEOL: noEOL})
		}
		if noEOL {
			i++
		}
	}
	out = append(out, a[pos:]...)
	var sb strings.Builder
	for _, l := range out {
		sb.WriteString(l.text)
		if !l.noEOL {
			sb.WriteByte('\n')
		}
	}
	return sb.String(), nil
}
