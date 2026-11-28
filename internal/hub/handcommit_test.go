package hub

import (
	"strings"
	"testing"
)

// W-TN7V (R-8HK1, I-Y0ZD): a hand commit starts only while no runs are working. While a
// worker run, a commit task or a steward turn is going, the hub refuses it with the reason,
// starts no commit task, and both pages show the commit button disabled with that reason.
func TestHandCommitOnlyWhileNothingRuns(t *testing.T) {
	f := newCommitFixture(t)
	f.h.SetCommitPerItem("proj", "off")
	a, wa := f.item("proj", "a.txt")
	writeFile(t, f.root, "a.txt", "a2\n")
	f.end(a, wa, "done", "A done.")
	if !a.Uncommitted {
		t.Fatalf("A isn't waiting to be committed: %s", a.Status)
	}

	// Something else is going: a worker run on another item, and a steward's turn.
	other, _ := f.item("proj", "b.txt")
	f.h.mu.Lock()
	f.h.procs["run-w"] = &proc{item: other.ID}
	f.h.procs["run-s"] = &proc{}
	f.h.mu.Unlock()

	const reason = "Commit is available when no runs are working: 2 running (1 worker run, 1 steward turn)"
	for _, pg := range []string{"home", "projects"} {
		page := f.page(pg, "")
		if !strings.Contains(page, reason) || !strings.Contains(page, `disabled title="`+reason+`"`) {
			t.Errorf("%s page: the commit button isn't disabled with the reason:\n%s", pg, page)
		}
	}
	before := len(f.h.st.Items)
	_, err := f.h.CommitDone("proj")
	if err == nil || !strings.Contains(err.Error(), reason) {
		t.Fatalf("hand commit while runs are working: %v", err)
	}
	if len(f.h.st.Items) != before || f.commitTask() != nil {
		t.Fatal("a commit task was created while runs were working")
	}

	// A commit task's run counts as a run too, and is named as one.
	f.h.mu.Lock()
	delete(f.h.procs, "run-w")
	delete(f.h.procs, "run-s")
	task := &Item{ID: "W-TASK", Project: a.Project, CommitTask: true, Status: StRunning}
	f.h.st.Items = append(f.h.st.Items, task)
	f.h.procs["run-t"] = &proc{item: task.ID}
	why := f.h.handCommitBlocked()
	delete(f.h.procs, "run-t")
	f.h.st.Items = f.h.st.Items[:len(f.h.st.Items)-1]
	f.h.mu.Unlock()
	if why != "Commit is available when no runs are working: 1 running (1 commit task)" {
		t.Errorf("a commit task running: %q", why)
	}

	// Nothing runs: the button is enabled again and starts a commit task as before.
	for _, pg := range []string{"home", "projects"} {
		if page := f.page(pg, ""); strings.Contains(page, "Commit is available when no runs are working") {
			t.Errorf("%s page still says commit waits, with nothing running", pg)
		}
	}
	if _, err := f.h.CommitDone("proj"); err != nil {
		t.Fatal(err)
	}
	if task := f.commitTask(); task == nil || len(task.CommitFor) != 1 || task.CommitFor[0] != a.ID {
		t.Fatalf("commit task %+v", task)
	}
}
