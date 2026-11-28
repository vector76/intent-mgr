package rx

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// These tests read an external data set named by RX_DIFF_DATA: a folder
// holding packs.json (pattern packs) and tests.json (commands). They are
// skipped when it is not set. The data is never copied into the repository.

type diffData struct {
	patterns []string
	commands []string
}

func loadDiffData(t *testing.T) *diffData {
	t.Helper()
	dir := os.Getenv("RX_DIFF_DATA")
	if dir == "" {
		t.Skip("RX_DIFF_DATA not set")
	}
	var packs struct {
		Packs []struct {
			Safe        []struct{ Regex string } `json:"safe_patterns"`
			Destructive []struct{ Regex string } `json:"destructive_patterns"`
		} `json:"packs"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "packs.json"))
	if err != nil {
		t.Skipf("no packs.json: %v", err)
	}
	if err := json.Unmarshal(b, &packs); err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Command string }
	b, err = os.ReadFile(filepath.Join(dir, "tests.json"))
	if err != nil {
		t.Skipf("no tests.json: %v", err)
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	d := &diffData{}
	for _, p := range packs.Packs {
		for _, x := range p.Safe {
			d.patterns = append(d.patterns, x.Regex)
		}
		for _, x := range p.Destructive {
			d.patterns = append(d.patterns, x.Regex)
		}
	}
	for _, c := range cases {
		d.commands = append(d.commands, c.Command)
	}
	return d
}

func variants(cmds []string) []string {
	out := make([]string, 0, 3*len(cmds))
	for _, c := range cmds {
		out = append(out, c, strings.ToUpper(c), c+"\n")
	}
	return out
}

// TestDiffGo compares FindIndex with Go's regexp for every pattern Go accepts.
func TestDiffGo(t *testing.T) {
	d := loadDiffData(t)
	texts := variants(d.commands)
	type result struct {
		compared, goMatches, mismatch, unicodeOnly, budget, rawMismatch int
		examples                                                        []string
	}
	var mu sync.Mutex
	var total result
	goCompiled := 0
	work := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < runtime.GOMAXPROCS(0); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range work {
				pat := d.patterns[i]
				gre, err := regexp.Compile(pat)
				if err != nil {
					continue
				}
				re, err := Compile(pat)
				if err != nil {
					t.Errorf("pattern %d compiles in Go but not here: %v", i, err)
					continue
				}
				are, err := compile(pat, true)
				if err != nil {
					t.Errorf("pattern %d: ascii compile: %v", i, err)
					continue
				}
				// raw has the prefilters turned off, so the engine sees every text.
				raw, _ := Compile(pat)
				raw.req, raw.useFirst, raw.anchored = reqLit{}, false, false
				var r result
				for j, s := range texts {
					want := gre.FindStringIndex(s)
					got, err := re.FindIndex(s)
					r.compared++
					if want != nil {
						r.goMatches++
					}
					if rgot, rerr := raw.FindIndex(s); rerr == nil && !slices.Equal(rgot, got) {
						r.rawMismatch++
						if len(r.examples) < 3 {
							r.examples = append(r.examples, "prefilter: "+describe(i, j, pat, s, rgot, got))
						}
					}
					if errors.Is(err, ErrBudget) {
						r.budget++
						continue
					}
					if slices.Equal(want, got) {
						continue
					}
					r.mismatch++
					if agot, _ := are.FindIndex(s); slices.Equal(want, agot) {
						r.unicodeOnly++
						continue
					}
					if len(r.examples) < 3 {
						r.examples = append(r.examples, describe(i, j, pat, s, want, got))
					}
				}
				mu.Lock()
				goCompiled++
				total.compared += r.compared
				total.goMatches += r.goMatches
				total.rawMismatch += r.rawMismatch
				total.mismatch += r.mismatch
				total.unicodeOnly += r.unicodeOnly
				total.budget += r.budget
				if len(total.examples) < 40 {
					total.examples = append(total.examples, r.examples...)
				}
				mu.Unlock()
			}
		}()
	}
	for i := range d.patterns {
		work <- i
	}
	close(work)
	wg.Wait()
	t.Logf("patterns accepted by Go: %d of %d; comparisons: %d; Go matches: %d", goCompiled, len(d.patterns), total.compared, total.goMatches)
	t.Logf("prefilter disagreements: %d", total.rawMismatch)
	t.Logf("mismatches: %d (explained by Unicode classes: %d); budget hits: %d", total.mismatch, total.unicodeOnly, total.budget)
	for _, e := range total.examples {
		t.Log(e)
	}
	if total.rawMismatch != 0 {
		t.Errorf("prefilters changed %d results", total.rawMismatch)
	}
	if total.mismatch != total.unicodeOnly {
		t.Errorf("%d unexplained mismatches", total.mismatch-total.unicodeOnly)
	}
}

func describe(i, j int, pat, s string, want, got []int) string {
	if len(s) > 300 {
		s = s[:300] + "..."
	}
	return fmt.Sprintf("pattern %d text %d\n  re:   %s\n  text: %q\n  go: %v rx: %v", i, j, pat, s, want, got)
}

// TestAllPatterns compiles every pattern and runs it over every command.
func TestAllPatterns(t *testing.T) {
	d := loadDiffData(t)
	var res []*Regexp
	failed := 0
	for i, p := range d.patterns {
		re, err := Compile(p)
		if err != nil {
			failed++
			t.Errorf("pattern %d does not compile: %v", i, err)
			continue
		}
		res = append(res, re)
	}
	start := time.Now()
	budget, matches, runs := 0, 0, 0
	var slowest time.Duration
	slowIdx := -1
	for i, re := range res {
		t0 := time.Now()
		for _, s := range d.commands {
			loc, err := re.FindIndex(s)
			runs++
			if err != nil {
				budget++
			} else if loc != nil {
				matches++
			}
		}
		if el := time.Since(t0); el > slowest {
			slowest, slowIdx = el, i
		}
	}
	el := time.Since(start)
	// Without prefilters the engine must give the same answers.
	disagree := 0
	for _, re := range res {
		raw, _ := Compile(re.expr)
		raw.req, raw.useFirst, raw.anchored = reqLit{}, false, false
		for _, s := range d.commands {
			a, aerr := re.FindIndex(s)
			b, berr := raw.FindIndex(s)
			if aerr == nil && berr == nil && !slices.Equal(a, b) {
				disagree++
				if disagree <= 5 {
					t.Errorf("prefilter changed the result: %q on %q: %v vs %v", re.expr, s, a, b)
				}
			}
		}
	}
	t.Logf("compiled %d of %d patterns (%d failed)", len(res), len(d.patterns), failed)
	t.Logf("%d searches in %v: %d matches, %d budget hits; slowest pattern %d took %v",
		runs, el, matches, budget, slowIdx, slowest)
	t.Logf("prefilter disagreements: %d", disagree)

	// One long text near the guard's 64 KiB command limit.
	var b strings.Builder
	for _, s := range d.commands {
		if b.Len()+len(s) > 64<<10 {
			break
		}
		b.WriteString(s)
		b.WriteString("; ")
	}
	long := b.String()
	start = time.Now()
	longBudget, longMatch := 0, 0
	for _, re := range res {
		loc, err := re.FindIndex(long)
		if err != nil {
			longBudget++
		} else if loc != nil {
			longMatch++
		}
	}
	t.Logf("one %d-byte text: %d patterns matched, %d budget hits, %v", len(long), longMatch, longBudget, time.Since(start))

	nested := 0
	for _, p := range d.patterns {
		if nestedNullableLoops(p) {
			nested++
		}
	}
	t.Logf("patterns with an empty-matching branch inside an empty-matching unbounded loop: %d", nested)
}
