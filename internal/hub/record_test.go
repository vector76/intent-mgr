package hub

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"intent-mgr/internal/kit"
)

// newKitRepo is a hub (not started) with one project: a git repository whose commits the
// kit's real code makes (package kit, run by the hub), through the kit's real
// prepare-commit-msg hook, and whose current-session file names a session other than the
// hub's agents' (a worker that started more recently).
func newKitRepo(t *testing.T) (*Hub, string) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is needed")
	}
	hook, err := os.ReadFile(filepath.Join("..", "..", "intent-kit", "githooks", "prepare-commit-msg"))
	if err != nil {
		t.Skip("the kit's prepare-commit-msg hook isn't here: " + err.Error())
	}
	root := makeProject(t, true)
	os.WriteFile(filepath.Join(root, "intent-kit/tools/entry.py"), []byte("# the hub runs the kit's entries in Go\n"), 0o600)
	os.MkdirAll(filepath.Join(root, "intent-kit/githooks"), 0o700)
	os.WriteFile(filepath.Join(root, "intent-kit/githooks/prepare-commit-msg"), hook, 0o755)
	os.MkdirAll(filepath.Join(root, "intent-kit/.state"), 0o700)
	os.WriteFile(filepath.Join(root, "intent-kit/.state/current-session"), []byte("latest-worker-session\n"), 0o600)
	runGit(t, root, "init", "-q")
	runGit(t, root, "config", "user.name", "Test")
	runGit(t, root, "config", "user.email", "test@example.invalid")
	runGit(t, root, "config", "core.autocrlf", "false")
	runGit(t, root, "config", "core.hooksPath", "intent-kit/githooks")
	runGit(t, root, "config", "intent-kit.name", "Owner")
	runGit(t, root, "add", "--", "intent-kit/intent/vision.md")
	runGit(t, root, "commit", "-q", "-m", "start")
	h, err := New(Config{Dir: t.TempDir(), Addr: "127.0.0.1:0", Model: "fake", Claude: "claude-not-run"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddProject(root, "proj"); err != nil {
		t.Fatal(err)
	}
	return h, root
}

func headSessions(t *testing.T, root string) []string {
	t.Helper()
	cs, err := commitsSince(root, "HEAD~1")
	if err != nil || len(cs) != 1 {
		t.Fatalf("commits: %v %v", cs, err)
	}
	return cs[0].Sessions
}

// Check 1: the steward's capture and commit-docs carry the steward's session, though the
// current-session file names a worker's that started later. (The capture waits for
// commit-docs, which commits it with the documents.)
func TestStewardKitCommitsCarryItsSession(t *testing.T) {
	h, root := newKitRepo(t)
	h.mu.Lock()
	p := h.st.project("proj")
	h.st.Stewards = append(h.st.Stewards, &Steward{Project: p.ID, Name: "steward-of-proj", SessionID: "steward-session", State: "idle", Chat: "chat-1"})
	h.st.Chat = append(h.st.Chat, &ChatMessage{ID: "M-1", Project: p.ID, Chat: "chat-1", From: "owner", Text: "Keep it simple.", At: now()})
	h.mu.Unlock()

	if _, err := h.Capture("steward-of-proj", []string{"M-1"}, nil, "keep-simple", nil); err != nil {
		t.Fatal(err)
	}
	vision := filepath.Join(root, "intent-kit/intent/vision.md")
	old, _ := os.ReadFile(vision)
	os.WriteFile(vision, append(old, []byte("more\n")...), 0o600)
	if _, err := h.CommitDocs("steward-of-proj", "Vision: keep it simple"); err != nil {
		t.Fatal(err)
	}
	if got := headSessions(t, root); len(got) != 1 || got[0] != "steward-session" {
		t.Errorf("commit-docs' commit has Session %v, want the steward's", got)
	}
}

// Check 2: a kit commit the hub makes for a worker (the owner's reply about its held item)
// carries that worker's session; with no calling session the hook's fallback is left as is.
func TestWorkerKitCommitCarriesItsSession(t *testing.T) {
	h, root := newKitRepo(t)
	h.mu.Lock()
	p := h.st.project("proj")
	it := &Item{ID: "W-TEST", Project: p.ID, Title: "t", Goal: "g", Checks: "c", Status: StHeld, HoldReason: "why", Worker: "amber-heron",
		CreatedAt: now(), ApprovedAt: now()}
	h.st.Items = append(h.st.Items, it)
	h.st.Workers = append(h.st.Workers, &Worker{Name: "amber-heron", Item: it.ID, SessionID: "worker-session", State: WParked, Runs: 1})
	h.mu.Unlock()

	if _, err := h.Reply("W-TEST", "Go on."); err != nil {
		t.Fatal(err)
	}
	if got := headSessions(t, root); len(got) != 1 || got[0] != "worker-session" {
		t.Errorf("reply's commit has Session %v, want the worker's", got)
	}

	env := strings.Join(kitEnv(""), "\n")
	if strings.Contains(env, "CLAUDE_CODE_SESSION_ID=") {
		t.Error("with no calling session, CLAUDE_CODE_SESSION_ID is set")
	}
}

// W-ZY10: the hub's record sweep runs the kit's session recording in Go, so it works with
// no Python on the PATH: the project's transcripts (a worktree's included) are copied into
// the private record, with their author noted, and the record is committed.
func TestSweepRecordWithoutPython(t *testing.T) {
	h, root := newKitRepo(t)
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is needed")
	}
	if _, err := exec.LookPath(filepath.Join(filepath.Dir(gitPath), "python")); err == nil {
		t.Skip("python is in git's folder")
	}
	os.Remove(filepath.Join(root, "intent-kit/tools/capture_session.py")) // not the stand-in sweep
	os.WriteFile(filepath.Join(root, ".gitignore"), []byte("intent-kit/record/\nintent-kit/.state/\n"), 0o600)
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	for _, kv := range []string{"GIT_AUTHOR_NAME=Rec", "GIT_AUTHOR_EMAIL=rec@example.invalid", "GIT_COMMITTER_NAME=Rec", "GIT_COMMITTER_EMAIL=rec@example.invalid"} {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
	var out strings.Builder
	if code := kit.KitRun(root, kitEnv(""), []string{"record"}, &out, &out); code != 0 {
		t.Fatalf("imgr kit record: %d %s", code, out.String())
	}
	resolved, _ := filepath.EvalSymlinks(root)
	mangle := regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString
	for name, sid := range map[string]string{mangle(resolved, "-"): "aaaa-main", mangle(resolved, "-") + "--claude-worktrees-w1": "bbbb-worktree"} {
		dir := filepath.Join(home, ".claude", "projects", name)
		os.MkdirAll(dir, 0o700)
		os.WriteFile(filepath.Join(dir, sid+".jsonl"), []byte(`{"type":"user","timestamp":"2026-11-29T10:00:00Z","message":{"role":"user","content":"hi"}}`+"\n"), 0o600)
	}
	t.Setenv("PATH", filepath.Dir(gitPath))
	if got := h.sweepRecord(root, "worker-session"); got != "swept into the record" {
		t.Fatalf("sweep: %q", got)
	}
	rec := filepath.Join(root, "intent-kit", "record")
	for _, sid := range []string{"aaaa-main", "bbbb-worktree"} {
		if data, err := os.ReadFile(filepath.Join(rec, "sessions", "2026-11-29_"+sid+".author")); err != nil || string(data) != "Owner\n" {
			t.Errorf("%s: author note %q %v", sid, data, err)
		}
	}
	cmd := exec.Command("git", "-C", rec, "log", "-1", "--format=%s", "--name-only")
	log, _ := cmd.Output()
	if !strings.Contains(string(log), "sync 2 session(s)") || !strings.Contains(string(log), "sessions/2026-11-29_bbbb-worktree.jsonl") {
		t.Errorf("the record's commit: %s", log)
	}
}
