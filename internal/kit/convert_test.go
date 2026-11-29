package kit

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// W-NJDZ's acceptance checks, in both layouts: on a project set up with the Python kit,
// imgr kit convert lists what it will change and changes nothing until --apply; with it,
// the hooks, the commit hook, the rules and the kit's guides run imgr, with no Python tool
// left in use, and imgr kit check passes; nothing in the record changes (the intent log,
// vision, plan, decisions, lessons, research, concepts, experiments and the record
// repository); run again, it says there is nothing to do and changes nothing.

// pyGuides are kit guides as the Python kit wrote them: its calls of the tools.
var pyGuides = map[string]string{
	"intent/README.md": "# Intent log\n\n## Adding an entry\n\n" +
		"Extract it from the session transcript; never retype or paraphrase it:\n\n```\n" +
		"python intent-kit/tools/extract_human_messages.py <session-id> --list\n" +
		"python intent-kit/tools/extract_human_messages.py <session-id> --slug short-name --msg 4 5\n```\n\n" +
		"Each clone is told once who works in it (`python intent-kit/tools/kit.py whoami --set \"<name>\"`).\n\n" +
		"To land an entry and the documents in one commit, capture with `--no-commit`\n(either tool): the next " +
		"`entry.py docs -m \"...\"` commits it. Commit with `python3 \"$CLAUDE_PROJECT_DIR/intent-kit/tools/entry.py\" docs -m \"...\"`.\n",
	"plan/decisions/README.md": "# Decisions\n\nCreated with\n`python intent-kit/tools/entry.py decision --slug short-name --file draft.md`.\n",
	"plan/lessons/README.md":   "# Lessons\n\n`python intent-kit/tools/entry.py lesson --slug short-name --file draft.md`.\n",
	"research/README.md":       "# Research\n\n`python intent-kit/tools/entry.py research --slug short-name --file draft.md`.\n",
	"concepts/README.md":       "# Concepts\n\n`py -3 intent-kit/tools/entry.py concept --slug short-name --file draft.md`.\n",
	"experiments/README.md":    "# Experiments\n\nStart one with `python intent-kit/tools/entry.py experiment --slug x --file d.md`:\n",
	"README.md": "# The kit\n\nLand with `python intent-kit/tools/land.py`, sync with `python intent-kit/tools/sync.py`, " +
		"secrets with `python intent-kit/tools/record_secrets.py`.\n",
}

// recordFiles are the record's files in a fixture, as the Python kit left them: entries of
// every kind, the vision and requirements naming the Python tools (which must stay as they
// are), and a record repository with a session in it.
var recordFiles = map[string]string{
	"intent/log/I-0002-second.md":            "---\nid: I-0002\nauthor: Owner\n---\n\nRun python intent-kit/tools/entry.py, I said.\n",
	"plan/requirements.md":                   "# Requirements\n\nIdentifiers come from `python intent-kit/tools/entry.py id R`.\n\n- **R-AB12** (hard) Notes can be exported.\n",
	"plan/decisions/D-BBBB-tools.md":         "---\nid: D-BBBB\ndate: 2026-11-01\nstatus: active\nfrom: []\nagreed_by: [Owner]\n---\n# Use `python intent-kit/tools/kit.py check`\n",
	"plan/lessons/L-CCCC-slip.md":            "---\nid: L-CCCC\nfound_by: Owner\n---\n# A slip\n\nkit.py check caught it.\n",
	"research/N-DDDD-note.md":                "---\nid: N-DDDD\n---\n# A note\n",
	"concepts/C-EEEE-idea.md":                "---\nid: C-EEEE\n---\n# An idea\n",
	"experiments/E-FFFF-try.md":              "---\nid: E-FFFF\n---\n# A try with python intent-kit/tools/land.py\n",
	"experiments/E-GGGG-rig/notes/README.md": "# Inside an experiment\n\npython intent-kit/tools/entry.py stays here.\n",
	"intent/vision.md":                       "# Vision\n\nA notes tool, recorded with `python intent-kit/tools/capture_session.py`.\n\n## Open questions and tensions\n\nNone.\n",
}

// pythonKitProject is a fixture set up as the Python kit set projects up: its capture hooks
// and commit hook call Python, its rules and guides name the tools, its tools are in its
// folder, its config names the Python kit's version and no imgr version, and its record holds
// entries and a recorded session. Everything is committed.
func pythonKitProject(t *testing.T, separate bool) (root string, env []string) {
	t.Helper()
	root, _, env = kitFixture(t, separate)
	env = withEnv(env, "GIT_AUTHOR_NAME=Rec", "GIT_AUTHOR_EMAIL=rec@example.invalid",
		"GIT_COMMITTER_NAME=Rec", "GIT_COMMITTER_EMAIL=rec@example.invalid")
	settings := ".claude/settings.json"
	if separate {
		settings = ".claude/settings.local.json"
	}
	wfile(root, settings, hooksJSON(pythonHook, "30"))
	wfile(root, "intent-kit/githooks/prepare-commit-msg", pythonCommitHook)
	wfile(root, "intent-kit/METHOD.md", "# Method\n\nThe tools are in `intent-kit/tools/`.\n")
	wfile(root, "intent-kit/METHOD-RULES.md", "# Rules\n\nCapture with `python intent-kit/tools/extract_human_messages.py`.\n")
	for rel, text := range pyGuides {
		wfile(root, "intent-kit/"+rel, text)
	}
	for rel, text := range recordFiles {
		wfile(root, "intent-kit/"+rel, text)
	}
	// the Python kit's tools, as stand-ins (nothing runs them), and kitlib's helper module
	for name := range pyTools {
		wfile(root, "intent-kit/tools/"+name+".py", "# a stand-in for the Python kit's "+name+".py\n")
	}
	wfile(root, "intent-kit/tools/kitlib.py", "# a stand-in for the Python kit's kitlib.py\n")
	// its config: the Python kit's version and Python command, and no imgr version
	cfgPath := filepath.Join(root, "intent-kit", "config.json")
	data, _ := os.ReadFile(cfgPath)
	v, _ := pyLoads(data)
	cfg := v.(*pyObj)
	pyCfg := newObj()
	pyCfg.set("kit_version", "1.4.1")
	for _, key := range cfg.keys {
		if key != versionKey {
			pyCfg.set(key, cfg.m[key])
		}
		if key == "main_branch" {
			pyCfg.set("python", "python")
		}
	}
	os.WriteFile(cfgPath, []byte(pyDumps(pyCfg, true)+"\n"), 0o600)
	if code, o := runGoRecordTool(root, env, "kit", []string{"record"}, ""); code != 0 {
		t.Fatalf("record: %d %s", code, o)
	}
	rec := filepath.Join(root, "intent-kit", "record")
	wfile(rec, "sessions/abc.jsonl", "{\"type\":\"user\"}\n")
	sh(t, rec, env, "add", "-A")
	sh(t, rec, env, "commit", "-q", "-m", "session abc")
	repo := kitRepo(root, separate)
	sh(t, repo, env, "add", "-A")
	sh(t, repo, env, "update-index", "--chmod=+x", kitRel(separate, "githooks/prepare-commit-msg"))
	sh(t, repo, env, "commit", "-q", "-m", "set up with the Python kit")
	return root, env
}

// fileTree is every file under dir (outside .git folders), by slash path, with a hash of its
// content and its mode.
func fileTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		info, _ := d.Info()
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = fmt.Sprintf("%x %v", sha256.Sum256(data), info.Mode())
		return nil
	})
	return out
}

// convertRecord is the record of a fixture: its files' contents, and the record repository's
// files, commits, branches and status.
func convertRecord(t *testing.T, root string) string {
	t.Helper()
	kit := filepath.Join(root, "intent-kit")
	var lines []string
	for rel, h := range fileTree(t, kit) {
		if regexp.MustCompile(`^(intent/log/|intent/vision\.md$|plan/|research/|concepts/|experiments/|record/)`).MatchString(rel) &&
			!regexp.MustCompile(`^[a-z]+(/[a-z]+)?/README\.md$`).MatchString(rel) {
			lines = append(lines, rel+" "+h)
		}
	}
	rec := filepath.Join(kit, "record")
	lines = append(lines, "log "+gitOut(t, rec, "log", "--all", "--format=%H %s"),
		"status "+gitOut(t, rec, "status", "--porcelain", "--ignored"),
		"refs "+gitOut(t, rec, "show-ref"))
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func convert(t *testing.T, root string, env []string, args ...string) string {
	t.Helper()
	var out, errb bytes.Buffer
	if code := KitRun(root, env, append([]string{"convert"}, args...), &out, &errb); code != 0 {
		t.Fatalf("convert %v: %d\n%s%s", args, code, out.String(), errb.String())
	}
	return out.String()
}

func TestConvertPythonKitProject(t *testing.T) {
	layouts(t, func(t *testing.T, separate bool) {
		root, env := pythonKitProject(t, separate)
		record := convertRecord(t, root)
		if !strings.Contains(record, "experiments/E-GGGG-rig/notes/README.md") || !strings.Contains(record, "record/sessions/abc.jsonl") {
			t.Fatalf("the snapshot misses part of the record:\n%s", record)
		}
		before := fileTree(t, root)

		// listed first, changing nothing
		plan := convert(t, root, env)
		settings := ".claude/settings.json"
		if separate {
			settings = ".claude/settings.local.json"
		}
		for _, want := range []string{"would change these files, and nothing in the record",
			"would: intent-kit/METHOD-RULES.md: render it", "would: " + settings + ": have the capture hooks run imgr capture-session",
			"would: intent-kit/githooks/prepare-commit-msg: have imgr kit commit-msg", "would: intent-kit/intent/README.md: name imgr's commands",
			"would: intent-kit/plan/decisions/README.md", "would: intent-kit/README.md", "would: intent-kit/config.json: say its kit files are imgr's",
			"intent-kit/tools/ (the Python tools) is left in place", "run imgr kit convert --apply"} {
			if !strings.Contains(plan, want) {
				t.Errorf("the plan doesn't say %q:\n%s", want, plan)
			}
		}
		if strings.Contains(plan, "done:") || strings.Contains(plan, "vision.md") || strings.Contains(plan, "requirements.md") ||
			strings.Contains(plan, "E-FFFF") || strings.Contains(plan, "E-GGGG") {
			t.Errorf("the plan names the record or claims to have done something:\n%s", plan)
		}
		if after := fileTree(t, root); fmt.Sprint(after) != fmt.Sprint(before) {
			t.Fatalf("listing the changes changed files")
		}

		done := convert(t, root, env, "--apply")
		if strings.Count(done, "kit: done: ") != strings.Count(plan, "kit: would: ") || !strings.Contains(done, "converted; commit these files") {
			t.Errorf("--apply didn't do what was listed:\n%s\n%s", plan, done)
		}
		if got := convertRecord(t, root); got != record {
			t.Fatalf("the record changed:\nbefore:\n%s\nafter:\n%s", record, got)
		}

		// no Python tool left in use: the hooks, the commit hook, the rules and the guides
		for _, rel := range []string{settings, "intent-kit/githooks/prepare-commit-msg", "intent-kit/METHOD-RULES.md", "intent-kit/METHOD.md"} {
			data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			if s := string(data); strings.Contains(s, "python") || pyToolNameRe.MatchString(s) {
				t.Errorf("%s still names Python:\n%s", rel, s)
			}
		}
		for rel := range pyGuides {
			data, _ := os.ReadFile(filepath.Join(root, "intent-kit", filepath.FromSlash(rel)))
			if s := string(data); strings.Contains(s, "python") || strings.Contains(s, "py -3") || strings.Contains(s, "tools/") {
				t.Errorf("%s still calls a Python tool:\n%s", rel, s)
			}
		}
		intent, _ := os.ReadFile(filepath.Join(root, "intent-kit", "intent", "README.md"))
		for _, want := range []string{"imgr extract <session-id> --list", "imgr kit whoami --set", "(`imgr extract` or `imgr entry intent`)",
			"imgr entry docs -m", "Extract it from the session transcript with `imgr`"} {
			if !strings.Contains(string(intent), want) {
				t.Errorf("intent/README.md doesn't say %q:\n%s", want, intent)
			}
		}
		if strings.Contains(done, "still names a Python tool in prose") {
			t.Errorf("a mention of a tool is left:\n%s", done)
		}

		// committed as the owner would, imgr kit check passes
		repo := kitRepo(root, separate)
		sh(t, repo, env, "add", "-A")
		sh(t, repo, env, "commit", "-q", "-m", "converted to imgr")
		var out, errb bytes.Buffer
		if code := KitRun(root, env, []string{"check"}, &out, &errb); code != 0 || strings.Contains(out.String(), "PROBLEM") {
			t.Fatalf("check after converting: %d\n%s%s", code, out.String(), errb.String())
		}
		if got := convertRecord(t, root); got != record {
			t.Fatalf("the record changed:\nbefore:\n%s\nafter:\n%s", record, got)
		}

		// run again: nothing to do, nothing changed
		converted := fileTree(t, root)
		for _, args := range [][]string{nil, {"--apply"}} {
			again := convert(t, root, env, args...)
			if strings.Contains(again, "would:") || strings.Contains(again, "done:") ||
				!strings.Contains(again, "nothing to convert") {
				t.Errorf("convert %v a second time:\n%s", args, again)
			}
		}
		if after := fileTree(t, root); fmt.Sprint(after) != fmt.Sprint(converted) {
			t.Errorf("converting a second time changed files")
		}
		if s := gitOut(t, repo, "status", "--porcelain"); s != "" {
			t.Errorf("converting a second time left changes:\n%s", s)
		}
	})
}

// A converted project's own rules that name a Python tool are reported, not changed.
func TestConvertLeavesOwnersRules(t *testing.T) {
	layouts(t, func(t *testing.T, separate bool) {
		root, env := pythonKitProject(t, separate)
		rel := "CLAUDE.md"
		if separate {
			rel = "intent-kit/PROJECT-RULES.md"
		}
		text := "# Project\n\nAlways run `python intent-kit/tools/kit.py check` first.\n\n@intent-kit/METHOD-RULES.md\n"
		wfile(root, rel, text)
		out := convert(t, root, env, "--apply")
		if !strings.Contains(out, "kit: note: "+rel+" (kit.py) still names a Python tool") {
			t.Errorf("the owner's rules aren't reported:\n%s", out)
		}
		data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if !strings.Contains(string(data), "python intent-kit/tools/kit.py check") {
			t.Errorf("%s was reworded:\n%s", rel, data)
		}
	})
}

func TestToImgrCalls(t *testing.T) {
	for in, want := range map[string]string{
		"python intent-kit/tools/entry.py docs -m x":                       "imgr entry docs -m x",
		"`python3 intent-kit/tools/kit.py check`":                          "`imgr kit check`",
		`python "$CLAUDE_PROJECT_DIR/intent-kit/tools/capture_session.py"`: "imgr capture-session",
		"py -3 kit/tools/land.py main":                                     "imgr land main",
		"/usr/bin/python3 intent-kit/tools/sync.py --quiet":                "imgr sync --quiet",
		"python.exe intent-kit/tools/record_secrets.py scan":               "imgr record-secrets scan",
		"intent-kit/tools/extract_human_messages.py S --list":              "imgr extract S --list",
		"entry.py refuses it":                                              "entry.py refuses it",
		"The next `entry.py docs -m \"...\"` commits it":                   "The next `imgr entry docs -m \"...\"` commits it",
		"`kit.py` is the tool":                                             "`kit.py` is the tool",
		"happy intent-kit/tools/kitlib.py":                                 "happy intent-kit/tools/kitlib.py",
	} {
		if got := toImgrCalls(in); got != want {
			t.Errorf("toImgrCalls(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestConvertWritesOnlyWithApply(t *testing.T) {
	for args, want := range map[string]bool{"convert": false, "convert --apply": true, "convert --ap": true, "convert --help": false} {
		if got := KitWrites(strings.Fields(args)); got != want {
			t.Errorf("KitWrites(%q) = %v, want %v", args, got, want)
		}
	}
}
