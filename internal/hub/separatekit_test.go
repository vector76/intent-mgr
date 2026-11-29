package hub

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// W-MTDY (R-VBWY, R-P0TK, R-K2X9): a project whose intent-kit is a repository of its own
// inside the project folder, ignored by the code repository through .git/info/exclude.

// makeSeparate turns the kit folder of a project whose code repository already exists into a
// repository of its own, excluded from the code repository, and commits it there.
func makeSeparate(t *testing.T, root string) {
	t.Helper()
	exclude := filepath.Join(root, ".git", "info", "exclude")
	os.MkdirAll(filepath.Dir(exclude), 0o700)
	old, _ := os.ReadFile(exclude)
	os.WriteFile(exclude, append(old, []byte("\n/intent-kit/\n")...), 0o600)
	kit := filepath.Join(root, "intent-kit")
	os.MkdirAll(kit, 0o700)
	os.WriteFile(filepath.Join(kit, ".gitignore"), []byte("__pycache__/\n/.state/\n/record/\n"), 0o600)
	runGit(t, kit, "init", "-q", "-b", "main")
	runGit(t, kit, "config", "user.name", "Test")
	runGit(t, kit, "config", "user.email", "test@example.invalid")
	runGit(t, kit, "config", "core.autocrlf", "false")
	runGit(t, kit, "config", "intent-kit.name", "Owner")
	runGit(t, kit, "add", "-A")
	runGit(t, kit, "commit", "-q", "--allow-empty", "-m", "kit")
}

// separateFixture is a commit fixture whose project has a separate kit (stub tools).
func separateFixture(t *testing.T) *commitFixture {
	f := newCommitFixture(t)
	for _, d := range []string{"intent-kit/tools", "intent-kit/plan/decisions", "intent-kit/intent/log"} {
		os.MkdirAll(filepath.Join(f.root, d), 0o700)
	}
	writeFile(t, f.root, "intent-kit/tools/entry.py", entryStub)
	writeFile(t, f.root, "intent-kit/plan/requirements.md", "# Requirements\n\n- **R-AB12** (hard) Notes can be exported.\n")
	writeFile(t, f.root, "intent-kit/intent/vision.md", "# Vision\n\nA notes tool.\n")
	makeSeparate(t, f.root)
	return f
}

// audited marks an item's audit as done, so its next done goes on to the commit.
func audited(it *Item) *Item { it.Audit = "AU-0"; return it }

// The project list tells the three layouts apart; a tracked kit reads as before.
func TestKitLayouts(t *testing.T) {
	f := separateFixture(t)
	tracked := newCommitFixture(t)
	for _, d := range []string{"intent-kit/tools"} {
		os.MkdirAll(filepath.Join(tracked.root, d), 0o700)
	}
	writeFile(t, tracked.root, "intent-kit/tools/entry.py", entryStub)
	runGit(t, tracked.root, "add", "--", "intent-kit")
	runGit(t, tracked.root, "commit", "-q", "-m", "kit")
	none := newCommitFixture(t)
	// A record without the kit's tools is no kit, as add-project and capture treat it (AF-36).
	planOnly := newCommitFixture(t)
	os.MkdirAll(filepath.Join(planOnly.root, "intent-kit", "plan"), 0o700)

	for _, c := range []struct {
		root, want string
		sep        bool
	}{{f.root, "separate intent-kit", true}, {tracked.root, "intent-kit", false}, {none.root, "no intent-kit", false}, {planOnly.root, "no intent-kit", false}} {
		if got := kitLayout(c.root); got != c.want {
			t.Errorf("%s: layout %q, want %q", c.root, got, c.want)
		}
		if separateKit(c.root) != c.sep {
			t.Errorf("%s: separate %v", c.root, !c.sep)
		}
	}
	if got := f.h.ProjectsText(); !strings.Contains(got, "(separate intent-kit; commit per item on)") {
		t.Errorf("projects: %s", got)
	}
	if got := tracked.h.ProjectsText(); !strings.Contains(got, "(intent-kit; commit per item on)") {
		t.Errorf("projects, tracked kit: %s", got)
	}
	if page := f.page("projects", ""); !strings.Contains(page, "separate intent-kit") {
		t.Error("the projects page doesn't say the kit is separate")
	}

	// Adding a project with a separate kit says so; a kit inside the folder that the code
	// repository tracks isn't separate even if it is a repository too.
	h, err := New(Config{Dir: t.TempDir(), Addr: "127.0.0.1:0", Model: "fake", Claude: "claude-not-run"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := h.AddProject(f.root, "again")
	if err != nil || !strings.Contains(out, "separate intent-kit") || strings.Contains(out, "no intent-kit") {
		t.Errorf("add-project: %s %v", out, err)
	}
	out, _ = h.AddProject(tracked.root, "tracked")
	if strings.Contains(out, "separate") || strings.Contains(out, "Note:") {
		t.Errorf("add-project, tracked kit: %s", out)
	}
}

// A separate kit is a kit: audits, the worker's record section and the decisions are there.
func TestSeparateKitBriefs(t *testing.T) {
	f := separateFixture(t)
	it, w := f.item("proj", "a.txt")
	f.h.mu.Lock()
	p := f.h.st.project("proj")
	brief := Packet(p, it, w.Name)
	ok := auditable(p)
	audit := f.h.auditPacket(p, &Audit{ID: "AU-1"}, nil)
	f.h.mu.Unlock()
	if !ok {
		t.Error("a project with a separate kit isn't auditable")
	}
	for _, want := range []string{"intent-kit/plan/requirements.md", "The code repository carries no record",
		"no W-, I-, R-, D-, L- or other identifiers", "comments, tests or docs", "no `CLAUDE.local.md`"} {
		if !strings.Contains(brief, want) {
			t.Errorf("worker brief lacks %q", want)
		}
	}
	if strings.Contains(brief, "keeps no intent-kit record") {
		t.Error("worker brief treats the separate kit as no kit")
	}
	if !strings.Contains(audit, "deliberately carries no references to the record") {
		t.Error("audit brief doesn't say the code carries no references")
	}

	// A tracked kit's brief is as before.
	tr := newCommitFixture(t)
	os.MkdirAll(filepath.Join(tr.root, "intent-kit/tools"), 0o700)
	writeFile(t, tr.root, "intent-kit/tools/entry.py", entryStub)
	tit, tw := tr.item("proj", "a.txt")
	tr.h.mu.Lock()
	tb := Packet(tr.h.st.project("proj"), tit, tw.Name)
	ta := tr.h.auditPacket(tr.h.st.project("proj"), &Audit{ID: "AU-1"}, nil)
	tr.h.mu.Unlock()
	if strings.Contains(tb, "carries no record") || strings.Contains(ta, "deliberately carries no references") {
		t.Error("a tracked kit's briefs say the code carries no record")
	}
}

// The commit turn asks for a plain message; the hub finds the commit by the hash in the
// report, takes a plain one, and holds one that cites the record. No hook is set and no
// tracked file changes beyond the item's own; no CLAUDE.local.md appears.
func TestSeparateKitCommitPerItem(t *testing.T) {
	f := separateFixture(t)
	writeFile(t, f.root, "CLAUDE.md", "# Upstream\n")
	runGit(t, f.root, "add", "--", "CLAUDE.md")
	runGit(t, f.root, "commit", "-q", "-m", "upstream notes")
	it, w := f.item("proj", "a.txt")
	audited(it)
	writeFile(t, f.root, "a.txt", "a changed\n")
	f.end(it, w, "done", "Reviewed.")
	turn := f.sendTurn(it, w)
	for _, want := range []string{"plain words", "no `Session:` line", "commit's hash", "commit nothing there"} {
		if !strings.Contains(turn, want) {
			t.Errorf("commit turn lacks %q:\n%s", want, turn)
		}
	}
	for _, bad := range []string{"Session: " + w.SessionID, it.ID + ": "} {
		if strings.Contains(turn, bad) {
			t.Errorf("commit turn asks for %q:\n%s", bad, turn)
		}
	}

	// A message citing the record is held.
	runGit(t, f.root, "add", "--", "a.txt")
	runGit(t, f.root, "commit", "-q", "-m", it.ID+": change a (R-AB12)", "--trailer", "Session: "+w.SessionID)
	bad := strings.TrimSpace(runGit(t, f.root, "rev-parse", "--short", "HEAD"))
	f.end(it, w, "done", "Committed "+bad+".")
	if it.Status != StHeld || !strings.Contains(it.HoldReason, "R-AB12") || !strings.Contains(it.HoldReason, "Session line") {
		t.Fatalf("a cited commit: %s (%s)", it.Status, it.HoldReason)
	}

	// Reworded: plain, found by its hash, and the item ends.
	runGit(t, f.root, "commit", "-q", "--amend", "-m", "Change a to say it changed")
	good := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD"))
	f.h.mu.Lock()
	it.Status = StRunning
	f.h.mu.Unlock()
	f.end(it, w, "done", "Reworded; commit "+good[:9]+".")
	if it.Status != StDone || it.Commit != good {
		t.Fatalf("plain commit: %s, commit %q (%s)", it.Status, it.Commit, it.HoldReason)
	}

	if out := strings.TrimSpace(runGit(t, f.root, "config", "--get-all", "core.hooksPath")); out != "no-hooks" {
		t.Errorf("core.hooksPath is %q, not the fixture's own", out)
	}
	if out := runGit(t, f.root, "diff", "--name-only", "HEAD~1", "HEAD"); strings.TrimSpace(out) != "a.txt" {
		t.Errorf("tracked files changed beyond the item's: %q", out)
	}
	if st := strings.TrimSpace(runGit(t, f.root, "status", "--porcelain")); st != "" {
		t.Errorf("code repository not clean: %q", st)
	}
	if _, err := os.Stat(filepath.Join(f.root, "CLAUDE.local.md")); err == nil {
		t.Error("a CLAUDE.local.md appeared")
	}
	if data, _ := os.ReadFile(filepath.Join(f.root, "CLAUDE.md")); string(data) != "# Upstream\n" {
		t.Errorf("CLAUDE.md changed: %q", data)
	}
}

// A report with no hash, when commits were made, holds the item rather than guessing.
func TestSeparateKitCommitNeedsHash(t *testing.T) {
	f := separateFixture(t)
	it, w := f.item("proj", "a.txt")
	audited(it)
	writeFile(t, f.root, "a.txt", "a changed\n")
	f.end(it, w, "done", "Reviewed.")
	f.sendTurn(it, w)
	runGit(t, f.root, "add", "--", "a.txt")
	runGit(t, f.root, "commit", "-q", "-m", "Change a")
	f.end(it, w, "done", "Committed.")
	if it.Status != StHeld || !strings.Contains(it.HoldReason, "gives no hash") {
		t.Fatalf("%s (%s)", it.Status, it.HoldReason)
	}
}

// A commit task beside a separate kit asks for a plain message and accepts one.
func TestSeparateKitCommitTask(t *testing.T) {
	f := separateFixture(t)
	f.h.SetCommitPerItem("proj", "off")
	a, wa := f.item("proj", "a.txt")
	audited(a)
	writeFile(t, f.root, "a.txt", "a2\n")
	f.end(a, wa, "done", "A done.")
	if _, err := f.h.CommitDone("proj"); err != nil {
		t.Fatal(err)
	}
	var task *Item
	for _, it := range f.h.st.Items {
		if it.isCommitTask() {
			task = it
		}
	}
	f.h.mu.Lock()
	tw := &Worker{Name: "task-worker", Item: task.ID, Token: token(), SessionID: uuid(), State: WRunning, Runs: 1}
	f.h.st.Workers = append(f.h.st.Workers, tw)
	task.Worker, task.Status = tw.Name, StRunning
	packet := f.h.commitTaskPacket(f.h.st.project("proj"), task, tw)
	task.CommitBase = gitHead(f.root)
	f.h.mu.Unlock()
	if !strings.Contains(packet, "plain words") || strings.Contains(packet, "Session: "+tw.SessionID) {
		t.Errorf("task packet:\n%s", packet)
	}
	runGit(t, f.root, "add", "--", "a.txt")
	runGit(t, f.root, "commit", "-q", "-m", "Update a")
	head := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD"))
	f.end(task, tw, "done", "Committed "+head[:10]+".")
	if task.Status != StDone || a.Commit != head || a.Uncommitted {
		t.Fatalf("task %s (%s); a's commit %q", task.Status, task.HoldReason, a.Commit)
	}
}

// The intent-log check looks in the kit's own repository: an edited committed entry there
// stops the steward's commits, as in a tracked kit.
func TestSeparateKitIntentLogCheck(t *testing.T) {
	f := separateFixture(t)
	kit := filepath.Join(f.root, "intent-kit")
	writeFile(t, f.root, "intent-kit/intent/log/I-AAAA-x.md", "words\n")
	runGit(t, kit, "add", "--", "intent/log")
	runGit(t, kit, "commit", "-q", "-m", "Add I-AAAA: x")
	if pr, err := intentLogProblems(f.root, nil, nil); err != nil || len(pr) != 0 {
		t.Fatalf("clean log: %v %v", pr, err)
	}
	writeFile(t, f.root, "intent-kit/intent/log/I-AAAA-x.md", "other words\n")
	writeFile(t, f.root, "intent-kit/intent/log/I-BBBB-y.md", "captured\n")
	pr, err := intentLogProblems(f.root, []string{"intent-kit/intent/log/I-BBBB-y.md"}, nil)
	if err != nil || len(pr) != 1 || pr[0] != "intent-kit/intent/log/I-AAAA-x.md is changed" {
		t.Fatalf("problems %q %v", pr, err)
	}
}

// With the real kit tools in a separate kit, the hub's capture and commit-docs commit in the
// kit's repository, and the code repository gets nothing.
func TestSeparateKitRealTools(t *testing.T) {
	for _, tool := range []string{"git", findPython()} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is needed")
		}
	}
	src := filepath.Join("..", "..", "intent-kit")
	tools, _ := filepath.Glob(filepath.Join(src, "tools", "*.py"))
	if len(tools) == 0 {
		t.Skip("this project's intent-kit tools aren't here")
	}
	root := makeProject(t, true)
	for _, s := range tools {
		data, _ := os.ReadFile(s)
		os.WriteFile(filepath.Join(root, "intent-kit", "tools", filepath.Base(s)), data, 0o600)
	}
	cfg, _ := os.ReadFile(filepath.Join(src, "config.json"))
	os.WriteFile(filepath.Join(root, "intent-kit", "config.json"), cfg, 0o600)
	os.MkdirAll(filepath.Join(root, "intent-kit/intent/log"), 0o700)
	os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o600)
	runGit(t, root, "init", "-q", "-b", "main")
	runGit(t, root, "config", "user.name", "Test")
	runGit(t, root, "config", "user.email", "test@example.invalid")
	makeSeparate(t, root)
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "code")

	h, err := New(Config{Dir: t.TempDir(), Addr: "127.0.0.1:0", Model: "fake", Claude: "claude-not-run"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddProject(root, "proj"); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	p := h.st.project("proj")
	h.st.Stewards = append(h.st.Stewards, &Steward{Project: p.ID, Name: "steward-of-proj", SessionID: "steward-session", State: "idle", Chat: "chat-1"})
	h.st.Chat = append(h.st.Chat, &ChatMessage{ID: "M-1", Project: p.ID, Chat: "chat-1", From: "owner", Text: "Keep it simple.", At: now()})
	h.mu.Unlock()
	id := capture(t, h, "M-1", "keep-simple")
	did, _ := decide(t, h, "plain-exports", decisionDraft)
	editDocs(t, root, id)
	if _, err := h.CommitDocs("steward-of-proj", "Vision: keep it simple"); err != nil {
		t.Fatal(err)
	}
	kit := filepath.Join(root, "intent-kit")
	if subj := gitOut(t, kit, "log", "-1", "--format=%s"); !strings.Contains(subj, id) || !strings.Contains(subj, did) {
		t.Errorf("kit's last commit: %q", subj)
	}
	if n := gitOut(t, root, "rev-list", "--count", "HEAD"); n != "1" {
		t.Errorf("the code repository has %s commits, want 1", n)
	}
	if st := gitOut(t, root, "status", "--porcelain"); st != "" {
		t.Errorf("code repository changed: %q", st)
	}
}
