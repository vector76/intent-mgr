package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// W-T5BN (R-9JK7): with a separate kit, the kit notes each finished item's code commit and
// branch, and audits find the item's code through that note.

// waitNote waits for an item's code note to leave "pending" and returns what became of it.
func waitNote(t *testing.T, h *Hub, it *Item) string {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		h.mu.Lock()
		n := it.CodeNote
		h.mu.Unlock()
		if n != codeNotePending {
			return n
		}
	}
	t.Fatal("the code note stayed pending")
	return ""
}

// commitItem takes an audited item through its commit turn to a plain commit of a.txt.
func commitItem(t *testing.T, f *commitFixture, it *Item, w *Worker, file, text string) string {
	t.Helper()
	writeFile(t, f.root, file, text)
	f.end(it, w, "done", "Reviewed.")
	f.sendTurn(it, w)
	runGit(t, f.root, "add", "--", file)
	runGit(t, f.root, "commit", "-q", "-m", "Change "+file)
	head := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD"))
	f.end(it, w, "done", "Committed "+head[:10]+".")
	if it.Status != StDone || it.Commit != head {
		t.Fatalf("commit: %s, commit %q (%s)", it.Status, it.Commit, it.HoldReason)
	}
	return head
}

func TestCodeNotePerItem(t *testing.T) {
	f := separateFixture(t)
	kit := filepath.Join(f.root, "intent-kit")
	kitBefore := gitOut(t, kit, "rev-list", "--count", "HEAD")
	it, w := f.item("proj", "a.txt")
	audited(it)
	it.Cites = []string{"R-AB12"}
	head := commitItem(t, f, it, w, "a.txt", "a changed for the note\n")
	branch := strings.TrimSpace(runGit(t, f.root, "symbolic-ref", "--short", "HEAD"))

	if n := waitNote(t, f.h, it); !strings.HasPrefix(n, "noted in intent-kit/code/"+it.ID+".md") {
		t.Fatalf("code note: %q", n)
	}
	// A new commit in the kit's repository, holding the note, which gives the code commit's
	// full hash (the one in the code repository) and its branch.
	if after := gitOut(t, kit, "rev-list", "--count", "HEAD"); after == kitBefore {
		t.Fatal("no new commit in the kit's repository")
	}
	files := gitOut(t, kit, "show", "--name-only", "--format=", "HEAD")
	if !strings.Contains(files, "code/"+it.ID+".md") || !strings.Contains(files, "code/README.md") {
		t.Errorf("kit commit holds %q", files)
	}
	if subj := gitOut(t, kit, "log", "-1", "--format=%s"); !strings.Contains(subj, it.ID) || !strings.Contains(subj, head[:10]) || !strings.Contains(subj, branch) {
		t.Errorf("kit commit subject %q", subj)
	}
	data, err := os.ReadFile(filepath.Join(kit, "code", it.ID+".md"))
	if err != nil {
		t.Fatal(err)
	}
	n := parseCodeNote(string(data))
	if n.Item != it.ID || len(n.Commits) != 1 || n.Commits[0].Hash != head || n.Commits[0].Branch != branch {
		t.Fatalf("note %+v:\n%s", n, data)
	}
	if got := strings.TrimSpace(runGit(t, f.root, "rev-parse", n.Commits[0].Hash+"^{commit}")); got != head {
		t.Errorf("the noted hash is %s in the code repository, want %s", got, head)
	}
	if !strings.Contains(string(data), "requirements: [R-AB12]") {
		t.Errorf("note lacks its requirements:\n%s", data)
	}
	// The code repository stays code-only and clean.
	if st := gitOut(t, f.root, "status", "--porcelain"); st != "" {
		t.Errorf("code repository changed: %q", st)
	}
	if msg := gitOut(t, f.root, "log", "-1", "--format=%B"); strings.Contains(msg, it.ID) {
		t.Errorf("code commit names the item: %q", msg)
	}
	f.h.mu.Lock()
	shown := f.h.commitText(it)
	f.h.mu.Unlock()
	if !strings.Contains(shown, "Code note in the kit (branch "+branch+")") {
		t.Errorf("imgr show: %s", shown)
	}

	// The audit finds the item's code through the note: the brief points to it, and imgr code
	// gives the commit's changes from the code repository.
	f.h.mu.Lock()
	brief := f.h.auditPacket(f.h.st.project("proj"), &Audit{ID: "AU-9"}, nil)
	f.h.mu.Unlock()
	for _, want := range []string{"intent-kit/code/W-XXXX.md", "imgr code W-XXXX", "imgr code ["} {
		if !strings.Contains(brief, want) {
			t.Errorf("audit brief lacks %q", want)
		}
	}
	out, err := f.h.CodeText("proj", strings.ToLower(it.ID))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{head, "branch " + branch, "a.txt", "+a changed for the note", "Change a.txt"} {
		if !strings.Contains(out, want) {
			t.Errorf("imgr code lacks %q:\n%s", want, out)
		}
	}
	if out, err := f.h.CodeText("", it.ID); err != nil || !strings.Contains(out, head) {
		t.Errorf("the owner's imgr code: %v\n%s", err, out)
	}
	list, err := f.h.CodeText("proj", "")
	if err != nil || !strings.Contains(list, it.ID+": "+it.Title) || !strings.Contains(list, head[:10]+" on "+branch) {
		t.Errorf("imgr code list: %v\n%s", err, list)
	}
	if _, err := f.h.CodeText("proj", "W-ZZZZ"); err == nil {
		t.Error("an item with no note was shown")
	}

	// A prerequisite's code is pointed to in a later item's audit.
	later, _ := f.item("proj", "b.txt")
	later.Prereqs = []string{it.ID}
	f.h.mu.Lock()
	scope := itemAuditScope(f.h.st.project("proj"), later, []string{"b.txt"})
	f.h.mu.Unlock()
	if !strings.Contains(scope, "Work it came after") || !strings.Contains(scope, it.ID) {
		t.Errorf("item audit scope lacks its prerequisite's note:\n%s", scope)
	}
}

// Items committed together by a commit task each get their note, naming the one commit.
func TestCodeNoteCommitTask(t *testing.T) {
	f := separateFixture(t)
	f.h.SetCommitPerItem("proj", "off")
	a, wa := f.item("proj", "a.txt")
	audited(a)
	writeFile(t, f.root, "a.txt", "a2\n")
	f.end(a, wa, "done", "A done.")
	b, wb := f.item("proj", "b.txt")
	audited(b)
	writeFile(t, f.root, "b.txt", "b2\n")
	f.end(b, wb, "done", "B done.")
	if a.CodeNote != "" || b.CodeNote != "" {
		t.Fatal("a note was written before the commit")
	}
	if _, err := f.h.CommitDone("proj"); err != nil {
		t.Fatal(err)
	}
	task := f.commitTask()
	tw, _ := f.startTask(task)
	runGit(t, f.root, "add", "--", "a.txt", "b.txt")
	runGit(t, f.root, "commit", "-q", "-m", "Update a and b")
	head := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD"))
	f.end(task, tw, "done", "Committed "+head[:10]+".")
	if task.Status != StDone {
		t.Fatalf("task %s (%s)", task.Status, task.HoldReason)
	}
	kit := filepath.Join(f.root, "intent-kit")
	for _, it := range []*Item{a, b} {
		if n := waitNote(t, f.h, it); !strings.HasPrefix(n, "noted") {
			t.Fatalf("%s: %q", it.ID, n)
		}
		data, _ := os.ReadFile(filepath.Join(kit, "code", it.ID+".md"))
		if n := parseCodeNote(string(data)); len(n.Commits) != 1 || n.Commits[0].Hash != head {
			t.Errorf("%s's note: %+v", it.ID, n)
		}
	}
	if task.CodeNote != "" {
		t.Error("the commit task itself got a note")
	}
	if st := gitOut(t, kit, "status", "--porcelain"); st != "" {
		t.Errorf("kit left uncommitted: %q", st)
	}
}

// A note the hub stopped before writing is written when it starts again.
func TestCodeNoteResumed(t *testing.T) {
	f := separateFixture(t)
	head := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD"))
	it, _ := f.item("proj", "a.txt")
	f.h.mu.Lock()
	it.Status, it.Commit, it.CodeBranch, it.CodeNote = StDone, head, "main", codeNotePending
	f.h.mu.Unlock()
	f.h.resumeCodeNotes()
	if n := waitNote(t, f.h, it); !strings.HasPrefix(n, "noted") {
		t.Fatalf("%q", n)
	}
	data, _ := os.ReadFile(filepath.Join(f.root, "intent-kit", "code", it.ID+".md"))
	if n := parseCodeNote(string(data)); len(n.Commits) != 1 || n.Commits[0].Hash != head || n.Commits[0].Branch != "main" {
		t.Errorf("note %+v", n)
	}
}

// A project whose kit its repository tracks commits and audits as before: no note.
func TestCodeNoteNotForTrackedKit(t *testing.T) {
	f := newCommitFixture(t)
	os.MkdirAll(filepath.Join(f.root, "intent-kit/tools"), 0o700)
	writeFile(t, f.root, "intent-kit/tools/entry.py", entryStub)
	runGit(t, f.root, "add", "--", "intent-kit")
	runGit(t, f.root, "commit", "-q", "-m", "kit")
	it, w := f.item("proj", "a.txt")
	audited(it)
	writeFile(t, f.root, "a.txt", "a changed\n")
	f.end(it, w, "done", "Reviewed.")
	turn := f.sendTurn(it, w)
	if !strings.Contains(turn, "Session: "+w.SessionID) {
		t.Fatalf("commit turn changed for a tracked kit:\n%s", turn)
	}
	runGit(t, f.root, "add", "--", "a.txt")
	runGit(t, f.root, "commit", "-q", "-m", it.ID+": change a", "--trailer", "Session: "+w.SessionID)
	head := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD"))
	f.end(it, w, "done", "Committed.")
	if it.Status != StDone || it.Commit != head {
		t.Fatalf("%s %q (%s)", it.Status, it.Commit, it.HoldReason)
	}
	if it.CodeNote != "" || it.CodeBranch != "" {
		t.Errorf("a tracked kit's item got a note: %q", it.CodeNote)
	}
	if _, err := os.Stat(filepath.Join(f.root, "intent-kit", "code")); err == nil {
		t.Error("a code notes folder appeared in a tracked kit")
	}
	if n := gitOut(t, f.root, "rev-list", "--count", head+"..HEAD"); n != "0" {
		t.Errorf("%s commits after the item's", n)
	}
	f.h.mu.Lock()
	brief := f.h.auditPacket(f.h.st.project("proj"), &Audit{ID: "AU-9"}, nil)
	f.h.mu.Unlock()
	if strings.Contains(brief, "code note") {
		t.Error("a tracked kit's audit brief speaks of code notes")
	}
	if _, err := f.h.CodeText("proj", it.ID); err == nil {
		t.Error("imgr code showed a note for a tracked kit")
	}
}

// A note keeps the commits it already had when more are added, and reads back as written.
func TestCodeNoteRoundTrip(t *testing.T) {
	j := codeNoteJob{item: "W-AB12", title: `Say "hi"`, cites: []string{"R-AB12", "R-CD34"}}
	cs := []codeCommit{{Hash: strings.Repeat("a", 40), Branch: "main", Date: "2026-11-29"}, {Hash: strings.Repeat("b", 40), Branch: "feature/x", Date: "2026-11-30"}}
	n := parseCodeNote(strings.ReplaceAll(renderCodeNote(j, cs), "\n", "\r\n"))
	if n.Item != "W-AB12" || n.Title != `Say "hi"` || len(n.Commits) != 2 || n.Commits[1] != cs[1] || n.Commits[0] != cs[0] {
		t.Errorf("%+v", n)
	}
}
