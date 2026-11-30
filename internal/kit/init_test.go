package kit

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// initEnv is an environment for imgr init in a test: no hub, no session, a home of its own
// (so the user's git config, gitignore and Claude Code account don't leak in), and a git
// identity for the commits it makes.
func initEnv(t *testing.T) []string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is needed")
	}
	home := t.TempDir()
	var env []string
	for _, kv := range os.Environ() {
		u := strings.ToUpper(kv)
		if strings.HasPrefix(u, "CLAUDE_CODE_") || strings.HasPrefix(u, "IMGR_") || strings.HasPrefix(u, "HOME=") ||
			strings.HasPrefix(u, "USERPROFILE=") || strings.HasPrefix(u, "GIT_") || strings.HasPrefix(u, "XDG_CONFIG_HOME=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "HOME="+home, "USERPROFILE="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid")
}

func runInit(t *testing.T, dir string, env []string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := InitRun(dir, env, args, &out, &errb)
	return code, out.String(), errb.String()
}

func gitIn(t *testing.T, env []string, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return universal(data)
}

// checkPasses runs imgr kit check from dir and fails the test if it finds a problem.
func checkPasses(t *testing.T, dir string, env []string) {
	t.Helper()
	var out, errb bytes.Buffer
	if code := KitRun(dir, env, []string{"check"}, &out, &errb); code != 0 {
		t.Fatalf("kit check failed (%d):\n%s%s", code, out.String(), errb.String())
	}
}

// noPythonTools says no file written names the Python kit's tools or a Python command.
func noPythonTools(t *testing.T, root string) {
	t.Helper()
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() && (d.Name() == ".git" || d.Name() == "record") {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		if strings.HasSuffix(p, ".py") {
			t.Errorf("%s: a Python file was written", p)
		}
		text := readFile(t, p)
		for _, bad := range []string{"entry.py", "kit.py", "kitlib.py", "capture_session.py", "extract_human_messages.py",
			"land.py", "sync.py", "record_secrets.py", "bootstrap.py", "python "} {
			if strings.Contains(text, bad) {
				t.Errorf("%s names %q", p, bad)
			}
		}
		return nil
	})
}

// The built-in kit files are the imgr-based kit's: they name imgr's commands, not the
// Python tools, and every starter the init writes is there.
func TestBuiltInKitFiles(t *testing.T) {
	want := []string{"files/METHOD.md", "files/ONBOARDING.md", "files/starter/gitattributes", "files/starter/gitignore",
		"files/starter/intent/README.md", "files/starter/intent/vision.md", "files/starter/plan/requirements.md",
		"files/starter/plan/decisions/README.md", "files/starter/plan/lessons/README.md",
		"files/starter/research/README.md", "files/starter/concepts/README.md", "files/starter/experiments/README.md"}
	for _, p := range want {
		data, err := builtIn.ReadFile(p)
		if err != nil {
			t.Fatalf("%s isn't built in: %v", p, err)
		}
		text := string(data)
		if strings.Contains(text, "python") || strings.Contains(text, ".py") || strings.Contains(text, "{{TOOLS}}") {
			t.Errorf("%s still names the Python tools", p)
		}
	}
	if data, _ := builtIn.ReadFile("files/METHOD.md"); !bytes.Equal(data, mustRead(t, filepath.Join("..", "..", "intent-kit", "METHOD.md"))) {
		t.Error("files/METHOD.md differs from this project's intent-kit/METHOD.md")
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Acceptance checks 1-3, integrated, new folder: a working kit from imgr alone, committed on
// main, passing kit check, and its config naming the version of the kit files that wrote it.
func TestInitIntegratedNew(t *testing.T) {
	env := initEnv(t)
	base := t.TempDir()
	code, out, errs := runInit(t, base, env, "proj", "--name", "Demo", "--summary", "A demo.",
		"--layers", "research,experiments", "--me", "Owner")
	if code != 0 {
		t.Fatalf("init failed (%d):\n%s%s", code, out, errs)
	}
	root := filepath.Join(base, "proj")
	if !strings.Contains(out, "kit: check passed") {
		t.Errorf("init's check didn't pass:\n%s", out)
	}
	if st := gitIn(t, env, root, "status", "--porcelain"); st != "" {
		t.Errorf("scaffold not all committed:\n%s", st)
	}
	files := gitIn(t, env, root, "ls-files")
	for _, f := range []string{"CLAUDE.md", "README.md", ".claude/settings.json", "intent-kit/METHOD.md", "intent-kit/METHOD-RULES.md",
		"intent-kit/config.json", "intent-kit/githooks/prepare-commit-msg", "intent-kit/intent/vision.md",
		"intent-kit/research/README.md", "intent-kit/experiments/README.md", "intent-kit/.gitignore"} {
		if !strings.Contains("\n"+files+"\n", "\n"+f+"\n") {
			t.Errorf("%s isn't committed", f)
		}
	}
	if strings.Contains(files, "intent-kit/concepts/") || strings.Contains(files, "intent-kit/tools/") {
		t.Errorf("a layer not chosen, or the Python tools, were written:\n%s", files)
	}
	if mode := gitIn(t, env, root, "ls-files", "-s", "intent-kit/githooks/prepare-commit-msg"); !strings.HasPrefix(mode, "100755") {
		t.Errorf("commit hook not executable in git: %s", mode)
	}
	if hp := gitIn(t, env, root, "config", "core.hooksPath"); hp != "intent-kit/githooks" {
		t.Errorf("core.hooksPath = %q", hp)
	}
	if who := gitIn(t, env, root, "config", "intent-kit.name"); who != "Owner" {
		t.Errorf("intent-kit.name = %q", who)
	}
	if !strings.Contains(readFile(t, filepath.Join(root, "CLAUDE.md")), "@intent-kit/METHOD-RULES.md") {
		t.Error("CLAUDE.md doesn't import the rules")
	}
	cfg := readFile(t, filepath.Join(root, "intent-kit", "config.json"))
	if !strings.HasPrefix(cfg, "{\n  \""+versionKey+"\": 1,\n") || strings.Contains(cfg, "kit_version\": \"") || strings.Contains(cfg, "\"python\"") {
		t.Errorf("config doesn't name the imgr kit files' version first, or carries the Python kit's keys:\n%s", cfg)
	}
	settings := readFile(t, filepath.Join(root, ".claude", "settings.json"))
	for _, ev := range hookEvents {
		if !strings.Contains(settings, `"`+ev+`"`) {
			t.Errorf("no %s hook", ev)
		}
	}
	if !strings.Contains(settings, "imgr capture-session") {
		t.Errorf("hooks don't run imgr:\n%s", settings)
	}
	if !isDir(filepath.Join(root, "intent-kit", "record", ".git")) {
		t.Error("the record isn't its own repository")
	}
	vision := readFile(t, filepath.Join(root, "intent-kit", "intent", "vision.md"))
	if !strings.Contains(vision, "of what Demo is") || !strings.Contains(vision, "A demo.") {
		t.Errorf("vision not filled in:\n%s", vision)
	}
	noPythonTools(t, root)
	checkPasses(t, root, env)
	checkPasses(t, filepath.Join(root, "intent-kit", "plan"), env)
	// The kit works: an entry is drawn and committed with imgr entry.
	draft := draftFile(t, "---\nid: {ID}\ndate: 2026-11-29\nstatus: active\nfrom: []\nagreed_by: [Owner]\n---\n# A decision\n")
	if code, out, errs := goEntry(root, env, "decision", "--slug", "first", "--file", draft); code != 0 {
		t.Fatalf("imgr entry in the new kit failed:\n%s%s", out, errs)
	}
}

// Acceptance checks 1-2, integrated, existing repository: the kit is written and staged, not
// committed; CLAUDE.md and the settings are merged into, keeping what they had.
func TestInitIntegratedExisting(t *testing.T) {
	env := initEnv(t)
	root := t.TempDir()
	gitIn(t, env, root, "init", "-q", "-b", "trunk")
	os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("# Mine\n\nKeep this.\n"), 0o644)
	os.MkdirAll(filepath.Join(root, ".claude"), 0o755)
	os.WriteFile(filepath.Join(root, ".claude", "settings.json"), []byte(`{"permissions": {"allow": ["Bash(ls)"]}}`), 0o644)
	os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644)
	gitIn(t, env, root, "add", "-A")
	gitIn(t, env, root, "commit", "-q", "-m", "code")
	code, out, errs := runInit(t, root, env, "--name", "Mine", "--kit-dir", "record-kit", "--me", "Owner")
	if code != 0 {
		t.Fatalf("init failed (%d):\n%s%s", code, out, errs)
	}
	if n := gitIn(t, env, root, "rev-list", "--count", "HEAD"); n != "1" {
		t.Errorf("init committed in an existing repository (%s commits)", n)
	}
	claude := readFile(t, filepath.Join(root, "CLAUDE.md"))
	if !strings.HasPrefix(claude, "# Mine\n\nKeep this.\n") || !strings.Contains(claude, "@record-kit/METHOD-RULES.md") {
		t.Errorf("CLAUDE.md not merged:\n%s", claude)
	}
	settings := readFile(t, filepath.Join(root, ".claude", "settings.json"))
	if !strings.Contains(settings, "Bash(ls)") || !strings.Contains(settings, "imgr capture-session") {
		t.Errorf("settings not merged:\n%s", settings)
	}
	if exists(filepath.Join(root, "README.md")) {
		t.Error("an existing project got a README")
	}
	cfg := readFile(t, filepath.Join(root, "record-kit", "config.json"))
	if !strings.Contains(cfg, `"main_branch": "trunk"`) {
		t.Errorf("main branch not taken from the repository:\n%s", cfg)
	}
	gitIn(t, env, root, "add", "-A")
	gitIn(t, env, root, "commit", "-q", "-m", "kit")
	checkPasses(t, root, env)
	noPythonTools(t, root)
}

// Acceptance checks 1-2, separate: the kit is a repository of its own, committed there; the
// code repository's tracked files and history are untouched, it ignores the kit and the
// local settings through .git/info/exclude, and kit check passes.
func TestInitSeparate(t *testing.T) {
	env := initEnv(t)
	root := t.TempDir()
	gitIn(t, env, root, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("# Upstream\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644)
	gitIn(t, env, root, "add", "-A")
	gitIn(t, env, root, "commit", "-q", "-m", "upstream")
	head := gitIn(t, env, root, "rev-parse", "HEAD")
	code, out, errs := runInit(t, root, env, "--separate", "--name", "Up", "--me", "Owner", "--layers", "concepts")
	if code != 0 {
		t.Fatalf("init failed (%d):\n%s%s", code, out, errs)
	}
	if !strings.Contains(out, "kit: check passed") {
		t.Errorf("init's check didn't pass:\n%s", out)
	}
	if st := gitIn(t, env, root, "status", "--porcelain", "-uall"); st != "" {
		t.Errorf("the code repository sees the kit:\n%s", st)
	}
	if h := gitIn(t, env, root, "rev-parse", "HEAD"); h != head {
		t.Error("the code repository got a commit")
	}
	if c := readFile(t, filepath.Join(root, "CLAUDE.md")); c != "# Upstream\n" {
		t.Errorf("CLAUDE.md changed:\n%s", c)
	}
	if hp := strings.TrimSpace(func() string {
		cmd := exec.Command("git", "-C", root, "config", "core.hooksPath")
		cmd.Env = env
		o, _ := cmd.Output()
		return string(o)
	}()); hp != "" {
		t.Errorf("the code repository got a hooks path: %q", hp)
	}
	exclude := readFile(t, filepath.Join(root, ".git", "info", "exclude"))
	if !strings.Contains(exclude, "/intent-kit/\n") || !strings.Contains(exclude, "/.claude/settings.local.json\n") {
		t.Errorf("exclude:\n%s", exclude)
	}
	kit := filepath.Join(root, "intent-kit")
	if st := gitIn(t, env, kit, "status", "--porcelain"); st != "" {
		t.Errorf("kit scaffold not committed:\n%s", st)
	}
	if hp := gitIn(t, env, kit, "config", "core.hooksPath"); hp != "githooks" {
		t.Errorf("kit core.hooksPath = %q", hp)
	}
	if !strings.Contains(gitIn(t, env, kit, "ls-files"), "concepts/README.md") {
		t.Error("the concepts layer wasn't written")
	}
	local := readFile(t, filepath.Join(root, ".claude", "settings.local.json"))
	if !strings.Contains(local, "imgr capture-session") {
		t.Errorf("hooks not in settings.local.json:\n%s", local)
	}
	if exists(filepath.Join(root, ".claude", "settings.json")) {
		t.Error("settings.json was written for a separate kit")
	}
	k, err := Open(kit, env)
	if err != nil || !k.Separate {
		t.Fatalf("not opened as a separate kit: %v", err)
	}
	rules := readFile(t, filepath.Join(kit, "METHOD-RULES.md"))
	if rules != k.RenderRules(mustCfg(t, k)) {
		t.Error("rules not rendered for the separate layout")
	}
	noPythonTools(t, kit)
	checkPasses(t, root, env)
}

func mustCfg(t *testing.T, k *Kit) *pyObj {
	t.Helper()
	cfg, err := k.pyConfig(k.Repo)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// A separate kit beside a project folder that isn't a repository is set up too.
func TestInitSeparateNoCodeRepo(t *testing.T) {
	env := initEnv(t)
	root := t.TempDir()
	if code, out, errs := runInit(t, root, env, "--separate", "--name", "Plain", "--me", "Owner"); code != 0 {
		t.Fatalf("init failed (%d):\n%s%s", code, out, errs)
	}
	if exists(filepath.Join(root, ".git")) {
		t.Error("the project folder was made a repository")
	}
	checkPasses(t, root, env)
}

// A dry run changes nothing; what's in the way stops init before anything is written.
func TestInitDryRunAndBlockers(t *testing.T) {
	env := initEnv(t)
	base := t.TempDir()
	code, out, _ := runInit(t, base, env, "p", "--name", "P", "--dry-run")
	if code != 0 || !strings.Contains(out, "dry run; nothing was changed") || exists(filepath.Join(base, "p")) {
		t.Fatalf("dry run: %d\n%s", code, out)
	}
	if code, _, _ := runInit(t, base, env, "p", "--name", "P", "--me", "Owner"); code != 0 {
		t.Fatal("init failed")
	}
	for _, f := range []string{"README.md", "CLAUDE.md"} {
		if text := readFile(t, filepath.Join(base, "p", f)); strings.Contains(text, "\n\n\n") {
			t.Errorf("%s with no summary has an empty paragraph:\n%q", f, text)
		}
	}
	code, _, errs := runInit(t, base, env, "p", "--name", "P")
	if code != 1 || !strings.Contains(errs, "already set up") {
		t.Errorf("second init: %d %s", code, errs)
	}

	other := t.TempDir()
	gitIn(t, env, other, "init", "-q")
	gitIn(t, env, other, "config", "core.hooksPath", "hooks")
	os.MkdirAll(filepath.Join(other, "intent-kit"), 0o755)
	os.WriteFile(filepath.Join(other, "intent-kit", "notes.txt"), []byte("mine"), 0o644)
	os.MkdirAll(filepath.Join(other, ".claude"), 0o755)
	os.WriteFile(filepath.Join(other, ".claude", "settings.json"), []byte("{not json"), 0o644)
	code, _, errs = runInit(t, other, env, "--name", "O")
	if code != 1 || !strings.Contains(errs, "nothing was changed") || !strings.Contains(errs, "isn't empty") ||
		!strings.Contains(errs, "core.hooksPath is already") || !strings.Contains(errs, "isn't valid JSON") {
		t.Errorf("blockers: %d\n%s", code, errs)
	}
	if entries, _ := os.ReadDir(filepath.Join(other, "intent-kit")); len(entries) != 1 {
		t.Error("a blocked init wrote files")
	}

	for _, bad := range [][]string{{"--summary", "x"}, {"--name", "x", "--layers", "nope"}, {"--name", "x", "--separate", "--kit-dir", "kit"},
		{"--name", "x", "--kit-dir", "a/b"}, {"--name", "x", "--visibility", "public"}} {
		if code, _, _ := runInit(t, t.TempDir(), env, bad...); code != 2 {
			t.Errorf("%v: exit %d, want 2", bad, code)
		}
	}
}

func TestInitWrites(t *testing.T) {
	for args, want := range map[string]bool{"--name x": true, "--name x --dry-run": false, "--guide": false,
		"--help": false, "--method": false, "--name x --me Bob": true, "--name x --m": false, "--name x --dry": false, "p --name x --separate": true} {
		if got := InitWrites(strings.Fields(args)); got != want {
			t.Errorf("InitWrites(%s) = %v", args, got)
		}
	}
}

// --commit in an existing repository commits exactly what init wrote, the hook executable,
// leaving the owner's other changes alone; with changes already staged, or uncommitted changes
// in CLAUDE.md, it changes nothing.
func TestInitCommitExisting(t *testing.T) {
	env := initEnv(t)
	root := t.TempDir()
	gitIn(t, env, root, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("# Mine\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644)
	gitIn(t, env, root, "add", "-A")
	gitIn(t, env, root, "commit", "-q", "-m", "code")
	os.WriteFile(filepath.Join(root, "notes.txt"), []byte("mine, untracked\n"), 0o644)

	os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("# Mine, edited\n"), 0o644)
	if code, out, errs := runInit(t, root, env, "--name", "Mine", "--me", "Owner", "--commit"); code == 0 ||
		!strings.Contains(out+errs, "CLAUDE.md has changes not committed") || exists(filepath.Join(root, "intent-kit")) {
		t.Fatalf("init --commit with CLAUDE.md edited (%d):\n%s%s", code, out, errs)
	}
	gitIn(t, env, root, "checkout", "--", "CLAUDE.md")
	os.WriteFile(filepath.Join(root, "main.go"), []byte("package main // staged\n"), 0o644)
	gitIn(t, env, root, "add", "main.go")
	if code, out, errs := runInit(t, root, env, "--name", "Mine", "--me", "Owner", "--commit"); code == 0 ||
		!strings.Contains(out+errs, "already staged") || exists(filepath.Join(root, "intent-kit")) {
		t.Fatalf("init --commit with a change staged (%d):\n%s%s", code, out, errs)
	}
	gitIn(t, env, root, "reset", "-q", "--", "main.go")

	code, out, errs := runInit(t, root, env, "--name", "Mine", "--me", "Owner", "--commit")
	if code != 0 || !strings.Contains(out, "committed the scaffold on main") {
		t.Fatalf("init --commit failed (%d):\n%s%s", code, out, errs)
	}
	if n := gitIn(t, env, root, "rev-list", "--count", "HEAD"); n != "2" {
		t.Errorf("%s commits, want 2", n)
	}
	status := gitIn(t, env, root, "status", "--porcelain")
	if !strings.Contains(status, "M main.go") || !strings.Contains(status, "?? notes.txt") || strings.Contains(status, "intent-kit") ||
		strings.Contains(status, "CLAUDE.md") || strings.Contains(status, ".claude") {
		t.Errorf("init --commit committed the wrong things; left:\n%s", status)
	}
	if mode := gitIn(t, env, root, "ls-files", "-s", "--", "intent-kit/githooks/prepare-commit-msg"); !strings.HasPrefix(mode, "100755") {
		t.Errorf("the commit hook isn't committed executable: %s", mode)
	}
	checkPasses(t, root, env)
}

func TestInitWritesCommit(t *testing.T) {
	if !InitWrites([]string{"--name", "x", "--commit"}) || InitWrites([]string{"--name", "x", "--commit", "--dry-run"}) {
		t.Error("InitWrites misreads --commit")
	}
}
