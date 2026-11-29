package hub

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// W-PPY5 (R-B11Z): a steward's intent entry and the documents updated from it land in one
// commit. These run the kit's real code (package kit, which the hub calls in place of
// entry.py) in a scratch repository.

// realKitProject is a git repository holding a copy of this project's intent-kit tools and
// config, with a vision and requirements committed, and an untracked file at the top that
// no capture or commit may take. (A stray intent entry in the log that nobody captured
// through the hub now stops the steward's commits altogether: intentlog_test.go.)
func realKitProject(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is needed")
	}
	kit := filepath.Join("..", "..", "intent-kit")
	tools, _ := filepath.Glob(filepath.Join(kit, "tools", "*.py"))
	if len(tools) == 0 {
		t.Skip("this project's intent-kit tools aren't here")
	}
	root := makeProject(t, true)
	for _, src := range tools {
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(root, "intent-kit", "tools", filepath.Base(src)), data, 0o600)
	}
	cfg, err := os.ReadFile(filepath.Join(kit, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "intent-kit", "config.json"), cfg, 0o600)
	os.WriteFile(filepath.Join(root, ".gitignore"), []byte("__pycache__/\nintent-kit/.state/\n"), 0o600)
	runGit(t, root, "init", "-q", "-b", "main")
	runGit(t, root, "config", "user.name", "Test")
	runGit(t, root, "config", "user.email", "test@example.invalid")
	runGit(t, root, "config", "core.autocrlf", "false")
	runGit(t, root, "config", "intent-kit.name", "Owner")
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "start")
	os.WriteFile(filepath.Join(root, "stray.txt"), []byte("someone else's work\n"), 0o600)
	os.MkdirAll(filepath.Join(root, "intent-kit/intent/log"), 0o700)
	return root
}

func gitOut(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

// newCommits are the subjects of the commits since the one named "start", newest first.
func newCommits(t *testing.T, root string) []string {
	t.Helper()
	out := gitOut(t, root, "log", "--format=%s", "HEAD")
	var subs []string
	for _, s := range strings.Split(out, "\n") {
		if s == "start" {
			break
		}
		subs = append(subs, s)
	}
	return subs
}

func headFiles(t *testing.T, root string) []string {
	t.Helper()
	files := strings.Split(gitOut(t, root, "show", "--name-only", "--format=", "HEAD"), "\n")
	sort.Strings(files)
	return files
}

// strayStaysOut checks that the files no capture may take are still uncommitted.
func strayStaysOut(t *testing.T, root string) {
	t.Helper()
	status := gitOut(t, root, "status", "--porcelain", "-uall")
	for _, f := range []string{"stray.txt"} {
		if !strings.Contains(status, "?? "+f) {
			t.Errorf("%s should still be untracked; status:\n%s", f, status)
		}
	}
}

// kitHub is a hub (not started) with the real-kit project and its steward, who has said
// "What matters most?" in the chat, and owner messages M-1 and M-2.
func kitHub(t *testing.T) (*Hub, string) {
	root := realKitProject(t)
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
	h.st.Chat = append(h.st.Chat,
		&ChatMessage{ID: "M-1", Project: p.ID, Chat: "chat-1", From: "owner", Text: "Keep it simple.", At: now()},
		&ChatMessage{ID: "M-2", Project: p.ID, Chat: "chat-1", From: "owner", Text: "And fast.", At: now()})
	h.mu.Unlock()
	return h, root
}

var capturedRe = regexp.MustCompile(`as (I-[0-9A-Z]{4})`)

func capture(t *testing.T, h *Hub, msg, slug string) string {
	t.Helper()
	out, err := h.Capture("steward-of-proj", []string{msg}, nil, slug, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := capturedRe.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("capture said: %s", out)
	}
	return m[1]
}

func editDocs(t *testing.T, root, id string) {
	for _, f := range []string{"intent-kit/intent/vision.md", "intent-kit/plan/requirements.md"} {
		p := filepath.Join(root, f)
		old, _ := os.ReadFile(p)
		os.WriteFile(p, append(old, []byte("- From "+id+".\n")...), 0o600)
	}
}

// Checks 1 and 5: a capture then commit-docs is one commit, holding the entry and the
// changed vision and requirements, its message naming both; nothing else goes in.
func TestCaptureAndCommitDocsAreOneCommit(t *testing.T) {
	h, root := kitHub(t)
	id := capture(t, h, "M-1", "keep-simple")
	if n := newCommits(t, root); len(n) != 0 {
		t.Fatalf("capture committed at once: %v", n)
	}
	entry := "intent-kit/intent/log/" + id + "-keep-simple.md"
	if _, err := os.Stat(filepath.Join(root, entry)); err != nil {
		t.Fatalf("the entry isn't written: %v", err)
	}
	editDocs(t, root, id)
	if _, err := h.CommitDocs("steward-of-proj", "Vision and R-AB12: keep it simple"); err != nil {
		t.Fatal(err)
	}
	subs := newCommits(t, root)
	if len(subs) != 1 || subs[0] != "Add "+id+"; Vision and R-AB12: keep it simple" {
		t.Fatalf("commits: %q", subs)
	}
	want := []string{entry, "intent-kit/intent/vision.md", "intent-kit/plan/requirements.md"}
	sort.Strings(want)
	if got := headFiles(t, root); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("the commit holds %v, want %v", got, want)
	}
	if got := headSessions(t, root); len(got) != 1 || got[0] != "steward-session" {
		t.Errorf("Session trailer %v, want the steward's", got)
	}
	strayStaysOut(t, root)
	h.mu.Lock()
	waiting := h.st.stewardByName("steward-of-proj").Waiting
	h.mu.Unlock()
	if len(waiting) != 0 {
		t.Errorf("still waiting after commit-docs: %v", waiting)
	}
}

// Check 5: commit-docs with nothing captured commits the documents alone, not other
// files left uncommitted in the checkout.
func TestCommitDocsWithoutCaptureLeavesStrayFile(t *testing.T) {
	h, root := kitHub(t)
	editDocs(t, root, "nothing")
	if _, err := h.CommitDocs("steward-of-proj", "Vision: tidy"); err != nil {
		t.Fatal(err)
	}
	if subs := newCommits(t, root); len(subs) != 1 || subs[0] != "Vision: tidy" {
		t.Fatalf("commits: %q", subs)
	}
	strayStaysOut(t, root)
}

// Checks 2 and 5: two captures and one commit-docs are one commit with both entries.
func TestTwoCapturesOneCommit(t *testing.T) {
	h, root := kitHub(t)
	id1 := capture(t, h, "M-1", "keep-simple")
	id2 := capture(t, h, "M-2", "and-fast")
	if id1 == id2 {
		t.Fatalf("both captures drew %s", id1)
	}
	editDocs(t, root, id1)
	if _, err := h.CommitDocs("steward-of-proj", "Vision: simple and fast"); err != nil {
		t.Fatal(err)
	}
	subs := newCommits(t, root)
	if len(subs) != 1 || subs[0] != "Add "+id1+", "+id2+"; Vision: simple and fast" {
		t.Fatalf("commits: %q", subs)
	}
	want := []string{"intent-kit/intent/log/" + id1 + "-keep-simple.md", "intent-kit/intent/log/" + id2 + "-and-fast.md",
		"intent-kit/intent/vision.md", "intent-kit/plan/requirements.md"}
	sort.Strings(want)
	if got := headFiles(t, root); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("the commit holds %v, want %v", got, want)
	}
	strayStaysOut(t, root)
}

// Checks 3 and 5: a capture with no commit-docs in the turn is committed by the hub when the
// steward's turn ends, alone; the documents the steward changed but didn't commit, and
// other files, stay out.
func TestTurnEndCommitsWaitingEntry(t *testing.T) {
	th := newTestHub(t, "noreport")
	root := realKitProject(t)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})
	m1 := strings.Fields(th.must("POST", "/v1/chat", map[string]any{"project": "notes", "text": "I want an export."}))[0]
	th.waitReply(m1)
	os.WriteFile(filepath.Join(root, "intent-kit/intent/vision.md"), []byte("# Vision\n\nHalf-edited.\n"), 0o600)
	m2 := strings.Fields(th.must("POST", "/v1/chat", map[string]any{"project": "notes", "text": "JSON Lines, please capture this."}))[0]
	r := th.waitReply(m2)
	m := capturedRe.FindStringSubmatch(r)
	if m == nil {
		t.Fatalf("capture reply: %s", r)
	}
	id := m[1]
	// the reply is posted after the turn-end commit, so it is there by now
	subs := newCommits(t, root)
	if len(subs) != 1 || subs[0] != "Add "+id+": chat-test" {
		t.Fatalf("commits after the turn: %q", subs)
	}
	if got := headFiles(t, root); len(got) != 1 || got[0] != "intent-kit/intent/log/"+id+"-chat-test.md" {
		t.Errorf("the turn-end commit holds %v", got)
	}
	strayStaysOut(t, root)
	if st := gitOut(t, root, "status", "--porcelain", "--", "intent-kit/intent/vision.md"); !strings.HasPrefix(st, "M") && !strings.HasPrefix(st, " M") {
		t.Errorf("the uncommitted vision edit should stay out of the turn-end commit; status %q", st)
	}
	th.mu.Lock()
	waiting := th.st.Stewards[0].Waiting
	th.mu.Unlock()
	if len(waiting) != 0 {
		t.Errorf("still waiting after the turn: %v", waiting)
	}
}

// Check 4: run by hand without --no-commit, entry.py intent and extract_human_messages.py
// commit the entry at once, as before.
func TestHandRunToolsStillCommitAtOnce(t *testing.T) {
	if _, err := exec.LookPath(findPython()); err != nil {
		t.Skip("python is needed for the kit's own tools")
	}
	root := realKitProject(t)
	py := findPython()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(py, args...)
		cmd.Dir = root
		cmd.Env = kitEnv("hand-session")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	draft := filepath.Join(t.TempDir(), "draft.md")
	os.WriteFile(draft, []byte("---\nid: {ID}\ndate: 2026-11-28\n---\n\nHand-written words.\n"), 0o600)
	out := run("intent-kit/tools/entry.py", "intent", "--slug", "by-hand", "--file", draft)
	id := intentIDRe.FindString(out)
	if subs := newCommits(t, root); len(subs) != 1 || subs[0] != "Add "+id+": by-hand" {
		t.Fatalf("entry.py intent: commits %q (%s)", subs, out)
	}

	transcript := filepath.Join(t.TempDir(), "session-hand.jsonl")
	at := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	os.WriteFile(transcript, []byte(`{"type":"user","sessionId":"hand-session","timestamp":"`+at+`","message":{"role":"user","content":"I want the export to be fast."}}`+"\n"), 0o600)
	out = run("intent-kit/tools/extract_human_messages.py", transcript, "--slug", "fast-export", "--msg", "1", "--author", "Owner")
	id2 := intentIDRe.FindString(out)
	if subs := newCommits(t, root); len(subs) != 2 || subs[0] != "Capture "+id2+": fast-export" {
		t.Fatalf("extract_human_messages.py: commits %q (%s)", subs, out)
	}
	strayStaysOut(t, root)

	// and with --no-commit, the extractor leaves it for entry.py docs
	os.WriteFile(transcript, []byte(`{"type":"user","sessionId":"hand-session","timestamp":"`+at+`","message":{"role":"user","content":"And small."}}`+"\n"), 0o600)
	out = run("intent-kit/tools/extract_human_messages.py", transcript, "--slug", "small", "--msg", "1", "--author", "Owner", "--no-commit")
	id3 := intentIDRe.FindString(out)
	if subs := newCommits(t, root); len(subs) != 2 {
		t.Fatalf("--no-commit committed: %q", subs)
	}
	run("intent-kit/tools/entry.py", "docs", "-m", "Vision: small", "--entry", "intent-kit/intent/log/"+id3+"-small.md")
	if subs := newCommits(t, root); len(subs) != 3 || subs[0] != "Add "+id3+": small" {
		t.Fatalf("docs with only an entry waiting: commits %q", subs)
	}
}

// W-MZ75 (R-PJP0): the steward's capture, decide and commit-docs need no Python. The hub
// runs the kit's code itself; here every folder on the PATH that holds a python is taken off
// it (git keeps the rest of its environment), and the hub's own setting names a python that
// doesn't exist.
func TestStewardToolsWithoutPython(t *testing.T) {
	root := realKitProject(t)
	var keep []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		has := false
		for _, p := range []string{"python", "python3", "py"} {
			for _, ext := range []string{"", ".exe", ".bat", ".cmd"} {
				if st, err := os.Stat(filepath.Join(dir, p+ext)); err == nil && !st.IsDir() {
					has = true
				}
			}
		}
		if !has {
			keep = append(keep, dir)
		}
	}
	t.Setenv("PATH", strings.Join(keep, string(os.PathListSeparator)))
	for _, p := range []string{"python", "python3", "py"} {
		if at, err := exec.LookPath(p); err == nil {
			t.Fatalf("%s is still on the PATH: %s", p, at)
		}
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git shares a folder with python on this PATH")
	}
	h, err := New(Config{Dir: t.TempDir(), Addr: "127.0.0.1:0", Model: "fake", Claude: "claude-not-run",
		Python: filepath.Join(t.TempDir(), "no-such-python")})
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
	subs := newCommits(t, root)
	if len(subs) != 1 || subs[0] != "Add "+id+", "+did+"; Vision: keep it simple" {
		t.Fatalf("commits: %q", subs)
	}
	if got := headSessions(t, root); len(got) != 1 || got[0] != "steward-session" {
		t.Errorf("Session trailer %v, want the steward's", got)
	}
	entry, _ := os.ReadFile(filepath.Join(root, "intent-kit/intent/log/"+id+"-keep-simple.md"))
	if !strings.Contains(string(entry), "id: "+id+"\nauthor: Owner\n") || !strings.Contains(string(entry), "Keep it simple.\n") {
		t.Errorf("the entry: %q", entry)
	}
	strayStaysOut(t, root)
}
