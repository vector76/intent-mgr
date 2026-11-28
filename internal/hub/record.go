package hub

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Record-keeping in the project's intent-kit: the owner's words as intent entries, and
// workers' transcripts swept into the private record.

func hasKit(root string) bool {
	_, err := os.Stat(filepath.Join(root, "intent-kit", "tools", "entry.py"))
	return err == nil
}

// kitMu serializes the hub's own commits through the kit's tools, per process: two at once
// would race for git's index lock.
var kitMu sync.Mutex

var intentIDRe = regexp.MustCompile(`\bI-[0-9A-Z]{4}\b`)

// captureIntent records the owner's words verbatim as an intent entry through the project's
// intent-kit (entry.py intent), with the text they answer quoted as not intent. It returns
// the entry's identifier, or "hub-only" for a project without intent-kit. session is the
// agent the hub captures it for, whose session the commit's trailer names (see kitTool).
func (h *Hub) captureIntent(root, session, slug, words, at, source, contextNote, context string, tags []string) (string, error) {
	return h.captureIntentMulti(root, session, slug, []string{words}, []string{at}, source, contextNote, context, tags)
}

// captureIntentMulti records several messages as one entry, separated as the kit's
// extractor separates them.
func (h *Hub) captureIntentMulti(root, session, slug string, words, stamps []string, source, contextNote, context string, tags []string) (string, error) {
	if !hasKit(root) {
		return "hub-only", nil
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
		return "", err
	}
	defer os.Remove(draft.Name())
	if _, err := draft.WriteString(b.String()); err != nil {
		draft.Close()
		return "", err
	}
	draft.Close()

	kitMu.Lock()
	defer kitMu.Unlock()
	var out []byte
	for attempt := 0; attempt < 3; attempt++ {
		out, err = h.kitTool(root, session, 2*time.Minute, filepath.Join("intent-kit", "tools", "entry.py"),
			"intent", "--slug", slug, "--file", draft.Name())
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
		return "", errors.New("intent-kit refused the entry: " + lastLines(text, 6))
	}
	id := intentIDRe.FindString(text)
	if id == "" {
		return "", errors.New("intent-kit gave no entry identifier: " + lastLines(text, 4))
	}
	return id, nil
}

// sweepRecord copies the project's session transcripts, the worker's included, into the
// private record and commits it (the hooks don't copy a run the hub killed). session is the
// run's.
func (h *Hub) sweepRecord(root, session string) string {
	tool := filepath.Join("intent-kit", "tools", "capture_session.py")
	if _, err := os.Stat(filepath.Join(root, tool)); err != nil {
		return "not recorded: the project has no intent-kit"
	}
	kitMu.Lock()
	defer kitMu.Unlock()
	out, err := h.kitTool(root, session, 3*time.Minute, tool, "--all", "--commit")
	if err != nil {
		return "record sweep failed: " + lastLines(strings.TrimSpace(string(out))+" "+err.Error(), 3)
	}
	return "swept into the record"
}

// kitTool runs one of the kit's tools for an agent. session is that agent's Claude session
// (the steward's, or the worker's whose item it is for): it goes to the tool as
// CLAUDE_CODE_SESSION_ID, so the kit's prepare-commit-msg hook names it in the commit's
// Session trailer instead of falling back to intent-kit/.state/current-session, which holds
// whichever session in the checkout started last. With no session ("") the variable is
// left unset.
func (h *Hub) kitTool(root, session string, timeout time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, h.cfg.Python, args...)
	cmd.Dir = root
	cmd.Env = kitEnv(session)
	return cmd.CombinedOutput()
}

// kitEnv is the environment of a kit tool run for the given session ("" for none).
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
