package hub

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"intent-mgr/internal/cli"
)

// W-GCGH (R-5PVE, R-B11Z): the steward records a new decision through the hub, committed in
// the same commit as the rest of its changes. These run the kit's real code in a scratch
// repository (onecommit_test.go).

const decisionDraft = `---
id: {ID}
date: 2026-11-28
status: active
from: [R-AB12]
agreed_by: [Owner]
---
# Exports are plain text

**Decision:** Notes export as plain text.
**Why:** R-AB12.
**Alternatives considered:** HTML.
**Revisit if:** the owner wants formatting.
`

var decidedRe = regexp.MustCompile(`Recorded (D-[0-9A-Z]{4}) in (\S+), not committed`)

func decide(t *testing.T, h *Hub, slug, draft string) (id, path string) {
	t.Helper()
	out, err := h.Decide("steward-of-proj", slug, draft)
	if err != nil {
		t.Fatal(err)
	}
	m := decidedRe.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("decide said: %s", out)
	}
	return m[1], m[2]
}

func decisionFiles(t *testing.T, root string) []string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(root, "intent-kit", "plan", "decisions", "D-*.md"))
	return m
}

// Check 1: the decision is written with a fresh identifier and nothing is committed.
func TestDecideWritesUncommitted(t *testing.T) {
	h, root := kitHub(t)
	id, path := decide(t, h, "plain-exports", decisionDraft)
	if !strings.HasPrefix(path, "intent-kit/plan/decisions/"+id+"-plain-exports.md") {
		t.Errorf("path %s", path)
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "{ID}") || !strings.Contains(string(data), "id: "+id+"\n") {
		t.Errorf("identifier not filled in:\n%s", data)
	}
	if subs := newCommits(t, root); len(subs) != 0 {
		t.Errorf("committed already: %v", subs)
	}
	if !strings.Contains(gitOut(t, root, "status", "--porcelain", "-uall"), "?? "+path) {
		t.Errorf("%s isn't left uncommitted", path)
	}
}

// Check 2: capture, decide and commit-docs make one commit, holding the entry, the decision and
// the documents, the decision named after the intent entry.
func TestDecideAndCommitDocsAreOneCommit(t *testing.T) {
	h, root := kitHub(t)
	iid := capture(t, h, "M-1", "keep-it-simple")
	did, dpath := decide(t, h, "plain-exports", decisionDraft)
	editDocs(t, root, iid)
	if _, err := h.CommitDocs("steward-of-proj", "Vision and R-AB12: plain exports"); err != nil {
		t.Fatal(err)
	}
	subs := newCommits(t, root)
	want := "Add " + iid + ", " + did + "; Vision and R-AB12: plain exports"
	if len(subs) != 1 || subs[0] != want {
		t.Fatalf("commits %q, want one: %q", subs, want)
	}
	files := strings.Join(headFiles(t, root), "\n")
	for _, f := range []string{dpath, "intent-kit/intent/vision.md", "intent-kit/plan/requirements.md", "intent-kit/intent/log/" + iid} {
		if !strings.Contains(files, f) {
			t.Errorf("the commit lacks %s:\n%s", f, files)
		}
	}
	strayStaysOut(t, root)
	h.mu.Lock()
	waiting := h.st.stewardByName("steward-of-proj").Waiting
	h.mu.Unlock()
	if len(waiting) != 0 {
		t.Errorf("still waiting: %v", waiting)
	}
}

// Check 2, a decision alone: commit-docs with no other change commits the decision, named.
func TestDecideAloneCommitDocs(t *testing.T) {
	h, root := kitHub(t)
	did, _ := decide(t, h, "plain-exports", decisionDraft)
	if _, err := h.CommitDocs("steward-of-proj", "Decision: plain exports"); err != nil {
		t.Fatal(err)
	}
	if subs := newCommits(t, root); len(subs) != 1 || !strings.HasPrefix(subs[0], "Add "+did) {
		t.Fatalf("commits %q", subs)
	}
	strayStaysOut(t, root)
}

// Check 3: a decision left uncommitted when the turn ends is committed by the hub, alone.
func TestDecideCommittedAtTurnEnd(t *testing.T) {
	h, root := kitHub(t)
	did, dpath := decide(t, h, "plain-exports", decisionDraft)
	editDocs(t, root, did) // documents the steward changed but didn't commit stay out
	h.commitWaitingEntries("steward-of-proj")
	subs := newCommits(t, root)
	if len(subs) != 1 || subs[0] != "Add "+did+": plain-exports" {
		t.Fatalf("commits %q", subs)
	}
	if files := headFiles(t, root); len(files) != 1 || files[0] != dpath {
		t.Errorf("the commit holds %v, want only %s", files, dpath)
	}
	if !strings.Contains(gitOut(t, root, "status", "--porcelain"), "intent-kit/intent/vision.md") {
		t.Error("the uncommitted vision went into the hub's commit")
	}
}

// Checks 4 and 5: bad drafts are refused with a reason, and nothing is written.
func TestDecideRefusals(t *testing.T) {
	h, root := kitHub(t)
	before := decisionFiles(t, root)
	cases := map[string]struct{ slug, draft, why string }{
		"no {ID}":           {"x", strings.Replace(decisionDraft, "{ID}", "D-ABCD", 1), "{ID}"},
		"no front matter":   {"x", "# Exports\n\n{ID}: plain text.\n", "front matter"},
		"missing agreed_by": {"x", strings.Replace(decisionDraft, "agreed_by: [Owner]\n", "", 1), "agreed_by"},
		"replaces nothing":  {"x", strings.Replace(decisionDraft, "agreed_by:", "replaces: D-ZZZZ\nagreed_by:", 1), "D-ZZZZ"},
		"slug into the log": {"../../intent/log/x", decisionDraft, "slug"},
		"slug with a slash": {"a/b", decisionDraft, "slug"},
	}
	for name, c := range cases {
		_, err := h.Decide("steward-of-proj", c.slug, c.draft)
		if err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: got %v, want a refusal naming %q", name, err, c.why)
		}
	}
	if after := decisionFiles(t, root); len(after) != len(before) {
		t.Errorf("files written: %v", after)
	}
	if log, _ := os.ReadDir(filepath.Join(root, "intent-kit/intent/log")); len(log) != 0 {
		t.Errorf("the intent log has %d files", len(log))
	}
	if subs := newCommits(t, root); len(subs) != 0 {
		t.Errorf("committed: %v", subs)
	}
}

// Check 4: a decision replacing one that exists is accepted, and the old one isn't touched.
func TestDecideReplaces(t *testing.T) {
	h, root := kitHub(t)
	oldPath := filepath.Join(root, "intent-kit/plan/decisions/D-0003-archived.md")
	old, _ := os.ReadFile(oldPath)
	decide(t, h, "unarchived", strings.Replace(decisionDraft, "agreed_by:", "replaces: D-0003\nagreed_by:", 1))
	if now, _ := os.ReadFile(oldPath); string(now) != string(old) {
		t.Error("the replaced decision was changed")
	}
}

// Check 6: the command is in the steward's tool section and imgr help.
func TestDecideListed(t *testing.T) {
	if !strings.Contains(cli.AllHelp("steward"), "imgr decide") {
		t.Error("decide isn't in imgr help for the steward")
	}
	pk := StewardPacket(&Project{Name: "proj", Path: t.TempDir()}, "steward-of-proj")
	if !strings.Contains(pk, "--- imgr decide ---") {
		t.Error("decide isn't in the steward packet's tool section")
	}
	if !strings.Contains(pk, "**Record design choices as decisions.**") || !strings.Contains(pk, "agreed_by:") {
		t.Error("the steward's instructions don't say when to use imgr decide")
	}
}

// Check 7: kit.py check finds nothing wrong with the decision once committed. The scratch
// repository isn't a full kit setup (no hooks, no record, no rendered rules), so check
// reports those; nothing it reports may be about the decision or its identifier.
func TestDecideKitCheck(t *testing.T) {
	if _, err := exec.LookPath(findPython()); err != nil {
		t.Skip("python is needed for kit.py check")
	}
	h, root := kitHub(t)
	did, _ := decide(t, h, "plain-exports", decisionDraft)
	if _, err := h.CommitDocs("steward-of-proj", "Decision: plain exports"); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(findPython(), "intent-kit/tools/kit.py", "check")
	cmd.Dir = root
	cmd.Env = kitEnv("")
	out, _ := cmd.CombinedOutput()
	if !strings.Contains(string(out), "kit:") {
		t.Fatalf("kit.py check didn't run: %s", out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "PROBLEM") && (strings.Contains(line, did) || strings.Contains(line, "decisions")) {
			t.Errorf("kit.py check on the decision: %s", line)
		}
	}
}
