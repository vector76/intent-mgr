package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// W-CFCZ (R-5PVE): the hub keeps committed intent entries unchanged. The steward's tests run
// the project's real intent-kit tools in a scratch repository (onecommit_test.go); the
// workers' drive the commit check directly (commit_test.go).

// committedEntry captures M-1 and commits it with commit-docs, and returns its path.
func committedEntry(t *testing.T, h *Hub, root string) string {
	t.Helper()
	id := capture(t, h, "M-1", "keep-simple")
	editDocs(t, root, id)
	if _, err := h.CommitDocs("steward-of-proj", "Vision: keep it simple"); err != nil {
		t.Fatal(err)
	}
	return "intent-kit/intent/log/" + id + "-keep-simple.md"
}

// refusedNothingCommitted runs commit-docs with a vision change beside whatever the test set
// up in the log, and checks it is refused naming want, with nothing committed.
func refusedNothingCommitted(t *testing.T, h *Hub, root string, want ...string) {
	t.Helper()
	before := gitOut(t, root, "rev-parse", "HEAD")
	editDocs(t, root, "more")
	_, err := h.CommitDocs("steward-of-proj", "Vision: more")
	if err == nil {
		t.Fatal("commit-docs went through")
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("the refusal doesn't name %q: %v", w, err)
		}
	}
	if !strings.Contains(err.Error(), "nothing was committed") {
		t.Errorf("the refusal doesn't say nothing was committed: %v", err)
	}
	if after := gitOut(t, root, "rev-parse", "HEAD"); after != before {
		t.Errorf("a commit was made: %s", gitOut(t, root, "log", "-1", "--format=%s %n%b"))
	}
	if st := gitOut(t, root, "status", "--porcelain", "--", "intent-kit/intent/vision.md"); st == "" {
		t.Error("the vision change was committed")
	}
}

// Check 1: an existing entry edited in the working tree stops commit-docs, the vision with it.
func TestCommitDocsRefusesEditedEntry(t *testing.T) {
	h, root := kitHub(t)
	entry := committedEntry(t, h, root)
	p := filepath.Join(root, entry)
	old, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(old), "Keep it simple.", "Keep it simple, tidied.", 1)), 0o600)
	refusedNothingCommitted(t, h, root, entry, "changed")

	// staged, it is refused the same way
	runGit(t, root, "add", "--", entry)
	refusedNothingCommitted(t, h, root, entry)
}

// Check 2: deleting or renaming an existing entry is refused the same way.
func TestCommitDocsRefusesDeletedOrRenamedEntry(t *testing.T) {
	h, root := kitHub(t)
	entry := committedEntry(t, h, root)
	os.Remove(filepath.Join(root, entry))
	refusedNothingCommitted(t, h, root, entry, "deleted")
	runGit(t, root, "checkout", "--", entry)

	renamed := strings.Replace(entry, "keep-simple", "keep-it-simple", 1)
	runGit(t, root, "mv", "--", entry, renamed)
	refusedNothingCommitted(t, h, root, entry, renamed, "renamed")
	runGit(t, root, "mv", "--", renamed, entry)

	// renamed without git: the old name is deleted, the new one added by hand
	os.Rename(filepath.Join(root, entry), filepath.Join(root, renamed))
	refusedNothingCommitted(t, h, root, entry, renamed)
}

// Check 3: a file added in the log by hand is refused; one capture wrote still commits, but
// not once it has been edited since.
func TestCommitDocsRefusesHandAddedEntry(t *testing.T) {
	h, root := kitHub(t)
	stray := "intent-kit/intent/log/I-ZZZ9-stray.md"
	os.WriteFile(filepath.Join(root, stray), []byte("---\nid: I-ZZZ9\nauthor: Someone\n---\n\nnot the steward's\n"), 0o600)
	refusedNothingCommitted(t, h, root, stray, "by hand")
	os.Remove(filepath.Join(root, stray))

	id := capture(t, h, "M-1", "keep-simple")
	entry := "intent-kit/intent/log/" + id + "-keep-simple.md"
	p := filepath.Join(root, entry)
	old, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(old), "Keep it simple.", "Keep things simple.", 1)), 0o600)
	refusedNothingCommitted(t, h, root, entry, "since imgr capture wrote it")
	os.WriteFile(p, old, 0o600)

	if _, err := h.CommitDocs("steward-of-proj", "Vision: keep it simple"); err != nil {
		t.Fatal(err)
	}
	if subs := newCommits(t, root); len(subs) != 1 || !strings.HasPrefix(subs[0], "Add "+id+"; ") {
		t.Fatalf("commits: %q", subs)
	}
	h.mu.Lock()
	s := h.st.stewardByName("steward-of-proj")
	waiting, sums := len(s.Waiting), len(s.WaitingSums)
	h.mu.Unlock()
	if waiting != 0 || sums != 0 {
		t.Errorf("still waiting after the commit: %d entries, %d sums", waiting, sums)
	}
}

// Check 4: the hub's own end-of-turn commit for the steward applies the same rule: with an
// existing entry changed, the captured one isn't committed, it stays waiting, and the chat
// says why, naming the entry; once the change is put back, it commits.
func TestTurnEndCommitRefusesEditedEntry(t *testing.T) {
	h, root := kitHub(t)
	entry := committedEntry(t, h, root)
	p := filepath.Join(root, entry)
	old, _ := os.ReadFile(p)
	os.WriteFile(p, append(old, []byte("tidied\n")...), 0o600)
	id := capture(t, h, "M-2", "and-fast")
	before := gitOut(t, root, "rev-parse", "HEAD")
	h.commitWaitingEntries("steward-of-proj")
	if after := gitOut(t, root, "rev-parse", "HEAD"); after != before {
		t.Fatalf("the turn-end commit went through: %s", gitOut(t, root, "log", "-1", "--format=%s"))
	}
	h.mu.Lock()
	waiting := append([]string(nil), h.st.stewardByName("steward-of-proj").Waiting...)
	last := h.st.Chat[len(h.st.Chat)-1]
	h.mu.Unlock()
	if len(waiting) != 1 || !strings.Contains(waiting[0], id) {
		t.Errorf("waiting: %v", waiting)
	}
	if last.From != "hub" || !strings.Contains(last.Text, entry) || !strings.Contains(last.Text, "not committed") {
		t.Errorf("the chat says: %s: %s", last.From, last.Text)
	}

	os.WriteFile(p, old, 0o600)
	h.commitWaitingEntries("steward-of-proj")
	if subs := newCommits(t, root); len(subs) != 2 || subs[0] != "Add "+id+": and-fast" {
		t.Fatalf("commits: %q", subs)
	}
}

// Check 5: a worker commit that changes, deletes or renames an existing intent entry holds
// the item, naming the entry and the commit; one that only adds an entry (as the hub's
// kit entries for a worker do) doesn't.
func TestWorkerCommitChangingEntryIsHeld(t *testing.T) {
	for _, how := range []string{"change", "delete", "rename"} {
		t.Run(how, func(t *testing.T) {
			f := newCommitFixture(t)
			entry := "intent-kit/intent/log/I-AAAA-words.md"
			os.MkdirAll(filepath.Join(f.root, "intent-kit/intent/log"), 0o700)
			writeFile(t, f.root, entry, "---\nid: I-AAAA\nauthor: Owner\n---\n\nThe owner's words.\n")
			runGit(t, f.root, "add", "--", entry)
			runGit(t, f.root, "commit", "-q", "-m", "Add I-AAAA: words")

			a, wa := f.item("proj", "a.txt")
			f.end(a, wa, "done", "Reviewed.")
			f.sendTurn(a, wa)
			writeFile(t, f.root, "a.txt", "a2\n")
			runGit(t, f.root, "add", "--", "a.txt")
			switch how {
			case "change":
				writeFile(t, f.root, entry, "---\nid: I-AAAA\nauthor: Owner\n---\n\nThe owner's words, tidied.\n")
				runGit(t, f.root, "add", "--", entry)
			case "delete":
				runGit(t, f.root, "rm", "-q", "--", entry)
			case "rename":
				runGit(t, f.root, "mv", "--", entry, "intent-kit/intent/log/I-AAAA-tidy.md")
			}
			runGit(t, f.root, "commit", "-q", "-m", a.ID+": its change", "--trailer", "Session: "+wa.SessionID)
			head := strings.TrimSpace(runGit(t, f.root, "rev-parse", "--short=10", "HEAD"))
			f.end(a, wa, "done", "Committed.")
			if a.Status != StHeld || !strings.Contains(a.HoldReason, entry) || !strings.Contains(a.HoldReason, head) {
				t.Fatalf("%s: %s", a.Status, a.HoldReason)
			}
			if len(f.h.reservedOf(a)) != 1 {
				t.Error("its reservations were released")
			}
		})
	}
}

func TestWorkerCommitAddingEntryIsNotHeld(t *testing.T) {
	f := newCommitFixture(t)
	a, wa := f.item("proj", "a.txt")
	f.end(a, wa, "done", "Reviewed.")
	f.sendTurn(a, wa)
	// the hub's kit entry for the worker (the owner's reply), with the worker's session
	os.MkdirAll(filepath.Join(f.root, "intent-kit/intent/log"), 0o700)
	entry := "intent-kit/intent/log/I-BBBB-reply-" + strings.ToLower(a.ID) + ".md"
	writeFile(t, f.root, entry, "---\nid: I-BBBB\nauthor: Owner\n---\n\nGo on.\n")
	runGit(t, f.root, "add", "--", entry)
	runGit(t, f.root, "commit", "-q", "-m", "Add I-BBBB: reply-"+strings.ToLower(a.ID), "--trailer", "Session: "+wa.SessionID)
	writeFile(t, f.root, "a.txt", "a2\n")
	runGit(t, f.root, "add", "--", "a.txt")
	runGit(t, f.root, "commit", "-q", "-m", a.ID+": its change", "--trailer", "Session: "+wa.SessionID)
	f.end(a, wa, "done", "Committed.")
	if a.Status != StDone {
		t.Fatalf("%s: %s", a.Status, a.HoldReason)
	}
}

// The commit task (commit by hand) is checked the same way.
func TestCommitTaskChangingEntryIsHeld(t *testing.T) {
	f := newCommitFixture(t)
	entry := "intent-kit/intent/log/I-AAAA-words.md"
	os.MkdirAll(filepath.Join(f.root, "intent-kit/intent/log"), 0o700)
	writeFile(t, f.root, entry, "words\n")
	runGit(t, f.root, "add", "--", entry)
	runGit(t, f.root, "commit", "-q", "-m", "Add I-AAAA: words")
	tk, w := f.item("proj")
	f.h.mu.Lock()
	tk.CommitTask, tk.CommitBase = true, gitHead(f.root)
	f.h.mu.Unlock()
	writeFile(t, f.root, entry, "words, tidied\n")
	runGit(t, f.root, "add", "--", entry)
	runGit(t, f.root, "commit", "-q", "-m", "Commit the waiting items", "--trailer", "Session: "+w.SessionID)
	f.h.mu.Lock()
	r := &Run{ID: f.h.st.next("run"), Worker: w.Name, Item: tk.ID, Project: tk.Project, Kind: "resume", StartedAt: now(), EndedAt: now()}
	held := ""
	f.h.settleCommitTask(r, tk, w, func(outcome, why string) { held = outcome + ": " + why })
	f.h.mu.Unlock()
	if !strings.Contains(held, entry) || !strings.Contains(held, "commit check failed") {
		t.Fatalf("held: %q", held)
	}
}
