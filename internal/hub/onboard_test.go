package hub

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"intent-mgr/internal/kit"
)

// onboardEnv is the environment imgr init runs in for these tests: no hub, no session, a home
// of its own, and a git identity for its commits.
func onboardEnv(t *testing.T) []string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is needed")
	}
	home := t.TempDir()
	var env []string
	for _, kv := range os.Environ() {
		u := strings.ToUpper(kv)
		if strings.HasPrefix(u, "CLAUDE_CODE_") || strings.HasPrefix(u, "IMGR_") || strings.HasPrefix(u, "HOME=") ||
			strings.HasPrefix(u, "USERPROFILE=") || strings.HasPrefix(u, "XDG_CONFIG_HOME=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "HOME="+home, "USERPROFILE="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid")
}

func onbGit(t *testing.T, env []string, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// stewardInit runs imgr init in the project as its steward would: the guard's check first,
// then init itself.
func stewardInit(t *testing.T, env []string, root string, args ...string) string {
	t.Helper()
	if why := kit.InitStewardRefusal(args, root, root); why != "" {
		t.Fatalf("the steward was refused imgr init in a project with no kit: %s", why)
	}
	var out, errs bytes.Buffer
	if code := kit.InitRun(root, env, args, &out, &errs); code != 0 {
		t.Fatalf("imgr init failed (%d):\n%s%s", code, out.String(), errs.String())
	}
	return out.String()
}

func (th *testHub) chatWait(project, text string) string {
	th.t.Helper()
	id := strings.Fields(th.must("POST", "/v1/chat", map[string]any{"project": project, "text": text}))[0]
	th.waitReply(id)
	return id
}

func (th *testHub) stewardName(project string) string {
	th.mu.Lock()
	defer th.mu.Unlock()
	return th.st.steward(th.st.project(project).ID).Name
}

// lastMessage is the newest message the fake claude was sent of this kind.
func (th *testHub) lastMessage(kind string) string {
	ents, _ := os.ReadDir(th.out)
	last := ""
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), kind) && e.Name() > last {
			last = e.Name()
		}
	}
	if last == "" {
		return ""
	}
	data, _ := os.ReadFile(filepath.Join(th.out, last))
	return string(data)
}

// Onboarding a project from its steward chat (R-39RH, D-43CR), for an empty folder and for an
// existing repository with a commit: the steward's first turn carries the onboarding guide;
// init, run as the steward runs it, leaves a committed kit whose check passes; the owner's setup
// answer is cited in the config by its M- ID and can't become intent; words said before the
// kit existed become its first intent entry, exactly; and the next turn brings the usual
// instructions.
func TestOnboardFromStewardChat(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "empty folder"
		if existing {
			name = "existing repository"
		}
		t.Run(name, func(t *testing.T) {
			env := onboardEnv(t)
			th := newTestHub(t, "noreport")
			root := t.TempDir()
			if existing {
				onbGit(t, env, root, "init", "-q", "-b", "main")
				os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644)
				onbGit(t, env, root, "add", "-A")
				onbGit(t, env, root, "commit", "-q", "-m", "code")
			}
			if out := th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"}); !strings.Contains(out, "set it up from the chat") {
				t.Errorf("adding a project with no kit doesn't say the steward can set it up: %s", out)
			}

			// 1: the steward's first turn has the onboarding brief and the guide.
			braindump := th.chatWait("notes", "It's a notes tool: quick capture, found again by tags.")
			first := th.lastMessage("steward-start")
			for _, want := range []string{"This project has no intent-kit yet", "Offer it.", "--dry-run",
				"Change nothing in the folder until the owner says yes", "imgr cite-setup", "# Onboarding a project"} {
				if !strings.Contains(first, want) {
					t.Errorf("the first turn of a steward with no kit lacks %q", want)
				}
			}
			answer := th.chatWait("notes", "Keep it confidential.")

			// 2: a dry run changes nothing.
			before, _ := os.ReadDir(root)
			stewardInit(t, env, root, "--name", "notes", "--me", "Owner", "--commit", "--dry-run")
			if after, _ := os.ReadDir(root); len(after) != len(before) || hasKit(root) {
				t.Fatal("the dry run changed the folder")
			}
			if c, _ := th.Capture(th.stewardName("notes"), []string{braindump}, nil, "too-soon", nil); !strings.Contains(c, "hub only") {
				t.Errorf("capture before the kit exists: %s", c)
			}

			// 3: init, committed, check passes.
			out := stewardInit(t, env, root, "--name", "notes", "--me", "Owner", "--commit")
			if !strings.Contains(out, "kit: check passed") {
				t.Errorf("init's check didn't pass:\n%s", out)
			}
			if st := onbGit(t, env, root, "status", "--porcelain", "--", "intent-kit", "CLAUDE.md", ".claude"); st != "" {
				t.Errorf("setup files left uncommitted:\n%s", st)
			}
			want := "1"
			if existing {
				want = "2"
			}
			if n := onbGit(t, env, root, "rev-list", "--count", "HEAD"); n != want {
				t.Errorf("%s commits after onboarding, want %s", n, want)
			}
			// 6: with the kit there, the steward may not run init again.
			if why := kit.InitStewardRefusal([]string{"--name", "notes"}, root, root); why == "" {
				t.Error("a steward may run imgr init in a project that has a kit")
			}

			// 4: the setup answer is cited by its M- ID, and isn't intent.
			steward := th.stewardName("notes")
			if _, err := th.CiteSetup(steward, []string{answer}, []string{"visibility"}); err != nil {
				t.Fatal(err)
			}
			cfg, _ := os.ReadFile(filepath.Join(root, "intent-kit", "config.json"))
			if !strings.Contains(string(cfg), `"hub_message": "`+answer+`"`) {
				t.Errorf("config.json doesn't cite %s:\n%s", answer, cfg)
			}
			if _, err := th.Capture(steward, []string{answer}, nil, "visibility", nil); err == nil {
				t.Error("a setup answer was captured as intent")
			}

			// 5: the words said before the kit existed become its first intent entry, exactly.
			got, err := th.Capture(steward, []string{braindump}, nil, "first-braindump", nil)
			if err != nil {
				t.Fatal(err)
			}
			ents, _ := filepath.Glob(filepath.Join(root, "intent-kit", "intent", "log", "I-*-first-braindump.md"))
			if len(ents) != 1 {
				t.Fatalf("no intent entry after capture (%s)", got)
			}
			entry, _ := os.ReadFile(ents[0])
			if !strings.Contains(string(entry), "It's a notes tool: quick capture, found again by tags.\n") {
				t.Errorf("the entry doesn't hold the owner's words:\n%s", entry)
			}
			id := strings.SplitN(filepath.Base(ents[0]), "-", 3)
			eid := id[0] + "-" + id[1]
			os.WriteFile(filepath.Join(root, "intent-kit", "intent", "vision.md"), []byte("# notes\n\nA notes tool, found again by tags ("+eid+").\n"), 0o644)
			if _, err := th.CommitDocs(steward, "Vision and config from onboarding"); err != nil {
				t.Fatal(err)
			}
			if st := onbGit(t, env, root, "status", "--porcelain", "--", "intent-kit"); st != "" {
				t.Errorf("left uncommitted after commit-docs:\n%s", st)
			}
			if log := onbGit(t, env, root, "log", "-1", "--format=%s"); !strings.Contains(log, eid) {
				t.Errorf("commit-docs' commit doesn't name %s: %s", eid, log)
			}

			// 7: the next turn brings the usual instructions, once.
			th.chatWait("notes", "What next?")
			next := th.lastMessage("steward-resume")
			if !strings.Contains(next, "The project now has an intent-kit") || strings.Contains(next, "This project has no intent-kit yet") ||
				!strings.Contains(next, "Capture the owner's intent, exactly.") {
				t.Errorf("the turn after onboarding doesn't bring the usual instructions:\n%.600s", next)
			}
			time.Sleep(10 * time.Millisecond) // a later file name
			th.chatWait("notes", "Thanks.")
			if again := th.lastMessage("steward-resume"); strings.Contains(again, "The project now has an intent-kit") {
				t.Error("the usual instructions came again on a later turn")
			}
		})
	}
}

// A project with a kit gets no onboarding brief, and the steward may not run imgr init there,
// nor in a folder other than its own (R-39RH).
func TestStewardInitOnlyWithoutKit(t *testing.T) {
	withKit := makeProject(t, true)
	if p := StewardPacket(&Project{Name: "notes", Path: withKit}, "steward-notes"); strings.Contains(p, "no intent-kit yet") {
		t.Error("a project with a kit got the onboarding brief")
	}
	if why := kit.InitStewardRefusal([]string{"--name", "x"}, withKit, withKit); why == "" {
		t.Error("init allowed in a project with a kit")
	}
	empty, other := t.TempDir(), t.TempDir()
	if why := kit.InitStewardRefusal([]string{"--name", "x"}, empty, empty); why != "" {
		t.Errorf("init refused in its own project with no kit: %s", why)
	}
	if why := kit.InitStewardRefusal([]string{other, "--name", "x"}, empty, empty); why == "" {
		t.Error("init allowed in another folder")
	}
	if why := kit.InitStewardRefusal([]string{"--name", "x", "--kit-dir", "record"}, empty, empty); why == "" {
		t.Error("init allowed with a kit folder the hub wouldn't find")
	}
	if why := kit.InitStewardRefusal([]string{"--name", "x"}, empty, ""); why == "" {
		t.Error("init allowed with no project named")
	}
}
