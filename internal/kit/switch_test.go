package kit

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// W-PKBN's acceptance checks, in both layouts: a kit project switched to imgr records a
// plain session, captures intent and gets Session lines with no Python on the PATH; with no
// imgr on the PATH the hooks do nothing quietly, commits work and the person is told; the
// rendered rules name no Python script and steer an agent without imgr away from the
// record; kit files written by a newer imgr make imgr say so and change nothing.

var (
	imgrOnce sync.Once
	imgrDir  string
	imgrErr  error
)

// builtImgr is a folder holding imgr built from this source.
func builtImgr(t *testing.T) string {
	t.Helper()
	imgrOnce.Do(func() {
		imgrDir, imgrErr = os.MkdirTemp("", "imgr-switch-")
		if imgrErr != nil {
			return
		}
		name := "imgr"
		if filepath.Separator == '\\' {
			name += ".exe"
		}
		cmd := exec.Command("go", "build", "-o", filepath.Join(imgrDir, name), "intent-mgr/cmd/imgr")
		if out, err := cmd.CombinedOutput(); err != nil {
			imgrErr = &failure{msg: string(out)}
		}
	})
	if imgrErr != nil {
		t.Fatalf("building imgr: %v", imgrErr)
	}
	return imgrDir
}

// pathEnv is env with PATH holding only git, sh and the given folders: no Python, and no
// imgr unless one of them has it.
func pathEnv(t *testing.T, env []string, extra ...string) []string {
	t.Helper()
	var dirs []string
	for _, tool := range []string{"git", "sh"} {
		p, err := exec.LookPath(tool)
		if err != nil {
			t.Skip(tool + " is needed")
		}
		dirs = append(dirs, filepath.Dir(p))
	}
	dirs = append(extra, dirs...)
	for _, d := range dirs {
		for _, py := range []string{"python", "python.exe", "python3", "python3.exe", "py.exe", "imgr", "imgr.exe"} {
			if isFile(filepath.Join(d, py)) && !contains(extra, d) {
				t.Skipf("%s is in %s, which the hooks need", py, d)
			}
		}
	}
	var out []string
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); !strings.EqualFold(k, "PATH") {
			out = append(out, kv)
		}
	}
	return append(out, "PATH="+strings.Join(dirs, string(os.PathListSeparator)))
}

// runShell runs a hook command as Claude Code does, with sh from the project folder.
func runShell(t *testing.T, root string, env []string, command, stdin string) (int, string, string) {
	t.Helper()
	shPath, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh is needed")
	}
	cmd := exec.Command(shPath, "-c", command)
	cmd.Dir, cmd.Env = root, append(env, "CLAUDE_PROJECT_DIR="+filepath.ToSlash(root))
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return code, universal(out.Bytes()), universal(errb.Bytes())
}

// run runs a program with env from dir.
func runIn(t *testing.T, dir string, env []string, name string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = dir, env
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return code, universal(out.Bytes()), universal(errb.Bytes())
}

const pythonCommitHook = `#!/bin/sh
msg_file="$1"
sid="$CLAUDE_CODE_SESSION_ID"
[ -n "$sid" ] || exit 0
git interpret-trailers --in-place --trailer "Session: $sid" "$msg_file"
`

// pythonKit makes a fixture look like a project set up by the Python kit (its hooks, its
// commit hook, no imgr version in the config), then switches it with imgr kit render, sets
// the record up and commits everything. It returns the project folder, home and environment.
func switchedKit(t *testing.T, separate bool) (root, home string, env []string) {
	t.Helper()
	root, home, env = kitFixture(t, separate)
	env = withEnv(env, "GIT_AUTHOR_NAME=Rec", "GIT_AUTHOR_EMAIL=rec@example.invalid",
		"GIT_COMMITTER_NAME=Rec", "GIT_COMMITTER_EMAIL=rec@example.invalid")
	settings := ".claude/settings.json"
	if separate {
		settings = ".claude/settings.local.json"
	}
	wfile(root, settings, hooksJSON(pythonHook, ""))
	wfile(root, "intent-kit/githooks/prepare-commit-msg", pythonCommitHook)
	wfile(root, "intent-kit/METHOD.md", "# Method\n")
	cfgPath := filepath.Join(root, "intent-kit", "config.json")
	data, _ := os.ReadFile(cfgPath)
	v, _ := pyLoads(data)
	cfg := v.(*pyObj)
	cfg.del(versionKey)
	os.WriteFile(cfgPath, []byte(pyDumps(cfg, true)+"\n"), 0o600)

	var out, errb bytes.Buffer
	if code := KitRun(root, env, []string{"render"}, &out, &errb); code != 0 {
		t.Fatalf("render: %d %s%s", code, out.String(), errb.String())
	}
	for _, want := range []string{"METHOD-RULES.md rendered", "hooks now run imgr capture-session",
		"githooks/prepare-commit-msg now runs imgr kit commit-msg", "now says its kit files are imgr's, version 1"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("render didn't say %q:\n%s", want, out.String())
		}
	}
	if code, o := runGoRecordTool(root, env, "kit", []string{"record"}, ""); code != 0 {
		t.Fatalf("record: %d %s", code, o)
	}
	sh(t, kitRepo(root, separate), env, "add", "-A")
	sh(t, kitRepo(root, separate), env, "update-index", "--chmod=+x", kitRel(separate, "githooks/prepare-commit-msg"))
	sh(t, kitRepo(root, separate), env, "commit", "-q", "-m", "switched to imgr")
	if separate {
		sh(t, root, env, "add", "-A")
		sh(t, root, env, "commit", "-q", "--allow-empty", "-m", "code")
	}
	return root, home, env
}

func layouts(t *testing.T, f func(t *testing.T, separate bool)) {
	for _, separate := range []bool{false, true} {
		name := "tracked"
		if separate {
			name = "separate"
		}
		t.Run(name, func(t *testing.T) { f(t, separate) })
	}
}

func TestSwitchedKitPassesCheck(t *testing.T) {
	layouts(t, func(t *testing.T, separate bool) {
		root, _, env := switchedKit(t, separate)
		var out, errb bytes.Buffer
		code := KitRun(root, env, []string{"check"}, &out, &errb)
		if code != 0 || strings.Contains(out.String(), "PROBLEM") {
			t.Fatalf("check: %d\n%s%s", code, out.String(), errb.String())
		}
		settings := ".claude/settings.json"
		if separate {
			settings = ".claude/settings.local.json"
		}
		s, _ := readSettings(filepath.Join(root, filepath.FromSlash(settings)))
		hooks := captureHooks(s)
		if len(hooks) != 3 {
			t.Fatalf("hooks: %v", hooks)
		}
		for _, h := range hooks {
			if c, _ := h.h.get("command"); c != hookCommandFor(h.event) || strings.Contains(c.(string), "python") {
				t.Errorf("%s runs %v", h.event, c)
			}
		}
		if data, _ := os.ReadFile(filepath.Join(root, "intent-kit", "githooks", "prepare-commit-msg")); string(data) != CommitHook {
			t.Errorf("the commit hook: %q", data)
		}
		// the Python kit's hooks, put back, are reported
		wfile(root, settings, hooksJSON(pythonHook, "30"))
		out.Reset()
		if code := KitRun(root, env, []string{"check"}, &out, &errb); code != 1 || !strings.Contains(out.String(), "hooks don't run imgr capture-session") {
			t.Errorf("python hooks: %d %s", code, out.String())
		}
	})
}

func TestHooksWithImgrAndNoPython(t *testing.T) {
	bin := builtImgr(t)
	layouts(t, func(t *testing.T, separate bool) {
		root, home, env := switchedKit(t, separate)
		env = pathEnv(t, env, bin)
		m, _, _ := projectDirs(root, home)
		tr := filepath.Join(m, recSidA+".jsonl")
		putTranscript(t, tr, `{"type":"user","timestamp":"2026-11-29T10:00:00.000Z","sessionId":"`+recSidA+
			`","message":{"role":"user","content":"Notes should export to Markdown."}}`+"\n", false)
		hook := func(event string) string {
			return hookJSON(event, recSidA, func(_, _ string) string { return tr })(root, home)
		}
		for _, event := range hookEvents {
			code, out, errs := runShell(t, root, env, hookCommandFor(event), hook(event))
			if code != 0 || errs != "" || strings.Contains(out, "systemMessage") {
				t.Fatalf("%s: %d %q %q", event, code, out, errs)
			}
		}
		rec := filepath.Join(root, "intent-kit", "record")
		copied := filepath.Join(rec, "sessions", "2026-11-29_"+recSidA+".jsonl")
		if data, _ := os.ReadFile(copied); !strings.Contains(string(data), "export to Markdown") {
			t.Fatalf("the session wasn't recorded: %q", data)
		}
		if log := gitOut(t, rec, "log", "--format=%s", "-1"); !strings.Contains(log, "session "+recSidA) {
			t.Errorf("the record wasn't committed: %q", log)
		}
		code, out, errs := runIn(t, root, env, filepath.Join(bin, "imgr"), "extract", recSidA, "--slug", "export", "--msg", "1")
		if code != 0 {
			t.Fatalf("extract: %d %s%s", code, out, errs)
		}
		kr := kitRepo(root, separate)
		if body := gitOut(t, kr, "log", "-1", "--format=%B"); !strings.Contains(body, "Capture I-") ||
			strings.Count(body, "Session: test-session") != 1 {
			t.Errorf("the capture's commit: %q", body)
		}
		wfile(root, "intent-kit/plan/notes.md", "notes\n")
		sh(t, kr, env, "add", "-A")
		code, out, errs = runIn(t, kr, env, "git", "commit", "-q", "-m", "plain commit")
		if code != 0 || errs != "" {
			t.Fatalf("commit: %d %s%s", code, out, errs)
		}
		if body := gitOut(t, kr, "log", "-1", "--format=%B"); !strings.Contains(body, "Session: test-session") {
			t.Errorf("a plain commit got no Session line: %q", body)
		}
	})
}

func TestHooksWithoutImgr(t *testing.T) {
	layouts(t, func(t *testing.T, separate bool) {
		root, home, env := switchedKit(t, separate)
		env = pathEnv(t, env)
		m, _, _ := projectDirs(root, home)
		tr := filepath.Join(m, recSidA+".jsonl")
		putTranscript(t, tr, tline("2026-11-29T10:00:00.000Z", "Hello."), false)
		hook := func(event string) string {
			return hookJSON(event, recSidA, func(_, _ string) string { return tr })(root, home)
		}
		code, out, errs := runShell(t, root, env, hookCommandFor("SessionStart"), hook("SessionStart"))
		if code != 0 || errs != "" {
			t.Fatalf("SessionStart: %d %q %q", code, out, errs)
		}
		var shown struct {
			SystemMessage string `json:"systemMessage"`
			Specific      struct {
				Event   string `json:"hookEventName"`
				Context string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal([]byte(out), &shown); err != nil {
			t.Fatalf("SessionStart's output isn't a hook's JSON: %v: %q", err, out)
		}
		for _, want := range []string{"imgr is the preferred way to work", "not being recorded", "record is not being kept"} {
			if !strings.Contains(shown.SystemMessage, want) {
				t.Errorf("the person isn't told %q: %q", want, shown.SystemMessage)
			}
		}
		if shown.Specific.Event != "SessionStart" || !strings.Contains(shown.Specific.Context, "attempt no command on the record") {
			t.Errorf("the agent isn't told: %+v", shown.Specific)
		}
		for _, event := range []string{"Stop", "SessionEnd"} {
			if code, out, errs := runShell(t, root, env, hookCommandFor(event), hook(event)); code != 0 || out != "" || errs != "" {
				t.Errorf("%s: %d %q %q", event, code, out, errs)
			}
		}
		if isFile(filepath.Join(root, "intent-kit", "record", "sessions", "2026-11-29_"+recSidA+".jsonl")) {
			t.Error("a session was recorded with no imgr")
		}
		kr := kitRepo(root, separate)
		wfile(root, "intent-kit/plan/notes.md", "notes\n")
		sh(t, kr, env, "add", "-A")
		code, out, errs = runIn(t, kr, env, "git", "commit", "-q", "-m", "plain commit")
		if code != 0 || errs != "" || out != "" {
			t.Fatalf("commit: %d %q %q", code, out, errs)
		}
		if body := gitOut(t, kr, "log", "-1", "--format=%B"); body != "plain commit" {
			t.Errorf("the commit's message: %q", body)
		}
	})
}

// recordSnapshot is the state of the record and of the kit's repository.
func recordSnapshot(t *testing.T, root string, separate bool) string {
	rec := filepath.Join(root, "intent-kit", "record")
	kr := kitRepo(root, separate)
	return gitOut(t, rec, "rev-parse", "HEAD") + gitOut(t, rec, "status", "--porcelain", "-uall") + "|" +
		gitOut(t, kr, "rev-parse", "HEAD") + gitOut(t, kr, "status", "--porcelain", "-uall")
}

func TestNewerKitFilesLeaveRecordAlone(t *testing.T) {
	bin := builtImgr(t)
	layouts(t, func(t *testing.T, separate bool) {
		root, home, env := switchedKit(t, separate)
		kr := kitRepo(root, separate)
		cfgPath := filepath.Join(root, "intent-kit", "config.json")
		data, _ := os.ReadFile(cfgPath)
		os.WriteFile(cfgPath, bytes.Replace(data, []byte(`"imgr_kit_version": 1`), []byte(`"imgr_kit_version": 2`), 1), 0o600)
		sh(t, kr, env, "commit", "-q", "-am", "a newer imgr's kit files")
		m, _, _ := projectDirs(root, home)
		tr := filepath.Join(m, recSidA+".jsonl")
		putTranscript(t, tr, tline("2026-11-29T10:00:00.000Z", "Notes should export to Markdown."), false)
		before := recordSnapshot(t, root, separate)
		says := func(what, s string) {
			t.Helper()
			if !strings.Contains(s, "written by a newer imgr") {
				t.Errorf("%s didn't say so: %q", what, s)
			}
		}
		code, out, errs := goEntry(root, env, "docs", "-m", "x")
		if code != 1 {
			t.Errorf("entry docs: %d", code)
		}
		says("entry docs", out+errs)
		draft := draftFile(t, "---\nid: {ID}\n---\n# A decision\n")
		code, out, errs = goEntry(root, env, "decision", "--slug", "x", "--file", draft)
		if code != 1 {
			t.Errorf("entry decision: %d", code)
		}
		says("entry decision", out+errs)
		for _, args := range [][]string{{"render"}, {"check"}, {"whoami", "--set", "X"}} {
			c, o := runGoRecordTool(root, env, "kit", args, "")
			if c != 1 {
				t.Errorf("kit %v: %d", args, c)
			}
			says("kit "+args[0], o)
		}
		code, out, errs = goExtract(root, withEnv(env, "HOME="+home, "USERPROFILE="+home), recSidA, "--slug", "x", "--msg", "1")
		if code == 0 {
			t.Errorf("extract: %d", code)
		}
		says("extract", out+errs)
		c, o := runGoRecordTool(root, env, "secrets", []string{"scan"}, "")
		if c != 1 {
			t.Errorf("record-secrets scan: %d", c)
		}
		says("record-secrets", o)
		hook := func(event string) string {
			return hookJSON(event, recSidA, func(_, _ string) string { return tr })(root, home)
		}
		c, o = runGoRecordTool(root, env, "capture", nil, hook("SessionStart"))
		if c != 0 || !strings.HasPrefix(o, "intent-kit WARNING: this session is NOT being recorded: ") {
			t.Errorf("SessionStart: %d %q", c, o)
		}
		says("SessionStart", o)
		for _, event := range []string{"Stop", "SessionEnd"} {
			if c, o := runGoRecordTool(root, env, "capture", nil, hook(event)); c != 0 || !strings.HasPrefix(o, "|") {
				t.Errorf("%s: %d %q", event, c, o)
			}
		}
		if code, out, errs := runIn(t, root, env, filepath.Join(bin, "imgr"), "land", "--no-push"); code != 1 {
			t.Errorf("land: %d %s%s", code, out, errs)
		}
		if after := recordSnapshot(t, root, separate); after != before {
			t.Errorf("the record changed:\n%s\n%s", before, after)
		}
		// a commit still goes ahead, with no Session line
		env = pathEnv(t, env, bin)
		wfile(root, "intent-kit/plan/notes.md", "notes\n")
		sh(t, kr, env, "add", "-A")
		code, out, errs = runIn(t, kr, env, "git", "commit", "-q", "-m", "plain commit")
		if code != 0 {
			t.Fatalf("commit: %d %s%s", code, out, errs)
		}
		says("the commit hook", errs)
		if body := gitOut(t, kr, "log", "-1", "--format=%B"); body != "plain commit" {
			t.Errorf("the commit's message: %q", body)
		}
	})
}

var pythonRe = regexp.MustCompile(`(?i)python|\.py\b`)

func TestRenderedRulesNameNoPython(t *testing.T) {
	configs := []string{
		`{}`,
		`{"layers": ["research", "concepts", "experiments"], "stances": ["wide-search", "forward-plausibility"]}`,
		`{"layers": ["research"], "agents": "any", "backplane": true, "python": "py -3", "landing": "merge"}`,
	}
	layouts(t, func(t *testing.T, separate bool) {
		root, env := fixture(t, separate)
		k, err := Open(filepath.Join(root, "intent-kit"), env)
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range configs {
			v, err := pyLoads([]byte(c))
			if err != nil {
				t.Fatal(err)
			}
			cfg := configDefaults()
			for _, key := range v.(*pyObj).keys {
				cfg.set(key, v.(*pyObj).m[key])
			}
			rules := k.RenderRules(cfg)
			if m := pythonRe.FindAllString(rules, -1); m != nil {
				t.Errorf("config %d: the rules name %v", i, m)
			}
			for _, want := range []string{"## First, check for `imgr`", "`command -v imgr`", "run none of the commands",
				"isn't being kept", "intent-kit/intent/vision.md` and `intent-kit/plan/requirements.md` say what is wanted",
				"`imgr extract <session-id>", "`imgr entry docs -m", "`imgr capture-session --all --commit`", "`imgr kit check`"} {
				if !strings.Contains(rules, want) {
					t.Errorf("config %d: the rules don't say %q", i, want)
				}
			}
			// the check for imgr comes before any command on the record
			if strings.Index(rules, "check for `imgr`") > strings.Index(rules, "`imgr extract") {
				t.Errorf("config %d: the check for imgr comes after the commands", i)
			}
		}
	})
}

// The hook commands put the notices in single quotes, so none may hold one.
func TestHookNoticesQuoteSafely(t *testing.T) {
	for _, s := range []string{notInstalledNotice, notInstalledContext, failedNotice} {
		if strings.ContainsAny(s, `'\`) {
			t.Errorf("a notice holds a quote or backslash: %q", s)
		}
	}
}

// imgr kit render on a Python kit's files: the hooks switched, with other settings and hooks
// left as they were and time to commit at session end; CLAUDE.md's old inlined rules swapped
// for the import; rules edited by hand rendered again; then nothing left to do.
func TestKitRender(t *testing.T) {
	layouts(t, func(t *testing.T, separate bool) {
		root, _, env := kitFixture(t, separate)
		settings := ".claude/settings.json"
		if separate {
			settings = ".claude/settings.local.json"
		}
		wfile(root, settings, hooksJSON("python old.py capture_session.py", "5"))
		if !separate {
			wfile(root, "CLAUDE.md", "# Project\n\nKeep it short.\n\n<!-- intent-kit:begin -->\nold rules\n<!-- intent-kit:end -->\n\nAfter.\n")
		}
		render := func() string {
			t.Helper()
			var out, errb bytes.Buffer
			if code := KitRun(root, env, []string{"render"}, &out, &errb); code != 0 {
				t.Fatalf("render: %d %s%s", code, out.String(), errb.String())
			}
			return out.String()
		}
		out := render()
		if !strings.Contains(out, "kit: "+settings+" hooks now run imgr capture-session, with 30s to commit at session end") ||
			!strings.Contains(out, "kit: commit with imgr entry docs") {
			t.Errorf("render: %s", out)
		}
		s, _ := readSettings(filepath.Join(root, filepath.FromSlash(settings)))
		if m, _ := s.get("model"); m != "x" {
			t.Errorf("another setting was lost: %v", s)
		}
		pre, _ := cfgVal(cfgVal(s, "hooks").(*pyObj), "PreToolUse").([]any)
		if len(pre) != 1 || !strings.Contains(pyDumps(pre, true), `"other"`) {
			t.Errorf("another hook was changed: %v", pyDumps(s, true))
		}
		for _, h := range captureHooks(s) {
			if c, _ := h.h.get("command"); c != hookCommandFor(h.event) {
				t.Errorf("%s runs %v", h.event, c)
			}
			if tm, _ := h.h.get("timeout"); h.event == "SessionEnd" && pyStr(tm) != "30" {
				t.Errorf("SessionEnd's timeout: %v", tm)
			}
		}
		if !separate {
			data, _ := os.ReadFile(filepath.Join(root, "CLAUDE.md"))
			if c := string(data); strings.Contains(c, "old rules") || !strings.Contains(c, "Keep it short.") ||
				!strings.Contains(c, "\n@intent-kit/METHOD-RULES.md\n") || !strings.HasSuffix(c, "After.\n") {
				t.Errorf("CLAUDE.md: %q", c)
			}
		}
		if out := render(); out != "kit: rules already current\n" {
			t.Errorf("a second render: %q", out)
		}
		wfile(root, "intent-kit/METHOD-RULES.md", "edited by hand\n")
		if out := render(); !strings.Contains(out, "METHOD-RULES.md rendered") {
			t.Errorf("rules edited by hand: %q", out)
		}
		data, _ := os.ReadFile(filepath.Join(root, "intent-kit", "METHOD-RULES.md"))
		if !strings.Contains(string(data), "by imgr kit render") || pythonRe.MatchString(string(data)) {
			t.Errorf("the rules: %s", data)
		}
	})
}
