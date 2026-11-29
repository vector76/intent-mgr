package kit

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// W-G740's acceptance checks, against the kit's own Python tools on the same input, in both
// layouts: check reports the same problems and notes for each kind it knows; render writes
// the same METHOD-RULES.md byte for byte; retention, cite, attribute and uninstall make the
// same changes with the same messages; land and sync land, refuse and change nothing alike.

// kstep is one command run by both: kit.py, land.py or sync.py, and its imgr counterpart.
type kstep struct {
	tool   string // "kit", "land" or "sync"
	dir    string // where it runs, relative to the project folder ("" for the folder itself)
	args   []string
	before func(root, home string) // edits made first, the same in both runs
}

var (
	hexRe     = regexp.MustCompile(`\b[0-9a-f]{7,40}\b`)
	tempNoise = regexp.MustCompile(`(?m)^(hint|warning: in the working copy).*\n`)
)

// kitFixture is a fixture with its own home folder and an environment pointing at it, with
// commit times fixed so both runs' commits match.
func kitFixture(t *testing.T, separate bool) (root, home string, env []string) {
	root, env = fixture(t, separate)
	home = t.TempDir()
	env = withEnv(env, "USERPROFILE="+home, "HOME="+home,
		"GIT_AUTHOR_DATE=2026-11-29T12:00:00Z", "GIT_COMMITTER_DATE=2026-11-29T12:00:00Z")
	return root, home, env
}

func sh(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return string(out)
}

func wfile(root, rel, text string) {
	p := filepath.Join(root, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.WriteFile(p, []byte(text), 0o600)
}

// runPyTool runs one of the kit's Python tools (from the tools folder of the checkout the
// step runs in) the way the rules tell agents to: from that folder.
func runPyTool(t *testing.T, py, dir, tools string, env []string, tool string, args []string) (int, string) {
	t.Helper()
	cmd := exec.Command(py, append([]string{filepath.Join(tools, tool+".py")}, args...)...)
	cmd.Dir, cmd.Env = dir, env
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

func runGoTool(dir string, env []string, tool string, args []string) (int, string) {
	var out, errb bytes.Buffer
	var code int
	switch tool {
	case "kit":
		code = KitRun(dir, env, args, &out, &errb)
	case "land":
		code = LandRun(dir, env, args, &out, &errb)
	case "sync":
		code = SyncRun(dir, env, args, &out, &errb)
	}
	return code, out.String() + "|" + errb.String()
}

func normTool(s, root, home string) string {
	for _, r := range []string{home, root} {
		for _, form := range []string{r, filepath.ToSlash(r), resolve(r), filepath.ToSlash(resolve(r))} {
			s = strings.ReplaceAll(s, form, "<ROOT>")
		}
	}
	s = hexRe.ReplaceAllString(s, "<SHA>")
	return tempNoise.ReplaceAllString(s, "")
}

// kitState is what the steps leave behind: every repository's history, branches and status,
// their git config that the kit sets, and the files the kit's tools write.
func kitState(t *testing.T, root, home string, separate bool, env []string) string {
	var b strings.Builder
	repos := []string{root}
	if separate {
		repos = append(repos, filepath.Join(root, "intent-kit"))
	}
	for _, r := range repos {
		b.WriteString("== " + r + "\n")
		// land.py hands commit-tree its message in text mode, which on Windows writes CRLF into
		// a merge commit's message; imgr land writes LF, as land.py does elsewhere
		b.WriteString(strings.ReplaceAll(sh(t, r, env, "log", "--all", "--format=%s%n%b", "--name-status", "--no-renames"), "", ""))
		b.WriteString(sh(t, r, env, "branch", "-v", "--no-abbrev"))
		b.WriteString(sh(t, r, env, "status", "--porcelain", "-uall"))
		for _, key := range []string{"core.hooksPath", "intent-kit.name"} {
			cmd := exec.Command("git", "-C", r, "config", "--get", key)
			out, _ := cmd.Output()
			b.WriteString(key + "=" + string(out))
		}
	}
	files := []string{"CLAUDE.md", ".claude/settings.json", ".claude/settings.local.json", "intent-kit/config.json",
		"intent-kit/METHOD-RULES.md", "intent-kit/intent/vision.md"}
	logs, _ := filepath.Glob(filepath.Join(root, "intent-kit", "intent", "log", "*.md"))
	for _, l := range logs {
		rel, _ := filepath.Rel(root, l)
		files = append(files, filepath.ToSlash(rel))
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			b.WriteString("-- " + f + ": none\n")
			continue
		}
		b.WriteString("-- " + f + ":\n" + string(data) + "\n")
	}
	data, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	b.WriteString("-- home settings: " + string(data) + "\n")
	if err != nil {
		b.WriteString("(none)\n")
	}
	return normTool(b.String(), root, home)
}

// compareKitSteps runs the steps in two copies of a fixture, kit.py's tools in one and imgr's
// code in the other, and compares what each step prints, its exit code, and what is left.
func compareKitSteps(t *testing.T, separate bool, steps []kstep) {
	t.Helper()
	py := findPython()
	if py == "" {
		t.Skip("python is needed to compare with the kit's tools")
	}
	if _, err := os.Stat(filepath.Join("..", "..", "intent-kit", "tools", "kit.py")); err != nil {
		t.Skip("this project's kit.py isn't here")
	}
	pRoot, pHome, pEnv := kitFixture(t, separate)
	gRoot, gHome, gEnv := kitFixture(t, separate)
	for i, s := range steps {
		if s.before != nil {
			s.before(pRoot, pHome)
			s.before(gRoot, gHome)
		}
		tools := filepath.Join("intent-kit", "tools")
		if separate && s.dir != "" {
			tools = "tools" // a worktree of the kit's own repository is a kit folder
		}
		pc, po := runPyTool(t, py, filepath.Join(pRoot, s.dir), tools, pEnv, s.tool, s.args)
		gc, gout := runGoTool(filepath.Join(gRoot, s.dir), gEnv, s.tool, s.args)
		if pc != gc {
			t.Errorf("step %d %s %v: exit %d from Python, %d from Go\npy: %s\ngo: %s", i, s.tool, s.args, pc, gc, po, gout)
			continue
		}
		if pc == 2 && strings.Contains(po, "usage:") {
			continue // a wrong command line: argparse's wording isn't kept
		}
		pn, gn := normTool(po, pRoot, pHome), normTool(gout, gRoot, gHome)
		t.Logf("step %d %s %v: %d %s", i, s.tool, s.args, pc, pn)
		if pn != gn {
			t.Errorf("step %d %s %v:\nPython: %q\nGo:     %q", i, s.tool, s.args, pn, gn)
		}
	}
	if ps, gs := kitState(t, pRoot, pHome, separate, pEnv), kitState(t, gRoot, gHome, separate, gEnv); ps != gs {
		if d := os.Getenv("KIT_PARITY_DUMP"); d != "" {
			os.WriteFile(filepath.Join(d, "py.txt"), []byte(ps), 0o600)
			os.WriteFile(filepath.Join(d, "go.txt"), []byte(gs), 0o600)
		}
		t.Errorf("what is left differs:\n--- Python:\n%s\n--- Go:\n%s", ps, gs)
	}
}

func bothLayouts(t *testing.T, steps func(separate bool) []kstep) {
	for _, separate := range []bool{false, true} {
		name := "tracked"
		if separate {
			name = "separate"
		}
		t.Run(name, func(t *testing.T) { compareKitSteps(t, separate, steps(separate)) })
	}
}

// kitRel is a path inside the kit folder, relative to the kit's repository.
func kitRel(separate bool, rel string) string {
	if separate {
		return rel
	}
	return "intent-kit/" + rel
}

func gitEnv(root string) []string {
	return append(os.Environ(), "GIT_AUTHOR_DATE=2026-11-29T12:00:00Z", "GIT_COMMITTER_DATE=2026-11-29T12:00:00Z",
		"CLAUDE_CODE_SESSION_ID=test-session")
}

// commitIn commits everything in the kit's repository.
func commitIn(t *testing.T, separate bool, msg string) func(root, home string) {
	return func(root, home string) {
		repo := kitRepo(root, separate)
		sh(t, repo, gitEnv(root), "add", "-A")
		sh(t, repo, gitEnv(root), "commit", "-q", "-m", msg)
	}
}

func seq(fs ...func(root, home string)) func(root, home string) {
	return func(root, home string) {
		for _, f := range fs {
			f(root, home)
		}
	}
}

func put(rel, text string) func(root, home string) {
	return func(root, home string) { wfile(root, rel, text) }
}

func putHome(rel, text string) func(root, home string) {
	return func(root, home string) { wfile(home, rel, text) }
}

func del(rel string) func(root, home string) {
	return func(root, home string) { os.Remove(filepath.Join(root, filepath.FromSlash(rel))) }
}

const goodHook = `python \"$CLAUDE_PROJECT_DIR/intent-kit/tools/capture_session.py\"`

func hooksJSON(cmd string, endTimeout string) string {
	h := func(extra string) string {
		return `[{"hooks": [{"type": "command", "command": "` + cmd + `"` + extra + `}]}]`
	}
	end := ""
	if endTimeout != "" {
		end = `, "timeout": ` + endTimeout
	}
	return `{"model": "x", "hooks": {"SessionStart": ` + h("") + `, "Stop": ` + h("") + `, "SessionEnd": ` + h(end) +
		`, "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "other"}]}]}}`
}

func TestKitCheckParity(t *testing.T) {
	bothLayouts(t, func(separate bool) []kstep {
		hookSettings := ".claude/settings.json"
		if separate {
			hookSettings = ".claude/settings.local.json"
		}
		transcripts := func(root, home string) string {
			return filepath.Join(home, ".claude", "projects", mangle(resolve(kitRepo(root, separate))))
		}
		check := func(before ...func(root, home string)) kstep {
			return kstep{tool: "kit", args: []string{"check"}, before: seq(before...)}
		}
		wtDir := func(name string) string {
			if separate {
				return "intent-kit/.wt/" + name
			}
			return ".wt/" + name
		}
		return []kstep{
			// the fixture: stale rules, no METHOD.md, no hooks, record/ not a repository, retention unset
			check(),
			check(put("intent-kit/METHOD.md", "# Method\n"),
				func(root, home string) { initRecord(t, root) },
				put(hookSettings, hooksJSON("python capture_session.py", ""))),
			check(put("intent-kit/record/.gitattributes", "transcript-dirs.txt merge=union\n"),
				put(hookSettings, hooksJSON(goodHook, "")),
				putHome(".claude/settings.json", `{"cleanupPeriodDays": 100}`)),
			check(put(hookSettings, hooksJSON(goodHook, "30")),
				put(".claude/settings.json", `{"cleanupPeriodDays": 9999, "hooks": `+strings.TrimPrefix(strings.TrimSuffix(hooksJSON(goodHook, "30"), "}"), `{"model": "x", "hooks": `)+`}`),
				putHome(".claude/settings.json", `{"cleanupPeriodDays": 99999}`)),
			check(put(".claude/settings.json", hooksJSON(goodHook, "30")),
				put("intent-kit/intent/vision.md", "# Vision\n\nNo section.\n"),
				put("intent-kit/README.md", "Run to_main.py.\n"),
				del("intent-kit/tools/land.py"),
				putHome(".claude/settings.json", `{not json`)),
			// a changed entry, an identifier used twice, an entry naming no author, a wrong hooksPath
			check(put("intent-kit/intent/log/I-0001-first.md", "---\nid: I-0001\nauthor: Owner\n---\n\nOther words.\n"),
				put("intent-kit/intent/log/I-0002-anon.md", "---\nid: I-0002\n---\n\nNobody's.\n"),
				commitIn(t, separate, "edit"),
				put("intent-kit/plan/decisions/D-AAAA-twice.md", "---\nid: D-AAAA\n---\n"),
				func(root, home string) {
					sh(t, kitRepo(root, separate), nil, "config", "core.hooksPath", "elsewhere")
				},
				putHome(".claude/settings.json", `[1, 2]`)),
			// transcripts that yield no typed message, the record's open secrets, sources
			check(del("intent-kit/plan/decisions/D-AAAA-twice.md"),
				func(root, home string) {
					jsonl(t, filepath.Join(transcripts(root, home), "s1.jsonl"),
						map[string]any{"type": "assistant", "timestamp": "2026-11-29T10:00:00Z", "sessionId": "s1"})
					wfile(root, "intent-kit/record/.git/intent-kit-secrets.json",
						`{"scanned": {}, "found": {"aaa": {"kind": "x"}, "bbb": {"kind": "y"}, "ccc": {}}}`)
					wfile(root, "intent-kit/record/redactions.txt", "aaa\n")
					wfile(root, "intent-kit/record/secrets-ignored.txt", "ccc\n")
					sh(t, kitRepo(root, separate), nil, "config", "core.hooksPath", kitRel(separate, "githooks"))
				}),
			check(func(root, home string) {
				jsonl(t, filepath.Join(transcripts(root, home), "s2.jsonl"), human("2026-11-29T10:01:00Z", "s2", "Hello."))
				cfg, _ := os.ReadFile(filepath.Join(root, "intent-kit", "config.json"))
				s := strings.Replace(string(cfg), `"python": "python"`, `"python": "no-such-python-here"`, 1)
				s = strings.Replace(s, `"kit_version"`, `"sources": {"x": [1]}, "kit_version"`, 1)
				wfile(root, "intent-kit/config.json", s)
			}),
			// record/ tracked, then not ignored; CLAUDE.md without the import
			check(put("CLAUDE.md", "# Project\n"),
				func(root, home string) {
					cfg, _ := os.ReadFile(filepath.Join(root, "intent-kit", "config.json"))
					wfile(root, "intent-kit/config.json", strings.Replace(string(cfg), `"no-such-python-here"`, `"python"`, 1))
					ign := ".gitignore"
					if separate {
						ign = "intent-kit/.gitignore"
					}
					wfile(root, ign, "__pycache__/\n")
				}),
			check(func(root, home string) {
				repo := kitRepo(root, separate)
				wfile(root, "intent-kit/record/notes/n.md", "x\n")
				rec := filepath.Join(root, "intent-kit", "record")
				os.Rename(filepath.Join(rec, ".git"), filepath.Join(rec, "git-aside"))
				sh(t, repo, gitEnv(root), "add", "-f", kitRel(separate, "record/notes/n.md"))
				os.Rename(filepath.Join(rec, "git-aside"), filepath.Join(rec, ".git"))
			}),
			// from a worktree: an identifier used twice on main, but not in this checkout
			{tool: "kit", args: []string{"check"}, dir: wtDir("w1"), before: func(root, home string) {
				repo := kitRepo(root, separate)
				wfile(repo, ".git/info/exclude", "/.wt/\n")
				sh(t, repo, gitEnv(root), "worktree", "add", "-q", "-b", "w1", filepath.Join(root, filepath.FromSlash(wtDir("w1"))))
				rel := kitRel(separate, "plan/decisions/D-AAAA-again.md")
				wfile(repo, rel, "---\nid: D-AAAA\n---\n")
				sh(t, repo, gitEnv(root), "add", "--", rel)
				sh(t, repo, gitEnv(root), "commit", "-q", "-m", "twice on main", "--", rel)
			}},
			// no config at all
			check(del("intent-kit/config.json")),
		}
	})
}

func TestKitRenderParity(t *testing.T) {
	bothLayouts(t, func(separate bool) []kstep {
		hookSettings := ".claude/settings.json"
		if separate {
			hookSettings = ".claude/settings.local.json"
		}
		render := func(before ...func(root, home string)) kstep {
			return kstep{tool: "kit", args: []string{"render"}, before: seq(before...)}
		}
		return []kstep{
			render(put(hookSettings, hooksJSON("python old.py capture_session.py", "5"))),
			render(),
			{tool: "kit", args: []string{"check"}},
			render(put("CLAUDE.md", "# Project\n\nKeep it short.\n\n<!-- intent-kit:begin -->\nold rules\n<!-- intent-kit:end -->\n\nAfter.\n"),
				put(hookSettings, `{"hooks": {"SessionEnd": [{"hooks": [{"command": "py capture_session.py", "timeout": 60}]}]}, "é": "ü"}`)),
			render(del("CLAUDE.md"), put("intent-kit/METHOD-RULES.md", "edited by hand\n")),
			render(func(root, home string) {
				cfg, _ := os.ReadFile(filepath.Join(root, "intent-kit", "config.json"))
				s := strings.Replace(string(cfg), `"python": "python"`, `"python": "py -3"`, 1)
				s = strings.Replace(s, `"landing": "linear"`, `"landing": "merge", "backplane": true, "agents": "any"`, 1)
				wfile(root, "intent-kit/config.json", s)
			}),
		}
	})
}

func TestKitRetentionParity(t *testing.T) {
	bothLayouts(t, func(separate bool) []kstep {
		ret := func(args []string, before ...func(root, home string)) kstep {
			return kstep{tool: "kit", args: append([]string{"retention"}, args...), before: seq(before...)}
		}
		return []kstep{
			ret(nil),
			ret([]string{"--set", "0"}),
			ret([]string{"--set", "9999"}),
			ret(nil, put(".claude/settings.json", `{"cleanupPeriodDays": 5}`), put(".claude/settings.local.json", `{"cleanupPeriodDays": 7.5}`)),
			ret([]string{"--set", "12000"}, putHome(".claude/settings.json", "{\n  \"théme\": \"dark\",\n  \"cleanupPeriodDays\": 30.5,\n  \"n\": [1, 2.0, 1e20, null, true]\n}\n")),
			ret(nil, putHome(".claude/settings.json", `{"cleanupPeriodDays": 1000000}`)),
			ret([]string{"--set", "3"}, putHome(".claude/settings.json", `{"a": 1,}`)),
			ret(nil),
			ret([]string{"--set", "3"}, putHome(".claude/settings.json", `["a"]`)),
			ret([]string{"--set=40"}, putHome(".claude/settings.json", `{"cleanupPeriodDays": true}`)),
		}
	})
}

func TestKitCiteParity(t *testing.T) {
	bothLayouts(t, func(separate bool) []kstep {
		tr := filepath.Join("session.jsonl")
		write := func(root, home string) {
			jsonl(t, filepath.Join(root, tr),
				human("2026-11-29T10:00:00Z", "s-1", "Make it publishable."),
				agent("2026-11-29T10:00:30Z", "s-1", "Sure."),
				human("2026-11-29T10:01:00Z", "s-1", "With research and experiments."))
		}
		cite := func(args ...string) kstep { return kstep{tool: "kit", args: append([]string{"cite"}, args...)} }
		return []kstep{
			{tool: "kit", args: []string{"cite", tr, "--msg", "1", "--keys", "visibility"}, before: write},
			cite(tr, "--msg", "1", "2", "--keys", "visibility, layers,"),
			cite(tr, "--msg", "2", "2", "--keys", "stances"),
			cite(tr, "--msg", "3", "--keys", "layers"),
			cite(tr, "--msg", "1", "--keys", "sources,bogus,layers"),
			cite("no-such-session", "--msg", "1", "--keys", "layers"),
			{tool: "kit", args: []string{"cite", tr, "--ms", "1", "--k=project"}, before: func(root, home string) {
				wfile(root, "intent-kit/config.json", "{\n  \"project\": \"Ünï\",\n  \"layers\": [\"research\"]\n}\n")
			}},
			cite(tr, "--msg", "x", "--keys", "layers"),
		}
	})
}

func TestKitAttributeParity(t *testing.T) {
	bothLayouts(t, func(separate bool) []kstep {
		attr := func(args []string, before ...func(root, home string)) kstep {
			return kstep{tool: "kit", args: append([]string{"attribute"}, args...), before: seq(before...)}
		}
		return []kstep{
			attr([]string{"Someone"}),
			attr([]string{"O'Brien Jr."},
				put("intent-kit/intent/log/I-0002-a.md", "---\nid: I-0002\ndate: 2026-11-01\n---\n\nWords a.\n"),
				put("intent-kit/intent/log/I-0003-b.md", "---\nid: I-0003\ncaptured_from: x\ndate: 2026-11-01\n---\n\nWords b.\n---\nmore\n"),
				commitIn(t, separate, "older entries")),
			attr([]string{"  "}),
			attr([]string{"Ann: B"}, put("intent-kit/intent/log/I-0003-b.md", "changed\n")),
			attr([]string{"Ann: B", "--apply"}),
			attr([]string{"Ann: B", "--apply"}, commitIn(t, separate, "restore")),
			attr([]string{"Ann: B", "--apply"},
				put("intent-kit/intent/log/I-0004-c.md", "---\r\nid: I-0004\r\n---\r\n\r\nCRLF.\r\n"), commitIn(t, separate, "crlf")),
			attr([]string{"Ann"}),
		}
	})
}

func TestKitUninstallParity(t *testing.T) {
	bothLayouts(t, func(separate bool) []kstep {
		hookSettings := ".claude/settings.json"
		if separate {
			hookSettings = ".claude/settings.local.json"
		}
		un := func(args []string, before ...func(root, home string)) kstep {
			return kstep{tool: "kit", args: append([]string{"uninstall"}, args...), before: seq(before...)}
		}
		return []kstep{
			un(nil, put(hookSettings, hooksJSON(goodHook, "30"))),
			un([]string{"--apply"}),
			un(nil),
			un([]string{"--apply"},
				put("CLAUDE.md", "# P\n\n"+"## How this project keeps its record\n\nThis project follows the intent-kit method. Everything the kit adds is in `intent-kit/`: `intent-kit/METHOD.md` explains the method, and the working rules below are generated into `intent-kit/METHOD-RULES.md` from `intent-kit/config.json`. Project-specific rules belong in this file, not that one.\n\n@intent-kit/METHOD-RULES.md\n"),
				put(hookSettings, `{"hooks": {"Stop": [{"hooks": [{"command": "x capture_session.py"}]}], "Other": []}}`),
				func(root, home string) {
					initRecord(t, root)
				}),
			un([]string{"--apply"}, put(hookSettings, `{"hooks": {"Stop": [{"hooks": [{"command": "x capture_session.py"}]}]}}`),
				put("CLAUDE.md", "@intent-kit/METHOD-RULES.md\n")),
		}
	})
}

func TestLandSyncParity(t *testing.T) {
	bothLayouts(t, func(separate bool) []kstep {
		// worktrees of the kit's repository, inside the project folder and ignored by it
		wt := func(name string) string {
			if separate {
				return "intent-kit/.wt/" + name
			}
			return ".wt/" + name
		}
		addWT := func(name string) func(root, home string) {
			return func(root, home string) {
				repo := kitRepo(root, separate)
				wfile(repo, ".git/info/exclude", "/.wt/\n")
				sh(t, repo, gitEnv(root), "worktree", "add", "-q", "-b", name, filepath.Join(root, filepath.FromSlash(wt(name))))
			}
		}
		inWT := func(name, rel, text string) func(root, home string) {
			return func(root, home string) {
				dir := filepath.Join(root, filepath.FromSlash(wt(name)))
				path := rel
				if !separate {
					path = "intent-kit/" + rel
				}
				wfile(dir, path, text)
				sh(t, dir, gitEnv(root), "add", "-A")
				sh(t, dir, gitEnv(root), "commit", "-q", "-m", "on "+name+": "+path)
			}
		}
		onMain := func(rel, text string) func(root, home string) {
			return seq(put("intent-kit/"+rel, text), commitIn(t, separate, "on main: "+rel))
		}
		land := func(args []string, before ...func(root, home string)) kstep {
			return kstep{tool: "land", args: args, before: seq(before...)}
		}
		syncIn := func(name string, before ...func(root, home string)) kstep {
			return kstep{tool: "sync", dir: wt(name), before: seq(before...)}
		}
		return []kstep{
			land(nil),
			land([]string{"nosuch"}),
			land([]string{"b1"}, addWT("b1")),
			syncIn("b1"),
			land([]string{"b1", "--dry-run"}, inWT("b1", "plan/decisions/D-BBBB-new.md", "---\nid: D-BBBB\n---\n"), onMain("research/a.md", "a\n")),
			syncIn("b1", put(wt("b1")+"/"+kitRel(separate, "scratch.txt"), "dirty\n")),
			land([]string{"b1"}),
			land([]string{"b1"}, del(wt("b1")+"/"+kitRel(separate, "scratch.txt"))),
			land([]string{"b1"}),
			// an identifier used twice in the combined result
			land([]string{"b2"}, addWT("b2"), inWT("b2", "plan/decisions/D-CCCC-one.md", "---\nid: D-CCCC\n---\n"),
				onMain("plan/decisions/D-CCCC-two.md", "---\nid: D-CCCC\n---\n")),
			syncIn("b2"),
			// a conflict: nothing changes
			land([]string{"b3"}, addWT("b3"), inWT("b3", "intent/vision.md", "# Vision\n\nB3's.\n"),
				onMain("intent/vision.md", "# Vision\n\nMain's.\n")),
			syncIn("b3"),
			// main has moved and the branch has nothing of its own: a fast-forward
			syncIn("b4", addWT("b4"), onMain("research/b.md", "b\n")),
			land([]string{"b4", "--no-push"}),
		}
	})
}

// The rendered rules are byte-identical to kit.py's render_rules for the same config, in both
// layouts, over every setting the rules depend on.
func TestRenderRulesMatchesKitPy(t *testing.T) {
	py := findPython()
	if py == "" {
		t.Skip("python is needed to compare with kit.py")
	}
	configs := []string{
		`{}`,
		`{"layers": ["research", "concepts", "experiments"], "visibility": "publishable", "push_on_land": false}`,
		`{"layers": ["experiments"], "stances": ["wide-search", "forward-plausibility"], "landing": "merge"}`,
		`{"layers": ["research"], "agents": "any", "backplane": true, "python": "py -3", "record_commit_every": 5}`,
		`{"layers": ["concepts", "research", "research"], "record_commit_every": 10.0, "python": "", "push_on_land": 0}`,
		`{"layers": "research experiments", "stances": "wide-search", "visibility": "x", "landing": "other", "agents": null}`,
		`{"python": "C:/Program Files/Python/python.exe", "record_commit_every": "twenty", "backplane": [1]}`,
	}
	for _, separate := range []bool{false, true} {
		root, env := fixture(t, separate)
		home := filepath.Join(root, "intent-kit")
		k, err := Open(home, env)
		if err != nil {
			t.Fatal(err)
		}
		tools := filepath.Join(home, "tools")
		for i, c := range configs {
			script := "import json, sys\nsys.path.insert(0, sys.argv[1])\nimport kit, kitlib\n" +
				"cfg = {**kitlib.DEFAULTS, **json.loads(sys.argv[2])}\nsys.stdout.buffer.write(kit.render_rules(cfg).encode('utf-8'))\n"
			cmd := exec.Command(py, "-I", "-c", script, tools, c)
			cmd.Dir, cmd.Env = root, env
			want, err := cmd.Output()
			if err != nil {
				t.Fatalf("config %d: python: %v", i, err)
			}
			v, err := pyLoads([]byte(c))
			if err != nil {
				t.Fatal(err)
			}
			cfg := configDefaults()
			for _, key := range v.(*pyObj).keys {
				cfg.set(key, v.(*pyObj).m[key])
			}
			if got := k.RenderRules(cfg); got != string(want) {
				t.Errorf("separate=%v config %d %s: the rules differ\n--- kit.py:\n%s\n--- Go:\n%s", separate, i, c, want, got)
			}
		}
	}
}

// pyLoads accepts and rejects what json.loads does, with its message, and pyDumps writes
// what json.dumps(indent=2) writes.
func TestPyJSONMatchesPython(t *testing.T) {
	py := findPython()
	if py == "" {
		t.Skip("python is needed")
	}
	texts := []string{`{}`, `[]`, `{"a":1,}`, `[1,]`, ``, `  `, `{"a" 1}`, `[1 2]`, `"abc`, `{"a":1} x`, `"\q"`, "\"a\x01\"",
		"\ufeff{}", `[1e400, -1e400, NaN, Infinity, -Infinity]`, `{"a":-0, "b":1E2, "c":1.5e-7, "d":1e16, "e": 12345678901234567890}`,
		`[0.1, 100.0, 1e-5, 0.0001, 123456789012345678.0, -0.0, 5e-324, 1.7976931348623157e308, 1.0e+2, 3.14159]`,
		`{"a": {"b": [], "c": {}}, "a": 2, "z": "é\u00e9\ud83d\ude00\n\t\"\\/\u007f"}`, `"\u12"`, `"\u12g4"`, `"\ud83d\uzzzz"`,
		`{"a"`, `{"a":`, `{"a":1`, `[`, `{`, `{1:2}`, "{\n\"a\":\n tru}", `01`, `-`, `1.`, `.5`, `1e`, `[1e5]`, `"\`,
		"\"\u2028\"", `{"x": [true, false, null, "s", 1, 2.5, {"y": []}]}`, `   [ 1 , 2 ]   `, "\t\r\n{\"a\":\r\n1}"}
	data, _ := json.Marshal(texts)
	script := "import json, sys\ntexts = json.loads(sys.stdin.buffer.read().decode('utf-8'))\nout = []\n" +
		"for t in texts:\n  try:\n    v = json.loads(t)\n    out.append(['ok', json.dumps(v, indent=2), json.dumps(v, indent=2, ensure_ascii=False)])\n" +
		"  except json.JSONDecodeError as e:\n    out.append(['err', str(e), ''])\n" +
		"sys.stdout.buffer.write(json.dumps(out).encode('utf-8'))\n"
	cmd := exec.Command(py, "-I", "-c", script)
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("python: %v", err)
	}
	var want [][3]string
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, text := range texts {
		v, err := pyLoads([]byte(text))
		var got [3]string
		if err != nil {
			got = [3]string{"err", err.Error(), ""}
		} else {
			got = [3]string{"ok", pyDumps(v, true), pyDumps(v, false)}
		}
		if got != want[i] {
			t.Errorf("text %d %q:\nPython: %q\nGo:     %q", i, text, want[i], got)
		}
	}
}

func initRecord(t *testing.T, root string) {
	rec := filepath.Join(root, "intent-kit", "record")
	os.MkdirAll(rec, 0o700)
	sh(t, rec, nil, "init", "-q")
}

// The "merge" landing policy, and landing when main isn't checked out anywhere (both policies).
func TestLandMergeParity(t *testing.T) {
	for _, policy := range []string{"merge", "linear"} {
		t.Run(policy, func(t *testing.T) {
			bothLayouts(t, func(separate bool) []kstep {
				wt := func(name string) string {
					if separate {
						return "intent-kit/.wt/" + name
					}
					return ".wt/" + name
				}
				addWT := func(name string) func(root, home string) {
					return func(root, home string) {
						repo := kitRepo(root, separate)
						wfile(repo, ".git/info/exclude", "/.wt/\n")
						sh(t, repo, gitEnv(root), "worktree", "add", "-q", "-b", name, filepath.Join(root, filepath.FromSlash(wt(name))))
					}
				}
				inWT := func(name, rel, text string) func(root, home string) {
					return func(root, home string) {
						dir := filepath.Join(root, filepath.FromSlash(wt(name)))
						path := kitRel(separate, rel)
						wfile(dir, path, text)
						sh(t, dir, gitEnv(root), "add", "-A")
						sh(t, dir, gitEnv(root), "commit", "-q", "-m", "on "+name+": "+path)
					}
				}
				onMain := func(rel, text string) func(root, home string) {
					return seq(put("intent-kit/"+rel, text), commitIn(t, separate, "on main: "+rel))
				}
				setPolicy := func(root, home string) {
					cfg, _ := os.ReadFile(filepath.Join(root, "intent-kit", "config.json"))
					wfile(root, "intent-kit/config.json", strings.Replace(string(cfg), `"landing": "linear"`, `"landing": "`+policy+`"`, 1))
					wfile(root, "intent-kit/config.json", strings.Replace(readStr(root, "intent-kit/config.json"), `"push_on_land": false`, `"push_on_land": true`, 1))
				}
				mainAway := func(root, home string) {
					sh(t, kitRepo(root, separate), gitEnv(root), "checkout", "-q", "-b", "away")
				}
				return []kstep{
					{tool: "land", args: []string{"b1"}, before: seq(setPolicy, commitIn(t, separate, "policy"), addWT("b1"),
						inWT("b1", "research/one.md", "1\n"), onMain("research/two.md", "2\n"))},
					{tool: "sync", dir: wt("b2"), before: seq(addWT("b2"), inWT("b2", "research/three.md", "3\n"), onMain("research/four.md", "4\n"))},
					{tool: "land", args: []string{"b2", "--dry-run"}},
					{tool: "land", dir: wt("b2"), args: []string{"--no-push"}, before: mainAway},
					{tool: "land", args: []string{"b3"}, before: seq(addWT("b3"), inWT("b3", "intent/vision.md", "x\n"),
						func(root, home string) {
							repo := kitRepo(root, separate)
							sh(t, repo, gitEnv(root), "checkout", "-q", "main")
							wfile(root, "intent-kit/intent/vision.md", "y\n")
							sh(t, repo, gitEnv(root), "commit", "-q", "-am", "vision on main")
							sh(t, repo, gitEnv(root), "checkout", "-q", "away")
						})},
					{tool: "land", args: []string{"b4"}, before: seq(addWT("b4"), inWT("b4", "research/five.md", "5\n"),
						func(root, home string) {
							// a remote that can't be pushed to: main keeps the work, and the failure is reported
							sh(t, kitRepo(root, separate), nil, "remote", "add", "nowhere", filepath.Join(root, "no-such-remote"))
						})},
				}
			})
		})
	}
}

func readStr(root, rel string) string {
	data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	return string(data)
}
