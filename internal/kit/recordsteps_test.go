package kit

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// W-ZY10's acceptance checks, as golden files (golden_test.go), in both layouts: what imgr
// capture-session copies into the record (worktree sessions included), the author it notes
// and the record commits it makes, with its messages for each hook event; what imgr
// record-secrets finds, lists (masked), ignores and scrubs, and the record, history and scan
// state it leaves; what imgr kit whoami and imgr kit record do.

const (
	recSidA = "11111111-aaaa-4aaa-8aaa-000000000001" // the main checkout's, with a subagent
	recSidB = "22222222-bbbb-4bbb-8bbb-000000000002" // a worktree's that is gone
	recSidC = "33333333-cccc-4ccc-8ccc-000000000003" // the main checkout's, added later
	recSidD = "44444444-dddd-4ddd-8ddd-000000000004" // a current worktree's
	recSidE = "55555555-eeee-4eee-8eee-000000000005" // started with no name set
)

// The likely secrets in the transcripts, built at run time so no file holds one.
var (
	leakA = fakeToken()
	leakC = "Q1w2E3r4T5y6U7xx"
)

func tline(ts, text string) string {
	return `{"type":"user","timestamp":"` + ts + `","message":{"role":"user","content":` + pyJSONStr(text, false) + `}}` + "\n"
}

var fixedTime = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// putTranscript writes a transcript file with a fixed modification time (bumped by one
// second each time it changes), the same in both runs.
func putTranscript(t *testing.T, path, text string, appendTo bool) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o700)
	old, _ := os.ReadFile(path)
	if appendTo {
		text = string(old) + text
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	when := fixedTime
	if len(old) > 0 {
		when = fixedTime.Add(time.Duration(len(old)) * time.Second)
	}
	os.Chtimes(path, when, when)
}

// projectDirs are where Claude Code files a fixture's transcripts: the main checkout's folder,
// a gone worktree's and a current worktree's.
func projectDirs(root, home string) (main, gone, wt string) {
	projects := filepath.Join(home, ".claude", "projects")
	m := mangle(resolve(root))
	return filepath.Join(projects, m), filepath.Join(projects, m+"--claude-worktrees-old"),
		filepath.Join(projects, mangle(resolve(root+"-wt")))
}

// rstep is one command: imgr kit, imgr capture-session or imgr record-secrets.
type rstep struct {
	tool   string // "kit", "capture" or "secrets"
	args   []string
	stdin  func(root, home string) string
	before func(root, home string)
}

func hookJSON(event, sid string, transcript func(root, home string) string) func(root, home string) string {
	return func(root, home string) string {
		tp := ""
		if transcript != nil {
			tp = transcript(root, home)
		}
		return `{"hook_event_name": "` + event + `", "session_id": "` + sid + `", "transcript_path": ` + pyJSONStr(tp, false) + `}`
	}
}

func runGoRecordTool(dir string, env []string, tool string, args []string, stdin string) (int, string) {
	var out, errb bytes.Buffer
	var code int
	switch tool {
	case "kit":
		code = KitRun(dir, env, args, &out, &errb)
	case "capture":
		code = CaptureRun(dir, env, args, strings.NewReader(stdin), &out, &errb)
	case "secrets":
		code = SecretsRun(dir, env, args, &out, &errb)
	}
	return code, universal(out.Bytes()) + "|" + universal(errb.Bytes())
}

func normRecord(s, root, home string) string {
	for _, r := range []string{home, root} {
		for _, form := range []string{r, resolve(r)} {
			s = strings.ReplaceAll(s, mangle(form), "<MANGLED>")
		}
	}
	return normTool(s, root, home)
}

// recordState is what the steps leave: the record's files (its .git aside, but for the
// scan's state), its history and branches, the remote's history, the checkout's session
// state, the clone's name, and Claude Code's own transcripts.
func recordState(t *testing.T, root, home string, separate bool, env []string) string {
	var b strings.Builder
	kitHome := filepath.Join(root, "intent-kit")
	rec := filepath.Join(kitHome, "record")
	dump := func(base, label string, skipGit bool) {
		var files []string
		filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() && d.Name() == ".git" && skipGit {
				return filepath.SkipDir
			}
			if !d.IsDir() {
				files = append(files, p)
			}
			return nil
		})
		sort.Strings(files)
		for _, f := range files {
			rel, _ := filepath.Rel(base, f)
			data, _ := os.ReadFile(f)
			b.WriteString("-- " + label + "/" + filepath.ToSlash(rel) + ":\n" + string(data) + "\n")
		}
	}
	dump(rec, "record", true)
	state, err := os.ReadFile(filepath.Join(rec, ".git", "intent-kit-secrets.json"))
	b.WriteString("-- scan state (" + map[bool]string{true: "none", false: "file"}[err != nil] + "):\n" + string(state) + "\n")
	if isDir(filepath.Join(rec, ".git")) {
		b.WriteString(sh(t, rec, env, "log", "--all", "--format=%s%n%b", "--name-status", "--no-renames"))
		b.WriteString(sh(t, rec, env, "log", "--all", "-p", "--format=%s"))
		b.WriteString(sh(t, rec, env, "branch", "-vv", "--no-abbrev"))
		b.WriteString(sh(t, rec, env, "status", "--porcelain", "-uall"))
		cmd := exec.Command("git", "-C", rec, "remote", "-v")
		out, _ := cmd.Output()
		b.WriteString("remotes: " + string(out))
	}
	if remote := root + "-remote.git"; isDir(remote) {
		b.WriteString("remote log:\n" + sh(t, remote, env, "log", "--all", "--format=%s", "--name-status"))
	}
	dump(filepath.Join(kitHome, ".state"), "state", false)
	cmd := exec.Command("git", "-C", kitRepo(root, separate), "config", "--get", "intent-kit.name")
	out, _ := cmd.Output()
	b.WriteString("intent-kit.name=" + string(out))
	dump(filepath.Join(home, ".claude", "projects"), "projects", false)
	return b.String()
}

func TestRecordSteps(t *testing.T) {
	idA, idC := sha(leakA)[:12], sha(leakC)[:12]
	mainT := func(sid string) func(root, home string) string {
		return func(root, home string) string {
			m, _, _ := projectDirs(root, home)
			return filepath.Join(m, sid+".jsonl")
		}
	}
	steps := []rstep{
		{tool: "kit", args: []string{"whoami"}},
		{tool: "kit", args: []string{"whoami", "--set", "  "}},
		{tool: "secrets", args: nil},
		{tool: "capture", args: []string{"--all"}},
		{tool: "capture", stdin: hookJSON("SessionStart", recSidA, mainT(recSidA))},
		{tool: "kit", args: []string{"record"}},
		{tool: "kit", args: []string{"record"}},
		{tool: "capture", stdin: hookJSON("SessionStart", recSidA, mainT(recSidA))},
		{tool: "secrets", args: []string{"list"}},
		{tool: "capture", stdin: hookJSON("Stop", recSidC, mainT(recSidC)), before: func(root, home string) {
			m, _, _ := projectDirs(root, home)
			putTranscript(t, filepath.Join(m, recSidC+".jsonl"), tline("2026-11-30T09:00:00.000Z", "The db password: "+leakC+" is set."), false)
		}},
		{tool: "capture", stdin: hookJSON("Stop", recSidC, mainT(recSidC))},
		{tool: "capture", stdin: hookJSON("SessionEnd", recSidC, mainT(recSidC)), before: func(root, home string) {
			m, _, _ := projectDirs(root, home)
			putTranscript(t, filepath.Join(m, recSidC+".jsonl"), tline("2026-11-30T09:05:00.000Z", "Bye."), true)
		}},
		{tool: "capture", stdin: func(string, string) string { return "not json" }},
		{tool: "capture", stdin: func(string, string) string { return "[1, 2]" }},
		{tool: "capture", stdin: hookJSON("Stop", recSidD, nil)}, // no transcript_path: found by its id, in the worktree's folder
		{tool: "capture", args: []string{"--all", "--commit"}, before: func(root, home string) {
			m, _, _ := projectDirs(root, home)
			putTranscript(t, filepath.Join(m, recSidA+".jsonl"), tline("2026-11-29T10:10:00.000Z", "More words."), true)
			putTranscript(t, filepath.Join(m, recSidA, "subagents", "agent-1.jsonl"), tline("2026-11-29T10:11:00.000Z", "sub more"), true)
		}},
		{tool: "secrets", args: nil},
		{tool: "secrets", args: []string{"scan"}},
		{tool: "secrets", args: []string{"scan", "--full"}},
		{tool: "secrets", args: []string{"ignore", "zz"}},
		{tool: "secrets", args: []string{"bogus"}},
		{tool: "secrets", args: []string{"scrub", "--sources"}},
		{tool: "secrets", args: []string{"scrub", idA, "--sources"}},
		{tool: "secrets", args: nil},
		{tool: "capture", args: []string{"--all", "--commit"}, before: func(root, home string) {
			m, _, _ := projectDirs(root, home)
			putTranscript(t, filepath.Join(m, recSidA+".jsonl"), tline("2026-11-29T10:20:00.000Z", "Again "+leakA+"."), true)
		}},
		{tool: "kit", args: []string{"whoami", "--set", " Some One "}},
		{tool: "kit", args: []string{"whoami"}},
		{tool: "capture", stdin: hookJSON("SessionStart", recSidE, mainT(recSidE)), before: func(root, home string) {
			m, _, _ := projectDirs(root, home)
			putTranscript(t, filepath.Join(m, recSidE+".jsonl"), tline("2026-12-01T08:00:00.000Z", "Hello."), false)
			cmd := exec.Command("git", "-C", root, "config", "--unset", "intent-kit.name")
			if isDir(filepath.Join(root, "intent-kit", ".git")) {
				cmd = exec.Command("git", "-C", filepath.Join(root, "intent-kit"), "config", "--unset", "intent-kit.name")
			}
			cmd.Run()
		}},
		{tool: "kit", args: []string{"whoami"}, before: func(root, home string) {
			wfile(home, ".claude.json", `{"oauthAccount": {"displayName": "dee@example.invalid", "fullName": "Dee Ess"}}`)
		}},
		{tool: "kit", args: []string{"record", "--remote", "REMOTE"}, before: func(root, home string) {
			sh(t, filepath.Dir(root), nil, "init", "-q", "--bare", "-b", "main", root+"-remote.git")
		}},
		{tool: "kit", args: []string{"record", "--remote", "OTHER"}},
		{tool: "kit", args: []string{"record", "--remote", "REMOTE"}},
		{tool: "secrets", args: []string{"ignore", idC}},
		{tool: "secrets", args: nil},
	}

	for _, separate := range []bool{false, true} {
		t.Run(layoutName(separate), func(t *testing.T) {
			root, home, env := kitFixture(t, separate)
			env = withEnv(env, "GIT_AUTHOR_NAME=Rec", "GIT_AUTHOR_EMAIL=rec@example.invalid",
				"GIT_COMMITTER_NAME=Rec", "GIT_COMMITTER_EMAIL=rec@example.invalid")
			cfg := filepath.Join(root, "intent-kit", "config.json")
			data, _ := os.ReadFile(cfg)
			if !bytes.Contains(data, []byte(`"record_commit_every": 10`)) {
				t.Fatal("the fixture's config has no record_commit_every to change")
			}
			os.WriteFile(cfg, bytes.Replace(data, []byte(`"record_commit_every": 10`), []byte(`"record_commit_every": 2`), 1), 0o600)
			sh(t, root, env, "worktree", "add", "-q", "-b", "side", root+"-wt")
			m, gone, wt := projectDirs(root, home)
			putTranscript(t, filepath.Join(m, recSidA+".jsonl"), tline("2026-11-29T10:00:00.000Z", "Start. The key is "+leakA+".")+
				tline("2026-11-29T10:01:00.000Z", "ü and more"), false)
			putTranscript(t, filepath.Join(m, recSidA, "subagents", "agent-1.jsonl"), tline("2026-11-29T10:02:00.000Z", "sub"), false)
			putTranscript(t, filepath.Join(m, recSidA, "tool-results", "r1.txt"), "tool output "+leakA+"\n", false)
			putTranscript(t, filepath.Join(gone, recSidB+".jsonl"), "{\"type\":\"summary\"}\n"+tline("2026-11-28T08:00:00.000Z", "Old worktree."), false)
			putTranscript(t, filepath.Join(wt, recSidD+".jsonl"), "no timestamp here\n", false)
			var b strings.Builder
			for i, s := range steps {
				if s.before != nil {
					s.before(root, home)
				}
				args := make([]string, len(s.args))
				for j, a := range s.args {
					args[j] = strings.NewReplacer("REMOTE", filepath.ToSlash(root+"-remote.git"), "OTHER", filepath.ToSlash(root+"-other.git")).Replace(a)
				}
				in := ""
				if s.stdin != nil {
					in = s.stdin(root, home)
				}
				code, out := runGoRecordTool(root, env, s.tool, args, in)
				if strings.Contains(out, leakA) || strings.Contains(out, leakC) {
					t.Errorf("step %d printed a secret in full", i)
				}
				fmt.Fprintf(&b, "== step %d: %s %s: exit %d\n%s\n", i, s.tool, strings.Join(s.args, " "), code, normRecord(out, root, home))
			}
			raw := recordState(t, root, home, separate, env)
			b.WriteString("== left behind\n" + normRecord(raw, root, home))
			// what the steps were meant to show is there: worktree sessions, authors, the commits, the scrub
			for _, want := range []string{"record/sessions/2026-11-29_" + recSidA + ".author:\nOwner\n",
				"record/sessions/2026-11-28_" + recSidB + ".jsonl", "record/sessions/undated_" + recSidD + ".jsonl",
				"record/sessions/2026-11-29_" + recSidA + "/subagents/agent-1.jsonl", "session " + recSidC + ": turn 2",
				"session " + recSidC + "\n", "Redact 1 secret(s)", "[REDACTED:" + idA + "]"} {
				if !strings.Contains(raw, want) {
					t.Errorf("the record lacks %q", want)
				}
			}
			// the record and its history (the secret came back afterwards in Claude Code's own
			// transcript, which the record's copy redacts as it is copied)
			if rec, _, _ := strings.Cut(raw, "intent-kit.name="); strings.Contains(rec, leakA) {
				t.Errorf("the scrubbed secret is still in the record or its history")
			}
			golden(t, t.Name(), b.String())
		})
	}
}
