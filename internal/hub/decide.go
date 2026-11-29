package hub

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Decide: the steward records a new decision (a D- entry in intent-kit/plan/decisions/) from
// a draft in the kit's template, for a design choice settled in the chat that isn't the
// owner's own words (R-5PVE). The kit draws its identifier and writes it (entry.py decision
// --no-commit); it is left uncommitted, like a captured intent entry, for the next
// commit-docs to commit with the documents in one commit, or the hub when the turn ends
// (R-B11Z). It never edits an existing decision or an intent entry.

var (
	decisionSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,60}$`)
	decisionRefRe  = regexp.MustCompile(`\bD-[0-9A-Z]{3,4}\b`)
	// wroteDecisionRe finds the decision entry.py decision --no-commit wrote and left uncommitted.
	wroteDecisionRe = regexp.MustCompile(`\bwrote (\S+\.md) \((D-[0-9A-Z]{4})\), not committed`)
	// committedDecisionRe finds the decision an older kit, without --no-commit for decisions, committed at once.
	committedDecisionRe = regexp.MustCompile(`\bcommitted (\S+/(D-[0-9A-Z]{4})-[a-z0-9-]+\.md)\b`)
)

const decisionsDir = "intent-kit/plan/decisions"

// decisionTemplateKeys are the front-matter fields the kit's decision template has.
var decisionTemplateKeys = []string{"id", "date", "status", "from", "agreed_by"}

// checkDecisionDraft refuses a draft that isn't in the kit's decision template, or that
// replaces a decision the project doesn't have. It returns the draft with LF line endings.
func checkDecisionDraft(root, draft string) (string, error) {
	draft = strings.ReplaceAll(draft, "\r\n", "\n")
	if !strings.Contains(draft, "{ID}") {
		return "", refuse(400, "the draft has no {ID} where the decision's identifier goes; the hub draws the identifier")
	}
	if !strings.HasPrefix(draft, "---\n") {
		return "", refuse(400, "the draft doesn't start with the decision template's front matter (--- id: {ID}, date, status, from, agreed_by ---); see %s/README.md", decisionsDir)
	}
	end := strings.Index(draft[4:], "\n---\n")
	if end < 0 {
		return "", refuse(400, "the draft's front matter has no closing ---")
	}
	fm := draft[4 : 4+end+1]
	fields := map[string]string{}
	for _, line := range strings.Split(fm, "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && !strings.HasPrefix(line, " ") {
			fields[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	var missing []string
	for _, k := range decisionTemplateKeys {
		if _, ok := fields[k]; !ok {
			missing = append(missing, k+":")
		}
	}
	if len(missing) > 0 {
		return "", refuse(400, "the draft's front matter lacks %s, which the decision template has (see %s/README.md)", strings.Join(missing, ", "), decisionsDir)
	}
	if fields["id"] != "{ID}" {
		return "", refuse(400, "the front matter's id: must be {ID}, for the hub to draw a new identifier; it is %q", fields["id"])
	}
	if fields["agreed_by"] == "" {
		return "", refuse(400, "agreed_by: needs a list, [] until the owner has agreed")
	}
	if r, ok := fields["replaces"]; ok && r != "" && r != "[]" {
		olds := decisionRefRe.FindAllString(r, -1)
		if len(olds) == 0 {
			return "", refuse(400, "replaces: names no decision (D-XXXX): %q", r)
		}
		for _, old := range olds {
			if m, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(decisionsDir), old+"-*.md")); len(m) == 0 {
				return "", refuse(400, "the draft replaces %s, and the project has no such decision in %s/", old, decisionsDir)
			}
		}
	}
	return draft, nil
}

// Decide records a new decision from the steward's draft, uncommitted.
func (h *Hub) Decide(steward, slug, draft string) (string, error) {
	if !decisionSlugRe.MatchString(slug) {
		return "", refuse(400, "--slug must be short, lower-case words joined by dashes")
	}
	h.mu.Lock()
	s, p, err := h.stewardCaller(steward)
	if err != nil {
		h.mu.Unlock()
		return "", err
	}
	root, session := p.Path, s.SessionID
	h.mu.Unlock()
	if !hasKit(root) {
		return "", refuse(409, "this project has no intent-kit")
	}
	draft, err = checkDecisionDraft(root, draft)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dataPath(h.cfg.Dir), "decision-*.md")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, werr := f.WriteString(draft)
	f.Close()
	if werr != nil {
		return "", werr
	}

	kitMu.Lock()
	args := []string{filepath.Join("intent-kit", "tools", "entry.py"), "decision", "--slug", slug, "--file", f.Name(), "--no-commit"}
	out, kerr := h.kitTool(root, session, 2*time.Minute, args...)
	if kerr != nil && strings.Contains(string(out), "--no-commit is for intent entries") && !strings.Contains(string(out), "and decisions") {
		// an older kit, whose decisions can't wait: it commits the decision at once, as entry.py does
		out, kerr = h.kitTool(root, session, 2*time.Minute, args[:len(args)-1]...)
	}
	kitMu.Unlock()
	text := strings.TrimSpace(string(out))
	if kerr != nil {
		if text == "" {
			text = kerr.Error()
		}
		return "", refuse(400, "intent-kit refused the decision: %s", lastLines(text, 6))
	}
	if m := committedDecisionRe.FindStringSubmatch(text); m != nil {
		return fmt.Sprintf("Recorded %s (%s) and committed it at once: this project's intent-kit can't leave a decision for commit-docs.", m[2], m[1]), nil
	}
	m := wroteDecisionRe.FindStringSubmatch(text)
	if m == nil {
		return "", refuse(500, "intent-kit gave no decision identifier: %s", lastLines(text, 4))
	}
	path, id := m[1], m[2]
	if !strings.HasPrefix(path, decisionsDir+"/") { // never anywhere else, the intent log least of all
		return "", refuse(500, "intent-kit wrote %s, outside %s/; it is left as it is for the owner to look at", path, decisionsDir)
	}
	h.mu.Lock()
	if s := h.st.stewardByName(steward); s != nil {
		s.Waiting = append(s.Waiting, path)
	}
	h.changed()
	h.mu.Unlock()
	return fmt.Sprintf("Recorded %s in %s, not committed yet. Your next imgr commit-docs commits it with the documents and "+
		"any intent entries you captured, in one commit, naming it after them. If you don't commit this turn, the hub commits "+
		"%s on its own when your turn ends. Once it is committed, don't edit it: a change of mind is a new decision that replaces it.", id, path, id), nil
}
