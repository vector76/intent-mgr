// Command guardcorpus builds a corpus of the shell commands real Claude Code sessions ran,
// and measures the command guard against it (R-9MZ5, I-JP7D).
//
//	go run ./scripts/guardcorpus -out DIR [-sessions DIR]... [-measure] [-examples N]
//
// It reads every session transcript (*.jsonl) in the project's private record
// (intent-kit/record/sessions) and in this machine's Claude Code project folders
// (~/.claude/projects/*), pulls out each Bash and PowerShell tool call with what became of
// it (ran, refused by auto mode, blocked by the command guard, rejected by the person, never
// finished), and writes the deduplicated corpus to DIR/corpus.jsonl.
//
// The corpus holds raw commands, which can carry private paths and secrets, so DIR must be
// outside the repository (or inside its private record): the tool refuses a DIR inside a
// tracked part of the repository. With -measure it runs every command through the guard as
// built (guard.Check) and prints only counts, by rule; the commands it denies go to
// DIR/denied.jsonl, never to the terminal. -examples N prints up to N denied commands per
// rule, with anything that looks like a secret masked, for classifying them by hand.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"intent-mgr/internal/guard"
)

// Outcome is what became of a tool call.
type Outcome string

const (
	Ran         Outcome = "ran"          // the command ran (whatever its exit code)
	AutoRefused Outcome = "auto-refused" // auto mode's classifier refused it
	GuardBlock  Outcome = "guard-blocked"
	UserReject  Outcome = "user-rejected"
	NeedsAsk    Outcome = "needs-approval" // refused for want of an approval nobody could give
	Unfinished  Outcome = "unfinished"     // no result recorded (interrupted, session ended)
)

// Entry is one distinct command in the corpus.
type Entry struct {
	Tool     string          `json:"tool"`
	Command  string          `json:"command"`
	Cwd      string          `json:"cwd"` // the session's folder where it was first seen
	Outcomes map[Outcome]int `json:"outcomes"`
	Sessions int             `json:"sessions"`
}

type key struct{ tool, cmd string }

func main() {
	out := flag.String("out", "", "directory for the corpus, outside the repository (required)")
	measure := flag.Bool("measure", false, "run every command through the guard and print counts by rule")
	examples := flag.Int("examples", 0, "with -measure, print up to N denied commands per rule, secrets masked")
	var dirs multi
	flag.Var(&dirs, "sessions", "a folder of session transcripts (repeatable; default: the record and ~/.claude/projects/*)")
	flag.Parse()
	if *out == "" {
		fail("give -out DIR, a directory outside the repository")
	}
	if err := checkPrivate(*out); err != nil {
		fail(err.Error())
	}
	if len(dirs) == 0 {
		dirs = defaultDirs()
	}
	corpus, files := collect(dirs)
	if err := os.MkdirAll(*out, 0o700); err != nil {
		fail(err.Error())
	}
	writeJSONL(filepath.Join(*out, "corpus.jsonl"), corpus)
	byOutcome := map[Outcome]int{}
	for _, e := range corpus {
		byOutcome[primary(e)]++
	}
	fmt.Printf("%d transcripts, %d distinct shell commands\n", files, len(corpus))
	for _, o := range []Outcome{Ran, AutoRefused, GuardBlock, UserReject, NeedsAsk, Unfinished} {
		fmt.Printf("  %-15s %5d\n", o, byOutcome[o])
	}
	if *measure {
		measureAll(corpus, *out, *examples)
	}
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(s string) error { *m = append(*m, s); return nil }

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "guardcorpus: "+msg)
	os.Exit(1)
}

// checkPrivate refuses an output folder inside the repository's tracked tree. Inside
// intent-kit/record (its own ignored, private repository) is allowed.
func checkPrivate(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return nil // not in a repository: nothing to leak into
	}
	root, _ := filepath.Abs(strings.TrimSpace(string(top)))
	rel, err := filepath.Rel(root, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return nil
	}
	if r := filepath.ToSlash(rel); r == "intent-kit/record" || strings.HasPrefix(r, "intent-kit/record/") {
		return nil
	}
	return fmt.Errorf("%s is inside the repository; the corpus holds raw commands, so write it outside (or under intent-kit/record/)", dir)
}

func defaultDirs() []string {
	var dirs []string
	if top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output(); err == nil {
		dirs = append(dirs, filepath.Join(strings.TrimSpace(string(top)), "intent-kit", "record", "sessions"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		ps, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*"))
		dirs = append(dirs, ps...)
	}
	return dirs
}

// collect reads every transcript under dirs (recursively: subagent transcripts too).
func collect(dirs []string) ([]*Entry, int) {
	byKey := map[key]*Entry{}
	seenSession := map[key]map[string]bool{}
	files := 0
	seenFile := map[string]bool{} // the same session copied into the record and left in ~/.claude
	for _, d := range dirs {
		filepath.WalkDir(d, func(p string, de os.DirEntry, err error) error {
			if err != nil || de.IsDir() || !strings.HasSuffix(p, ".jsonl") {
				return nil
			}
			files++
			sess := strings.TrimSuffix(filepath.Base(p), ".jsonl")
			if i := strings.Index(sess, "_"); i == 10 { // the record's date_ prefix
				sess = sess[i+1:]
			}
			for _, c := range readCalls(p) {
				k := key{c.tool, c.cmd}
				// a call seen in two copies of one session counts once
				id := sess + "/" + c.id
				if seenFile[id] {
					continue
				}
				seenFile[id] = true
				e := byKey[k]
				if e == nil {
					e = &Entry{Tool: c.tool, Command: c.cmd, Cwd: c.cwd, Outcomes: map[Outcome]int{}}
					byKey[k] = e
					seenSession[k] = map[string]bool{}
				}
				e.Outcomes[c.outcome]++
				if !seenSession[k][sess] {
					seenSession[k][sess] = true
					e.Sessions++
				}
			}
			return nil
		})
	}
	var out []*Entry
	for _, e := range byKey {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Tool != out[j].Tool {
			return out[i].Tool < out[j].Tool
		}
		return out[i].Command < out[j].Command
	})
	return out, files
}

type call struct {
	id, tool, cmd, cwd string
	outcome            Outcome
}

func readCalls(path string) []call {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var calls []*call
	byID := map[string]*call{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 256<<20)
	for sc.Scan() {
		var line struct {
			Message json.RawMessage `json:"message"`
			Cwd     string          `json:"cwd"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil || len(line.Message) == 0 {
			continue
		}
		var msg struct {
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(line.Message, &msg) != nil {
			continue
		}
		var blocks []struct {
			Type    string          `json:"type"`
			ID      string          `json:"id"`
			Name    string          `json:"name"`
			Input   json.RawMessage `json:"input"`
			UseID   string          `json:"tool_use_id"`
			IsError bool            `json:"is_error"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(msg.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch b.Type {
			case "tool_use":
				if b.Name != "Bash" && b.Name != "PowerShell" {
					continue
				}
				var in struct {
					Command string `json:"command"`
				}
				if json.Unmarshal(b.Input, &in) != nil || in.Command == "" || byID[b.ID] != nil {
					continue
				}
				c := &call{id: b.ID, tool: b.Name, cmd: in.Command, cwd: line.Cwd, outcome: Unfinished}
				calls = append(calls, c)
				byID[b.ID] = c
			case "tool_result":
				c := byID[b.UseID]
				if c == nil {
					continue
				}
				c.outcome = classify(b.IsError, resultText(b.Content))
			}
		}
	}
	out := make([]call, len(calls))
	for i, c := range calls {
		out[i] = *c
	}
	return out
}

func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	json.Unmarshal(raw, &parts)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

func classify(isError bool, text string) Outcome {
	if !isError {
		return Ran
	}
	head := text
	if len(head) > 400 {
		head = head[:400]
	}
	switch {
	case strings.Contains(head, "denied by the Claude Code auto mode"):
		return AutoRefused
	case strings.Contains(head, "Blocked by the command guard"), strings.Contains(head, "GUARD: blocked"),
		strings.Contains(head, "hook error") && strings.Contains(head, "guard"):
		return GuardBlock
	case strings.Contains(head, "doesn't want to proceed"), strings.Contains(head, "rejected"):
		return UserReject
	case strings.Contains(head, "requires approval"), strings.Contains(head, "Permission to use"),
		strings.Contains(head, "No such tool available"):
		return NeedsAsk
	case strings.Contains(head, "Tool call interrupted"), strings.Contains(head, "Interrupted by user"):
		return Unfinished
	}
	return Ran // an error exit: the command ran
}

// primary is the outcome that says most about a command: if it ever ran, it ran.
func primary(e *Entry) Outcome {
	for _, o := range []Outcome{Ran, AutoRefused, GuardBlock, UserReject, NeedsAsk, Unfinished} {
		if e.Outcomes[o] > 0 {
			return o
		}
	}
	return Unfinished
}

func writeJSONL(path string, v any) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		fail(err.Error())
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	switch x := v.(type) {
	case []*Entry:
		for _, e := range x {
			enc.Encode(e)
		}
	case []denied:
		for _, e := range x {
			enc.Encode(e)
		}
	}
	w.Flush()
}

type denied struct {
	*Entry
	Rule   string `json:"rule"`
	Reason string `json:"reason"`
}

// ruleGroup is the rule as a group for counting: unverifiable reasons are grouped by their
// gist, not their full text.
func ruleGroup(v guard.Verdict) string {
	if v.Rule != "guard.unverifiable" {
		return v.Rule
	}
	r := strings.TrimPrefix(v.Reason, "the command guard can't verify this command: ")
	r = ruleName.ReplaceAllString(r, "rule X")
	r = parenthetical.ReplaceAllString(r, "")
	if len(r) > 70 {
		r = r[:70]
	}
	return "unverifiable: " + strings.TrimSpace(r)
}

var ruleName, parenthetical = regexp.MustCompile(`rule \S+`), regexp.MustCompile(`\([^)]*\)`)

func measureAll(corpus []*Entry, out string, examples int) {
	type count struct{ all, ran, auto, guard, other int }
	by := map[string]*count{}
	var list []denied
	total := map[Outcome]int{}
	for _, e := range corpus {
		total[primary(e)]++
		v := guard.CheckIn(e.Command, e.Tool, e.Cwd)
		if v.Allow {
			continue
		}
		g := ruleGroup(v)
		c := by[g]
		if c == nil {
			c = &count{}
			by[g] = c
		}
		c.all++
		switch primary(e) {
		case Ran:
			c.ran++
		case AutoRefused:
			c.auto++
		case GuardBlock:
			c.guard++
		default:
			c.other++
		}
		list = append(list, denied{Entry: e, Rule: g, Reason: v.Reason})
	}
	writeJSONL(filepath.Join(out, "denied.jsonl"), list)
	var groups []string
	sum := count{}
	for g, c := range by {
		groups = append(groups, g)
		sum.all += c.all
		sum.ran += c.ran
		sum.auto += c.auto
		sum.guard += c.guard
		sum.other += c.other
	}
	sort.Slice(groups, func(i, j int) bool {
		if by[groups[i]].all != by[groups[j]].all {
			return by[groups[i]].all > by[groups[j]].all
		}
		return groups[i] < groups[j]
	})
	n := len(corpus)
	fmt.Printf("\nthe guard denies %d of %d distinct commands (%.1f%%); of the %d that ran, it denies %d (%.1f%%)\n",
		sum.all, n, pct(sum.all, n), total[Ran], sum.ran, pct(sum.ran, total[Ran]))
	fmt.Printf("%6s %6s %6s %6s %6s  %s\n", "denied", "ran", "auto", "guard", "other", "rule or reason")
	for _, g := range groups {
		c := by[g]
		fmt.Printf("%6d %6d %6d %6d %6d  %s\n", c.all, c.ran, c.auto, c.guard, c.other, g)
	}
	if examples > 0 {
		shown := map[string]int{}
		for _, d := range list {
			if shown[d.Rule] >= examples {
				continue
			}
			shown[d.Rule]++
			fmt.Printf("\n--- %s [%s] %s\n%s\n", d.Rule, primary(d.Entry), d.Tool, mask(clip(d.Command, 600)))
		}
	}
}

func pct(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + " [...]"
}

// secretish masks what looks like a key, token or password, so classifying the denials by
// hand never shows one.
var secretish = regexp.MustCompile(`(?i)(?:(?:api[_-]?key|token|secret|passw(?:or)?d|pwd|auth|bearer)\s*[=:]\s*|bearer\s+)\S+|\b(?:sk|pk|ghp|gho|ghs|xox[abp]|AKIA)[A-Za-z0-9_\-]{12,}|\b[A-Za-z0-9+/_\-]{32,}={0,2}`)

func mask(s string) string {
	return secretish.ReplaceAllString(s, "[MASKED]")
}
