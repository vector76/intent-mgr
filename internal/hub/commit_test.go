package hub

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These tests drive the commit steps (commit.go) directly, against a real git repository:
// the hub's settle step is called as a run's end would call it, and the "worker" commits
// with git as the commit turn tells it to.

type commitFixture struct {
	t    *testing.T
	h    *Hub
	root string
}

func runGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Env = append(childEnv(), "GIT_CONFIG_NOSYSTEM=1")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, errb.String())
	}
	return out.String()
}

func writeFile(t *testing.T, root, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// newCommitFixture is a hub (not started: nothing runs) with one project in a git
// repository holding one commit.
func newCommitFixture(t *testing.T) *commitFixture {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is needed")
	}
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	runGit(t, root, "config", "user.name", "Test")
	runGit(t, root, "config", "user.email", "test@example.invalid")
	runGit(t, root, "config", "core.autocrlf", "false")
	runGit(t, root, "config", "core.hooksPath", "no-hooks")
	writeFile(t, root, "shared.txt", "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\n")
	writeFile(t, root, "a.txt", "a\n")
	writeFile(t, root, "b.txt", "b\n")
	runGit(t, root, "add", "--", "shared.txt", "a.txt", "b.txt")
	runGit(t, root, "commit", "-q", "-m", "start")
	h, err := New(Config{Dir: t.TempDir(), Addr: "127.0.0.1:0", Model: "fake", Claude: "claude-not-run"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddProject(root, "proj"); err != nil {
		t.Fatal(err)
	}
	return &commitFixture{t, h, root}
}

// item adds a running item with a worker that has reserved files and reported done after
// its review turn.
func (f *commitFixture) item(project string, files ...string) (*Item, *Worker) {
	h := f.h
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.st.project(project)
	it := &Item{ID: randomID("W", func(id string) bool { return h.st.item(id) != nil }), Project: p.ID, Title: "Change " + strings.Join(files, " "),
		Goal: "g", Checks: "c", Status: StRunning, CreatedAt: now(), ApprovedAt: now(), GoAhead: true, ReviewRun: "run-review"}
	w := &Worker{Name: workerName(func(n string) bool { return h.st.worker(n) != nil }), Item: it.ID, Token: token(), SessionID: uuid(), State: WRunning, Runs: 1}
	it.Worker = w.Name
	h.st.Items = append(h.st.Items, it)
	h.st.Workers = append(h.st.Workers, w)
	for _, fl := range files {
		key, disp := normPath(p.Path, fl)
		it.Expected = append(it.Expected, &Expected{Key: key, Path: disp, At: now()})
		h.st.Reservations = append(h.st.Reservations, &Reservation{Key: key, Path: disp, Holder: w.Name, Item: it.ID, At: now()})
	}
	return it, w
}

// end is the end of a run of the item's worker that reported status: what supervise does.
func (f *commitFixture) end(it *Item, w *Worker, status, report string) *Run {
	h := f.h
	h.mu.Lock()
	defer h.mu.Unlock()
	r := &Run{ID: h.st.next("run"), Worker: w.Name, Item: it.ID, Project: it.Project, Kind: "resume", StartedAt: now(), EndedAt: now()}
	h.st.Runs = append(h.st.Runs, r)
	it.ReportStatus, it.Report = status, report
	h.settle(r, &proc{}, true, nil)
	return r
}

// sendTurn is what launch does when it sends the queued turn.
func (f *commitFixture) sendTurn(it *Item, w *Worker) string {
	h := f.h
	h.mu.Lock()
	defer h.mu.Unlock()
	if it.Status != StReady || it.Pending == "" {
		f.t.Fatalf("%s is %s with pending %q (%s)", it.ID, it.Status, it.Pending, it.HoldReason)
	}
	msg := it.Pending
	if it.CommitDue {
		it.CommitDue, it.CommitRun = false, h.st.next("run")
	}
	it.Status, it.Pending, it.ReportStatus, it.Report = StRunning, "", "", ""
	w.State = WRunning
	return msg
}

func (f *commitFixture) commits() int {
	return strings.Count(runGit(f.t, f.root, "log", "--format=%H"), "\n")
}

// Checks 1, 2, 5: after the review turn's done the worker is told to commit, in the same
// session; no commit is made before that; the one commit it makes names the item, carries
// its session, ends the item and releases its files; the item's page shows the commit.
func TestCommitPerItem(t *testing.T) {
	f := newCommitFixture(t)
	it, w := f.item("proj", "a.txt")
	writeFile(t, f.root, "a.txt", "a changed\n")
	before := f.commits()

	f.end(it, w, "done", "Reviewed: nothing to fix.")
	if it.Status != StReady || !it.CommitDue || it.Ended() {
		t.Fatalf("after the review's done: %s, commit due %v (%s)", it.Status, it.CommitDue, it.HoldReason)
	}
	if f.commits() != before {
		t.Fatal("a commit appeared before the hub asked for one")
	}
	if len(f.h.reservedOf(it)) != 1 {
		t.Fatal("reservations released before the commit")
	}
	turn := f.sendTurn(it, w)
	for _, want := range []string{"<hub-message>", it.ID + ": ", "Session: " + w.SessionID, "a.txt", "git apply --cached", "git commit -a", "imgr report --status done"} {
		if !strings.Contains(turn, want) {
			t.Errorf("commit turn lacks %q:\n%s", want, turn)
		}
	}
	runGit(t, f.root, "add", "--", "a.txt")
	runGit(t, f.root, "commit", "-q", "-m", it.ID+": "+it.Title, "--trailer", "Session: "+w.SessionID)
	f.end(it, w, "done", "Committed.")

	if it.Status != StDone || f.commits() != before+1 {
		t.Fatalf("after the commit: %s, %d new commits (%s)", it.Status, f.commits()-before, it.HoldReason)
	}
	head := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD"))
	if it.Commit != head {
		t.Errorf("item's commit %q, HEAD %q", it.Commit, head)
	}
	if it.Report != "Reviewed: nothing to fix." || it.CommitReport != "Committed." {
		t.Errorf("reports: %q / %q", it.Report, it.CommitReport)
	}
	f.h.mu.Lock()
	n := len(f.h.reservedOf(it))
	f.h.mu.Unlock()
	if n != 0 {
		t.Errorf("%d reservations left after the commit", n)
	}
	show, _ := f.h.ItemText(it.ID)
	if !strings.Contains(show, "Commit: "+head) || !strings.Contains(show, "Report after the commit turn:\n  Committed.") {
		t.Errorf("imgr show:\n%s", show)
	}
	if page := f.page("item", it.ID); !strings.Contains(page, head) {
		t.Errorf("item page doesn't show the commit")
	}
}

// Check 3: a file with two items' changes; A commits only its part, B's stays in the folder.
// Check 4: B's own file, and the owner's change, aren't in A's commit.
func TestCommitPartOfAFile(t *testing.T) {
	f := newCommitFixture(t)
	a, wa := f.item("proj", "shared.txt")
	b, _ := f.item("proj", "b.txt")
	writeFile(t, f.root, "shared.txt", "one\nTWO (A)\nthree\nfour\nfive\nsix\nSEVEN (B)\neight\n")
	writeFile(t, f.root, "b.txt", "b changed\n")
	writeFile(t, f.root, "owner.txt", "the owner's\n")

	f.end(a, wa, "done", "Reviewed.")
	turn := f.sendTurn(a, wa)
	if !strings.Contains(turn, "b.txt (") || !strings.Contains(turn, b.ID) {
		t.Errorf("commit turn doesn't name what another item holds:\n%s", turn)
	}
	// A stages only its hunk, as the turn says: a patch of it applied to the index.
	patch := "--- a/shared.txt\n+++ b/shared.txt\n@@ -1,3 +1,3 @@\n one\n-two\n+TWO (A)\n three\n"
	pf := filepath.Join(t.TempDir(), "a.patch")
	os.WriteFile(pf, []byte(patch), 0o600)
	runGit(t, f.root, "apply", "--cached", pf)
	runGit(t, f.root, "commit", "-q", "-m", a.ID+": its part", "--trailer", "Session: "+wa.SessionID)
	f.end(a, wa, "done", "Committed my part.")

	if a.Status != StDone {
		t.Fatalf("A is %s: %s", a.Status, a.HoldReason)
	}
	files := runGit(t, f.root, "show", "--name-only", "--format=", "HEAD")
	if strings.TrimSpace(files) != "shared.txt" {
		t.Errorf("A's commit holds %q", files)
	}
	if got := runGit(t, f.root, "show", "HEAD:shared.txt"); !strings.Contains(got, "TWO (A)") || strings.Contains(got, "SEVEN (B)") {
		t.Errorf("committed shared.txt:\n%s", got)
	}
	if d := runGit(t, f.root, "diff", "--", "shared.txt"); !strings.Contains(d, "+SEVEN (B)") || strings.Contains(d, "TWO (A)") {
		t.Errorf("B's change isn't left uncommitted:\n%s", d)
	}
	st := runGit(t, f.root, "status", "--porcelain")
	if !strings.Contains(st, "b.txt") || !strings.Contains(st, "owner.txt") {
		t.Errorf("B's file or the owner's isn't left as it was:\n%s", st)
	}
	if b.Status != StRunning || len(f.h.reservedOf(b)) != 1 {
		t.Errorf("B: %s, %d reservations", b.Status, len(f.h.reservedOf(b)))
	}
}

// Check 4: a commit holding a file another item has reserved is refused by the hub's check:
// the item is held, its files still reserved.
func TestCommitHoldingOthersFileIsHeld(t *testing.T) {
	f := newCommitFixture(t)
	a, wa := f.item("proj", "a.txt")
	f.item("proj", "b.txt")
	writeFile(t, f.root, "a.txt", "a2\n")
	writeFile(t, f.root, "b.txt", "b2\n")
	f.end(a, wa, "done", "Reviewed.")
	f.sendTurn(a, wa)
	runGit(t, f.root, "add", "--", "a.txt", "b.txt")
	runGit(t, f.root, "commit", "-q", "-m", a.ID+": too much", "--trailer", "Session: "+wa.SessionID)
	f.end(a, wa, "done", "Committed.")
	if a.Status != StHeld || !strings.Contains(a.HoldReason, "b.txt") || !strings.Contains(a.HoldReason, "reserved") {
		t.Fatalf("A is %s: %s", a.Status, a.HoldReason)
	}
	if len(f.h.reservedOf(a)) != 1 {
		t.Error("A's reservations were released")
	}
}

// A commit without the worker's Session trailer is held too; a commit turn that ends with
// nothing committed while its files have changes is held as not committed.
func TestCommitChecks(t *testing.T) {
	f := newCommitFixture(t)
	a, wa := f.item("proj", "a.txt")
	writeFile(t, f.root, "a.txt", "a2\n")
	f.end(a, wa, "done", "Reviewed.")
	f.sendTurn(a, wa)
	f.end(a, wa, "done", "Forgot.")
	if a.Status != StHeld || !strings.Contains(a.HoldReason, "made no commit") {
		t.Fatalf("no commit: %s: %s", a.Status, a.HoldReason)
	}
	runGit(t, f.root, "add", "--", "a.txt")
	runGit(t, f.root, "commit", "-q", "-m", a.ID+": no trailer")
	f.end(a, wa, "done", "Committed.")
	if a.Status != StHeld || !strings.Contains(a.HoldReason, "no Session trailer") {
		t.Fatalf("no trailer: %s: %s", a.Status, a.HoldReason)
	}
}

// A stray commit with the worker's session that doesn't name the item (one the session's
// trailer reached by mistake) doesn't hold it when another commit does name it; with only
// the stray commit, the item is held.
func TestCommitCheckIgnoresStrayCommit(t *testing.T) {
	f := newCommitFixture(t)
	a, wa := f.item("proj", "a.txt")
	f.item("proj", "b.txt")
	f.end(a, wa, "done", "Reviewed.")
	f.sendTurn(a, wa)
	// The stray commit touches a file another item holds: it isn't the item's, so that
	// isn't held against it either.
	writeFile(t, f.root, "b.txt", "b2\n")
	runGit(t, f.root, "add", "--", "b.txt")
	runGit(t, f.root, "commit", "-q", "-m", "Tidy b.txt", "--trailer", "Session: "+wa.SessionID)
	stray := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD"))
	f.end(a, wa, "done", "Nothing yet.")
	if a.Status != StHeld || !strings.Contains(a.HoldReason, "no commit names "+a.ID) {
		t.Fatalf("only a stray commit: %s: %s", a.Status, a.HoldReason)
	}

	writeFile(t, f.root, "a.txt", "a2\n")
	runGit(t, f.root, "add", "--", "a.txt")
	runGit(t, f.root, "commit", "-q", "-m", a.ID+": its change", "--trailer", "Session: "+wa.SessionID)
	head := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD"))
	f.end(a, wa, "done", "Committed.")
	if a.Status != StDone {
		t.Fatalf("with the item's commit beside a stray one: %s: %s", a.Status, a.HoldReason)
	}
	if a.Commit != head || strings.Contains(a.Commit, stray) {
		t.Errorf("item's commit %q, want only %q", a.Commit, head)
	}
}

// A kit entry the hub made for the worker (the owner's reply, with the worker's session)
// isn't the item's commit: with nothing else committed and nothing left to commit, the
// item ends as having nothing to commit.
func TestCommitCheckSkipsKitEntry(t *testing.T) {
	f := newCommitFixture(t)
	a, wa := f.item("proj", "a.txt")
	f.end(a, wa, "done", "Reviewed.")
	f.sendTurn(a, wa)
	writeFile(t, f.root, "entry.md", "words\n")
	runGit(t, f.root, "add", "--", "entry.md")
	runGit(t, f.root, "commit", "-q", "-m", "Add I-ZZZZ: reply-"+strings.ToLower(a.ID), "--trailer", "Session: "+wa.SessionID)
	f.end(a, wa, "done", "Nothing of mine to commit.")
	if a.Status != StDone || a.Commit != "" {
		t.Fatalf("%s, commit %q: %s", a.Status, a.Commit, a.HoldReason)
	}
}

// Check 6: commit per item is on by default, and turning it off for one project leaves
// another's alone; the settings page shows each.
func TestCommitPerItemPerProject(t *testing.T) {
	f := newCommitFixture(t)
	other := t.TempDir()
	if _, err := f.h.AddProject(other, "other"); err != nil {
		t.Fatal(err)
	}
	if !commitPerItem(f.h.st.project("proj")) || !commitPerItem(f.h.st.project("other")) {
		t.Fatal("not on by default")
	}
	if _, err := f.h.SetCommitPerItem("proj", "off"); err != nil {
		t.Fatal(err)
	}
	if commitPerItem(f.h.st.project("proj")) || !commitPerItem(f.h.st.project("other")) {
		t.Fatal("the setting isn't per project")
	}
	page := f.page("projects", "")
	if !strings.Contains(page, `/ui/projects/proj/commit-per-item`) || !strings.Contains(page, "Turn on") || !strings.Contains(page, "Turn off") {
		t.Errorf("projects page:\n%s", page)
	}
	if _, err := f.h.SetCommitPerItem("proj", "maybe"); err == nil {
		t.Error("a bad value was taken")
	}
	if txt := f.h.ProjectsText(); !strings.Contains(txt, "commit per item off") || !strings.Contains(txt, "commit per item on") {
		t.Errorf("projects:\n%s", txt)
	}
}

// Check 7: with commit per item off, done items end as done but not committed, and the
// commit task commits them together, its message listing every item and every session.
func TestCommitByHand(t *testing.T) {
	f := newCommitFixture(t)
	f.h.SetCommitPerItem("proj", "off")
	a, wa := f.item("proj", "a.txt")
	b, wb := f.item("proj", "b.txt")
	writeFile(t, f.root, "a.txt", "a2\n")
	writeFile(t, f.root, "b.txt", "b2\n")
	before := f.commits()
	f.end(a, wa, "done", "A done.")
	f.end(b, wb, "done", "B done.")
	if a.Status != StDone || !a.Uncommitted || b.Status != StDone || !b.Uncommitted || f.commits() != before {
		t.Fatalf("A %s %v, B %s %v, %d commits", a.Status, a.Uncommitted, b.Status, b.Uncommitted, f.commits()-before)
	}
	home := f.page("home", "")
	if !strings.Contains(home, "not committed") || !strings.Contains(home, "/ui/projects/proj/commit-done") {
		t.Errorf("home page lacks the not-committed items or the button")
	}

	out, err := f.h.CommitDone("proj")
	if err != nil {
		t.Fatal(err)
	}
	var task *Item
	for _, it := range f.h.st.Items {
		if len(it.CommitFor) > 0 {
			task = it
		}
	}
	if task == nil || task.Status != StReady || len(task.CommitFor) != 2 {
		t.Fatalf("%s: task %+v", out, task)
	}
	if _, err := f.h.CommitDone("proj"); err == nil {
		t.Error("a second commit task started while the first is going")
	}
	// what launch does for the task's first run
	f.h.mu.Lock()
	tw := &Worker{Name: "task-worker", Item: task.ID, Token: token(), SessionID: uuid(), State: WRunning, Runs: 1}
	f.h.st.Workers = append(f.h.st.Workers, tw)
	task.Worker, task.Status = tw.Name, StRunning
	packet := f.h.commitTaskPacket(f.h.st.project("proj"), task, tw)
	task.CommitBase = gitHead(f.root)
	f.h.mu.Unlock()
	for _, want := range []string{a.ID, b.ID, wa.SessionID, wb.SessionID, "a.txt", "intent-kit/record/sessions/", "Session: " + tw.SessionID} {
		if !strings.Contains(packet, want) {
			t.Errorf("task packet lacks %q", want)
		}
	}

	// A message that leaves out a session is refused.
	runGit(t, f.root, "add", "--", "a.txt", "b.txt")
	runGit(t, f.root, "commit", "-q", "-m", "Commit "+a.ID+", "+b.ID+"\n\nSessions: "+wa.SessionID, "--trailer", "Session: "+tw.SessionID)
	f.end(task, tw, "done", "Committed.")
	if task.Status != StHeld || !strings.Contains(task.HoldReason, wb.SessionID) || !a.Uncommitted {
		t.Fatalf("task: %s: %s", task.Status, task.HoldReason)
	}
	msg := "Commit " + a.ID + ", " + b.ID + "\n\nWork items:\n- " + a.ID + "\n- " + b.ID + "\n\nSessions:\n- " + wa.SessionID + " (" + a.ID + ")\n- " + wb.SessionID + " (" + b.ID + ")"
	runGit(t, f.root, "commit", "-q", "--amend", "-m", msg, "--trailer", "Session: "+tw.SessionID)
	f.end(task, tw, "done", "Committed again.")
	if task.Status != StDone {
		t.Fatalf("task: %s: %s", task.Status, task.HoldReason)
	}
	head := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD"))
	if a.Commit != head || b.Commit != head || a.Uncommitted || b.Uncommitted || f.commits() != before+1 {
		t.Errorf("items' commits %q %q (HEAD %q), uncommitted %v %v", a.Commit, b.Commit, head, a.Uncommitted, b.Uncommitted)
	}
}

// Check 8: workers' instructions say to commit only when the hub asks.
func TestPacketSaysCommitWhenAsked(t *testing.T) {
	p := &Project{Name: "x", Path: t.TempDir()}
	pk := Packet(p, &Item{ID: "W-TEST", Title: "t", Goal: "g"}, "w")
	if !strings.Contains(pk, "Commit only when the hub tells you to") {
		t.Error("the packet doesn't say to commit only when the hub asks")
	}
	for _, not := range []string{"Don't commit", "never commit", "Workers don't commit"} {
		if strings.Contains(pk, not) {
			t.Errorf("the packet still says %q", not)
		}
	}
}

// A project that isn't a git repository ends its items as before.
func TestNoGitNoCommitTurn(t *testing.T) {
	f := newCommitFixture(t)
	plain := t.TempDir()
	f.h.AddProject(plain, "plain")
	it, w := f.item("plain", "x.txt")
	f.end(it, w, "done", "Reviewed.")
	if it.Status != StDone || it.Uncommitted || it.CommitRun != "" {
		t.Fatalf("%s, uncommitted %v", it.Status, it.Uncommitted)
	}
}

func (f *commitFixture) page(name, id string) string {
	p, ok := f.h.buildPage(name, id)
	if !ok {
		f.t.Fatalf("no page %s %s", name, id)
	}
	var buf bytes.Buffer
	if err := uiTmpl.ExecuteTemplate(&buf, name+".html", p); err != nil {
		f.t.Fatal(err)
	}
	return buf.String()
}

// Another item's commit that only mentions this item's ID isn't taken for its commit; a
// commit the worker made before the hub asked is on record in the item's history.
func TestCommitMatchesBySession(t *testing.T) {
	f := newCommitFixture(t)
	a, wa := f.item("proj", "a.txt")
	writeFile(t, f.root, "b.txt", "early\n")
	runGit(t, f.root, "add", "--", "b.txt")
	runGit(t, f.root, "commit", "-q", "-m", "too early", "--trailer", "Session: "+wa.SessionID)
	f.end(a, wa, "done", "Reviewed.")
	if !strings.Contains(f.h.history(a.ID), "committed before the hub asked") {
		t.Errorf("an early commit isn't on record:\n%s", f.h.history(a.ID))
	}
	f.sendTurn(a, wa)
	writeFile(t, f.root, "owner.txt", "x\n")
	runGit(t, f.root, "add", "--", "owner.txt")
	runGit(t, f.root, "commit", "-q", "-m", "Owner's change, after "+a.ID+" started", "--trailer", "Session: someone-else")
	f.end(a, wa, "done", "Nothing of mine was left.")
	if a.Status != StDone || a.Commit != "" || !strings.Contains(a.CommitNote, "nothing to commit") {
		t.Fatalf("A is %s, commit %q, note %q (%s)", a.Status, a.Commit, a.CommitNote, a.HoldReason)
	}
}

func (h *Hub) history(id string) string {
	var b strings.Builder
	for _, e := range h.st.History {
		if e.Item == id {
			b.WriteString(e.Text + "\n")
		}
	}
	return b.String()
}

// startTask is what launch does for a commit task's first run: it returns the task's worker
// and its packet.
func (f *commitFixture) startTask(task *Item) (*Worker, string) {
	f.h.mu.Lock()
	defer f.h.mu.Unlock()
	tw := &Worker{Name: workerName(func(n string) bool { return f.h.st.worker(n) != nil }), Item: task.ID, Token: token(), SessionID: uuid(), State: WRunning, Runs: 1}
	f.h.st.Workers = append(f.h.st.Workers, tw)
	task.Worker, task.Status = tw.Name, StRunning
	packet := f.h.commitTaskPacket(f.h.st.project(task.Project), task, tw)
	task.CommitBase = gitHead(f.root)
	return tw, packet
}

func (f *commitFixture) commitTask() *Item {
	var task *Item
	for _, it := range f.h.st.Items {
		if it.isCommitTask() && !it.Ended() {
			task = it
		}
	}
	return task
}

// W-E957 checks 1, 5, 6: "Commit now" shows for every project, on or off, with or without
// waiting items; with nothing uncommitted it says so and starts no task; while a task is
// going the button says so and a second isn't started.
func TestCommitNowButton(t *testing.T) {
	f := newCommitFixture(t)
	other := t.TempDir()
	runGit(t, other, "init", "-q")
	f.h.AddProject(other, "other")
	f.h.SetCommitPerItem("other", "off")
	page := f.page("projects", "")
	for _, want := range []string{"/ui/projects/proj/commit-done", "/ui/projects/other/commit-done"} {
		if !strings.Contains(page, want) {
			t.Errorf("projects page lacks %s", want)
		}
	}
	if strings.Count(page, ">Commit now</button>") != 2 {
		t.Errorf("not one Commit now button per project:\n%s", page)
	}
	before := len(f.h.st.Items)
	if _, err := f.h.CommitDone("proj"); err == nil || !strings.Contains(err.Error(), "nothing to commit") {
		t.Errorf("clean folder: %v", err)
	}
	if len(f.h.st.Items) != before {
		t.Error("a task was started with nothing to commit")
	}
	writeFile(t, f.root, "a.txt", "changed by hand\n")
	if _, err := f.h.CommitDone("proj"); err != nil {
		t.Fatal(err)
	}
	task := f.commitTask()
	if task == nil || len(task.CommitFor) != 0 || len(task.CommitFiles) != 1 || task.CommitFiles[0] != "a.txt" {
		t.Fatalf("task %+v", task)
	}
	if _, err := f.h.CommitDone("proj"); err == nil {
		t.Error("a second commit task started")
	}
	page = f.page("projects", "")
	if !strings.Contains(page, "commit task <a href=\"/items/"+task.ID+"\">") || !strings.Contains(page, "disabled") {
		t.Errorf("the button doesn't say a task is going:\n%s", page)
	}
}

// W-E957 checks 2, 4: with commit per item on, a file an item's own commit missed is
// committed by "Commit now", its message naming the session that changed it; a file a
// running item holds stays out and stays uncommitted.
func TestCommitNowPerItemOn(t *testing.T) {
	f := newCommitFixture(t)
	// An earlier item, ended and committed, whose record lists b.txt; b.txt was left uncommitted.
	f.h.mu.Lock()
	old := &Item{ID: "W-OLD1", Project: f.h.st.project("proj").ID, Title: "Old", Status: StDone, Files: []string{"b.txt"}, Sessions: []string{"sess-old"}, Commit: "x"}
	f.h.st.Items = append(f.h.st.Items, old)
	f.h.mu.Unlock()
	writeFile(t, f.root, "b.txt", "b missed\n")
	running, rw := f.item("proj", "shared.txt")
	writeFile(t, f.root, "shared.txt", "running item's change\n")

	out, err := f.h.CommitDone("proj")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "shared.txt") {
		t.Errorf("the reply doesn't say shared.txt is left out: %s", out)
	}
	task := f.commitTask()
	if task == nil || len(task.CommitFiles) != 1 || task.CommitFiles[0] != "b.txt" {
		t.Fatalf("task %+v", task)
	}
	tw, packet := f.startTask(task)
	for _, want := range []string{"b.txt", "W-OLD1", "sess-old", "shared.txt", running.ID, rw.SessionID, "intent-kit/record/sessions/"} {
		if !strings.Contains(packet, want) {
			t.Errorf("packet lacks %q", want)
		}
	}
	// A commit holding the running item's file is refused.
	runGit(t, f.root, "add", "--", "b.txt", "shared.txt")
	runGit(t, f.root, "commit", "-q", "-m", "Commit missed changes\n\nSessions: sess-old", "--trailer", "Session: "+tw.SessionID)
	f.end(task, tw, "done", "Committed.")
	if task.Status != StHeld || !strings.Contains(task.HoldReason, "shared.txt") {
		t.Fatalf("task %s: %s", task.Status, task.HoldReason)
	}
	runGit(t, f.root, "reset", "-q", "--soft", "HEAD~1")
	runGit(t, f.root, "reset", "-q", "--", "shared.txt")
	runGit(t, f.root, "commit", "-q", "-m", "Commit missed changes\n\nSessions: sess-old (W-OLD1, b.txt)", "--trailer", "Session: "+tw.SessionID)
	f.end(task, tw, "done", "Committed again.")
	if task.Status != StDone {
		t.Fatalf("task %s: %s", task.Status, task.HoldReason)
	}
	if st := runGit(t, f.root, "status", "--porcelain"); !strings.Contains(st, "shared.txt") || strings.Contains(st, "b.txt") {
		t.Errorf("status after: %s", st)
	}
}

// W-E957 check 3: with commit per item off, "Commit now" takes the waiting done items and
// other uncommitted changes in one commit, and the items no longer show "not committed".
func TestCommitNowByHandWithOthers(t *testing.T) {
	f := newCommitFixture(t)
	f.h.SetCommitPerItem("proj", "off")
	a, wa := f.item("proj", "a.txt")
	writeFile(t, f.root, "a.txt", "a2\n")
	f.end(a, wa, "done", "A done.")
	writeFile(t, f.root, "new.txt", "nobody reserved this\n")
	if _, err := f.h.CommitDone("proj"); err != nil {
		t.Fatal(err)
	}
	task := f.commitTask()
	if task == nil || len(task.CommitFor) != 1 || strings.Join(task.CommitFiles, ",") != "a.txt,new.txt" {
		t.Fatalf("task %+v", task)
	}
	tw, packet := f.startTask(task)
	if !strings.Contains(packet, "new.txt") || !strings.Contains(packet, wa.SessionID) {
		t.Errorf("packet:\n%s", packet)
	}
	runGit(t, f.root, "add", "--", "a.txt", "new.txt")
	runGit(t, f.root, "commit", "-q", "-m", "Commit "+a.ID+" and other changes\n\nSessions: "+wa.SessionID+", sess-x", "--trailer", "Session: "+tw.SessionID)
	f.end(task, tw, "done", "Committed.")
	if task.Status != StDone || a.Uncommitted || a.Commit == "" {
		t.Fatalf("task %s (%s); item uncommitted %v", task.Status, task.HoldReason, a.Uncommitted)
	}
	if txt := f.h.commitText(a); strings.Contains(txt, "not committed") {
		t.Errorf("item still shows not committed: %s", txt)
	}
}

// A task started with no done items whose worker finds nothing to commit ends, not held.
func TestCommitNowNothingFound(t *testing.T) {
	f := newCommitFixture(t)
	writeFile(t, f.root, "a.txt", "x\n")
	if _, err := f.h.CommitDone("proj"); err != nil {
		t.Fatal(err)
	}
	task := f.commitTask()
	tw, _ := f.startTask(task)
	f.end(task, tw, "done", "Nothing of it should be committed.")
	if task.Status != StDone {
		t.Fatalf("task %s: %s", task.Status, task.HoldReason)
	}
}

// dirtyFiles lists both sides of a staged rename, and only the project folder's files,
// relative to it.
func TestDirtyFiles(t *testing.T) {
	f := newCommitFixture(t)
	runGit(t, f.root, "mv", "a.txt", "renamed.txt")
	writeFile(t, f.root, "new.txt", "n\n")
	got, err := dirtyFiles(f.root)
	if err != nil || strings.Join(got, ",") != "a.txt,new.txt,renamed.txt" {
		t.Errorf("top folder: %v %v", got, err)
	}
	sub := filepath.Join(f.root, "sub")
	os.Mkdir(sub, 0o700)
	writeFile(t, sub, "in.txt", "i\n")
	got, err = dirtyFiles(sub)
	if err != nil || strings.Join(got, ",") != "in.txt" {
		t.Errorf("subfolder: %v %v", got, err)
	}
}
