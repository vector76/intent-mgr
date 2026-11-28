package hub

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// committingEntryStub stands in for the kit's entry.py and commits as it does, so the
// kit's own prepare-commit-msg hook writes the Session trailer.
const committingEntryStub = `import pathlib, subprocess, sys
a = sys.argv[1:]
if a[0] == "docs":
    p = pathlib.Path("intent-kit/intent/vision.md")
    p.write_text(p.read_text(encoding="utf-8") + "more\n", encoding="utf-8")
    subprocess.run(["git", "add", "--", str(p)], check=True)
    subprocess.run(["git", "commit", "-q", "-m", a[a.index("-m") + 1]], check=True)
    print("entry: committed the documents")
    sys.exit(0)
src = pathlib.Path(a[a.index("--file") + 1]).read_text(encoding="utf-8")
slug = a[a.index("--slug") + 1]
log = pathlib.Path("intent-kit/intent/log")
log.mkdir(parents=True, exist_ok=True)
eid = "I-T%03d" % (len(list(log.glob("*.md"))) + 1)
f = log / f"{eid}-{slug}.md"
f.write_bytes(src.replace("{ID}", eid).encode("utf-8"))
subprocess.run(["git", "add", "--", str(f)], check=True)
subprocess.run(["git", "commit", "-q", "-m", f"Add {eid}: {slug}"], check=True)
print(f"entry: committed {f}")
`

// newKitRepo is a hub (not started) with one project: a git repository whose commits go
// through the kit's real prepare-commit-msg hook, and whose current-session file names
// a session other than the hub's agents' (a worker that started more recently).
func newKitRepo(t *testing.T) (*Hub, string) {
	for _, tool := range []string{"git", findPython()} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is needed")
		}
	}
	hook, err := os.ReadFile(filepath.Join("..", "..", "intent-kit", "githooks", "prepare-commit-msg"))
	if err != nil {
		t.Skip("the kit's prepare-commit-msg hook isn't here: " + err.Error())
	}
	root := makeProject(t, true)
	os.WriteFile(filepath.Join(root, "intent-kit/tools/entry.py"), []byte(committingEntryStub), 0o600)
	os.MkdirAll(filepath.Join(root, "intent-kit/githooks"), 0o700)
	os.WriteFile(filepath.Join(root, "intent-kit/githooks/prepare-commit-msg"), hook, 0o755)
	os.MkdirAll(filepath.Join(root, "intent-kit/.state"), 0o700)
	os.WriteFile(filepath.Join(root, "intent-kit/.state/current-session"), []byte("latest-worker-session\n"), 0o600)
	runGit(t, root, "init", "-q")
	runGit(t, root, "config", "user.name", "Test")
	runGit(t, root, "config", "user.email", "test@example.invalid")
	runGit(t, root, "config", "core.autocrlf", "false")
	runGit(t, root, "config", "core.hooksPath", "intent-kit/githooks")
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
// current-session file names a worker's that started later.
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
	if got := headSessions(t, root); len(got) != 1 || got[0] != "steward-session" {
		t.Errorf("capture's commit has Session %v, want the steward's", got)
	}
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
