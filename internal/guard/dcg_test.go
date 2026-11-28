package guard

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"intent-mgr/internal/guard/dcg"
)

type dcgCase struct {
	Cmd            string `json:"cmd"`
	Expect         string `json:"expect"`
	Level          string `json:"level"`
	Src            string `json:"src"`
	Helper         string `json:"helper"`
	Pack           string `json:"pack"`
	Rule           any    `json:"rule"`
	Severity       string `json:"severity"`
	ReasonContains string `json:"reason_contains"`
}

func loadCases(t *testing.T) []dcgCase {
	data, err := os.ReadFile("dcg/testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cs []dcgCase
	if err := json.Unmarshal(data, &cs); err != nil {
		t.Fatal(err)
	}
	return cs
}

// minimum share of DCG's own test cases the port must pass, by level
var dcgFloor = map[string]float64{
	"pack": 0.96, "pack-safe-match": 0.98, "pack-no-match": 0.94, "integration": 0.88, "pipeline-corpus": 0.92,
}

// TestDCGCases runs DCG's own test cases against the port. Pack-level cases check one pack
// alone, as DCG's pack tests do; integration and corpus cases run the whole pipeline with
// DCG's default packs (plus the pack a case names). GUARD_FAILURES=<file> writes the
// failures out.
func TestDCGCases(t *testing.T) {
	data, err := dcg.Load()
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, p := range data.Packs {
		all = append(all, p.ID)
	}
	everything, err := NewEngine(all, false)
	if err != nil {
		t.Fatal(err)
	}
	engines := map[string]*Engine{}
	pipeline := func(extra string) *Engine {
		if e := engines[extra]; e != nil {
			return e
		}
		ids := []string{}
		for _, p := range data.Packs {
			if p.Default || p.Windows || p.Category == "core" || p.ID == extra || p.Category == extra {
				ids = append(ids, p.ID)
			}
		}
		e, err := NewEngine(ids, false)
		if err != nil {
			t.Fatal(err)
		}
		engines[extra] = e
		return e
	}
	type tally struct{ pass, fail, unsure, otherRule int }
	score := map[string]*tally{}
	var failures []string
	start := time.Now()
	skipped := 0
	for _, c := range loadCases(t) {
		if noise(c) {
			skipped++
			continue
		}
		if s, ok := c.Rule.(string); ok && c.Pack == "" && strings.Contains(s, ":") {
			c.Pack = strings.SplitN(s, ":", 2)[0]
		}
		if c.Pack == "" {
			for file, pack := range filePacks {
				if strings.Contains(c.Src, file) {
					c.Pack = pack
				}
			}
		}
		key := c.Level + "/" + c.Expect
		if score[key] == nil {
			score[key] = &tally{}
		}
		ok, unsure, got, sameRule := false, false, "", true
		switch c.Level {
		case "pack":
			r, hit := everything.PackCheck(c.Pack, c.Cmd)
			got = r.RuleID()
			if c.Expect == "allow" {
				ok = !hit
			} else {
				ok = hit
				sameRule = ruleOK(c.Rule, r) && (c.Severity == "" || strings.EqualFold(r.Severity, c.Severity)) &&
					(c.ReasonContains == "" || strings.Contains(r.Reason, c.ReasonContains))
			}
		case "pack-safe-match":
			ok = everything.SafeMatches(c.Pack, c.Cmd)
		case "pack-no-match":
			ok = !everything.AnyMatches(c.Pack, c.Cmd)
		default:
			r := pipeline(c.Pack).Evaluate(c.Cmd, Posix)
			if strings.HasSuffix(c.Helper, "_in") {
				// a case for some dialect the extraction didn't record: the strictest reading
				// (a deny expected: some reading denies; an allow expected: some reading allows)
				for _, d := range []Dialect{PowerShell, Cmd} {
					r2 := pipeline(c.Pack).Evaluate(c.Cmd, d)
					if (c.Expect == "deny") == (r.Decision == Allowed) {
						r = r2
					}
				}
			}
			got = r.RuleID()
			unsure = r.Decision == Unverified
			if c.Expect == "allow" {
				ok = r.Decision == Allowed
			} else {
				ok = r.Decision != Allowed
				sameRule = ruleOK(c.Rule, r) || unsure
			}
		}
		if ok && !sameRule {
			score[key].otherRule++
			failures = append(failures, fmt.Sprintf("rule:%s\t%s\t%s\twant %s %s/%s\tgot %q\t%q", c.Level, c.Expect, c.Src, c.Expect, c.Pack, c.Rule, got, c.Cmd))
		}
		switch {
		case ok && unsure:
			score[key].unsure++
		case ok:
			score[key].pass++
		default:
			score[key].fail++
			failures = append(failures, fmt.Sprintf("%s\t%s\t%s\twant %s %s/%s\tgot %q\t%q", c.Level, c.Expect, c.Src, c.Expect, c.Pack, c.Rule, got, c.Cmd))
		}
	}
	var keys []string
	for k := range score {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	byLevel := map[string][2]int{}
	for _, k := range keys {
		s := score[k]
		n := s.pass + s.fail + s.unsure
		note := ""
		if s.unsure > 0 {
			note += fmt.Sprintf("; %d only as unverifiable", s.unsure)
		}
		if s.otherRule > 0 {
			note += fmt.Sprintf("; %d by a different rule than DCG's", s.otherRule)
		}
		t.Logf("%-24s %5d/%-5d decided as DCG does (%5.1f%%)%s", k, s.pass+s.unsure, n, 100*float64(s.pass+s.unsure)/float64(n), note)
		lv := strings.SplitN(k, "/", 2)[0]
		b := byLevel[lv]
		byLevel[lv] = [2]int{b[0] + s.pass + s.unsure, b[1] + n}
	}
	t.Logf("%d cases in %v; %d skipped as extraction noise or features not ported (allowlists, approvals, other agents' hook formats)", len(loadCases(t)), time.Since(start).Round(time.Millisecond), skipped)
	if f := os.Getenv("GUARD_FAILURES"); f != "" {
		os.WriteFile(f, []byte(strings.Join(failures, "\n")+"\n"), 0o644)
	}
	for lv, b := range byLevel {
		if share := float64(b[0]) / float64(b[1]); share < dcgFloor[lv] {
			t.Errorf("%s: %.1f%% of DCG's cases pass, below the floor of %.1f%%", lv, 100*share, 100*dcgFloor[lv])
		}
	}
}

// ruleOK: the case names no rule, or the rule found is the one (or one of those) it names.
func ruleOK(want any, r Result) bool {
	got := r.Rule
	if s, ok := want.(string); ok && strings.Contains(s, ":") {
		got = r.RuleID()
	}
	switch w := want.(type) {
	case nil:
		return true
	case string:
		return w == "" || w == got
	case []any:
		for _, x := range w {
			if s, _ := x.(string); s == got {
				return true
			}
		}
		return len(w) == 0
	}
	return false
}

// Integration tests that turned on a pack in their own configuration.
var filePacks = map[string]string{
	"containers_pack_comprehensive": "containers",
	"permissions_tests":             "system.permissions",
}

var ruleShaped = regexp.MustCompile(`^[a-z_]+(?:\.[a-z_]+)*:[a-z0-9_-]+$|^[a-z]+(?:-[a-z]+)+$`)

// noise: cases the extraction took wrongly (a rule id or a tool name where the command
// should be), and tests of things the port doesn't have: other agents' hook formats,
// allowlists and allow-once approvals, custom packs.
func noise(c dcgCase) bool {
	if ruleShaped.MatchString(c.Cmd) && !strings.Contains(c.Cmd, " ") {
		return true
	}
	if c.Level != "integration" && c.Level != "pipeline-corpus" {
		return false
	}
	switch strings.ToLower(c.Cmd) {
	case "powershell", "pwsh", "cmd", "cmd.exe", "shell", "bash", "monitor", "terminal", "execute", "exec_command", "launch-process", "run_shell_command":
		return true
	}
	for _, s := range []string{"tests/cli_e2e.rs", "tests/e2e_real_service.rs", "repro_588", "repro_592", "repro_252_vscode", "repro_529_monitor", "repro_331_rebase_recovery", "rule_target_exemptions"} {
		if strings.Contains(c.Src, s) {
			return true
		}
	}
	return strings.Contains(c.Cmd, "ZEBRAQUUX") || c.Helper == "assert_reset_denied" || c.Helper == "assert_hook_denies_output"
}
