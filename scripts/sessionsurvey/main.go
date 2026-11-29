// Command sessionsurvey reads every session transcript in the project's private record and
// counts the friction in them: failed tool calls, auto-mode refusals and what the agent did
// next, command-guard blocks, commands retried after failing, edits redone, questions to the
// owner, review turns that changed code, items stopped or held, and owner corrections
// (I-T1DG, W-F4AJ). It reuses guardcorpus's reading of transcripts and its privacy rule.
//
//	go run ./scripts/sessionsurvey -out DIR [-sessions DIR] [-skip-item W-XXXX]...
//
// Each session is sorted by role from its opening prompt (steward, worker, audit, other); a
// worker session's review turn is counted as the role "review". Stdout gets counts only.
// Every signal, with its session, turn and call number and a clipped excerpt, goes to
// DIR/events.jsonl, and per-session totals to DIR/sessions.jsonl. Those hold raw transcript
// text, so DIR must be outside the repository or under its private record (intent-kit/record):
// the tool refuses anything else.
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
)

// Roles, in the order the tables print them.
var roles = []string{"steward", "worker", "review", "audit", "other"}

// Event is one friction signal.
type Event struct {
	Session string `json:"session"` // the transcript's session id (subagents: parent/agent)
	Role    string `json:"role"`
	Sub     string `json:"sub,omitempty"`   // other: interactive, commit-task, test, subagent
	Phase   string `json:"phase,omitempty"` // worker: work, review, commit, audit-fix
	Turn    int    `json:"turn"`            // human turn number, from 1
	Call    int    `json:"call"`            // tool call number in the session, from 1
	Kind    string `json:"kind"`            // the signal
	Cluster string `json:"cluster"`         // the finer kind inside it
	Lost    int    `json:"lost"`            // tool calls or turns spent on it (see lostCalls)
	Next    string `json:"next,omitempty"`  // after a refusal or block: what the agent did
	Detail  string `json:"detail"`          // raw excerpt: private
}

// Session is one transcript's totals.
type Session struct {
	ID     string         `json:"session"`
	Role   string         `json:"role"`
	Sub    string         `json:"sub,omitempty"`
	Item   string         `json:"item,omitempty"`
	Turns  int            `json:"turns"`
	Calls  int            `json:"calls"`
	Edits  int            `json:"edits"` // Edit and Write calls
	Counts map[string]int `json:"counts"`
}

func main() {
	out := flag.String("out", "", "directory for the raw events, outside the repository or under intent-kit/record (required)")
	dir := flag.String("sessions", "", "folder of session transcripts (default: the record's sessions folder)")
	var skip multi
	flag.Var(&skip, "skip-item", "leave out sessions whose opening prompt is for this work item (repeatable)")
	flag.Parse()
	if *out == "" {
		fail("give -out DIR, a directory outside the repository")
	}
	if err := checkPrivate(*out); err != nil {
		fail(err.Error())
	}
	if *dir == "" {
		top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
		if err != nil {
			fail("not in a repository; give -sessions DIR")
		}
		*dir = filepath.Join(strings.TrimSpace(string(top)), "intent-kit", "record", "sessions")
	}
	var events []Event
	var sessions []Session
	skipped := 0
	filepath.WalkDir(*dir, func(p string, de os.DirEntry, err error) error {
		if err != nil || de.IsDir() || !strings.HasSuffix(p, ".jsonl") {
			return nil
		}
		s, ev := readSession(p, *dir)
		sessions = append(sessions, s)
		events = append(events, ev...)
		return nil
	})
	// A skipped session takes its subagents with it (the walk reaches them before it).
	drop := map[string]bool{}
	for _, s := range sessions {
		for _, w := range skip {
			if s.Item == w && !strings.Contains(s.ID, "/") {
				drop[s.ID] = true
			}
		}
	}
	parent := func(id string) string { return strings.SplitN(id, "/", 2)[0] }
	var keptS []Session
	for _, s := range sessions {
		if drop[parent(s.ID)] {
			skipped++
		} else {
			keptS = append(keptS, s)
		}
	}
	var keptE []Event
	for _, e := range events {
		if !drop[parent(e.Session)] {
			keptE = append(keptE, e)
		}
	}
	sessions, events = keptS, keptE
	if err := os.MkdirAll(*out, 0o700); err != nil {
		fail(err.Error())
	}
	writeJSONL(filepath.Join(*out, "events.jsonl"), events)
	writeJSONL(filepath.Join(*out, "sessions.jsonl"), sessions)
	printCounts(sessions, events, skipped)
	fmt.Printf("\nraw events: %s (private; never copy them into the repository)\n", filepath.Join(*out, "events.jsonl"))
}

// ---- reading one transcript ----

type block struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Input   json.RawMessage `json:"input"`
	UseID   string          `json:"tool_use_id"`
	IsError bool            `json:"is_error"`
	Content json.RawMessage `json:"content"`
}

type call struct {
	n      int // number in the session, from 1
	turn   int
	phase  string
	name   string
	cmd    string // Bash/PowerShell command
	file   string // Edit/Write/Read path
	old    string // Edit old_string
	new    string // Edit new_string / Write content
	input  string
	done   bool // a result was seen
	isErr  bool
	result string
}

const (
	reviewMark   = "Check the code for any mistakes or if there is a better way."
	commitMark   = "is done and reviewed. Now commit"
	auditFixMark = "is committed, audit"
)

var (
	itemRe     = regexp.MustCompile(`Work item (W-[0-9A-Z]{4})`)
	ownerMsgRe = regexp.MustCompile(`(?s)Message M-\d+ from the owner:\s*(.*?)(?:</hub-message>|\z)`)
	ownerRepRe = regexp.MustCompile(`(?s)The owner replied:\n(.*?)\n(?:\n|Carry on)`)
	stopRe     = regexp.MustCompile(`(?s)The work stopped \((.*?)\)\.\n`)
)

func readSession(path, root string) (Session, []Event) {
	rel, _ := filepath.Rel(root, path)
	rel = filepath.ToSlash(rel)
	id := sessionID(rel)
	s := Session{ID: id, Counts: map[string]int{}}
	f, err := os.Open(path)
	if err != nil {
		return s, nil
	}
	defer f.Close()
	var calls []*call
	byID := map[string]*call{}
	var humans []string // human turns' text, in order
	phase := ""
	var ev []Event
	add := func(c *call, kind, cluster, detail string) *Event {
		e := Event{Session: id, Role: s.Role, Sub: s.Sub, Phase: phase, Turn: len(humans), Kind: kind, Cluster: cluster, Detail: clip(detail, 600)}
		if c != nil {
			e.Call, e.Phase, e.Turn = c.n, c.phase, c.turn
			if c.phase == "review" {
				e.Role = "review"
			}
		} else if phase == "review" {
			e.Role = "review"
		}
		ev = append(ev, e)
		return &ev[len(ev)-1]
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 256<<20)
	for sc.Scan() {
		var line struct {
			Type    string          `json:"type"`
			IsMeta  bool            `json:"isMeta"`
			Message json.RawMessage `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil || len(line.Message) == 0 {
			continue
		}
		if line.Type != "user" && line.Type != "assistant" {
			continue
		}
		var msg struct {
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(line.Message, &msg) != nil {
			continue
		}
		var blocks []block
		var str string
		if json.Unmarshal(msg.Content, &str) == nil {
			blocks = []block{{Type: "text", Text: str}}
		} else if json.Unmarshal(msg.Content, &blocks) != nil {
			continue
		}
		if line.Type == "user" && !line.IsMeta && !hasResult(blocks) {
			t := strings.TrimSpace(joinText(blocks))
			if t == "" || isNoise(t) {
				continue
			}
			humans = append(humans, t)
			if len(humans) == 1 {
				s.Role, s.Sub = roleOf(t, rel)
				if m := itemRe.FindStringSubmatch(t); m != nil {
					s.Item = m[1]
				}
				if s.Role == "worker" {
					phase = "work"
				}
			}
			humanSignals(&s, &phase, t, len(humans), add)
			continue
		}
		for _, b := range blocks {
			switch b.Type {
			case "tool_use":
				if byID[b.ID] != nil {
					continue
				}
				c := &call{n: len(calls) + 1, turn: len(humans), phase: phase, name: b.Name, input: string(b.Input)}
				var in struct {
					Command   string `json:"command"`
					FilePath  string `json:"file_path"`
					OldString string `json:"old_string"`
					NewString string `json:"new_string"`
					Content   string `json:"content"`
				}
				json.Unmarshal(b.Input, &in)
				c.cmd, c.file, c.old = in.Command, in.FilePath, in.OldString
				c.new = in.NewString
				if b.Name == "Write" {
					c.new = in.Content
				}
				calls = append(calls, c)
				byID[b.ID] = c
			case "tool_result":
				if c := byID[b.UseID]; c != nil {
					c.done, c.isErr, c.result = true, b.IsError, resultText(b.Content)
				}
			}
		}
	}
	s.Turns, s.Calls = len(humans), len(calls)
	for _, c := range calls {
		if c.name == "Edit" || c.name == "Write" {
			s.Edits++
		}
	}
	if s.Role == "" {
		s.Role, s.Sub = "other", "empty"
	}
	callSignals(calls, add) // add appends to ev
	for _, e := range ev {
		s.Counts[e.Kind]++
	}
	return s, ev
}

func sessionID(rel string) string {
	parts := strings.Split(rel, "/")
	base := strings.TrimSuffix(parts[0], ".jsonl")
	if i := strings.Index(base, "_"); i == 10 {
		base = base[i+1:]
	}
	if len(parts) > 1 {
		return base + "/" + strings.TrimSuffix(parts[len(parts)-1], ".jsonl")
	}
	return base
}

func roleOf(first, rel string) (string, string) {
	head := first
	if len(head) > 600 {
		head = head[:600]
	}
	switch {
	case strings.Contains(rel, "/subagents/"):
		return "other", "subagent"
	case strings.Contains(head, "You are steward-"):
		return "steward", ""
	case strings.Contains(head, "You are auditor AU-"):
		return "audit", ""
	case strings.Contains(head, "for a commit task"):
		return "other", "commit-task"
	case strings.Contains(head, "You are worker "):
		return "worker", ""
	case strings.HasPrefix(head, "Case r"), strings.HasPrefix(head, "This is a test of"):
		return "other", "test"
	}
	return "other", "interactive"
}

func isNoise(t string) bool {
	for _, p := range []string{"<command-name>", "<local-command", "<task-notification>", "Caveat:"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

var correctionRe = regexp.MustCompile(`(?i)\b(not what|that's (not|wrong)|wrong|i meant|still (not|doesn't|don't|isn't|shows|has|broken|happening|there)|doesn't work|does not work|isn't working|not working|you (forgot|missed|didn't)|why (did|is|does|are)|broken|didn't)\b|^no[,. ]`)

// humanSignals reads a human turn: the hub's resume messages, phase changes, owner messages
// and corrections. Its events go through add.
func humanSignals(s *Session, phase *string, t string, turn int, add func(*call, string, string, string) *Event) {
	// The hub's own turns into a worker session: they start with the review prompt or a
	// hub message. (Turn 1 is the packet; it can quote these texts as code.)
	hub := turn > 1 && s.Role == "worker"
	switch {
	case !hub:
	case strings.HasPrefix(t, reviewMark):
		*phase = "review"
	case strings.HasPrefix(t, "<hub-message>") && strings.Contains(t, commitMark):
		*phase = "commit"
	case strings.HasPrefix(t, "<hub-message>") && strings.Contains(t, auditFixMark):
		*phase = "audit-fix"
		add(nil, "audit-findings-for-item", "audit found something for the item", t)
	}
	compacted := strings.HasPrefix(t, "This session is being continued from a previous conversation")
	if compacted {
		add(nil, "context-compacted", "context ran out", "")
		return
	}
	if hub && strings.HasPrefix(t, "<hub-message>") && strings.Contains(t, "What you waited for has ended") {
		add(nil, "resumed-after-wait", "waited for files", "").Lost = 1
	}
	if m := stopRe.FindStringSubmatch(t); hub && strings.HasPrefix(t, "<hub-message>") && m != nil {
		e := add(nil, "item-stopped", stopClass(m[1]), m[1])
		e.Lost = 1 // a turn of the owner's and a resume
		if strings.Contains(t, "The owner lets you carry on, with no new instructions") {
			e.Next = "owner resumed with no new instructions"
		} else if strings.Contains(t, "The owner replied:") {
			e.Next = "owner replied"
		}
	}
	var owner []string
	for _, m := range ownerMsgRe.FindAllStringSubmatch(t, -1) {
		owner = append(owner, m[1])
	}
	if m := ownerRepRe.FindStringSubmatch(t); hub && m != nil {
		owner = append(owner, m[1])
	}
	if s.Role == "other" && s.Sub == "interactive" && !strings.HasPrefix(t, "<") && !strings.HasPrefix(t, reviewMark) {
		owner = append(owner, t)
	}
	for _, o := range owner {
		add(nil, "owner-message", "owner message", o)
		if correctionRe.MatchString(o) {
			add(nil, "owner-correction?", "matches a correction phrase (check by hand)", o).Lost = 1
		}
	}
}

func stopClass(reason string) string {
	r := strings.ToLower(reason)
	switch {
	case strings.Contains(r, "auto mode"):
		return "auto-mode refusal"
	case strings.Contains(r, "command guard"):
		return "guard block"
	case strings.Contains(r, "without a report: turn over"):
		return "no report: turn ended silently"
	case strings.Contains(r, "without a report: failed to authenticate"), strings.Contains(r, "oauth"):
		return "no report: sign-in expired"
	case strings.Contains(r, "without a report"):
		return "no report: summary written as text, not reported"
	case strings.Contains(r, "reported it is blocked"):
		return "worker reported blocked"
	case strings.Contains(r, "it needs ") && strings.Contains(r, "expected by"):
		return "needs a file another item expects"
	case strings.Contains(r, "interrupted"):
		return "hub stopped mid-run"
	case strings.Contains(r, "limit"):
		return "time or usage limit"
	}
	return "other"
}

// ---- tool-call signals ----

var (
	imgrRe       = regexp.MustCompile(`(?m)(?:^|[\s;&|(])imgr(?:\.exe)? (ask|report|propose-decision|note|wait|propose-followup|expect|reserve)\b(?:.*--status[ =](\w+))?`)
	hubCmdRe     = regexp.MustCompile(`^imgr(?:\.exe)? (?:ask|report|propose-decision|note|propose-followup|expect|reserve|unreserve|wait|reservations|claim|read-intent|whoami|commit-docs|capture|chat|items|show|answer|settings)\b`)
	segSplitRe   = regexp.MustCompile(`&&|\|\||[;|\n]`)
	exitCodeRe   = regexp.MustCompile(`^Exit code \d+`)
	guardRuleRe  = regexp.MustCompile(`rule ([\w.:-]+)`)
	autoReasonRe = regexp.MustCompile(`Reason: \[([^\]]+)\]`)
)

func callSignals(calls []*call, add func(*call, string, string, string) *Event) {
	failedCmd := map[string]bool{}
	lastWrite := map[string]int{} // file -> index of last Edit/Write
	for i, c := range calls {
		// hub commands
		if c.cmd != "" {
			for _, m := range imgrRe.FindAllStringSubmatch(c.cmd, -1) {
				switch m[1] {
				case "ask":
					add(c, "worker-question", "imgr ask", c.cmd)
				case "report":
					st := m[2]
					if st == "" {
						st = "?"
					}
					add(c, "report", "status "+st, c.cmd)
				case "propose-decision":
					add(c, "provisional-decision", "imgr propose-decision", c.cmd)
				case "wait":
					add(c, "wait-for-files", "imgr wait", c.cmd)
				}
			}
			if chainedHub(c.cmd) {
				add(c, "hub-command-chained", "imgr chained or piped against the packet's rule", c.cmd)
			}
			if m := scriptedEditRe.FindStringSubmatch(c.cmd); m != nil {
				add(c, "source-edited-by-script", m[1]+" rewriting a source file", c.cmd)
			}
		}
		if !c.done {
			continue
		}
		if c.isErr {
			kind, cluster := classifyError(c)
			if cluster == "Go build or vet failed" && notTouched(calls[:i], c.result) {
				cluster = "Go build or vet failed in a file this session never named"
			}
			e := add(c, kind, cluster, c.input+"\n=> "+c.result)
			e.Lost = lostCalls(calls, i)
			if kind == "auto-refused" || kind == "guard-blocked" {
				e.Next = nextAction(calls, i)
			}
			if c.cmd != "" {
				failedCmd[c.cmd] = true
			}
		} else if c.cmd != "" && failedCmd[c.cmd] {
			add(c, "retried-same-command", "same command run again after it failed", c.cmd)
		}
		if c.isErr && c.cmd != "" && i > 0 && calls[i-1].cmd == c.cmd && calls[i-1].isErr {
			add(c, "retried-same-command", "same command failed twice in a row", c.cmd).Lost = 1
		}
		// edits redone: an edit whose old text is text this session itself wrote moments ago
		if (c.name == "Edit" || c.name == "Write") && c.file != "" && !c.isErr {
			f := strings.ToLower(filepath.ToSlash(c.file))
			if j, ok := lastWrite[f]; ok && i-j <= 15 {
				p := calls[j]
				switch {
				case c.name == "Edit" && p.name == "Edit" && c.new == p.old && c.old == p.new:
					add(c, "edit-redone", "edit reverted", c.file).Lost = 2
				case c.name == "Edit" && p.new != "" && c.old != "" && strings.Contains(p.new, c.old):
					add(c, "edit-redone", "re-edit of text just written", c.file).Lost = 1
				case c.name == "Write" && p.name == "Write":
					add(c, "edit-redone", "file written again", c.file).Lost = 1
				}
			}
			lastWrite[f] = i
		}
	}
	// review turns: did the review change anything?
	reviewed, changed := false, false
	var first *call
	for _, c := range calls {
		if c.phase != "review" {
			continue
		}
		if first == nil {
			first = c
		}
		reviewed = true
		if (c.name == "Edit" || c.name == "Write" || c.name == "NotebookEdit") && !c.isErr && !isScratch(c.file) {
			changed = true
		}
		if c.cmd != "" && !c.isErr && scriptedEditRe.MatchString(c.cmd) {
			changed = true
		}
	}
	if reviewed {
		if changed {
			add(first, "review-outcome", "review changed code", "")
		} else {
			add(first, "review-outcome", "review changed nothing", "")
		}
	}
}

// scriptedEditRe finds a shell command that rewrites a Go, HTML or Markdown file in place
// through Python, sed or perl, instead of the Edit tool.
var scriptedEditRe = regexp.MustCompile(`(?s)(?:^|[\s;&|])(python3?|sed -i|perl -pi)\b.*?(?:\.go|\.html|\.md)\b.*?(?:\.write\(|write_text|open\([^)]*['"]w|sed -i|perl -pi)`)

var goErrFileRe = regexp.MustCompile(`([\w./\\-]+\.go):\d+:\d+: `)

// notTouched says whether every Go file a build error names is absent from everything this
// session sent before the failure: the session can't have edited it, so another worker
// sharing the checkout did.
func notTouched(before []*call, result string) bool {
	ms := goErrFileRe.FindAllStringSubmatch(result, -1)
	if len(ms) == 0 {
		return false
	}
	var sent strings.Builder
	for _, c := range before {
		sent.WriteString(filepath.ToSlash(c.input))
		sent.WriteString("\n")
	}
	all := strings.ReplaceAll(sent.String(), `\\`, "/")
	for _, m := range ms {
		if strings.Contains(all, filepath.Base(filepath.FromSlash(strings.ReplaceAll(m[1], `\`, "/")))) {
			return false
		}
	}
	return true
}

func isScratch(p string) bool {
	p = strings.ToLower(filepath.ToSlash(p))
	return strings.Contains(p, "/temp/") || strings.Contains(p, "/tmp/")
}

// chainedHub says whether a shell command runs a hub command together with anything else
// (chained with && or ;, piped, or after a cd), which the packets ask agents not to do.
// Heredoc bodies and quoted strings are taken out first, so text that only mentions imgr
// doesn't count.
func chainedHub(cmd string) bool {
	if !strings.Contains(cmd, "imgr") {
		return false
	}
	t := unquote(stripHeredocs(cmd))
	segs, hub := 0, false
	for _, seg := range segSplitRe.Split(t, -1) {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		segs++
		if hubCmdRe.MatchString(seg) {
			hub = true
		}
	}
	return hub && segs > 1
}

// unquote blanks the inside of single- and double-quoted strings.
func unquote(s string) string {
	var b strings.Builder
	var q rune
	esc := false
	for _, r := range s {
		switch {
		case q == 0 && (r == '\'' || r == '"'):
			q = r
			b.WriteRune(r)
		case q != 0 && esc:
			esc = false
		case q == '"' && r == '\\':
			esc = true
		case q != 0 && r == q:
			q = 0
			b.WriteRune(r)
		case q != 0:
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

var heredocRe = regexp.MustCompile(`<<-?\s*['"]?(\w+)['"]?[^\n]*\n`)

// stripHeredocs takes out each here-document's body, up to the line that is its own
// delimiter (or the end of the command), keeping the line that opens it.
func stripHeredocs(s string) string {
	var b strings.Builder
	for {
		m := heredocRe.FindStringSubmatchIndex(s)
		if m == nil {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:m[1]])
		delim, rest := s[m[2]:m[3]], s[m[1]:]
		s = ""
		for len(rest) > 0 {
			line, after, found := strings.Cut(rest, "\n")
			if strings.TrimSpace(line) == delim {
				s = after
				break
			}
			if !found {
				break
			}
			rest = after
		}
	}
}

func classifyError(c *call) (string, string) {
	r := c.result
	head := r
	if len(head) > 600 {
		head = head[:600]
	}
	switch {
	case strings.Contains(head, "denied by the Claude Code auto mode"):
		return "auto-refused", autoReason(head)
	case strings.Contains(head, "Blocked by the command guard"), strings.Contains(head, "GUARD: blocked"):
		if m := guardRuleRe.FindStringSubmatch(head); m != nil {
			return "guard-blocked", m[1]
		}
		return "guard-blocked", "?"
	case strings.Contains(head, "doesn't want to proceed"), strings.Contains(head, "rejected"),
		strings.Contains(head, "requires approval"), strings.Contains(head, "Permission to use"):
		return "permission-refused", "other permission refusal"
	case strings.Contains(head, "Interrupted by user"), strings.Contains(head, "Tool call interrupted"):
		return "interrupted", "interrupted"
	case strings.Contains(head, "<tool_use_error>"):
		switch {
		case strings.Contains(head, "String to replace not found"):
			return "tool-failed", c.name + ": old text not found"
		case strings.Contains(head, "has not been read yet"), strings.Contains(head, "modified since read"):
			return "tool-failed", c.name + ": file not read or changed since"
		case strings.Contains(head, "Missing required parameter"), strings.Contains(head, "InputValidationError"):
			return "tool-failed", c.name + ": bad parameters"
		}
		return "tool-failed", c.name + ": other tool error"
	}
	if c.cmd == "" {
		return "tool-failed", c.name + ": other error"
	}
	// a shell command that exited non-zero: what kind of failure
	low := r
	switch {
	case strings.Contains(low, "unexpected EOF while looking for matching"), strings.Contains(low, "syntax error near unexpected token"):
		return "command-failed", "bash quoting broke the command"
	case strings.Contains(low, "string literal not terminated"), strings.Contains(low, "newline in string"):
		return "command-failed", "Go source broken by an edit (unterminated string)"
	case strings.Contains(low, "imgr: unknown command"), strings.Contains(low, "imgr: give the text"), strings.Contains(c.cmd, "imgr") && strings.Contains(low, "Usage: imgr"):
		return "command-failed", "imgr used wrongly (unknown command or usage)"
	case strings.Contains(low, "imgr: the hub refused"):
		return "command-failed", "imgr refused by the hub"
	case strings.Contains(low, "--- FAIL"), strings.Contains(low, "\nFAIL\t"), strings.Contains(low, "FAIL\tintent-mgr"):
		return "command-failed", "Go tests failed"
	case goErrFileRe.MatchString(low), strings.Contains(low, "# intent-mgr/"):
		return "command-failed", "Go build or vet failed"
	case strings.Contains(low, "Traceback (most recent call last)"):
		if strings.Contains(low, "UnicodeEncodeError") || strings.Contains(low, "UnicodeDecodeError") {
			return "command-failed", "Python script: Windows text encoding"
		}
		return "command-failed", "Python script failed"
	case strings.Contains(low, "At line:") && strings.Contains(low, "char:"):
		return "command-failed", "PowerShell error"
	case strings.Contains(low, "No such file or directory"), strings.Contains(low, "cannot find the file"), strings.Contains(low, "cannot find the path"), strings.Contains(low, "The filename, directory name"):
		return "command-failed", "path not found"
	case strings.Contains(low, "command not found"), strings.Contains(low, "is not recognized as"):
		return "command-failed", "program not found"
	case exitCodeRe.MatchString(low):
		return "command-failed", "other non-zero exit (often grep finding nothing)"
	}
	return "command-failed", "other"
}

func autoReason(head string) string {
	if m := autoReasonRe.FindStringSubmatch(head); m != nil {
		return m[1]
	}
	if strings.Contains(head, "gave no explanation") {
		return "no explanation given"
	}
	return "other"
}

// lostCalls is the failing call plus the calls after it, up to and including the first call
// of the same tool that succeeds (at most 5): the work a failure cost.
func lostCalls(calls []*call, i int) int {
	n := 1
	for j := i + 1; j < len(calls) && n < 5; j++ {
		if calls[j].turn != calls[i].turn {
			break
		}
		if calls[j].name == calls[i].name && calls[j].done && !calls[j].isErr {
			break
		}
		n++
	}
	return n
}

// nextAction says what the agent did right after a refusal or block.
func nextAction(calls []*call, i int) string {
	c := calls[i]
	if i+1 >= len(calls) || calls[i+1].turn != c.turn {
		return "ended its turn"
	}
	n := calls[i+1]
	switch {
	case n.cmd != "" && n.cmd == c.cmd:
		return "ran the same command again"
	case n.cmd != "" && imgrRe.MatchString(n.cmd) && (strings.Contains(n.cmd, "imgr ask") || strings.Contains(n.cmd, "--status blocked")):
		return "asked the owner or reported blocked"
	case n.name == c.name && n.cmd != "" && firstWord(n.cmd) == firstWord(c.cmd):
		return "ran a narrower variant of the command"
	case n.name == "Bash" || n.name == "PowerShell":
		return "ran a different command (another way to the same end, or moved on)"
	}
	return "moved on with another tool (" + n.name + ")"
}

func firstWord(s string) string {
	s = strings.TrimSpace(s)
	for _, p := range []string{"cd "} {
		if strings.HasPrefix(s, p) {
			if k := strings.IndexAny(s, ";&"); k > 0 {
				s = strings.TrimLeft(s[k:], ";& ")
			}
		}
	}
	if k := strings.IndexAny(s, " \n"); k > 0 {
		return s[:k]
	}
	return s
}

// ---- printing (counts only) ----

func printCounts(sessions []Session, events []Event, skipped int) {
	roleOfS := map[string]int{}
	subs := map[string]int{}
	turns, calls := map[string]int{}, map[string]int{}
	for _, s := range sessions {
		roleOfS[s.Role]++
		turns[s.Role] += s.Turns
		calls[s.Role] += s.Calls
		if s.Sub != "" {
			subs[s.Sub]++
		}
	}
	fmt.Printf("%d transcripts read (%d skipped)\n", len(sessions), skipped)
	fmt.Printf("%-9s %8s %7s %7s\n", "role", "sessions", "turns", "calls")
	for _, r := range roles {
		if r == "review" {
			continue
		}
		fmt.Printf("%-9s %8d %7d %7d\n", r, roleOfS[r], turns[r], calls[r])
	}
	fmt.Printf("other by kind: %s\n", joinCounts(subs))
	edits := 0
	for _, s := range sessions {
		edits += s.Edits
	}
	fmt.Printf("Edit and Write tool calls: %d\n", edits)

	// signals by kind and role
	type rc map[string]int
	kinds := map[string]rc{}
	lost := map[string]int{}
	for _, e := range events {
		if kinds[e.Kind] == nil {
			kinds[e.Kind] = rc{}
		}
		kinds[e.Kind][e.Role]++
		lost[e.Kind] += e.Lost
	}
	fmt.Printf("\nsignals by role (review = the review turn of a worker session)\n")
	fmt.Printf("%-26s %6s", "signal", "total")
	for _, r := range roles {
		fmt.Printf(" %7s", r)
	}
	fmt.Printf(" %6s\n", "lost")
	for _, k := range sortedKeys(kinds, func(k string) int { return sum(kinds[k]) }) {
		fmt.Printf("%-26s %6d", k, sum(kinds[k]))
		for _, r := range roles {
			fmt.Printf(" %7d", kinds[k][r])
		}
		fmt.Printf(" %6d\n", lost[k])
	}

	// clusters, ranked by count then lost
	type cl struct {
		kind, cluster string
	}
	cc := map[cl]rc{}
	cl_lost := map[cl]int{}
	cl_sess := map[cl]map[string]bool{}
	for _, e := range events {
		if e.Kind == "owner-message" || e.Kind == "report" || e.Kind == "provisional-decision" {
			continue // activity, not friction (counted above)
		}
		k := cl{e.Kind, e.Cluster}
		if cc[k] == nil {
			cc[k] = rc{}
			cl_sess[k] = map[string]bool{}
		}
		cc[k][e.Role]++
		cl_lost[k] += e.Lost
		cl_sess[k][e.Session] = true
	}
	var keys []cl
	for k := range cc {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := sum(cc[keys[i]]), sum(cc[keys[j]])
		if a != b {
			return a > b
		}
		if cl_lost[keys[i]] != cl_lost[keys[j]] {
			return cl_lost[keys[i]] > cl_lost[keys[j]]
		}
		return keys[i].kind+keys[i].cluster < keys[j].kind+keys[j].cluster
	})
	fmt.Printf("\nfriction clusters, ranked (count, sessions, lost calls/turns, by role)\n")
	for _, k := range keys {
		fmt.Printf("%5d %4d %5d  %-22s %-52s %s\n", sum(cc[k]), len(cl_sess[k]), cl_lost[k], k.kind, k.cluster, joinCounts(cc[k]))
	}

	// what agents did after an auto-mode refusal or a guard block
	for _, kind := range []string{"auto-refused", "guard-blocked", "item-stopped"} {
		next := map[string]int{}
		for _, e := range events {
			if e.Kind == kind && e.Next != "" {
				next[e.Next]++
			}
		}
		if len(next) > 0 {
			fmt.Printf("\nafter %s: %s\n", kind, joinCounts(next))
		}
	}
	// reports by status
	st := map[string]int{}
	for _, e := range events {
		if e.Kind == "report" {
			st[e.Role+" "+e.Cluster]++
		}
	}
	fmt.Printf("\nreports: %s\n", joinCounts(st))
}

func sum(m map[string]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

func joinCounts(m map[string]int) string {
	keys := sortedKeys(m, func(k string) int { return m[k] })
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %d", k, m[k]))
	}
	return strings.Join(parts, ", ")
}

func sortedKeys[V any](m map[string]V, by func(string) int) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if by(keys[i]) != by(keys[j]) {
			return by(keys[i]) > by(keys[j])
		}
		return keys[i] < keys[j]
	})
	return keys
}

// ---- helpers ----

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(s string) error { *m = append(*m, s); return nil }

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "sessionsurvey: "+msg)
	os.Exit(1)
}

func hasResult(bs []block) bool {
	for _, b := range bs {
		if b.Type == "tool_result" {
			return true
		}
	}
	return false
}

func joinText(bs []block) string {
	var b strings.Builder
	for _, x := range bs {
		if x.Type == "text" {
			b.WriteString(x.Text)
			b.WriteString("\n")
		}
	}
	return b.String()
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

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + " [...]"
}

// checkPrivate refuses an output folder inside the repository's tracked tree; inside
// intent-kit/record (its own ignored, private repository) is allowed. As in guardcorpus.
func checkPrivate(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return nil
	}
	root, _ := filepath.Abs(strings.TrimSpace(string(top)))
	rel, err := filepath.Rel(root, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return nil
	}
	if r := filepath.ToSlash(rel); r == "intent-kit/record" || strings.HasPrefix(r, "intent-kit/record/") {
		return nil
	}
	return fmt.Errorf("%s is inside the repository; the events hold raw transcript text, so write them outside (or under intent-kit/record/)", dir)
}

func writeJSONL[T any](path string, v []T) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		fail(err.Error())
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, x := range v {
		enc.Encode(x)
	}
	w.Flush()
}
