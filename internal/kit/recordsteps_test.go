package kit

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// W-ZY10's acceptance checks, checked step by step, in both layouts: what imgr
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

// rctx is what a step's check sees: the step's exit code and output, and the fixture.
type rctx struct {
	t               *testing.T
	code            int
	out, errs       string
	root, home, rec string
	separate        bool
}

func (c rctx) exit(want int) {
	c.t.Helper()
	if c.code != want {
		c.t.Errorf("exit %d, want %d\nout: %s\nerr: %s", c.code, want, c.out, c.errs)
	}
}

// has checks that the output ("out" or "err") holds each part.
func (c rctx) has(stream string, parts ...string) {
	c.t.Helper()
	s := c.out
	if stream == "err" {
		s = c.errs
	}
	for _, p := range parts {
		if !strings.Contains(s, p) {
			c.t.Errorf("%s lacks %q:\n%s", stream, p, s)
		}
	}
}

func (c rctx) empty(stream string) {
	c.t.Helper()
	s := c.out
	if stream == "err" {
		s = c.errs
	}
	if s != "" {
		c.t.Errorf("%s should be empty: %q", stream, s)
	}
}

// subjects are the record repository's commit subjects, newest first.
func (c rctx) subjects() []string {
	c.t.Helper()
	if !isDir(filepath.Join(c.rec, ".git")) {
		return nil
	}
	s := gitOut(c.t, c.rec, "log", "--format=%s")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// commits checks the record's history, newest first, is exactly want.
func (c rctx) commits(want ...string) {
	c.t.Helper()
	if got := c.subjects(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		c.t.Errorf("the record's commits are %q, want %q", got, want)
	}
}

// newest checks the record's newest commit has this subject and is n commits from the start.
func (c rctx) newest(subject string, n int) {
	c.t.Helper()
	if s := c.subjects(); len(s) != n || s[0] != subject {
		c.t.Errorf("the record's commits are %q, want %d with %q newest", s, n, subject)
	}
}

// changed is what the record's newest commit adds (A) or changes (M), one "A path" per line.
func (c rctx) changed() string {
	c.t.Helper()
	return strings.ReplaceAll(gitOut(c.t, c.rec, "show", "--format=", "--name-status", "--no-renames", "HEAD"), "\t", " ")
}

func (c rctx) file(rel string) string {
	c.t.Helper()
	data, err := os.ReadFile(filepath.Join(c.rec, filepath.FromSlash(rel)))
	if err != nil {
		c.t.Errorf("the record has no %s", rel)
	}
	return string(data)
}

func (c rctx) noFile(rel string) {
	c.t.Helper()
	if _, err := os.Stat(filepath.Join(c.rec, filepath.FromSlash(rel))); err == nil {
		c.t.Errorf("the record has %s, and shouldn't", rel)
	}
}

// state is a file of the checkout's session state (intent-kit/.state), trimmed.
func (c rctx) state(rel string) string {
	data, _ := os.ReadFile(filepath.Join(c.root, "intent-kit", ".state", filepath.FromSlash(rel)))
	return strings.TrimSpace(string(data))
}

// clean checks the record has nothing uncommitted.
func (c rctx) clean() {
	c.t.Helper()
	if st := gitOut(c.t, c.rec, "status", "--porcelain", "-uall"); st != "" {
		c.t.Errorf("the record has uncommitted changes: %q", st)
	}
}

// listed checks the secrets list shows exactly these findings, each on a line with its ID,
// kind, masked preview and the files it is in.
func (c rctx) listed(findings ...[]string) {
	c.t.Helper()
	c.has("out", fmt.Sprintf("%d possible secret(s) in the record (masked):", len(findings)),
		"Ask the owner: scrub ID ... (rewrites the record's history) or ignore ID ... (not a secret).")
	for _, f := range findings {
		var line string
		for _, l := range strings.Split(c.out, "\n") {
			if strings.HasPrefix(strings.TrimSpace(l), f[0]+" ") {
				line = l
			}
		}
		for _, part := range f[1:] {
			if !strings.Contains(line, part) {
				c.t.Errorf("the list's line for %s lacks %q:\n%s", f[0], part, c.out)
			}
		}
	}
	if n := strings.Count(c.out, "\n  "); n != len(findings) {
		c.t.Errorf("the list has %d finding line(s), want %d:\n%s", n, len(findings), c.out)
	}
}

func TestRecordSteps(t *testing.T) {
	idA, idC := sha(leakA)[:12], sha(leakC)[:12]
	nameA, nameB := "sessions/2026-11-29_"+recSidA, "sessions/2026-11-28_"+recSidB
	nameC, nameD, nameE := "sessions/2026-11-30_"+recSidC, "sessions/undated_"+recSidD, "sessions/2026-12-01_"+recSidE
	tokenA := []string{idA, "GitHub token", "ghp_... (44 chars)", nameA + ".jsonl, " + nameA + "/tool-results/r1.txt"}
	passC := []string{idC, "assigned secret", "Q1w2... (16 chars)", nameC + ".jsonl"}
	usage := []string{"imgr record-secrets: find secrets that have reached the private record",
		"imgr record-secrets scrub ID [ID ...] [--sources]", "never in full"}
	notRecorded := "intent-kit/record/ is not set up as its own git repository (in the main checkout: imgr kit record [--remote <private url>])"
	openSecrets := "intent-kit: the private record holds 1 possible secret(s) that haven't been dealt with. Tell the owner. " +
		"`imgr record-secrets` lists them, masked."
	mainT := func(sid string) func(root, home string) string {
		return func(root, home string) string {
			m, _, _ := projectDirs(root, home)
			return filepath.Join(m, sid+".jsonl")
		}
	}
	type cstep struct {
		rstep
		check func(c rctx)
	}
	steps := []cstep{
		// 0-1: whoami with a name set, and a blank name refused
		{rstep{tool: "kit", args: []string{"whoami"}}, func(c rctx) {
			c.exit(0)
			c.has("out", "kit: this clone records sessions and intent as Owner's")
		}},
		{rstep{tool: "kit", args: []string{"whoami", "--set", "  "}}, func(c rctx) {
			c.exit(1)
			c.has("err", "kit: a name is one line of text")
			if got := gitOut(c.t, kitRepo(c.root, c.separate), "config", "--get", "intent-kit.name"); got != "Owner" {
				c.t.Errorf("a refused name changed the clone's name to %q", got)
			}
		}},
		// 2-4: before the record is set up, the list, a sweep and a hook say so and copy nothing
		{rstep{tool: "secrets"}, func(c rctx) {
			c.exit(1)
			c.has("err", "record_secrets: ", filepath.Join("intent-kit", "record")+" isn't set up (imgr kit record)")
		}},
		{rstep{tool: "capture", args: []string{"--all"}}, func(c rctx) {
			c.exit(1)
			c.has("err", "capture_session: FAILED: "+notRecorded+"; nothing copied. Run imgr kit check.")
			if isDir(filepath.Join(c.rec, "sessions")) {
				c.t.Error("a sweep with no record copied sessions")
			}
		}},
		{rstep{tool: "capture", stdin: hookJSON("SessionStart", recSidA, mainT(recSidA))}, func(c rctx) {
			c.exit(0) // a hook never stops the session
			c.has("out", "intent-kit WARNING: this session is NOT being recorded: "+notRecorded, "Tell the owner")
			if isDir(filepath.Join(c.rec, "sessions")) {
				c.t.Error("a hook with no record copied sessions")
			}
		}},
		// 5-6: imgr kit record sets the record up as its own repository, once
		{rstep{tool: "kit", args: []string{"record"}}, func(c rctx) {
			c.exit(0)
			c.has("out", "kit: record/ is now its own git repository")
			c.commits("Start the private record")
			if ch := c.changed(); ch != "A .gitattributes\nA README.md" {
				c.t.Errorf("the record's first commit holds %q", ch)
			}
			if attrs := c.file(".gitattributes"); !strings.Contains(attrs, "transcript-dirs.txt merge=union") ||
				!strings.Contains(attrs, "redactions.txt merge=union") || !strings.Contains(attrs, "secrets-ignored.txt merge=union") {
				c.t.Errorf(".gitattributes: %q", attrs)
			}
			if !strings.Contains(c.file("README.md"), "Never publish it.") {
				c.t.Error("the record's README doesn't say it's private")
			}
		}},
		{rstep{tool: "kit", args: []string{"record"}}, func(c rctx) {
			c.exit(0)
			c.empty("out")
			c.empty("err")
			c.commits("Start the private record")
		}},
		// 7: the session start copies every session of the project (worktrees', gone or not),
		// notes their author, commits in the record, and reports the open secret
		{rstep{tool: "capture", stdin: hookJSON("SessionStart", recSidA, mainT(recSidA))}, func(c rctx) {
			c.exit(0)
			c.has("out", openSecrets)
			if strings.Contains(c.out, "NOT being recorded") {
				c.t.Error("still says the session isn't recorded")
			}
			c.commits("sync at start of session "+recSidA, "Start the private record")
			ch := c.changed()
			for _, w := range []string{nameB + ".author", nameB + ".jsonl", nameA + ".author", nameA + ".jsonl",
				nameA + "/subagents/agent-1.jsonl", nameA + "/tool-results/r1.txt", nameD + ".author", nameD + ".jsonl", "transcript-dirs.txt"} {
				if !strings.Contains(ch+"\n", "A "+w+"\n") {
					c.t.Errorf("the start's commit lacks %s: %q", w, ch)
				}
			}
			for _, a := range []string{nameA, nameB, nameD} {
				if got := c.file(a + ".author"); got != "Owner\n" {
					c.t.Errorf("%s.author: %q", a, got)
				}
			}
			if got := c.file(nameD + ".jsonl"); got != "no timestamp here\n" {
				c.t.Errorf("the undated session's copy: %q", got)
			}
			if got := c.file(nameB + ".jsonl"); !strings.Contains(got, `{"type":"summary"}`) || !strings.Contains(got, "Old worktree.") {
				c.t.Errorf("the gone worktree's session wasn't copied whole: %q", got)
			}
			if !strings.Contains(c.file(nameA+"/subagents/agent-1.jsonl"), `"content":"sub"`) {
				c.t.Error("the subagent's transcript wasn't copied")
			}
			if !strings.Contains(c.file(nameA+".jsonl"), "ü and more") {
				c.t.Error("the copy lost text")
			}
			if strings.TrimSpace(c.file("transcript-dirs.txt")) == "" {
				c.t.Error("transcript-dirs.txt names no folder")
			}
			if got := c.state("current-session"); got != recSidA {
				c.t.Errorf("current-session: %q", got)
			}
			c.clean()
		}},
		// 8
		{rstep{tool: "secrets", args: []string{"list"}}, func(c rctx) {
			c.exit(0)
			c.listed(tokenA)
		}},
		// 9-10: Stop copies at once and commits every second turn (record_commit_every 2); a
		// new secret is reported to the person as a systemMessage, once
		{rstep{tool: "capture", stdin: hookJSON("Stop", recSidC, mainT(recSidC)), before: func(root, home string) {
			m, _, _ := projectDirs(root, home)
			putTranscript(t, filepath.Join(m, recSidC+".jsonl"), tline("2026-11-30T09:00:00.000Z", "The db password: "+leakC+" is set."), false)
		}}, func(c rctx) {
			c.exit(0)
			c.has("out", `{"systemMessage": "intent-kit: 1 possible secret(s) just reached the private record. `+
				"`imgr record-secrets` lists them, masked; ask the agent to scrub or ignore them.\"}")
			c.commits("sync at start of session "+recSidA, "Start the private record")
			if got := c.file(nameC + ".author"); got != "Owner\n" {
				c.t.Errorf("C's author: %q", got)
			}
			if !strings.Contains(c.file(nameC+".jsonl"), "The db password: ") {
				c.t.Error("C's transcript wasn't copied")
			}
			if got := c.state("record-turns/" + recSidC); got != "1" {
				c.t.Errorf("C's turns: %q", got)
			}
		}},
		{rstep{tool: "capture", stdin: hookJSON("Stop", recSidC, mainT(recSidC))}, func(c rctx) {
			c.exit(0)
			c.empty("out")
			c.commits("session "+recSidC+": turn 2", "sync at start of session "+recSidA, "Start the private record")
			if ch := c.changed(); ch != "A "+nameC+".author\nA "+nameC+".jsonl" {
				c.t.Errorf("turn 2's commit holds %q", ch)
			}
			if got := c.state("record-turns/" + recSidC); got != "2" {
				c.t.Errorf("C's turns: %q", got)
			}
			c.clean()
		}},
		// 11: SessionEnd copies the rest and commits it
		{rstep{tool: "capture", stdin: hookJSON("SessionEnd", recSidC, mainT(recSidC)), before: func(root, home string) {
			m, _, _ := projectDirs(root, home)
			putTranscript(t, filepath.Join(m, recSidC+".jsonl"), tline("2026-11-30T09:05:00.000Z", "Bye."), true)
		}}, func(c rctx) {
			c.exit(0)
			c.empty("out")
			c.empty("err")
			c.commits("session "+recSidC, "session "+recSidC+": turn 2", "sync at start of session "+recSidA, "Start the private record")
			if ch := c.changed(); ch != "M "+nameC+".jsonl" {
				c.t.Errorf("the end's commit holds %q", ch)
			}
			if !strings.Contains(c.file(nameC+".jsonl"), "Bye.") {
				c.t.Error("the end wasn't copied")
			}
			c.clean()
		}},
		// 12-13: a hook's input that isn't JSON, or isn't an object: nothing is done, and the
		// session goes on
		{rstep{tool: "capture", stdin: func(string, string) string { return "not json" }}, func(c rctx) {
			c.exit(0)
			c.empty("out")
			c.empty("err")
			c.newest("session "+recSidC, 4)
		}},
		{rstep{tool: "capture", stdin: func(string, string) string { return "[1, 2]" }}, func(c rctx) {
			c.exit(0)
			c.empty("out")
			c.has("err", "capture_session: ")
			c.newest("session "+recSidC, 4)
		}},
		// 14: no transcript_path: the session is found by its id, in the worktree's folder
		{rstep{tool: "capture", stdin: hookJSON("Stop", recSidD, nil)}, func(c rctx) {
			c.exit(0)
			c.empty("out")
			c.empty("err")
			if got := c.state("record-turns/" + recSidD); got != "1" {
				c.t.Errorf("D's turns: %q (the session wasn't found by its id)", got)
			}
			if got := c.file(nameD + ".jsonl"); got != "no timestamp here\n" {
				c.t.Errorf("D's copy: %q", got)
			}
		}},
		// 15: a sweep with --commit: what changed since, subagents included, in one commit
		{rstep{tool: "capture", args: []string{"--all", "--commit"}, before: func(root, home string) {
			m, _, _ := projectDirs(root, home)
			putTranscript(t, filepath.Join(m, recSidA+".jsonl"), tline("2026-11-29T10:10:00.000Z", "More words."), true)
			putTranscript(t, filepath.Join(m, recSidA, "subagents", "agent-1.jsonl"), tline("2026-11-29T10:11:00.000Z", "sub more"), true)
		}}, func(c rctx) {
			c.exit(0)
			c.has("out", "capture_session: synced 4 session(s) into ", filepath.Join("intent-kit", "record", "sessions"))
			c.newest("sync 4 session(s)", 5)
			if ch := c.changed(); ch != "M "+nameA+".jsonl\nM "+nameA+"/subagents/agent-1.jsonl" {
				c.t.Errorf("the sweep's commit holds %q", ch)
			}
			if !strings.Contains(c.file(nameA+"/subagents/agent-1.jsonl"), "sub more") {
				c.t.Error("the subagent's new text wasn't copied")
			}
			c.clean()
		}},
		// 16-18: the list, a scan and a full scan: both secrets, masked, with their files
		{rstep{tool: "secrets"}, func(c rctx) { c.exit(0); c.listed(tokenA, passC) }},
		{rstep{tool: "secrets", args: []string{"scan"}}, func(c rctx) { c.exit(0); c.listed(tokenA, passC) }},
		{rstep{tool: "secrets", args: []string{"scan", "--full"}}, func(c rctx) {
			c.exit(0)
			c.listed(tokenA, passC)
			data, err := os.ReadFile(filepath.Join(c.rec, ".git", "intent-kit-secrets.json"))
			if err != nil {
				c.t.Fatal("no scan state in the record's .git")
			}
			st := string(data)
			for _, w := range []string{`"scanned"`, `"found"`, sha(leakA), sha(leakC), `"kind": "GitHub token"`,
				`"preview": "ghp_... (44 chars)"`, `"kind": "assigned secret"`, `"preview": "Q1w2... (16 chars)"`, nameC + ".jsonl"} {
				if !strings.Contains(st, w) {
					c.t.Errorf("the scan state lacks %q", w)
				}
			}
			if strings.Contains(st, leakA) || strings.Contains(st, leakC) {
				c.t.Error("the scan state holds a secret in full")
			}
		}},
		// 19-21: refusals: an ID that matches nothing, an unknown command, a scrub with no ID
		{rstep{tool: "secrets", args: []string{"ignore", "zz"}}, func(c rctx) {
			c.exit(1)
			c.has("err", "record_secrets: 'zz' matches 0 findings; use the ID from the list")
			c.noFile("secrets-ignored.txt")
		}},
		{rstep{tool: "secrets", args: []string{"bogus"}}, func(c rctx) { c.exit(1); c.has("err", usage...) }},
		{rstep{tool: "secrets", args: []string{"scrub", "--sources"}}, func(c rctx) {
			c.exit(1)
			c.has("err", usage...)
			c.newest("sync 4 session(s)", 5)
			c.noFile("redactions.txt")
		}},
		// 22: scrub redacts the secret from the record's files, from every commit of its
		// history, and (--sources) from Claude Code's own transcripts
		{rstep{tool: "secrets", args: []string{"scrub", idA, "--sources"}}, func(c rctx) {
			c.exit(0)
			c.has("out", "record_secrets: scrubbed 1 secret(s); 4 commit(s) of the record rewritten",
				"record_secrets: redacted 2 of Claude Code's own transcript file(s)",
				"record_secrets: scrubbing doesn't undo exposure. If a secret was real, revoke or change it.")
			c.commits("Redact 1 secret(s)", "sync 4 session(s)", "session "+recSidC, "session "+recSidC+": turn 2",
				"sync at start of session "+recSidA, "Start the private record")
			if ch := c.changed(); ch != "A redactions.txt" {
				c.t.Errorf("the redaction's commit holds %q", ch)
			}
			if got := c.file("redactions.txt"); got != sha(leakA)+"\n" {
				c.t.Errorf("redactions.txt: %q", got)
			}
			red := "[REDACTED:" + idA + "]"
			// the scrub resets the record's checkout to the rewritten history, so git's own
			// core.autocrlf (system-wide on some Windows machines) decides this file's line ends
			if got := universal([]byte(c.file(nameA + "/tool-results/r1.txt"))); got != "tool output "+red+"\n" {
				c.t.Errorf("r1.txt: %q", got)
			}
			if !strings.Contains(c.file(nameA+".jsonl"), "Start. The key is "+red+".") {
				c.t.Error("A's copy isn't redacted")
			}
			if h := gitOut(c.t, c.rec, "log", "--all", "-p", "--format=%s"); strings.Contains(h, leakA) {
				c.t.Error("the record's history still holds the scrubbed secret")
			}
			m, _, _ := projectDirs(c.root, c.home)
			for _, f := range []string{recSidA + ".jsonl", filepath.Join(recSidA, "tool-results", "r1.txt")} {
				data, _ := os.ReadFile(filepath.Join(m, f))
				if strings.Contains(string(data), leakA) || !strings.Contains(string(data), red) {
					c.t.Errorf("Claude Code's own %s isn't redacted: %q", f, data)
				}
			}
			c.clean()
		}},
		// 23
		{rstep{tool: "secrets"}, func(c rctx) { c.exit(0); c.listed(passC) }},
		// 24: the secret comes back in Claude Code's transcript; the record's copy redacts it
		{rstep{tool: "capture", args: []string{"--all", "--commit"}, before: func(root, home string) {
			m, _, _ := projectDirs(root, home)
			putTranscript(t, filepath.Join(m, recSidA+".jsonl"), tline("2026-11-29T10:20:00.000Z", "Again "+leakA+"."), true)
		}}, func(c rctx) {
			c.exit(0)
			c.has("out", "capture_session: synced 4 session(s) into ")
			c.newest("sync 4 session(s)", 7)
			if ch := c.changed(); ch != "M "+nameA+".jsonl" {
				c.t.Errorf("the sweep's commit holds %q", ch)
			}
			if !strings.Contains(c.file(nameA+".jsonl"), "Again [REDACTED:"+idA+"].") {
				c.t.Error("the returning secret wasn't redacted in the copy")
			}
			c.clean()
		}},
		// 25-26: a name is set trimmed, in the clone's git config, not committed
		{rstep{tool: "kit", args: []string{"whoami", "--set", " Some One "}}, func(c rctx) {
			c.exit(0)
			c.has("out", "kit: sessions and intent in this clone are now recorded as Some One's (kept in its git config; not committed)")
			if got := gitOut(c.t, kitRepo(c.root, c.separate), "config", "--get", "intent-kit.name"); got != "Some One" {
				c.t.Errorf("intent-kit.name = %q", got)
			}
		}},
		{rstep{tool: "kit", args: []string{"whoami"}}, func(c rctx) {
			c.exit(0)
			c.has("out", "kit: this clone records sessions and intent as Some One's")
		}},
		// 27: no name: the session start asks for one, suggesting git's user name, and the new
		// session is copied with no author noted
		{rstep{tool: "capture", stdin: hookJSON("SessionStart", recSidE, mainT(recSidE)), before: func(root, home string) {
			m, _, _ := projectDirs(root, home)
			putTranscript(t, filepath.Join(m, recSidE+".jsonl"), tline("2026-12-01T08:00:00.000Z", "Hello."), false)
			cmd := exec.Command("git", "-C", root, "config", "--unset", "intent-kit.name")
			if isDir(filepath.Join(root, "intent-kit", ".git")) {
				cmd = exec.Command("git", "-C", filepath.Join(root, "intent-kit"), "config", "--unset", "intent-kit.name")
			}
			cmd.Run()
		}}, func(c rctx) {
			c.exit(0)
			c.has("out", "intent-kit: this clone doesn't know who is working in it", `suggesting "Test"`,
				"then run `imgr kit whoami --set \"<name>\"`", openSecrets)
			c.newest("sync at start of session "+recSidE, 8)
			if ch := c.changed(); ch != "A "+nameE+".jsonl" {
				c.t.Errorf("E's start commit holds %q", ch)
			}
			c.noFile(nameE + ".author")
			if got := c.state("current-session"); got != recSidE {
				c.t.Errorf("current-session: %q", got)
			}
		}},
		// 28: whoami with no name suggests the name on Claude's account, not its email
		{rstep{tool: "kit", args: []string{"whoami"}, before: func(root, home string) {
			wfile(home, ".claude.json", `{"oauthAccount": {"displayName": "dee@example.invalid", "fullName": "Dee Ess"}}`)
		}}, func(c rctx) {
			c.exit(1)
			c.has("out", "kit: this clone doesn't know who works in it. Ask them what to call them (suggest 'Dee Ess'), then: imgr kit whoami --set \"<name>\"")
			if strings.Contains(c.out, "dee@example.invalid") {
				c.t.Error("whoami suggests the account's email")
			}
		}},
		// 29-31: a remote is added, pushed and tracked; a different one is refused; the same
		// one again is fine
		{rstep{tool: "kit", args: []string{"record", "--remote", "REMOTE"}, before: func(root, home string) {
			sh(t, filepath.Dir(root), nil, "init", "-q", "--bare", "-b", "main", root+"-remote.git")
		}}, func(c rctx) {
			c.exit(0)
			c.has("out", "kit: record/ pushed to ", "-remote.git and tracks it")
			if got := gitOut(c.t, c.root+"-remote.git", "rev-parse", "main"); got != gitOut(c.t, c.rec, "rev-parse", "HEAD") {
				c.t.Error("the remote's main isn't the record's")
			}
			if up := gitOut(c.t, c.rec, "rev-parse", "--abbrev-ref", "main@{upstream}"); up != "origin/main" {
				c.t.Errorf("main tracks %q", up)
			}
		}},
		{rstep{tool: "kit", args: []string{"record", "--remote", "OTHER"}}, func(c rctx) {
			c.exit(1)
			c.has("err", "kit: FAILED: record/ already has a remote 'origin' (", "-remote.git); change it with git -C record remote set-url origin <url>")
			if got := gitOut(c.t, c.rec, "remote", "get-url", "origin"); !strings.HasSuffix(got, "-remote.git") {
				c.t.Errorf("origin changed to %q", got)
			}
		}},
		{rstep{tool: "kit", args: []string{"record", "--remote", "REMOTE"}}, func(c rctx) {
			c.exit(0)
			c.has("out", "kit: record/ tracks its remote; push and pull it like any repo (git -C record push)")
		}},
		// 32-33: ignoring the last finding is committed in the record, and nothing is open
		{rstep{tool: "secrets", args: []string{"ignore", idC}}, func(c rctx) {
			c.exit(0)
			c.has("out", "record_secrets: nothing open")
			c.newest("Mark possible secret(s) as not secret", 9)
			if ch := c.changed(); ch != "A secrets-ignored.txt" {
				c.t.Errorf("the ignore's commit holds %q", ch)
			}
			if got := c.file("secrets-ignored.txt"); got != sha(leakC)+"\n" {
				c.t.Errorf("secrets-ignored.txt: %q", got)
			}
			c.clean()
		}},
		{rstep{tool: "secrets"}, func(c rctx) {
			c.exit(0)
			c.has("out", "record_secrets: nothing open")
			if strings.Contains(c.out, "possible secret(s) in the record") {
				c.t.Error("an ignored finding is still listed")
			}
		}},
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
			repo := kitRepo(root, separate)
			kitHead, codeHead := gitOut(t, repo, "rev-parse", "HEAD"), gitOut(t, root, "rev-parse", "HEAD")
			rec := filepath.Join(root, "intent-kit", "record")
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
				code, both := runGoRecordTool(root, env, s.tool, args, in)
				out, errs, _ := strings.Cut(both, "|")
				if strings.Contains(both, leakA) || strings.Contains(both, leakC) {
					t.Errorf("step %d printed a secret in full", i)
				}
				name := fmt.Sprintf("step%02d_%s_%s", i, s.tool, strings.Join(s.args, "_"))
				if !t.Run(name, func(t *testing.T) {
					s.check(rctx{t: t, code: code, out: out, errs: errs, root: root, home: home, rec: rec, separate: separate})
				}) {
					t.Logf("step %d (%s %v) printed:\n%s", i, s.tool, s.args, both)
				}
			}
			c := rctx{t: t, root: root, home: home, rec: rec, separate: separate}
			// the record is committed in its own repository, never the kit's or the code's
			if got := gitOut(t, repo, "rev-parse", "HEAD"); got != kitHead {
				t.Error("the steps committed in the kit's repository")
			}
			if got := gitOut(t, root, "rev-parse", "HEAD"); got != codeHead {
				t.Error("the steps committed in the project's repository")
			}
			if st := gitOut(t, repo, "status", "--porcelain", "-uall"); st != "M "+kitRel(separate, "config.json") {
				t.Errorf("the kit's repository was left with %q", st)
			}
			c.commits("Mark possible secret(s) as not secret", "sync at start of session "+recSidE, "sync 4 session(s)",
				"Redact 1 secret(s)", "sync 4 session(s)", "session "+recSidC, "session "+recSidC+": turn 2",
				"sync at start of session "+recSidA, "Start the private record")
			c.clean()
			if b := gitOut(t, rec, "branch", "--format=%(refname:short)"); b != "main" {
				t.Errorf("the record's branches: %q", b)
			}
			// the ignore came after the last push: the remote has all but that commit
			if n := gitOut(t, rec, "rev-list", "--count", "origin/main..main"); n != "1" {
				t.Errorf("main is %s commit(s) ahead of the remote, want 1", n)
			}
			if got := gitOut(t, root+"-remote.git", "log", "-1", "--format=%s", "main"); got != "sync at start of session "+recSidE {
				t.Errorf("the remote's newest commit: %q", got)
			}
			if got := c.state("record-turns/" + recSidC); got != "2" {
				t.Errorf("C's turns: %q", got)
			}
			if _, err := exec.Command("git", "-C", repo, "config", "--get", "intent-kit.name").Output(); err == nil {
				t.Error("the clone has a name after it was unset")
			}
			// Claude Code's own transcripts: only the scrubbed ones changed
			if data, _ := os.ReadFile(filepath.Join(wt, recSidD+".jsonl")); string(data) != "no timestamp here\n" {
				t.Errorf("the worktree's transcript was changed: %q", data)
			}
			if data, _ := os.ReadFile(filepath.Join(m, recSidA+".jsonl")); !strings.Contains(string(data), "Again "+leakA+".") {
				t.Error("Claude Code's own transcript lost what was written after the scrub")
			}
			// what the steps were meant to show is there: worktree sessions, authors, the
			// commits, the scrub
			var files strings.Builder
			filepath.WalkDir(rec, func(p string, d fs.DirEntry, err error) error {
				if err == nil && d.IsDir() && d.Name() == ".git" {
					return filepath.SkipDir
				}
				if err == nil && !d.IsDir() {
					rel, _ := filepath.Rel(rec, p)
					data, _ := os.ReadFile(p)
					files.WriteString("record/" + filepath.ToSlash(rel) + ":\n" + string(data) + "\n")
				}
				return nil
			})
			all := files.String() + gitOut(t, rec, "log", "--all", "-p", "--format=%s%n%b")
			for _, want := range []string{"record/sessions/2026-11-29_" + recSidA + ".author:\nOwner\n",
				"record/sessions/2026-11-28_" + recSidB + ".jsonl", "record/sessions/undated_" + recSidD + ".jsonl",
				"record/sessions/2026-11-29_" + recSidA + "/subagents/agent-1.jsonl", "session " + recSidC + ": turn 2",
				"session " + recSidC + "\n", "Redact 1 secret(s)", "[REDACTED:" + idA + "]"} {
				if !strings.Contains(all, want) {
					t.Errorf("the record lacks %q", want)
				}
			}
			// the record and its history (the secret came back afterwards in Claude Code's own
			// transcript, which the record's copy redacts as it is copied)
			if strings.Contains(all, leakA) {
				t.Errorf("the scrubbed secret is still in the record or its history")
			}
		})
	}
}
