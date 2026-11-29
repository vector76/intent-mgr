package kit

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// W-ZY10's acceptance checks against the kit's own Python tools, in both layouts: on the
// same transcripts, imgr capture-session copies the same files into the record (worktree
// sessions included), notes the same author and makes the same record commits as
// capture_session.py, with the same messages for each hook event; imgr record-secrets finds,
// lists (masked), ignores and scrubs the same secrets as record_secrets.py, leaving the same
// record, history and scan state; imgr kit whoami and imgr kit record do what kit.py does.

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

// rstep is one command run by both: a Python tool and its imgr counterpart.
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

func runPyStdin(t *testing.T, py, dir string, env []string, script string, args []string, stdin string) (int, string) {
	t.Helper()
	cmd := exec.Command(py, append([]string{filepath.Join(dir, "intent-kit", "tools", script)}, args...)...)
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return code, universal([]byte(out.String())) + "|" + universal([]byte(errb.String()))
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

func TestRecordParityWithPython(t *testing.T) {
	py := findPython()
	tools := filepath.Join("..", "..", "intent-kit", "tools")
	if py == "" || !isFile(filepath.Join(tools, "capture_session.py")) || !isFile(filepath.Join(tools, "record_secrets.py")) {
		t.Skip("python and the kit's capture_session.py and record_secrets.py are needed")
	}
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
		name := "tracked"
		if separate {
			name = "separate"
		}
		t.Run(name, func(t *testing.T) {
			pyRoot, pyHome, env := kitFixture(t, separate)
			goRoot, goHome, _ := kitFixture(t, separate)
			env = withEnv(env, "GIT_AUTHOR_NAME=Rec", "GIT_AUTHOR_EMAIL=rec@example.invalid",
				"GIT_COMMITTER_NAME=Rec", "GIT_COMMITTER_EMAIL=rec@example.invalid")
			pyEnv := withEnv(env, "USERPROFILE="+pyHome, "HOME="+pyHome)
			goEnv := withEnv(env, "USERPROFILE="+goHome, "HOME="+goHome)
			for _, rh := range [][2]string{{pyRoot, pyHome}, {goRoot, goHome}} {
				root, home := rh[0], rh[1]
				cfg := filepath.Join(root, "intent-kit", "config.json")
				data, _ := os.ReadFile(cfg)
				os.WriteFile(cfg, bytes.Replace(data, []byte(`"record_commit_every": 10`), []byte(`"record_commit_every": 2`), 1), 0o600)
				sh(t, root, env, "worktree", "add", "-q", "-b", "side", root+"-wt")
				m, gone, wt := projectDirs(root, home)
				putTranscript(t, filepath.Join(m, recSidA+".jsonl"), tline("2026-11-29T10:00:00.000Z", "Start. The key is "+leakA+".")+
					tline("2026-11-29T10:01:00.000Z", "ü and more"), false)
				putTranscript(t, filepath.Join(m, recSidA, "subagents", "agent-1.jsonl"), tline("2026-11-29T10:02:00.000Z", "sub"), false)
				putTranscript(t, filepath.Join(m, recSidA, "tool-results", "r1.txt"), "tool output "+leakA+"\n", false)
				putTranscript(t, filepath.Join(gone, recSidB+".jsonl"), "{\"type\":\"summary\"}\n"+tline("2026-11-28T08:00:00.000Z", "Old worktree."), false)
				putTranscript(t, filepath.Join(wt, recSidD+".jsonl"), "no timestamp here\n", false)
			}
			if cfg, _ := os.ReadFile(filepath.Join(pyRoot, "intent-kit", "config.json")); !strings.Contains(string(cfg), `"record_commit_every": 2`) {
				t.Fatal("the fixture's config has no record_commit_every to change")
			}
			for i, s := range steps {
				if s.before != nil {
					s.before(pyRoot, pyHome)
					s.before(goRoot, goHome)
				}
				sub := func(root string, args []string) []string {
					out := make([]string, len(args))
					for j, a := range args {
						out[j] = strings.NewReplacer("REMOTE", filepath.ToSlash(root+"-remote.git"), "OTHER", filepath.ToSlash(root+"-other.git")).Replace(a)
					}
					return out
				}
				in := func(root, home string) string {
					if s.stdin == nil {
						return ""
					}
					return s.stdin(root, home)
				}
				script := map[string]string{"kit": "kit.py", "capture": "capture_session.py", "secrets": "record_secrets.py"}[s.tool]
				pc, po := runPyStdin(t, py, pyRoot, pyEnv, script, sub(pyRoot, s.args), in(pyRoot, pyHome))
				gc, gout := runGoRecordTool(goRoot, goEnv, s.tool, sub(goRoot, s.args), in(goRoot, goHome))
				po, gout = normRecord(asImgr(po), pyRoot, pyHome), normRecord(gout, goRoot, goHome)
				t.Logf("step %d %s %v: %d %s", i, s.tool, s.args, pc, po)
				if strings.Contains(po, "Find secrets that have reached the private record") {
					// a wrong command line: record_secrets.py prints its docstring, imgr its own help
					if pc != gc || !strings.Contains(gout, "imgr record-secrets:") {
						t.Errorf("step %d %v: exit %d from Python, %d from Go: %q", i, s.args, pc, gc, gout)
					}
					continue
				}
				if pc != gc || po != gout {
					t.Errorf("step %d %s %v:\nPython (%d): %q\nGo     (%d): %q", i, s.tool, s.args, pc, po, gc, gout)
				}
				for _, out := range []string{po, gout} {
					if strings.Contains(out, leakA) || strings.Contains(out, leakC) {
						t.Errorf("step %d printed a secret in full", i)
					}
				}
			}
			ps := normRecord(asImgr(recordState(t, pyRoot, pyHome, separate, env)), pyRoot, pyHome)
			raw := recordState(t, goRoot, goHome, separate, env)
			gs := normRecord(raw, goRoot, goHome)
			if ps != gs {
				t.Errorf("the records differ:\n--- Python:\n%s\n--- Go:\n%s", ps, gs)
			}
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
		})
	}
}
