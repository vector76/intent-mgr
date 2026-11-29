package hub

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"intent-mgr/internal/kit"
)

// Record-keeping in the project's intent-kit: the owner's words as intent entries, and
// workers' transcripts swept into the private record.

// hasKit says whether the project has an intent-kit: its config, or (a kit set up by the
// Python tools) its entry.py. The kit's commands are imgr's either way (R-BY45).
func hasKit(root string) bool {
	for _, p := range []string{filepath.Join("intent-kit", "config.json"), filepath.Join("intent-kit", "tools", "entry.py")} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			return true
		}
	}
	return false
}

// separateKit says whether the project's intent-kit is a repository of its own inside the
// project folder, which the project's repository doesn't track (ignored through
// .git/info/exclude, R-VBWY), rather than a folder the project's repository tracks. With a
// separate kit the kit's tools commit the record in the kit's repository, and the code
// repository stays code-only: plain commit messages, no Session lines, no commit hook, no
// references to the kit's entries (R-P0TK), and nothing about the kit added for Claude Code
// (R-K2X9).
func separateKit(root string) bool {
	kit := filepath.Join(root, "intent-kit")
	// A repository of its own has its .git there (a folder, or a file for a worktree); without
	// one there is no need to ask git, so a tracked kit costs no git calls (page renders).
	if _, err := os.Stat(filepath.Join(kit, ".git")); err != nil {
		return false
	}
	top, err := git(kit, "rev-parse", "--show-toplevel")
	if err != nil || !samePath(strings.TrimSpace(top), kit) {
		return false // not a repository, or a folder of one further up (the project's)
	}
	if isGitRepo(root) {
		if out, err := git(root, "ls-files", "--", "intent-kit"); err != nil || strings.TrimSpace(out) != "" {
			return false // the project's repository tracks it (or can't say): not separate
		}
	}
	return true
}

// samePath compares two folder paths as the file system would on Windows: slashes either
// way, case aside, symbolic links resolved where they can be.
func samePath(a, b string) bool {
	norm := func(p string) string {
		p = filepath.Clean(filepath.FromSlash(p))
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		return p
	}
	return strings.EqualFold(norm(a), norm(b))
}

// kitLayout names how a project keeps its intent-kit, as the project list shows it: a kit
// the project's repository tracks reads as it always has, "intent-kit", and a project
// without the kit's tools is "no intent-kit", as add-project says and as the hub treats it
// (answers kept in the hub only).
func kitLayout(root string) string {
	switch {
	case !hasKit(root):
		return "no intent-kit"
	case separateKit(root):
		return "separate intent-kit"
	default:
		return "intent-kit"
	}
}

// kitMu serializes the hub's own commits through the kit's tools, per process: two at once
// would race for git's index lock.
var kitMu sync.Mutex

var intentIDRe = regexp.MustCompile(`\bI-[0-9A-Z]{4}\b`)

// captureIntent records the owner's words verbatim as an intent entry through the project's
// intent-kit (imgr entry intent), with the text they answer quoted as not intent. It returns
// the entry's identifier, or "hub-only" for a project without intent-kit. session is the
// agent the hub captures it for, whose session the commit's trailer names (see kitEntry).
func (h *Hub) captureIntent(root, session, slug, words, at, source, contextNote, context string, tags []string) (string, error) {
	return h.captureIntentMulti(root, session, slug, []string{words}, []string{at}, source, contextNote, context, tags)
}

// captureIntentMulti records several messages as one entry, separated as the kit's
// extractor separates them, and commits it.
func (h *Hub) captureIntentMulti(root, session, slug string, words, stamps []string, source, contextNote, context string, tags []string) (string, error) {
	id, _, err := h.writeIntent(root, session, slug, words, stamps, source, contextNote, context, tags, false)
	return id, err
}

// writeIntent writes the entry through the kit (imgr entry intent), which draws its
// identifier and checks it. With noCommit it is left uncommitted (--no-commit) and its
// repo-relative path is returned, for commit-docs or the end of the steward's turn to
// commit (R-B11Z); path is "" when it was committed at once.
func (h *Hub) writeIntent(root, session, slug string, words, stamps []string, source, contextNote, context string, tags []string, noCommit bool) (id, path string, err error) {
	if !hasKit(root) {
		return "hub-only", "", nil
	}
	var b strings.Builder
	b.WriteString("---\nid: {ID}\n")
	fmt.Fprintf(&b, "date: %s\n", stamps[0][:10])
	fmt.Fprintf(&b, "captured_from: %s\n", source)
	fmt.Fprintf(&b, "message_timestamps: [%s]\n", strings.Join(stamps, ", "))
	b.WriteString("supersedes: []\n")
	fmt.Fprintf(&b, "tags: [%s]\n", strings.Join(tags, ", "))
	b.WriteString("---\n\n")
	b.WriteString("<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->\n")
	for i, w := range words {
		if i > 0 {
			b.WriteString("\n---\n\n")
		}
		b.WriteString(strings.TrimRight(w, "\n") + "\n")
	}
	if strings.TrimSpace(context) != "" {
		b.WriteString("\n<!-- Not intent: " + contextNote + " -->\n\n")
		for _, line := range strings.Split(strings.TrimRight(context, "\n"), "\n") {
			b.WriteString(strings.TrimRight("> "+line, " ") + "\n")
		}
	}
	draft, err := os.CreateTemp(dataPath(h.cfg.Dir), "intent-*.md")
	if err != nil {
		return "", "", err
	}
	defer os.Remove(draft.Name())
	if _, err := draft.WriteString(b.String()); err != nil {
		draft.Close()
		return "", "", err
	}
	draft.Close()

	kitMu.Lock()
	defer kitMu.Unlock()
	args := []string{"intent", "--slug", slug, "--file", draft.Name()}
	if noCommit {
		args = append(args, "--no-commit")
	}
	var out []byte
	for attempt := 0; attempt < 3; attempt++ {
		out, err = h.kitEntry(root, session, args...)
		if err == nil || !strings.Contains(string(out), "index.lock") {
			break
		}
		time.Sleep(time.Second)
	}
	text := strings.TrimSpace(string(out))
	if err != nil {
		if text == "" {
			text = err.Error()
		}
		return "", "", errors.New("intent-kit refused the entry: " + lastLines(text, 6))
	}
	id = intentIDRe.FindString(text)
	if id == "" {
		return "", "", errors.New("intent-kit gave no entry identifier: " + lastLines(text, 4))
	}
	if m := wroteEntryRe.FindStringSubmatch(text); noCommit && m != nil {
		path = m[1]
	}
	return id, path, nil
}

// wroteEntryRe finds the entry imgr entry intent --no-commit wrote and left uncommitted.
var wroteEntryRe = regexp.MustCompile(`\bwrote (\S+\.md) \(I-[0-9A-Z]{4}\), not committed`)

// commitWaitingEntries commits the intent entries the steward captured and hasn't yet
// committed with commit-docs, alone (imgr entry docs --entries-only), so the owner's words are
// never left uncommitted after its turn (R-B11Z). Only those entries go in the commit,
// never other uncommitted files in the checkout. If the commit fails, they stay waiting
// and the chat says so; the next commit-docs or turn end tries again.
func (h *Hub) commitWaitingEntries(steward string) {
	kitMu.Lock()
	defer kitMu.Unlock()
	h.mu.Lock()
	s := h.st.stewardByName(steward)
	var p *Project
	if s != nil {
		p = h.st.project(s.Project)
	}
	if s == nil || p == nil || len(s.Waiting) == 0 {
		h.mu.Unlock()
		return
	}
	waiting, session, root, sums := append([]string(nil), s.Waiting...), s.SessionID, p.Path, s.waitingSums()
	h.mu.Unlock()

	// The same rule as commit-docs (R-5PVE): nothing goes in while the log has a change
	// no commit may carry. The entries stay waiting, and the chat says why.
	problems, lerr := intentLogProblems(root, waiting, sums)
	if lerr != nil || len(problems) > 0 {
		why := ""
		if lerr != nil {
			why = "the hub couldn't check the intent log: " + lerr.Error()
		} else {
			why = intentLogRefusal(problems)
		}
		h.mu.Lock()
		h.addChat(s.Project, "hub", fmt.Sprintf("%s written but not committed: %s "+
			"The hub tries again at the next imgr commit-docs or the end of the steward's next turn.", waitingWhat(waiting), why), "")
		h.changed()
		h.mu.Unlock()
		return
	}

	args := []string{"docs", "--entries-only"}
	for _, e := range waiting {
		args = append(args, "--entry", e)
	}
	out, err := h.kitEntry(root, session, args...)
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil {
		h.addChat(s.Project, "hub", fmt.Sprintf("%s written but could not be committed: %s. "+
			"The hub tries again at the next imgr commit-docs or the end of the steward's next turn.",
			waitingWhat(waiting), lastLines(strings.TrimSpace(string(out))+" "+err.Error(), 4)), "")
		h.changed()
		return
	}
	s.dropWaiting(waiting)
	h.changed()
}

// waitingIDRe is the identifier of an entry that can wait for commit-docs: an intent entry
// or a decision (decide.go).
var waitingIDRe = regexp.MustCompile(`\b[ID]-[0-9A-Z]{4}\b`)

// entryIDs are the identifiers in entries' file names.
func entryIDs(paths []string) []string {
	var ids []string
	for _, p := range paths {
		if id := waitingIDRe.FindString(filepath.Base(p)); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// waitingWhat names waiting entries for the chat, with the verb that goes with them: "The
// owner's words in I-K7QM are", "Decision D-P3XA is", or both.
func waitingWhat(paths []string) string {
	var intent, dec []string
	for _, id := range entryIDs(paths) {
		if strings.HasPrefix(id, "D-") {
			dec = append(dec, id)
		} else {
			intent = append(intent, id)
		}
	}
	var parts []string
	if len(intent) > 0 {
		parts = append(parts, "the owner's words in "+strings.Join(intent, ", "))
	}
	if len(dec) > 0 {
		name := "decision "
		if len(dec) > 1 {
			name = "decisions "
		}
		parts = append(parts, name+strings.Join(dec, ", "))
	}
	w, verb := strings.Join(parts, " and "), "are"
	if len(intent) == 0 && len(dec) == 1 {
		verb = "is"
	}
	if w == "" {
		w = "entries"
	}
	return strings.ToUpper(w[:1]) + w[1:] + " " + verb
}

func withoutPaths(list, drop []string) []string {
	var out []string
	for _, x := range list {
		keep := true
		for _, d := range drop {
			if x == d {
				keep = false
				break
			}
		}
		if keep {
			out = append(out, x)
		}
	}
	return out
}

// sweepRecord copies the project's session transcripts, the worker's included, into the
// private record and commits it (the hooks don't copy a run the hub killed). session is the
// run's.
// It runs imgr capture-session --all --commit's code in this process, so it needs no Python.
func (h *Hub) sweepRecord(root, session string) string {
	if !hasKit(root) {
		return "not recorded: the project has no intent-kit"
	}
	kitMu.Lock()
	defer kitMu.Unlock()
	out, err := runSweep(root, kitEnv(session))
	if err != nil {
		return "record sweep failed: " + lastLines(strings.TrimSpace(string(out))+" "+err.Error(), 3)
	}
	return "swept into the record"
}

// runSweep copies the project's session transcripts into its private record and commits it
// (imgr capture-session --all --commit, package kit), with env as the tool's environment.
// It returns what the tool printed, and an error if it failed. Tests replace it to stand in
// for a kit.
var runSweep = func(root string, env []string) ([]byte, error) {
	var buf bytes.Buffer
	if code := kit.CaptureRun(filepath.Join(root, "intent-kit"), env, []string{"--all", "--commit"}, strings.NewReader(""), &buf, &buf); code != 0 {
		return buf.Bytes(), fmt.Errorf("imgr capture-session: exit status %d", code)
	}
	return buf.Bytes(), nil
}

// runEntry runs the kit's entries and document commits (imgr entry: entry.py's command
// line in Go, package kit) on the project's kit folder, in this process, with env as the
// tool's environment. It returns what the tool printed, and an error if it refused. Tests
// replace it to stand in for a kit.
var runEntry = func(root string, env []string, args ...string) ([]byte, error) {
	var buf bytes.Buffer
	if code := kit.Run(filepath.Join(root, "intent-kit"), env, args, &buf, &buf); code != 0 {
		return buf.Bytes(), fmt.Errorf("imgr entry: exit status %d", code)
	}
	return buf.Bytes(), nil
}

// kitEntry runs imgr entry for an agent. session is that agent's Claude session (the
// steward's, or the worker's whose item it is for), named in the Session line of what it
// commits instead of the kit's fallback, intent-kit/.state/current-session, which holds
// whichever session in the checkout started last ("" for none, when the fallback applies).
// No Python is needed.
func (h *Hub) kitEntry(root, session string, args ...string) ([]byte, error) {
	return runEntry(root, kitEnv(session), args...)
}

// kitEnv is the environment of a kit tool run for the given session ("" for none): the
// session goes to it as CLAUDE_CODE_SESSION_ID, as Claude Code gives it to the kit's hooks.
func kitEnv(session string) []string {
	env := append(childEnv(), "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1")
	if session != "" {
		env = append(env, "CLAUDE_CODE_SESSION_ID="+session)
	}
	return env
}

// sessionOf is the Claude session of the worker or steward with this name, or "".
// Callers hold h.mu.
func (h *Hub) sessionOf(name string) string {
	if w := h.st.worker(name); w != nil {
		return w.SessionID
	}
	if s := h.st.stewardByName(name); s != nil {
		return s.SessionID
	}
	if a := h.st.audit(name); a != nil { // an auditor's name is its audit's (audit.go)
		return a.SessionID
	}
	return ""
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " / ")
}

// requirementText finds a requirement in intent-kit/plan/requirements.md: the list item
// that names it in bold (with its indented continuation lines), or the section under a
// heading that names it.
func requirementText(root, id string) string {
	f, err := os.Open(filepath.Join(root, "intent-kit", "plan", "requirements.md"))
	if err != nil {
		return ""
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	idRe := regexp.MustCompile(`(^|[^0-9A-Z-])` + regexp.QuoteMeta(id) + `($|[^0-9A-Z])`)
	for i, l := range lines {
		if !idRe.MatchString(l) {
			continue
		}
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "#"):
			level := len(t) - len(strings.TrimLeft(t, "#"))
			out := []string{l}
			for _, m := range lines[i+1:] {
				mt := strings.TrimSpace(m)
				if strings.HasPrefix(mt, "#") && len(mt)-len(strings.TrimLeft(mt, "#")) <= level {
					break
				}
				out = append(out, m)
			}
			return strings.TrimSpace(strings.Join(out, "\n"))
		case (strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ")) && strings.Contains(t, "**"+id+"**"):
			ind := len(l) - len(strings.TrimLeft(l, " "))
			out := []string{l}
			for _, m := range lines[i+1:] {
				if strings.TrimSpace(m) == "" || len(m)-len(strings.TrimLeft(m, " ")) <= ind {
					break
				}
				out = append(out, m)
			}
			return strings.TrimSpace(strings.Join(out, "\n"))
		}
	}
	return ""
}
