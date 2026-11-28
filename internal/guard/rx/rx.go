// Package rx is a backtracking regular-expression engine for patterns
// written for Rust's fancy-regex crate: lookaround, atomic groups,
// backreferences and large repeat counts, with Unicode-aware classes.
//
// Every search runs under a step budget. When the budget runs out the
// search returns ErrBudget, which means the answer is unknown.
package rx

import (
	"errors"
	"strings"
	"sync"
)

// ErrBudget reports that a search used up its step budget before it could
// decide whether the text matches.
var ErrBudget = errors.New("rx: backtracking step budget exhausted")

// DefaultBudget is the number of backtracking steps one search may take,
// counted across all start positions and lookarounds.
var DefaultBudget = 1_000_000

// Regexp is a compiled pattern. It is safe for concurrent use.
type Regexp struct {
	expr     string
	progs    [][]inst
	nreg     int
	ncap     int
	first    [256]bool
	useFirst bool
	nullable bool
	anchored bool
	minLen   int // fewest characters a match can have
	req      reqLit
	pool     sync.Pool
}

// Compile parses a pattern in fancy-regex syntax.
func Compile(pattern string) (*Regexp, error) {
	return compile(pattern, false)
}

// compile with ascii set makes \d \s \w \b ASCII-only, as in Go's regexp.
func compile(pattern string, ascii bool) (*Regexp, error) {
	tree, p, err := parse(pattern, ascii)
	if err != nil {
		return nil, err
	}
	c := &compiler{caps: len(p.backrefs) > 0}
	c.compileProg(tree)
	re := &Regexp{expr: pattern, progs: c.progs, nreg: c.nreg}
	if c.caps {
		re.ncap = 2 * (p.ncap + 1)
	}
	re.nullable = firstBytes(tree, &re.first)
	re.useFirst = !re.nullable
	re.anchored = anchoredStart(tree)
	re.minLen = minWidth(tree)
	re.req = required(tree)
	return re, nil
}

// String returns the source pattern.
func (re *Regexp) String() string { return re.expr }

func (re *Regexp) get() *machine {
	if v := re.pool.Get(); v != nil {
		return v.(*machine)
	}
	return &machine{re: re, regs: make([]int, re.nreg), caps: make([]int, re.ncap)}
}

// FindIndex returns the byte offsets of the leftmost-first match in s, or
// nil if there is none. The error is ErrBudget when the search could not
// finish; the result is then unknown, not a non-match.
func (re *Regexp) FindIndex(s string) ([]int, error) {
	if re.req.s != "" {
		if re.req.fold {
			if !containsFold(s, re.req.s) {
				return nil, nil
			}
		} else if !strings.Contains(s, re.req.s) {
			return nil, nil
		}
	}
	m := re.get()
	defer re.pool.Put(m)
	m.reset(s, DefaultBudget)
	defer func() { m.s = "" }()
	for start := 0; start <= len(s); {
		// Each character takes at least one byte.
		if len(s)-start < re.minLen {
			return nil, nil
		}
		if re.useFirst {
			for start < len(s) && !re.first[s[start]] {
				start++
			}
			if start >= len(s) {
				return nil, nil
			}
		}
		if !m.spend() {
			return nil, ErrBudget
		}
		end, ok := m.run(0, start, -1)
		if m.err != nil {
			return nil, m.err
		}
		if ok {
			return []int{start, end}, nil
		}
		if re.anchored || start >= len(s) {
			break
		}
		_, w := decode(s, start)
		start += w
	}
	return nil, nil
}

// MatchString reports whether s contains a match.
func (re *Regexp) MatchString(s string) (bool, error) {
	loc, err := re.FindIndex(s)
	return loc != nil, err
}
