package kit

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// fixtureConfig is a fixture's kit config: an imgr kit's, with all three layers.
const fixtureConfig = `{
  "imgr_kit_version": 1,
  "project": "Notes",
  "summary": "A notes tool.",
  "main_branch": "main",
  "visibility": "publishable",
  "layers": [
    "research",
    "concepts",
    "experiments"
  ],
  "stances": [],
  "landing": "linear",
  "push_on_land": false,
  "agents": "claude-only",
  "backplane": false,
  "record_commit_every": 10,
  "not_human_prefixes": []
}
`

// fixture is a project with an imgr kit (fixtureConfig, and this repository's commit hook):
// the kit tracked by the project's repository, or (separate) a repository of its own inside
// the project folder, excluded from the code repository. It returns the project folder and
// the environment the kit runs in.
func fixture(t *testing.T, separate bool) (string, []string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is needed")
	}
	root := t.TempDir()
	kit := filepath.Join(root, "intent-kit")
	src := filepath.Join("..", "..", "intent-kit")
	copyFile := func(from, to string) {
		data, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(to), 0o700)
		if err := os.WriteFile(to, data, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	copyFile(filepath.Join(src, "githooks", "prepare-commit-msg"), filepath.Join(kit, "githooks", "prepare-commit-msg"))
	write := func(rel, text string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("intent-kit/config.json", fixtureConfig)
	write("intent-kit/intent/vision.md", "# Vision\n\nA notes tool.\n\n## Open questions and tensions\n\nNone.\n")
	write("intent-kit/plan/requirements.md", "# Requirements\n\n- **R-AB12** (hard) Notes can be exported.\n")
	write("intent-kit/plan/decisions/D-AAAA-old.md", "---\nid: D-AAAA\ndate: 2026-11-01\nstatus: active\nfrom: []\nagreed_by: [Owner]\n---\n# Old\n")
	write("intent-kit/intent/log/I-0001-first.md", "---\nid: I-0001\nauthor: Owner\n---\n\nThe first words.\n")
	write("intent-kit/METHOD-RULES.md", "# Rules\n")
	write("main.go", "package main\n")
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		// the fixture's own commits belong to no session: not the one running the tests
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(strings.ToUpper(kv), "CLAUDE_CODE_") {
				cmd.Env = append(cmd.Env, kv)
			}
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	setup := func(dir, hooks string) {
		git(dir, "init", "-q", "-b", "main")
		git(dir, "config", "user.name", "Test")
		git(dir, "config", "user.email", "test@example.invalid")
		git(dir, "config", "core.autocrlf", "false")
		git(dir, "config", "intent-kit.name", "Owner")
		git(dir, "config", "core.hooksPath", hooks)
	}
	if separate {
		write("CLAUDE.md", "# Project\n\n@intent-kit/METHOD-RULES.md\n")
		write("intent-kit/.gitignore", "/.state/\n/record/\n")
		write("intent-kit/PROJECT-RULES.md", "# Project rules\n")
		setup(root, "no-hooks")
		write(".git/info/exclude", "/intent-kit/\n")
		git(root, "add", "-A")
		git(root, "commit", "-q", "-m", "code")
		setup(kit, "githooks")
		git(kit, "add", "-A")
		git(kit, "update-index", "--chmod=+x", "githooks/prepare-commit-msg") // as on every platform
		git(kit, "commit", "-q", "-m", "start")
	} else {
		write("CLAUDE.md", "# Project\n\n@intent-kit/METHOD-RULES.md\n")
		write(".gitignore", "intent-kit/.state/\nintent-kit/record/\n")
		setup(root, "intent-kit/githooks")
		git(root, "add", "-A")
		git(root, "update-index", "--chmod=+x", "intent-kit/githooks/prepare-commit-msg")
		git(root, "commit", "-q", "-m", "start")
	}
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "CLAUDE_CODE_") && !strings.HasPrefix(strings.ToUpper(kv), "IMGR_") {
			env = append(env, kv)
		}
	}
	env = append(env, "CLAUDE_CODE_SESSION_ID=test-session")
	return root, env
}

// kitRepo is the repository that holds the kit in a fixture.
func kitRepo(root string, separate bool) string {
	if separate {
		return filepath.Join(root, "intent-kit")
	}
	return root
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

// goEntry runs imgr entry's code in dir.
func goEntry(dir string, env []string, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := Run(dir, env, args, &out, &errb)
	return code, out.String(), errb.String()
}

func draftFile(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "draft.md")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

var drawnRe = regexp.MustCompile(`\b([A-Z]-[0-9A-Z]{4})\b`)

// Acceptance check 1: with no hub (no IMGR_URL or IMGR_TOKEN), an ID is drawn, an entry
// of each kind is added and the documents are committed, in both layouts.
func TestEntriesWithoutHub(t *testing.T) {
	for _, separate := range []bool{false, true} {
		name := "tracked"
		if separate {
			name = "separate"
		}
		t.Run(name, func(t *testing.T) {
			root, env := fixture(t, separate)
			repo := kitRepo(root, separate)
			start := gitOut(t, repo, "rev-parse", "HEAD")
			code, out, errs := goEntry(root, env, "id", "R")
			if code != 0 || !regexp.MustCompile(`^R-[0-9A-Z]{4}\n$`).MatchString(out) {
				t.Fatalf("id R: %d %q %q", code, out, errs)
			}
			drafts := map[string]string{
				"intent":     "---\nid: {ID}\ndate: 2026-11-29\n---\n\nWords.\n",
				"decision":   "---\nid: {ID}\ndate: 2026-11-29\nstatus: active\nfrom: []\nagreed_by: [Owner]\nreplaces: D-AAAA\n---\n# A decision\n",
				"lesson":     "---\nid: {ID}\nfound_by: [Owner]\n---\n# A lesson\n",
				"research":   "---\nid: {ID}\n---\n# A note\n",
				"concept":    "---\nid: {ID}\n---\n# A concept\n",
				"experiment": "---\nid: {ID}\n---\n# An experiment\n",
			}
			folders := map[string]string{"intent": "intent/log", "decision": "plan/decisions", "lesson": "plan/lessons",
				"research": "research", "concept": "concepts", "experiment": "experiments"}
			for _, kind := range []string{"intent", "decision", "lesson", "research", "concept", "experiment"} {
				code, out, errs := goEntry(root, env, kind, "--slug", "a-"+kind, "--file", draftFile(t, drafts[kind]))
				if code != 0 {
					t.Fatalf("%s: %d %s %s", kind, code, out, errs)
				}
				id := drawnRe.FindString(out)
				rel := "intent-kit/" + folders[kind] + "/" + id + "-a-" + kind + ".md"
				if kind == "experiment" {
					rel = "intent-kit/experiments/" + id + "-a-experiment/README.md"
				}
				if !strings.Contains(out, "entry: committed "+rel+" on main (") {
					t.Errorf("%s: %q", kind, out)
				}
				data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
				if err != nil || !strings.Contains(string(data), "id: "+id+"\n") {
					t.Errorf("%s: %s: %q %v", kind, rel, data, err)
				}
				if kind == "intent" && !strings.Contains(string(data), "id: "+id+"\nauthor: Owner\n") {
					t.Errorf("intent entry has no author: %q", data)
				}
				msg := gitOut(t, repo, "log", "-1", "--format=%B")
				if msg != "Add "+id+": a-"+kind+"\n\nSession: test-session" {
					t.Errorf("%s: commit message %q", kind, msg)
				}
			}
			// an intent entry left waiting, and the documents changed: one commit
			code, out, _ = goEntry(root, env, "intent", "--slug", "later", "--file", draftFile(t, drafts["intent"]), "--no-commit")
			id := drawnRe.FindString(out)
			if code != 0 || !strings.Contains(out, "wrote intent-kit/intent/log/"+id+"-later.md ("+id+"), not committed") {
				t.Fatalf("--no-commit: %d %q", code, out)
			}
			vision := filepath.Join(root, "intent-kit", "intent", "vision.md")
			old, _ := os.ReadFile(vision)
			os.WriteFile(vision, append(old, []byte("- From "+id+".\n")...), 0o600)
			code, out, errs = goEntry(root, env, "docs", "-m", "Vision: later")
			if code != 0 || !strings.Contains(out, "entry: committed "+id+" and the documents on main") {
				t.Fatalf("docs: %d %q %q", code, out, errs)
			}
			if msg := gitOut(t, repo, "log", "-1", "--format=%B"); msg != "Add "+id+"; Vision: later\n\nSession: test-session" {
				t.Errorf("docs commit: %q", msg)
			}
			if n := gitOut(t, repo, "rev-list", "--count", start+"..HEAD"); n != "7" {
				t.Errorf("%s commits, want 7", n)
			}
			if separate {
				if n := gitOut(t, root, "rev-list", "--count", "HEAD"); n != "1" {
					t.Errorf("the code repository has %s commits, want 1", n)
				}
			}
			if st := gitOut(t, repo, "status", "--porcelain"); st != "" {
				t.Errorf("left uncommitted: %q", st)
			}
		})
	}
}

// Acceptance check 3: a drawn ID is never one already used on a visible branch or in a
// checkout, nor all digits; an ID used twice is reported.
func TestIDsAvoidUsedOnes(t *testing.T) {
	root, env := fixture(t, false)
	runGit := func(args ...string) string { return gitOut(t, root, args...) }
	// I-ZZZZ is used only on another branch; I-YYYY only inside an uncommitted file
	runGit("checkout", "-q", "-b", "other")
	os.WriteFile(filepath.Join(root, "intent-kit/intent/log/I-ZZZZ-elsewhere.md"), []byte("x\n"), 0o600)
	runGit("add", "-A")
	runGit("commit", "-q", "-m", "other")
	runGit("checkout", "-q", "main")
	os.WriteFile(filepath.Join(root, "intent-kit/plan/notes.md"), []byte("see I-YYYY\n"), 0o600)
	draws := []string{"ZZZZ", "1234", "YYYY", "0001", "Q8RT"}
	old := randomID
	defer func() { randomID = old }()
	randomID = func() string {
		if len(draws) == 0 {
			return "ZZZZ"
		}
		s := draws[0]
		draws = draws[1:]
		return s
	}
	code, out, errs := goEntry(root, env, "id", "I")
	if code != 0 || out != "I-Q8RT\n" {
		t.Fatalf("id: %d %q %q (draws left %v)", code, out, errs, draws)
	}
	randomID = func() string { return "ZZZZ" }
	code, _, errs = goEntry(root, env, "id", "I")
	if code != 1 || errs != "kit: FAILED: couldn't find an unused I- identifier\n" {
		t.Errorf("no unused one: %d %q", code, errs)
	}
	randomID = old

	code, out, _ = goEntry(root, env, "duplicates")
	if code != 0 || !strings.Contains(out, "no identifier is used more than once") {
		t.Errorf("duplicates, none: %d %q", code, out)
	}
	os.WriteFile(filepath.Join(root, "intent-kit/plan/lessons/L-0002-x.md"), []byte("x\n"), 0o600)
	os.MkdirAll(filepath.Join(root, "intent-kit/plan/lessons"), 0o700)
	os.WriteFile(filepath.Join(root, "intent-kit/plan/lessons/L-0002-x.md"), []byte("x\n"), 0o600)
	os.WriteFile(filepath.Join(root, "intent-kit/plan/decisions/D-AAAA-again.md"), []byte("x\n"), 0o600)
	req := filepath.Join(root, "intent-kit/plan/requirements.md")
	old2, _ := os.ReadFile(req)
	os.WriteFile(req, append(old2, []byte("- **R-AB12** (target) Again.\n")...), 0o600)
	code, out, _ = goEntry(root, env, "duplicates")
	want1 := "entry: PROBLEM: D-AAAA is used more than once in this checkout (intent-kit/plan/decisions/D-AAAA-again.md, " +
		"intent-kit/plan/decisions/D-AAAA-old.md). Tell the owner: a person decides which keeps it, gives the other a new " +
		"identifier (imgr entry id D) and fixes the citations of the one that changed\n"
	if code != 1 || !strings.Contains(out, want1) || !strings.Contains(out, "R-AB12 is used more than once in this checkout "+
		"(intent-kit/plan/requirements.md, intent-kit/plan/requirements.md)") {
		t.Errorf("duplicates: %d %q", code, out)
	}
}

// fakeToken builds a likely secret at run time, so no source file or transcript holds one.
func fakeToken() string { return "gh" + "p_" + strings.Repeat("a1B2c3D4e5", 4) }

// Acceptance check 4: a draft holding a likely secret is refused, naming the kind and not
// the value, unless redaction or keeping is asked for.
func TestSecretGuard(t *testing.T) {
	root, env := fixture(t, false)
	tok := fakeToken()
	draft := draftFile(t, "---\nid: {ID}\nfound_by: [Owner]\n---\nThe key was "+tok+".\n")
	code, out, errs := goEntry(root, env, "lesson", "--slug", "leak", "--file", draft)
	if code != 1 || out != "" || !strings.Contains(errs, "entry: FAILED: intent-kit/plan/lessons/") ||
		!strings.Contains(errs, "would hold 1 possible secret(s): GitHub token ghp_... (44 chars).") || strings.Contains(errs, tok) {
		t.Fatalf("stop: %d %q %q", code, out, errs)
	}
	if st := gitOut(t, root, "status", "--porcelain", "--", "intent-kit/plan/lessons"); st != "" {
		t.Errorf("a refused entry was written: %q", st)
	}
	code, out, _ = goEntry(root, env, "lesson", "--slug", "leak", "--file", draft, "--redact-secrets")
	id := drawnRe.FindString(out)
	data, _ := os.ReadFile(filepath.Join(root, "intent-kit/plan/lessons", id+"-leak.md"))
	if code != 0 || !strings.Contains(out, "entry: redacted 1 possible secret(s) in intent-kit/plan/lessons/"+id+"-leak.md\n") ||
		!strings.Contains(string(data), "The key was [REDACTED:"+sha(tok)[:12]+"].") {
		t.Errorf("redact: %d %q %q", code, out, data)
	}
	code, out, _ = goEntry(root, env, "lesson", "--slug", "kept", "--file", draft, "--keep-secrets")
	id = drawnRe.FindString(out)
	data, _ = os.ReadFile(filepath.Join(root, "intent-kit/plan/lessons", id+"-kept.md"))
	if code != 0 || !strings.Contains(string(data), tok) {
		t.Errorf("keep: %d %q", code, out)
	}
	// the documents too
	vision := filepath.Join(root, "intent-kit/intent/vision.md")
	os.WriteFile(vision, []byte("# Vision\n\npassword = "+"Q1w2E3r4T5y6U7\n"), 0o600)
	code, _, errs = goEntry(root, env, "docs", "-m", "Vision: leak")
	if code != 1 || !strings.Contains(errs, "the documents would gain 1 possible secret(s): assigned secret Q1w2... (14 chars).") {
		t.Errorf("docs: %d %q", code, errs)
	}
	if st := gitOut(t, root, "diff", "--cached", "--name-only"); st != "" {
		t.Errorf("left staged: %q", st)
	}
}

func TestSecretDetectors(t *testing.T) {
	key := "-----BEGIN RSA PRIVATE KEY-----\n" + strings.Repeat("MIIEow", 10) + "\n-----END RSA PRIVATE KEY-----"
	for _, c := range []struct {
		text  string
		kinds []string
	}{
		{"x " + fakeToken() + " y", []string{"GitHub token"}},
		{"é" + fakeToken(), nil}, // no \b between é and g, as Python reads it
		{"AKIA" + "ABCDEFGHIJKLMNOP", []string{"AWS access key"}},
		{"AKIA" + "ABCDEFGHIJKLMNOPQ", nil},
		{"sk-" + "ant-" + strings.Repeat("x", 30), []string{"Anthropic key"}},
		{"sk-" + strings.Repeat("ab12", 9), []string{"API key (sk-)"}},
		{"https://user:" + "s3cr3tPassw0rd@host", []string{"password in a URL"}},
		{"api_key: \"" + "Q1w2E3r4T5y6U7" + "\"", []string{"assigned secret"}},
		{"password = " + "example_example_1", nil},
		{key, []string{"private key"}},
		{"-----BEGIN RSA PRIVATE KEY-----\nshort\n-----END RSA PRIVATE KEY-----", nil},
	} {
		var got []string
		for _, h := range findSecrets(c.text) {
			got = append(got, h.kind)
		}
		if strings.Join(got, ",") != strings.Join(c.kinds, ",") {
			t.Errorf("%q: %v, want %v", c.text, got, c.kinds)
		}
	}
	if m := maskSecret("private key", key); m != "BEGIN RSA PRIVATE KEY ("+strconv.Itoa(len(key))+" chars)" {
		t.Errorf("mask: %q", m)
	}
}

// imgr entry's refusals.
func TestRefusals(t *testing.T) {
	root, env := fixture(t, false)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"decision", "--slug", "x", "--file", draftFile(t, "---\nid: {ID}\n---\n")}, "entry: FAILED: a decision says who agreed to it: add `agreed_by: [<name>, ...]` to the draft's front matter\n"},
		{[]string{"decision", "--slug", "x", "--file", draftFile(t, "---\nid: {ID}\nagreed_by: []\nreplaces: D-ZZZZ\n---\n")}, "entry: FAILED: the draft replaces D-ZZZZ, and there is no such decision in intent-kit/plan/decisions/\n"},
		{[]string{"lesson", "--slug", "x", "--file", draftFile(t, "---\nid: {ID}\n---\n")}, "entry: FAILED: a lesson says who found the problem: add `found_by: [<name>, ...]` to the draft's front matter\n"},
		{[]string{"research", "--slug", "Bad_Slug", "--file", draftFile(t, "{ID}\n")}, "entry: FAILED: a slug is lowercase letters, digits and hyphens\n"},
		{[]string{"research", "--slug", "x", "--file", draftFile(t, "no id\n")}, "entry: FAILED: the draft has no {ID} placeholder\n"},
		{[]string{"intent", "--slug", "x", "--file", draftFile(t, "{ID} without front matter\n")}, "entry: FAILED: an intent entry needs front matter (--- ... ---) with its author:\n"},
		{[]string{"lesson", "--slug", "x", "--file", draftFile(t, "{ID}\n"), "--no-commit"}, "entry: FAILED: --no-commit is for intent entries and decisions\n"},
		{[]string{"lesson", "--slug", "x"}, "entry: FAILED: an entry needs --slug and --file\n"},
		{[]string{"docs", "--redact-secrets"}, "entry: FAILED: --redact-secrets is for entries; edit a secret out of a document yourself\n"},
		{[]string{"docs", "--no-entries", "--entries-only"}, "entry: FAILED: --no-entries leaves the entries out; --entry and --entries-only put them in\n"},
		{[]string{"lesson", "--entries-only"}, "entry: FAILED: --entry, --entries-only and --no-entries are for docs\n"},
		{[]string{"docs", "--entry", "intent-kit/plan/notes.md"}, "entry: FAILED: intent-kit/plan/notes.md isn't an intent entry (intent-kit/intent/log/I-XXXX-slug.md) or a decision\n"},
		{[]string{"docs", "--entry", "intent-kit/intent/log/I-QQQQ-gone.md"}, "entry: FAILED: intent-kit/intent/log/I-QQQQ-gone.md doesn't exist\n"},
		{[]string{"id", "RR"}, "entry: FAILED: a prefix is one letter (R, I, D, L, ...)\n"},
	} {
		code, out, errs := goEntry(root, env, c.args...)
		if code != 1 || errs != c.want {
			t.Errorf("%v: %d %q %q, want %q", c.args, code, out, errs, c.want)
		}
	}
	// no name for this clone: an intent entry without author: is refused
	gitOut(t, root, "config", "--unset", "intent-kit.name")
	code, _, errs := goEntry(root, env, "intent", "--slug", "x", "--file", draftFile(t, "---\nid: {ID}\n---\n"))
	if code != 1 || !strings.Contains(errs, "this clone hasn't been told who works in it") {
		t.Errorf("no author: %d %q", code, errs)
	}
	if code, _, _ := goEntry(root, env, "nonsense"); code != 2 {
		t.Errorf("an unknown kind: exit %d, want 2", code)
	}
	if code, out, _ := goEntry(root, env, "docs"); code != 0 || out != "entry: no document changes\n" {
		t.Errorf("docs with nothing: %d %q", code, out)
	}
}

func TestYAMLStr(t *testing.T) {
	for in, want := range map[string]string{"Owner": "Owner", "Jamie K.": "Jamie K.", "Zoë": "Zoë", "a: b": `"a: b"`,
		"trailing ": `"trailing "`, "é": `"` + `\` + `u00e9"`, "x\"y": `"x\"y"`} {
		if got := yamlStr(in); got != want {
			t.Errorf("yamlStr(%q) = %q, want %q", in, got, want)
		}
	}
}
