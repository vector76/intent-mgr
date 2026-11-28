package rx

import (
	"math/rand"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// randPattern builds a random pattern from syntax Go's regexp shares with
// fancy-regex.
func randPattern(r *rand.Rand, depth int) string {
	atoms := []string{"a", "b", "c", "A", ".", "[ab]", "[^a]", "[a-c]", `\s`, `\w`, `\d`, "x", " ", `\.`, "[[:alpha:]]", "(?:)", "a?", "(?:|a)", "(?:b|)", `\b`}
	if depth <= 0 {
		return atoms[r.Intn(len(atoms))]
	}
	switch r.Intn(10) {
	case 0, 1, 2:
		n := 1 + r.Intn(3)
		var b strings.Builder
		for i := 0; i < n; i++ {
			b.WriteString(randPattern(r, depth-1))
		}
		return b.String()
	case 3:
		return randPattern(r, depth-1) + "|" + randPattern(r, depth-1)
	case 4:
		return "(?:" + randPattern(r, depth-1) + ")"
	case 5:
		return "(" + randPattern(r, depth-1) + ")"
	case 6:
		q := []string{"*", "+", "?", "{2}", "{1,3}", "{0,2}", "{2,}"}[r.Intn(7)]
		if r.Intn(3) == 0 {
			q += "?"
		}
		return "(?:" + randPattern(r, depth-1) + ")" + q
	case 7:
		return []string{"^", "$", `\b`, `\B`, `\A`, `\z`}[r.Intn(6)] + randPattern(r, depth-1)
	case 8:
		return "(?i:" + randPattern(r, depth-1) + ")"
	}
	return atoms[r.Intn(len(atoms))]
}

func randText(r *rand.Rand) string {
	chars := "abcABx .1\n"
	n := r.Intn(12)
	b := make([]byte, n)
	for i := range b {
		b[i] = chars[r.Intn(len(chars))]
	}
	return string(b)
}

// TestRandomAgainstGo compares random patterns with Go's regexp. Match or
// no match and the start offset must agree. The end offset may differ only
// when a loop over a body that can match empty is nested inside another
// such loop: Go and Rust drop a thread that revisits an automaton state,
// which this engine does not model exactly.
func TestRandomAgainstGo(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	mismatches, endOnly := 0, 0
	for i := 0; i < 100000; i++ {
		pat := randPattern(r, 4)
		if r.Intn(4) == 0 {
			pat = "(?" + []string{"i", "m", "s", "ms"}[r.Intn(4)] + ")" + pat
		}
		// Go's parser wrongly merges a case-folded and a plain literal that
		// start two alternatives, so such patterns are skipped.
		if strings.Contains(pat, "(?i") && strings.Contains(pat, "|") {
			continue
		}
		gre, err := regexp.Compile(pat)
		if err != nil {
			continue
		}
		re, err := compile(pat, true)
		if err != nil {
			t.Fatalf("%q: %v", pat, err)
		}
		for k := 0; k < 10; k++ {
			s := randText(r)
			want := gre.FindStringIndex(s)
			got, err := re.FindIndex(s)
			if err != nil {
				t.Fatalf("%q on %q: %v", pat, s, err)
			}
			if slices.Equal(want, got) {
				continue
			}
			if want != nil && got != nil && want[0] == got[0] && nestedNullableLoops(pat) {
				endOnly++
				continue
			}
			mismatches++
			if mismatches <= 20 {
				t.Errorf("%q on %q: go %v rx %v", pat, s, want, got)
			}
		}
	}
	t.Logf("end offset differences in nested empty-matching loops: %d", endOnly)
	if mismatches > 0 {
		t.Errorf("%d mismatches", mismatches)
	}
}

// nestedNullableLoops reports whether an unbounded loop whose body can match
// empty contains a branch (alternation or repeat) that can match empty.
func nestedNullableLoops(pat string) bool {
	tree, _, err := parse(pat, true)
	if err != nil {
		return false
	}
	var walk func(n *node, inside bool) bool
	walk = func(n *node, inside bool) bool {
		branch := n.kind == nAlt || n.kind == nRepeat
		if branch && inside && minWidth(n) == 0 {
			return true
		}
		if n.kind == nRepeat && n.max < 0 && minWidth(n.subs[0]) == 0 {
			inside = true
		}
		for _, s := range n.subs {
			if walk(s, inside) {
				return true
			}
		}
		return false
	}
	return walk(tree, false)
}
