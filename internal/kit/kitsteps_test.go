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

// W-G740's checks of imgr kit, land and sync, in both layouts, checked directly against what
// the requirements ask (R-CB47): what check reports for each kind of problem it knows and that
// a fixed problem is no longer reported; the changes and messages of retention, cite,
// attribute and uninstall; and that land and sync land linearly (or merge, when configured),
// refuse, and change nothing on a refusal or a conflict.

// kstep is one command (imgr kit, imgr land or imgr sync) and what must hold after it.
type kstep struct {
	tool   string // "kit", "land" or "sync"
	dir    string // where it runs, relative to the project folder ("" for the folder itself)
	args   []string
	before func(root, home string) // edits made first
	check  func(t *testing.T, r kres)
}

// kres is what a step printed and where it ran.
type kres struct {
	code      int
	out, errs string
	root      string
	home      string
	separate  bool
}

// all is what the step printed on both streams, with the fixture's folders as <ROOT>.
func (r kres) all() string {
	return normFolders(r.out+r.errs, r.root, r.home)
}

func (r kres) exit(t *testing.T, want int) {
	t.Helper()
	if r.code != want {
		t.Errorf("exit %d, want %d\n%s", r.code, want, r.all())
	}
}

// has checks that each piece is in what the step printed.
func (r kres) has(t *testing.T, pieces ...string) {
	t.Helper()
	for _, p := range pieces {
		if !strings.Contains(r.all(), p) {
			t.Errorf("output lacks %q:\n%s", p, r.all())
		}
	}
}

// lacks checks that no piece is in what the step printed.
func (r kres) lacks(t *testing.T, pieces ...string) {
	t.Helper()
	for _, p := range pieces {
		if strings.Contains(r.all(), p) {
			t.Errorf("output has %q:\n%s", p, r.all())
		}
	}
}

// kp is a path inside the kit folder as the kit's messages show it in this layout.
func (r kres) kp(rel string) string { return kitRel(r.separate, rel) }

// repo is the kit's repository.
func (r kres) repo() string { return kitRepo(r.root, r.separate) }

func normFolders(s, root, home string) string {
	for _, r := range []string{home, root} {
		for _, form := range []string{r, filepath.ToSlash(r), resolve(r), filepath.ToSlash(resolve(r))} {
			s = strings.ReplaceAll(s, form, "<ROOT>")
		}
	}
	// a path below a fixture's folder, with / on every platform
	return rootPath.ReplaceAllStringFunc(s, func(p string) string { return strings.ReplaceAll(p, `\`, "/") })
}

var (
	hexRe     = regexp.MustCompile(`\b[0-9a-f]{7,40}\b`)
	tempNoise = regexp.MustCompile(`(?m)^(hint|warning: in the working copy).*\n`)
	// rootPath is a path in a fixture's folders, once shown as starting with <ROOT>
	rootPath = regexp.MustCompile(`<ROOT>[^\s"'();,]*`)
)

// kitFixture is a fixture with its own home folder and an environment pointing at it, with
// commit times fixed.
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

func runGoTool(dir string, env []string, tool string, args []string) (int, string) {
	code, out, errs := runGoTool2(dir, env, tool, args)
	return code, out + "|" + errs
}

func runGoTool2(dir string, env []string, tool string, args []string) (int, string, string) {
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
	return code, out.String(), errb.String()
}

// normTool is s with the fixture's folders as <ROOT>, hashes as <SHA> and git's hints dropped.
func normTool(s, root, home string) string {
	s = normFolders(s, root, home)
	s = hexRe.ReplaceAllString(s, "<SHA>")
	return tempNoise.ReplaceAllString(s, "")
}

// runKitSteps runs the steps in a fixture, each followed by its checks.
func runKitSteps(t *testing.T, separate bool, steps []kstep) {
	t.Helper()
	root, home, env := kitFixture(t, separate)
	for i, s := range steps {
		if s.before != nil {
			s.before(root, home)
		}
		code, out, errs := runGoTool2(filepath.Join(root, s.dir), env, s.tool, s.args)
		if s.check == nil {
			t.Fatalf("step %d %s %v has no checks", i, s.tool, s.args)
		}
		t.Run(stepName(i, s), func(t *testing.T) {
			s.check(t, kres{code: code, out: out, errs: errs, root: root, home: home, separate: separate})
		})
	}
}

func stepName(i int, s kstep) string {
	return strings.Join(append([]string{string(rune('a' + i/26)), string(rune('a' + i%26)), s.tool}, s.args...), "_")
}

func layoutName(separate bool) string {
	if separate {
		return "separate"
	}
	return "tracked"
}

func bothLayouts(t *testing.T, steps func(separate bool) []kstep) {
	for _, separate := range []bool{false, true} {
		t.Run(layoutName(separate), func(t *testing.T) { runKitSteps(t, separate, steps(separate)) })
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

// pythonHook is the capture hook a project set up with the Python kit has, written as it
// stands in a JSON string: what imgr kit check points out and imgr kit convert replaces.
const pythonHook = `python \"$CLAUDE_PROJECT_DIR/intent-kit/tools/capture_session.py\"`

// hooksJSON is a settings file whose three capture hooks run cmd (as it stands in a JSON
// string), with a timeout on the SessionEnd hook if one is given, and another hook beside them.
func hooksJSON(cmd string, endTimeout string) string {
	return hooksJSONFor(func(string) string { return cmd }, endTimeout)
}

// imgrHooksJSON is hooksJSON with the capture hooks imgr kit render writes.
func imgrHooksJSON(endTimeout string) string {
	return hooksJSONFor(func(event string) string {
		q := pyJSONStr(hookCommandFor(event), false)
		return q[1 : len(q)-1]
	}, endTimeout)
}

func hooksJSONFor(cmd func(event string) string, endTimeout string) string {
	h := func(event, extra string) string {
		return `[{"hooks": [{"type": "command", "command": "` + cmd(event) + `"` + extra + `}]}]`
	}
	end := ""
	if endTimeout != "" {
		end = `, "timeout": ` + endTimeout
	}
	return `{"model": "x", "hooks": {"SessionStart": ` + h("SessionStart", "") + `, "Stop": ` + h("Stop", "") +
		`, "SessionEnd": ` + h("SessionEnd", end) +
		`, "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "other"}]}]}}`
}

// Problems and notes imgr kit check reports, as fragments of their lines.
const (
	pStaleRules   = "PROBLEM: intent-kit/METHOD-RULES.md is stale or was edited by hand (imgr kit render)"
	pNoMethod     = "PROBLEM: intent-kit/METHOD.md is missing"
	pNoRecordRepo = "PROBLEM: intent-kit/record/ is not set up as its own git repository"
	pNoAttributes = "PROBLEM: intent-kit/record/ has no .gitattributes telling git to merge transcript-dirs.txt"
	pWrongHooks   = "hooks don't run imgr capture-session as the kit does"
	pShortEnd     = "PROBLEM: the SessionEnd hook has Claude Code's default 1.5 s"
	pProjectDays  = "PROBLEM: .claude/settings.json sets cleanupPeriodDays."
	pOldReadme    = "PROBLEM: intent-kit/README.md still names to_main.py (replaced by imgr entry)"
	pNoTensions   = "PROBLEM: intent-kit/intent/vision.md has no 'Open questions and tensions' section"
	pNoTyped      = "PROBLEM: none of this project's latest Claude Code transcripts (1 checked) yields a typed message"
	pNoImport     = "PROBLEM: CLAUDE.md doesn't import intent-kit/METHOD-RULES.md (imgr kit render)"
	pNoConfig     = "PROBLEM: no intent-kit/config.json: this project isn't set up (imgr init sets one up)"
	pNotExec      = "is tracked as not executable, so git on macOS and Linux skips it"
	pNotKitHook   = "isn't the kit's commit hook"
	nDefaultDays  = "note: Claude Code deletes session transcripts after 30 days unless told otherwise, and the user's settings don't say."
	n100Days      = "note: Claude Code deletes session transcripts after 100 days here (cleanupPeriodDays in the user's settings)."
	nBadSettings  = "note: <ROOT>/.claude/settings.json isn't valid JSON, so how long Claude Code keeps sessions can't be read"
	nNoSources    = `has no "sources": cite the owner's messages that set its choices (imgr kit cite ...)`
	nNoAuthor     = `note: 1 intent entry names no author. If one person said them all and agrees, imgr kit attribute "<name>" names them`
	nOpenSecrets  = "note: the record holds 1 possible secret(s) not yet dealt with (imgr record-secrets; tell the owner)"
	pChangedEntry = "differs from the commit that first added it. An entry is never edited"
)

func noHookFor(event string) string {
	return "has no " + event + " hook running imgr capture-session"
}

func TestKitCheck(t *testing.T) {
	bothLayouts(t, func(separate bool) []kstep {
		hookSettings := ".claude/settings.json"
		if separate {
			hookSettings = ".claude/settings.local.json"
		}
		transcripts := func(root, home string) string {
			return filepath.Join(home, ".claude", "projects", mangle(resolve(kitRepo(root, separate))))
		}
		check := func(c func(t *testing.T, r kres), before ...func(root, home string)) kstep {
			return kstep{tool: "kit", args: []string{"check"}, before: seq(before...), check: func(t *testing.T, r kres) {
				r.exit(t, 1)
				c(t, r)
			}}
		}
		wtDir := func(name string) string {
			if separate {
				return "intent-kit/.wt/" + name
			}
			return ".wt/" + name
		}
		changed := func(r kres) string {
			return "PROBLEM: intent entry " + r.kp("intent/log/I-0001-first.md") + " (first added in "
		}
		twiceHere := func(r kres) string {
			return "PROBLEM: D-AAAA is used more than once in this checkout (" + r.kp("plan/decisions/D-AAAA-old.md") + ", " +
				r.kp("plan/decisions/D-AAAA-twice.md") + "). Tell the owner: a person decides which keeps it"
		}
		return []kstep{
			// the fixture: stale rules, no METHOD.md, no hooks, record/ not a repository, retention unset
			check(func(t *testing.T, r kres) {
				r.has(t, nDefaultDays, nNoSources, pNoRecordRepo, noHookFor("SessionStart"), noHookFor("Stop"),
					noHookFor("SessionEnd"), pStaleRules, pNoMethod)
				r.lacks(t, pNoTensions, pNoImport, "used more than once", nNoAuthor)
			}),
			// METHOD.md back, record a repository, hooks that aren't the kit's
			check(func(t *testing.T, r kres) {
				r.has(t, nDefaultDays, pNoAttributes, pWrongHooks, pShortEnd, pStaleRules)
				r.lacks(t, pNoMethod, pNoRecordRepo, noHookFor("Stop"))
			}, put("intent-kit/METHOD.md", "# Method\n"),
				func(root, home string) { initRecord(t, root) },
				put(hookSettings, hooksJSON("python capture_session.py", ""))),
			// the Python kit's hooks, the user's retention short
			check(func(t *testing.T, r kres) {
				r.has(t, n100Days, pWrongHooks, pShortEnd)
				r.lacks(t, pNoAttributes, nDefaultDays)
			}, put("intent-kit/record/.gitattributes", "transcript-dirs.txt merge=union\n"),
				put(hookSettings, hooksJSON(pythonHook, "")),
				putHome(".claude/settings.json", `{"cleanupPeriodDays": 100}`)),
			// imgr's hooks with a timeout, a long retention, but the project's settings set it too
			check(func(t *testing.T, r kres) {
				r.has(t, pProjectDays, pStaleRules)
				r.lacks(t, pWrongHooks, pShortEnd, n100Days, nDefaultDays, "isn't valid JSON")
			}, put(hookSettings, imgrHooksJSON("30")),
				put(".claude/settings.json", `{"cleanupPeriodDays": 9999, "hooks": `+strings.TrimPrefix(strings.TrimSuffix(imgrHooksJSON("30"), "}"), `{"model": "x", "hooks": `)+`}`),
				putHome(".claude/settings.json", `{"cleanupPeriodDays": 99999}`)),
			// a vision without its section, an old README, the user's settings unreadable
			check(func(t *testing.T, r kres) {
				r.has(t, nBadSettings, pNoTensions, pOldReadme)
				r.lacks(t, pProjectDays, pWrongHooks)
			}, put(".claude/settings.json", imgrHooksJSON("30")),
				put("intent-kit/intent/vision.md", "# Vision\n\nNo section.\n"),
				put("intent-kit/README.md", "Run to_main.py.\n"),
				putHome(".claude/settings.json", `{not json`)),
			// a changed entry, an identifier used twice, an entry naming no author, a wrong hooksPath
			check(func(t *testing.T, r kres) {
				r.has(t, nNoAuthor, nDefaultDays, changed(r), pChangedEntry, twiceHere(r))
				if separate {
					r.has(t, "PROBLEM: core.hooksPath is not githooks, so commits get no Session: trailer (git -C intent-kit config core.hooksPath githooks)")
				} else {
					r.has(t, "PROBLEM: core.hooksPath is not intent-kit/githooks, so commits get no Session: trailer (git config core.hooksPath intent-kit/githooks)")
				}
				r.lacks(t, nBadSettings)
			}, put("intent-kit/intent/log/I-0001-first.md", "---\nid: I-0001\nauthor: Owner\n---\n\nOther words.\n"),
				put("intent-kit/intent/log/I-0002-anon.md", "---\nid: I-0002\n---\n\nNobody's.\n"),
				commitIn(t, separate, "edit"),
				put("intent-kit/plan/decisions/D-AAAA-twice.md", "---\nid: D-AAAA\n---\n"),
				func(root, home string) {
					sh(t, kitRepo(root, separate), nil, "config", "core.hooksPath", "elsewhere")
				},
				putHome(".claude/settings.json", `[1, 2]`)),
			// transcripts that yield no typed message, the record's open secrets (one redacted, one
			// ignored, one open)
			check(func(t *testing.T, r kres) {
				r.has(t, pNoTyped, nOpenSecrets, changed(r))
				r.lacks(t, "used more than once", "core.hooksPath is not")
			}, del("intent-kit/plan/decisions/D-AAAA-twice.md"),
				func(root, home string) {
					jsonl(t, filepath.Join(transcripts(root, home), "s1.jsonl"),
						map[string]any{"type": "assistant", "timestamp": "2026-11-29T10:00:00Z", "sessionId": "s1"})
					wfile(root, "intent-kit/record/.git/intent-kit-secrets.json",
						`{"scanned": {}, "found": {"aaa": {"kind": "x"}, "bbb": {"kind": "y"}, "ccc": {}}}`)
					wfile(root, "intent-kit/record/redactions.txt", "aaa\n")
					wfile(root, "intent-kit/record/secrets-ignored.txt", "ccc\n")
					sh(t, kitRepo(root, separate), nil, "config", "core.hooksPath", kitRel(separate, "githooks"))
				}),
			// a transcript with a typed message; the config gains sources
			check(func(t *testing.T, r kres) {
				r.has(t, nOpenSecrets, nNoAuthor)
				r.lacks(t, pNoTyped, nNoSources)
			}, func(root, home string) {
				jsonl(t, filepath.Join(transcripts(root, home), "s2.jsonl"), human("2026-11-29T10:01:00Z", "s2", "Hello."))
				cfg, _ := os.ReadFile(filepath.Join(root, "intent-kit", "config.json"))
				wfile(root, "intent-kit/config.json", strings.Replace(string(cfg), `"project"`, `"sources": {"x": [1]}, "project"`, 1))
			}),
			// record/ not ignored; CLAUDE.md without the import
			check(func(t *testing.T, r kres) {
				if separate {
					r.has(t, "PROBLEM: intent-kit/record/ is not ignored (intent-kit/.gitignore should list /record/)")
					// in this layout the rules are imported through the kit's own files
				} else {
					r.has(t, "PROBLEM: intent-kit/record/ is not ignored (.gitignore should list /record/)", pNoImport)
				}
			}, put("CLAUDE.md", "# Project\n"),
				func(root, home string) {
					ign := ".gitignore"
					if separate {
						ign = "intent-kit/.gitignore"
					}
					wfile(root, ign, "/out/\n")
				}),
			// record/ tracked by the repository that holds the kit
			check(func(t *testing.T, r kres) {
				if separate {
					r.has(t, "PROBLEM: intent-kit/record/ is tracked by the kit's repository")
				} else {
					r.has(t, "PROBLEM: intent-kit/record/ is tracked by the project repository")
				}
				r.lacks(t, "is not ignored")
			}, func(root, home string) {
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
			}, check: func(t *testing.T, r kres) {
				r.exit(t, 1)
				r.has(t, "PROBLEM: D-AAAA is used more than once in main ("+r.kp("plan/decisions/D-AAAA-again.md")+", "+
					r.kp("plan/decisions/D-AAAA-old.md")+")", "differs from the commit that first added it")
				r.lacks(t, "used more than once in this checkout")
			}},
			// the commit hook tracked as not executable
			check(func(t *testing.T, r kres) {
				r.has(t, "PROBLEM: intent-kit/githooks/prepare-commit-msg "+pNotExec,
					"update-index --chmod=+x "+r.kp("githooks/prepare-commit-msg"))
				r.lacks(t, pNotKitHook)
			}, func(root, home string) {
				sh(t, kitRepo(root, separate), nil, "update-index", "--chmod=-x", kitRel(separate, "githooks/prepare-commit-msg"))
			}),
			// no config at all: nothing else is checked
			check(func(t *testing.T, r kres) {
				r.has(t, pNoConfig)
				if n := strings.Count(r.all(), "PROBLEM:"); n != 1 {
					t.Errorf("%d problems, want only the missing config:\n%s", n, r.all())
				}
			}, del("intent-kit/config.json")),
		}
	})
}

// homeSettings is the user's settings file, as text ("" when there is none).
func homeSettings(r kres) string { return readStr(r.home, ".claude/settings.json") }

// jsonObj parses text as a JSON object, failing the test if it isn't one.
func jsonObj(t *testing.T, text string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("not a JSON object: %v\n%s", err, text)
	}
	return v
}

func TestKitRetention(t *testing.T) {
	bothLayouts(t, func(separate bool) []kstep {
		ret := func(args []string, c func(t *testing.T, r kres), before ...func(root, home string)) kstep {
			return kstep{tool: "kit", args: append([]string{"retention"}, args...), before: seq(before...), check: c}
		}
		days := func(t *testing.T, r kres, want float64) {
			t.Helper()
			if got := jsonObj(t, homeSettings(r))["cleanupPeriodDays"]; got != want {
				t.Errorf("cleanupPeriodDays is %v, want %v", got, want)
			}
		}
		unchanged := func(want string) func(t *testing.T, r kres) {
			return func(t *testing.T, r kres) {
				t.Helper()
				if got := homeSettings(r); got != want {
					t.Errorf("the user's settings changed: %q, want %q", got, want)
				}
			}
		}
		projectKept := func(t *testing.T, r kres) {
			t.Helper()
			if a, b := readStr(r.root, ".claude/settings.json"), readStr(r.root, ".claude/settings.local.json"); a != `{"cleanupPeriodDays": 5}` ||
				b != `{"cleanupPeriodDays": 7.5}` {
				t.Errorf("the project's settings were changed: %q, %q", a, b)
			}
		}
		return []kstep{
			ret(nil, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "for 30 days, its default: <ROOT>/.claude/settings.json doesn't set cleanupPeriodDays",
					"With the owner's OK: imgr kit retention --set 9999")
				unchanged("")(t, r)
			}),
			ret([]string{"--set", "0"}, func(t *testing.T, r kres) {
				r.exit(t, 1)
				r.has(t, "kit: FAILED: Claude Code accepts 1 day or more")
				unchanged("")(t, r)
			}),
			ret([]string{"--set", "9999"}, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "now keeps session transcripts on this machine for 9999 days (cleanupPeriodDays in <ROOT>/.claude/settings.json; it was unset)",
					"This is the user's own setting and applies to every project here")
				days(t, r, 9999)
				if isFile(filepath.Join(r.root, ".claude", "settings.json")) {
					t.Error("the project's settings were written")
				}
			}),
			// the project's own settings set it too: reported, never changed
			ret(nil, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "keeps session transcripts on this machine for 9999 days",
					"kit: .claude/settings.json sets cleanupPeriodDays too. Take it out",
					"kit: .claude/settings.local.json sets cleanupPeriodDays too. Take it out")
				projectKept(t, r)
			}, put(".claude/settings.json", `{"cleanupPeriodDays": 5}`), put(".claude/settings.local.json", `{"cleanupPeriodDays": 7.5}`)),
			// the other settings are kept as they are, the new value replaces the old
			ret([]string{"--set", "12000"}, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "for 12000 days (cleanupPeriodDays in <ROOT>/.claude/settings.json; it was 30.5)")
				days(t, r, 12000)
				s := homeSettings(r)
				v := jsonObj(t, s)
				if v["théme"] != "dark" {
					t.Errorf("théme lost: %s", s)
				}
				if n, _ := json.Marshal(v["n"]); string(n) != `[1,2,100000000000000000000,null,true]` {
					t.Errorf("n changed: %s", n)
				}
				if !strings.Contains(s, "  \"n\": [\n    1,\n    2.0,\n    1e+20,\n    null,\n    true\n  ]") {
					t.Errorf("not written as the kit writes JSON (two-space indent, floats kept): %s", s)
				}
				projectKept(t, r)
			}, putHome(".claude/settings.json", "{\n  \"théme\": \"dark\",\n  \"cleanupPeriodDays\": 30.5,\n  \"n\": [1, 2.0, 1e20, null, true]\n}\n")),
			ret(nil, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "keeps session transcripts on this machine for 1e+06 days")
				unchanged(`{"cleanupPeriodDays": 1000000}`)(t, r)
			}, putHome(".claude/settings.json", `{"cleanupPeriodDays": 1000000}`)),
			// settings that aren't valid JSON are left alone
			ret([]string{"--set", "3"}, func(t *testing.T, r kres) {
				r.exit(t, 1)
				r.has(t, "kit: FAILED: <ROOT>/.claude/settings.json isn't valid JSON, so it wasn't changed")
				unchanged(`{"a": 1,}`)(t, r)
			}, putHome(".claude/settings.json", `{"a": 1,}`)),
			ret(nil, func(t *testing.T, r kres) {
				r.exit(t, 1)
				r.has(t, "kit: <ROOT>/.claude/settings.json isn't valid JSON")
				unchanged(`{"a": 1,}`)(t, r)
			}),
			// nor is a file that isn't a settings object
			ret([]string{"--set", "3"}, func(t *testing.T, r kres) {
				r.exit(t, 1)
				r.has(t, "kit: FAILED: <ROOT>/.claude/settings.json doesn't hold a settings object, so it wasn't changed")
				unchanged(`["a"]`)(t, r)
			}, putHome(".claude/settings.json", `["a"]`)),
			// a value that isn't a number counts as unset
			ret([]string{"--set=40"}, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "for 40 days (cleanupPeriodDays in <ROOT>/.claude/settings.json; it was unset)")
				days(t, r, 40)
				projectKept(t, r)
			}, putHome(".claude/settings.json", `{"cleanupPeriodDays": true}`)),
		}
	})
}

// sources is the config's "sources", each key's citations as session@message.
func sources(t *testing.T, r kres) map[string][]string {
	t.Helper()
	v := jsonObj(t, readStr(r.root, "intent-kit/config.json"))
	out := map[string][]string{}
	src, _ := v["sources"].(map[string]any)
	for key, refs := range src {
		list, _ := refs.([]any)
		for _, ref := range list {
			m, _ := ref.(map[string]any)
			out[key] = append(out[key], m["session"].(string)+"@"+m["message"].(string))
		}
	}
	return out
}

func TestKitCite(t *testing.T) {
	bothLayouts(t, func(separate bool) []kstep {
		tr := filepath.Join("session.jsonl")
		write := func(root, home string) {
			jsonl(t, filepath.Join(root, tr),
				human("2026-11-29T10:00:00Z", "s-1", "Make it publishable."),
				agent("2026-11-29T10:00:30Z", "s-1", "Sure."),
				human("2026-11-29T10:01:00Z", "s-1", "With research and experiments."))
		}
		m1, m2 := "s-1@2026-11-29T10:00:00Z", "s-1@2026-11-29T10:01:00Z"
		var cfgBefore string
		keep := func(root, home string) { cfgBefore = readStr(root, "intent-kit/config.json") }
		cite := func(c func(t *testing.T, r kres), args ...string) kstep {
			return kstep{tool: "kit", args: append([]string{"cite"}, args...), before: keep, check: c}
		}
		srcIs := func(t *testing.T, r kres, want map[string][]string) {
			t.Helper()
			got := sources(t, r)
			g, _ := json.Marshal(got)
			w, _ := json.Marshal(want)
			if string(g) != string(w) {
				t.Errorf("sources %s, want %s", g, w)
			}
		}
		refused := func(code int, msg string) func(t *testing.T, r kres) {
			return func(t *testing.T, r kres) {
				r.exit(t, code)
				r.has(t, msg)
				if got := readStr(r.root, "intent-kit/config.json"); got != cfgBefore {
					t.Errorf("a refused cite changed the config:\n%s", got)
				}
			}
		}
		uncommitted := func(t *testing.T, r kres) {
			t.Helper()
			r.has(t, "(commit with imgr entry docs)")
			if st := sh(t, r.repo(), nil, "status", "--porcelain", "--", r.kp("config.json")); !strings.Contains(st, "M ") {
				t.Errorf("the config should be changed and left uncommitted: %q", st)
			}
		}
		return []kstep{
			{tool: "kit", args: []string{"cite", tr, "--msg", "1", "--keys", "visibility"}, before: write, check: func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "kit: cited 1 message(s) for visibility in intent-kit/config.json")
				srcIs(t, r, map[string][]string{"visibility": {m1}})
				uncommitted(t, r)
				if v := jsonObj(t, readStr(r.root, "intent-kit/config.json")); v["project"] != "Notes" || v["landing"] != "linear" {
					t.Errorf("the other settings changed: %v", v)
				}
			}},
			// the agent's message isn't counted: message 2 is the person's second
			cite(func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "kit: cited 2 message(s) for visibility, layers in intent-kit/config.json")
				srcIs(t, r, map[string][]string{"visibility": {m1, m2}, "layers": {m1, m2}})
			}, tr, "--msg", "1", "2", "--keys", "visibility, layers,"),
			cite(func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "kit: cited 2 message(s) for stances")
				got := sources(t, r)
				if len(got["stances"]) == 0 || got["stances"][0] != m2 || len(got["visibility"]) != 2 {
					t.Errorf("sources %v", got)
				}
			}, tr, "--msg", "2", "2", "--keys", "stances"),
			cite(refused(1, "kit: --msg numbers run from 1 to 2; see imgr extract --list"), tr, "--msg", "3", "--keys", "layers"),
			cite(refused(1, "kit: not config settings: sources, bogus"), tr, "--msg", "1", "--keys", "sources,bogus,layers"),
			cite(refused(1, "transcript not found: no-such-session"), "no-such-session", "--msg", "1", "--keys", "layers"),
			// abbreviated options; a config of the kit's other format is rewritten as the kit writes JSON
			{tool: "kit", args: []string{"cite", tr, "--ms", "1", "--k=project"}, before: func(root, home string) {
				wfile(root, "intent-kit/config.json", "{\n  \"project\": \"Ünï\",\n  \"layers\": [\"research\"]\n}\n")
			}, check: func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "kit: cited 1 message(s) for project")
				srcIs(t, r, map[string][]string{"project": {m1}})
				s := readStr(r.root, "intent-kit/config.json")
				if !strings.Contains(s, `"project": "\u00dcn\u00ef"`) || !strings.Contains(s, "\"layers\": [\n    \"research\"\n  ]") {
					t.Errorf("the config isn't written as the kit writes JSON: %s", s)
				}
			}},
			cite(refused(2, "argument --msg: invalid int value: 'x'"), tr, "--msg", "x", "--keys", "layers"),
		}
	})
}

// entryText is the text of an intent entry in the kit folder, with LF line ends.
func entryText(r kres, name string) string {
	return universal([]byte(readStr(r.root, "intent-kit/intent/log/"+name)))
}

func TestKitAttribute(t *testing.T) {
	bothLayouts(t, func(separate bool) []kstep {
		var head string
		keep := func(root, home string) {
			head = strings.TrimSpace(sh(t, kitRepo(root, separate), nil, "rev-parse", "HEAD"))
		}
		attr := func(args []string, c func(t *testing.T, r kres), before ...func(root, home string)) kstep {
			return kstep{tool: "kit", args: append([]string{"attribute"}, args...), before: seq(append(before, keep)...), check: c}
		}
		noCommit := func(t *testing.T, r kres) {
			t.Helper()
			if now := strings.TrimSpace(sh(t, r.repo(), nil, "rev-parse", "HEAD")); now != head {
				t.Errorf("a commit was made")
			}
		}
		listed := func(r kres, names ...string) []string {
			var out []string
			for _, n := range names {
				out = append(out, "  "+r.kp("intent/log/"+n)+"\n")
			}
			return out
		}
		wordsA := "---\nid: I-0002\ndate: 2026-11-01\n---\n\nWords a.\n"
		return []kstep{
			attr([]string{"Someone"}, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "kit: every intent entry on main names its author")
				noCommit(t, r)
			}),
			// a dry run lists the entries and changes nothing
			attr([]string{"O'Brien Jr."}, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "kit: 2 intent entries on main name no author:\n")
				r.has(t, listed(r, "I-0002-a.md", "I-0003-b.md")...)
				r.has(t, "kit: run again with --apply to name O'Brien Jr. as the author of all of them. Do that only if O'Brien Jr. says those words are all theirs.")
				r.lacks(t, "I-0001-first.md")
				noCommit(t, r)
				if entryText(r, "I-0002-a.md") != wordsA {
					t.Error("a dry run changed an entry")
				}
			}, put("intent-kit/intent/log/I-0002-a.md", wordsA),
				put("intent-kit/intent/log/I-0003-b.md", "---\nid: I-0003\ncaptured_from: x\ndate: 2026-11-01\n---\n\nWords b.\n---\nmore\n"),
				commitIn(t, separate, "older entries")),
			attr([]string{"  "}, func(t *testing.T, r kres) {
				r.exit(t, 1)
				r.has(t, "kit: a name is one line of text")
				noCommit(t, r)
			}),
			attr([]string{"Ann: B"}, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "run again with --apply to name Ann: B")
				noCommit(t, r)
			}, put("intent-kit/intent/log/I-0003-b.md", "changed\n")),
			// an entry changed and not committed: nothing is changed
			attr([]string{"Ann: B", "--apply"}, func(t *testing.T, r kres) {
				r.exit(t, 1)
				r.has(t, "kit: FAILED: <ROOT>", " has uncommitted changes to these entries; nothing was changed")
				noCommit(t, r)
				if entryText(r, "I-0002-a.md") != wordsA || entryText(r, "I-0003-b.md") != "changed\n" {
					t.Error("a refused attribute changed an entry")
				}
			}),
			// the author is named after id:, the words are unchanged, and it is committed
			attr([]string{"Ann: B", "--apply"}, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "kit: 1 intent entry on main name no author:\n")
				r.has(t, listed(r, "I-0002-a.md")...)
				r.has(t, "kit: named Ann: B as the author of 1 entry, committed on main")
				if got := entryText(r, "I-0002-a.md"); got != "---\nid: I-0002\nauthor: \"Ann: B\"\ndate: 2026-11-01\n---\n\nWords a.\n" {
					t.Errorf("the entry is %q", got)
				}
				msg := sh(t, r.repo(), nil, "log", "-1", "--format=%B")
				if !strings.HasPrefix(msg, "Attribute 1 earlier intent entries to Ann: B\n\nOnly the author: line was added; the words are unchanged.\n\nSession: test-session") {
					t.Errorf("commit message %q", msg)
				}
				if files := strings.TrimSpace(sh(t, r.repo(), nil, "show", "--name-only", "--format=", "HEAD")); files != r.kp("intent/log/I-0002-a.md") {
					t.Errorf("the commit holds %q", files)
				}
				if st := strings.TrimSpace(sh(t, r.repo(), nil, "status", "--porcelain")); st != "" {
					t.Errorf("left uncommitted: %q", st)
				}
				if separate && strings.TrimSpace(sh(t, r.root, nil, "rev-list", "--count", "HEAD")) != "1" {
					t.Error("the code repository got a commit")
				}
			}, commitIn(t, separate, "restore")),
			// an entry with CRLF line ends
			attr([]string{"Ann: B", "--apply"}, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, listed(r, "I-0004-c.md")...)
				r.has(t, "kit: named Ann: B as the author of 1 entry, committed on main")
				if got := entryText(r, "I-0004-c.md"); got != "---\nid: I-0004\nauthor: \"Ann: B\"\n---\n\nCRLF.\n" {
					t.Errorf("the entry is %q", got)
				}
			}, put("intent-kit/intent/log/I-0004-c.md", "---\r\nid: I-0004\r\n---\r\n\r\nCRLF.\r\n"), commitIn(t, separate, "crlf")),
			attr([]string{"Ann"}, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "kit: every intent entry on main names its author")
				noCommit(t, r)
			}),
		}
	})
}

// gitConfig is a git config value in dir, "" when unset.
func gitConfig(dir, key string) string {
	out, _ := exec.Command("git", "-C", dir, "config", "--get", key).Output()
	return strings.TrimSpace(string(out))
}

func TestKitUninstall(t *testing.T) {
	bothLayouts(t, func(separate bool) []kstep {
		hookSettings := ".claude/settings.json"
		if separate {
			hookSettings = ".claude/settings.local.json"
		}
		var head, claudeBefore, settingsBefore string
		keep := func(root, home string) {
			head = strings.TrimSpace(sh(t, kitRepo(root, separate), nil, "rev-parse", "HEAD"))
			claudeBefore, settingsBefore = readStr(root, "CLAUDE.md"), readStr(root, hookSettings)
		}
		un := func(args []string, c func(t *testing.T, r kres), before ...func(root, home string)) kstep {
			return kstep{tool: "kit", args: append([]string{"uninstall"}, args...), before: seq(append(before, keep)...),
				check: func(t *testing.T, r kres) {
					r.exit(t, 0)
					c(t, r)
					if now := strings.TrimSpace(sh(t, r.repo(), nil, "rev-parse", "HEAD")); now != head {
						t.Errorf("uninstall made a commit")
					}
					if !isFile(filepath.Join(r.root, "intent-kit", "config.json")) || !isFile(filepath.Join(r.root, "intent-kit", "intent", "log", "I-0001-first.md")) {
						t.Errorf("uninstall removed the kit's files")
					}
					r.has(t, "kit: left as it is: intent-kit/, which holds the project's intent, plan and tools")
					if separate {
						r.has(t, "delete intent-kit/, its own repository, by hand")
					} else {
						r.has(t, "git rm -r intent-kit (then commit)")
					}
				}}
		}
		hooksIn := "kit: done: " + hookSettings + ": remove the capture hooks"
		return []kstep{
			// a dry run changes nothing
			un(nil, func(t *testing.T, r kres) {
				r.has(t, "kit: would: CLAUDE.md: remove the import of intent-kit/METHOD-RULES.md",
					"kit: would: "+hookSettings+": remove the capture hooks",
					"kit: would: git config: unset core.hooksPath ("+r.kp("githooks")+")",
					"kit: would: git config: unset intent-kit.name (Owner)",
					"(it isn't a repository here)", "kit: dry run; run again with --apply")
				if readStr(r.root, "CLAUDE.md") != claudeBefore || readStr(r.root, hookSettings) != settingsBefore {
					t.Error("a dry run changed a file")
				}
				if gitConfig(r.repo(), "core.hooksPath") == "" || gitConfig(r.repo(), "intent-kit.name") != "Owner" {
					t.Error("a dry run changed git config")
				}
			}, put(hookSettings, imgrHooksJSON("30"))),
			// the hooks go and the other settings stay; the clone's git config is unset
			un([]string{"--apply"}, func(t *testing.T, r kres) {
				r.has(t, "kit: done: CLAUDE.md: remove the import of intent-kit/METHOD-RULES.md (the text around it was edited; check what's left)",
					hooksIn+"\n", "kit: nothing was committed; review the changes and commit them")
				s := readStr(r.root, hookSettings)
				v := jsonObj(t, s)
				if strings.Contains(s, "capture-session") || v["model"] != "x" || !strings.Contains(s, `"other"`) {
					t.Errorf("settings left: %s", s)
				}
				if strings.Contains(readStr(r.root, "CLAUDE.md"), "@intent-kit/METHOD-RULES.md") || !strings.Contains(readStr(r.root, "CLAUDE.md"), "# Project") {
					t.Errorf("CLAUDE.md left: %q", readStr(r.root, "CLAUDE.md"))
				}
				if gitConfig(r.repo(), "core.hooksPath") != "" || gitConfig(r.repo(), "intent-kit.name") != "" {
					t.Error("git config is still set")
				}
			}),
			un(nil, func(t *testing.T, r kres) {
				r.has(t, "kit: nothing to take out; the kit isn't wired into this clone")
				r.lacks(t, "would:")
			}),
			// the kit's section of CLAUDE.md, and a settings file holding nothing else, removed
			un([]string{"--apply"}, func(t *testing.T, r kres) {
				r.has(t, "kit: done: CLAUDE.md: remove the import of intent-kit/METHOD-RULES.md\n",
					hooksIn+" (nothing else is in it, so delete it)", "(it has no remote, so it exists only here)")
				if c := readStr(r.root, "CLAUDE.md"); !strings.HasPrefix(c, "# P") || strings.Contains(c, "How this project keeps its record") ||
					strings.Contains(c, "METHOD-RULES") {
					t.Errorf("CLAUDE.md left: %q", c)
				}
				if isFile(filepath.Join(r.root, filepath.FromSlash(hookSettings))) {
					t.Error("the empty settings file is still there")
				}
				if !isDir(filepath.Join(r.root, "intent-kit", "record", ".git")) {
					t.Error("the record was removed")
				}
			}, put("CLAUDE.md", "# P\n\n"+"## How this project keeps its record\n\nThis project follows the intent-kit method. Everything the kit adds is in `intent-kit/`: `intent-kit/METHOD.md` explains the method, and the working rules below are generated into `intent-kit/METHOD-RULES.md` from `intent-kit/config.json`. Project-specific rules belong in this file, not that one.\n\n@intent-kit/METHOD-RULES.md\n"),
				put(hookSettings, `{"hooks": {"Stop": [{"hooks": [{"command": "x capture_session.py"}]}], "Other": []}}`),
				func(root, home string) {
					initRecord(t, root)
				}),
			un([]string{"--apply"}, func(t *testing.T, r kres) {
				r.has(t, "kit: done: CLAUDE.md: remove the import of intent-kit/METHOD-RULES.md (the text around it was edited; check what's left)",
					hooksIn+" (nothing else is in it, so delete it)")
				if c := readStr(r.root, "CLAUDE.md"); strings.Contains(c, "METHOD-RULES") {
					t.Errorf("CLAUDE.md left: %q", c)
				}
				if isFile(filepath.Join(r.root, filepath.FromSlash(hookSettings))) {
					t.Error("the settings file is still there")
				}
			}, put(hookSettings, `{"hooks": {"Stop": [{"hooks": [{"command": "x capture_session.py"}]}]}}`),
				put("CLAUDE.md", "@intent-kit/METHOD-RULES.md\n")),
		}
	})
}

// gitState is what landing and syncing may change: the branches' commits and each checkout's status.
type gitState struct {
	revs   map[string]string
	status map[string]string
}

// landFixture is what the land and sync steps share: worktrees of the kit's repository, inside the
// project folder and ignored by it, and the commits made in them and on main.
type landFixture struct {
	t        *testing.T
	separate bool
	saved    gitState
}

func (f *landFixture) wt(name string) string {
	if f.separate {
		return "intent-kit/.wt/" + name
	}
	return ".wt/" + name
}

func (f *landFixture) addWT(name string) func(root, home string) {
	return func(root, home string) {
		repo := kitRepo(root, f.separate)
		wfile(repo, ".git/info/exclude", "/.wt/\n")
		sh(f.t, repo, gitEnv(root), "worktree", "add", "-q", "-b", name, filepath.Join(root, filepath.FromSlash(f.wt(name))))
	}
}

func (f *landFixture) inWT(name, rel, text string) func(root, home string) {
	return func(root, home string) {
		dir := filepath.Join(root, filepath.FromSlash(f.wt(name)))
		path := kitRel(f.separate, rel)
		wfile(dir, path, text)
		sh(f.t, dir, gitEnv(root), "add", "-A")
		sh(f.t, dir, gitEnv(root), "commit", "-q", "-m", "on "+name+": "+path)
	}
}

func (f *landFixture) onMain(rel, text string) func(root, home string) {
	return seq(put("intent-kit/"+rel, text), commitIn(f.t, f.separate, "on main: "+rel))
}

// state is the kit repository's branches and every checkout's status.
func (f *landFixture) state(root string) gitState {
	repo := kitRepo(root, f.separate)
	s := gitState{revs: map[string]string{}, status: map[string]string{}}
	for _, line := range strings.Split(strings.TrimSpace(sh(f.t, repo, nil, "for-each-ref", "--format=%(refname:short) %(objectname)", "refs/heads")), "\n") {
		if name, rev, ok := strings.Cut(line, " "); ok {
			s.revs[name] = rev
		}
	}
	for _, line := range strings.Split(sh(f.t, repo, nil, "worktree", "list", "--porcelain"), "\n") {
		if dir, ok := strings.CutPrefix(line, "worktree "); ok {
			s.status[dir] = sh(f.t, dir, nil, "status", "--porcelain", "-uall")
		}
	}
	return s
}

// save keeps the state before a step, to compare with after it.
func (f *landFixture) save(root, home string) { f.saved = f.state(root) }

// unchanged checks that the step changed no branch and no checkout.
func (f *landFixture) unchanged(t *testing.T, r kres) {
	t.Helper()
	now := f.state(r.root)
	for b, rev := range f.saved.revs {
		if now.revs[b] != rev {
			t.Errorf("branch %s moved", b)
		}
	}
	for d, st := range f.saved.status {
		if now.status[d] != st {
			t.Errorf("the checkout %s changed: %q, was %q", d, now.status[d], st)
		}
	}
	for _, d := range []string{"rebase-merge", "rebase-apply", "MERGE_HEAD"} {
		if m, _ := filepath.Glob(filepath.Join(r.repo(), ".git", "worktrees", "*", d)); len(m) > 0 {
			t.Errorf("left %v", m)
		}
		if p := filepath.Join(r.repo(), ".git", d); isDir(p) || isFile(p) {
			t.Errorf("left %s", p)
		}
	}
}

func (f *landFixture) rev(r kres, ref string) string {
	return strings.TrimSpace(sh(f.t, r.repo(), nil, "rev-parse", ref))
}

// isAncestor is whether a is in b's history.
func (f *landFixture) isAncestor(r kres, a, b string) bool {
	return exec.Command("git", "-C", r.repo(), "merge-base", "--is-ancestor", a, b).Run() == nil
}

// merges are the merge commits in the range.
func (f *landFixture) merges(r kres, rng string) []string {
	return strings.Fields(sh(f.t, r.repo(), nil, "rev-list", "--merges", rng))
}

// subjects are the commit subjects in main's history, newest first.
func (f *landFixture) subjects(r kres, ref string) string {
	return sh(f.t, r.repo(), nil, "log", "--format=%s", ref)
}

func TestLandSync(t *testing.T) {
	bothLayouts(t, func(separate bool) []kstep {
		f := &landFixture{t: t, separate: separate}
		land := func(args []string, c func(t *testing.T, r kres), before ...func(root, home string)) kstep {
			return kstep{tool: "land", args: args, before: seq(append(before, f.save)...), check: c}
		}
		syncIn := func(name string, c func(t *testing.T, r kres), before ...func(root, home string)) kstep {
			return kstep{tool: "sync", dir: f.wt(name), before: seq(append(before, f.save)...), check: c}
		}
		linear := func(t *testing.T, r kres) {
			t.Helper()
			if m := f.merges(r, "main"); len(m) > 0 {
				t.Errorf("main has merge commits: %v", m)
			}
		}
		codeRepoAlone := func(t *testing.T, r kres) {
			t.Helper()
			if separate && strings.TrimSpace(sh(t, r.root, nil, "rev-list", "--count", "HEAD")) != "1" {
				t.Error("the code repository was changed")
			}
		}
		scratch := f.wt("b1") + "/" + kitRel(separate, "scratch.txt")
		var b1Commit string
		return []kstep{
			land(nil, func(t *testing.T, r kres) {
				r.exit(t, 1)
				r.has(t, "land: FAILED: name the branch to land (or run this on that branch, not on main)")
				f.unchanged(t, r)
			}),
			land([]string{"nosuch"}, func(t *testing.T, r kres) {
				r.exit(t, 1)
				r.has(t, "land: FAILED: no local branch 'nosuch'")
				f.unchanged(t, r)
			}),
			land([]string{"b1"}, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "land: nothing to land: b1 has no commits that main lacks")
				f.unchanged(t, r)
			}, f.addWT("b1")),
			syncIn("b1", func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "sync: b1 already has everything on main")
				f.unchanged(t, r)
			}),
			// a dry run says what would land and changes nothing
			land([]string{"b1", "--dry-run"}, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "land: b1 -> main by linear (1 commit(s), 1 new on main)",
					" on b1: "+kitRel(separate, "plan/decisions/D-BBBB-new.md"), "land: dry run; would land, then push to: (none)")
				f.unchanged(t, r)
			}, f.inWT("b1", "plan/decisions/D-BBBB-new.md", "---\nid: D-BBBB\n---\n"), f.onMain("research/a.md", "a\n")),
			// sync rebases the branch onto main, keeping an untracked file
			syncIn("b1", func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "sync: rebased 1 commit(s) onto main (1 new commit(s) from main)")
				if !f.isAncestor(r, "main", "b1") || f.rev(r, "main") != f.saved.revs["main"] {
					t.Error("b1 isn't on top of main, or main moved")
				}
				if n := strings.TrimSpace(sh(t, r.repo(), nil, "rev-list", "--count", "main..b1")); n != "1" {
					t.Errorf("b1 has %s commits of its own, want 1", n)
				}
				if m := f.merges(r, "main..b1"); len(m) > 0 {
					t.Errorf("sync made a merge commit: %v", m)
				}
				if !isFile(filepath.Join(r.root, filepath.FromSlash(scratch))) {
					t.Error("the untracked file was lost")
				}
			}, put(scratch, "dirty\n")),
			// uncommitted changes in the branch's checkout: refused
			land([]string{"b1"}, func(t *testing.T, r kres) {
				r.exit(t, 1)
				r.has(t, "land: FAILED: b1 has uncommitted changes in <ROOT>/"+f.wt("b1")+"; they would not be landed. Commit them first.")
				f.unchanged(t, r)
			}),
			// landed: main fast-forwards to the branch, with no merge commit
			land([]string{"b1"}, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "land: b1 -> main by linear (1 commit(s))", "land: main is now at ", "land: landed locally only")
				b1Commit = f.rev(r, "b1")
				if f.rev(r, "main") != b1Commit || b1Commit != f.saved.revs["b1"] {
					t.Error("main isn't the branch fast-forwarded")
				}
				if !f.isAncestor(r, f.saved.revs["main"], "main") {
					t.Error("main lost commits")
				}
				linear(t, r)
				codeRepoAlone(t, r)
			}, del(scratch)),
			land([]string{"b1"}, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "land: nothing to land: b1 has no commits that main lacks")
				f.unchanged(t, r)
			}),
			// an identifier used twice in the combined result: nothing changes
			land([]string{"b2"}, func(t *testing.T, r kres) {
				r.exit(t, 1)
				r.has(t, "land: FAILED: landing would use an identifier twice; nothing was changed.",
					"D-CCCC is used more than once in main with b2 ("+kitRel(separate, "plan/decisions/D-CCCC-one.md")+", "+
						kitRel(separate, "plan/decisions/D-CCCC-two.md")+")")
				f.unchanged(t, r)
			}, f.addWT("b2"), f.inWT("b2", "plan/decisions/D-CCCC-one.md", "---\nid: D-CCCC\n---\n"),
				f.onMain("plan/decisions/D-CCCC-two.md", "---\nid: D-CCCC\n---\n")),
			// sync brings the branch up to date and reports the identifier used twice
			syncIn("b2", func(t *testing.T, r kres) {
				r.exit(t, 1)
				r.has(t, "sync: rebased 1 commit(s) onto main (1 new commit(s) from main)",
					"sync: PROBLEM: D-CCCC is used more than once in b2 (")
				if !f.isAncestor(r, "main", "b2") || f.rev(r, "main") != f.saved.revs["main"] {
					t.Error("b2 isn't on top of main, or main moved")
				}
			}),
			// a conflict: nothing changes
			land([]string{"b3"}, func(t *testing.T, r kres) {
				r.exit(t, 1)
				r.has(t, "sync: FAILED: b3 conflicts with main in:\n  "+kitRel(separate, "intent/vision.md")+"\nNothing was changed.",
					"land: FAILED: rebase onto main failed; nothing was changed")
				f.unchanged(t, r)
			}, f.addWT("b3"), f.inWT("b3", "intent/vision.md", "# Vision\n\nB3's.\n"),
				f.onMain("intent/vision.md", "# Vision\n\nMain's.\n")),
			syncIn("b3", func(t *testing.T, r kres) {
				r.exit(t, 1)
				r.has(t, "sync: FAILED: b3 conflicts with main in:\n  "+kitRel(separate, "intent/vision.md")+"\nNothing was changed. Resolve by hand, or ask the owner.")
				f.unchanged(t, r)
				if got := readStr(r.root, f.wt("b3")+"/"+kitRel(separate, "intent/vision.md")); got != "# Vision\n\nB3's.\n" {
					t.Errorf("the branch's vision changed: %q", got)
				}
			}),
			// main has moved and the branch has nothing of its own: a fast-forward
			syncIn("b4", func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "sync: fast-forwarded to main (1 new commit(s) from main)")
				if f.rev(r, "b4") != f.rev(r, "main") {
					t.Error("b4 isn't main")
				}
			}, f.addWT("b4"), f.onMain("research/b.md", "b\n")),
			land([]string{"b4", "--no-push"}, func(t *testing.T, r kres) {
				r.exit(t, 0)
				r.has(t, "land: nothing to land: b4 has no commits that main lacks")
				f.unchanged(t, r)
				// what was landed is still there, main's history is linear, and main kept its own vision
				linear(t, r)
				if !f.isAncestor(r, b1Commit, "main") || !strings.Contains(f.subjects(r, "main"), "on b1: "+kitRel(separate, "plan/decisions/D-BBBB-new.md")) {
					t.Error("b1's commit isn't on main")
				}
				if strings.Contains(f.subjects(r, "main"), "on b2:") || strings.Contains(f.subjects(r, "main"), "on b3:") {
					t.Error("a refused branch reached main")
				}
				if got := readStr(r.root, "intent-kit/intent/vision.md"); got != "# Vision\n\nMain's.\n" {
					t.Errorf("main's vision is %q", got)
				}
				codeRepoAlone(t, r)
			}),
		}
	})
}

func TestPyJSON(t *testing.T) {
	type c struct {
		text, err, ascii, raw string // raw is "" when it is ascii
	}
	cases := []c{
		{text: `{}`, ascii: `{}`},
		{text: `[]`, ascii: `[]`},
		{text: `{"a":1,}`, err: "Illegal trailing comma before end of object: line 1 column 7 (char 6)"},
		{text: `[1,]`, err: "Illegal trailing comma before end of array: line 1 column 3 (char 2)"},
		{text: ``, err: "Expecting value: line 1 column 1 (char 0)"},
		{text: `  `, err: "Expecting value: line 1 column 3 (char 2)"},
		{text: `{"a" 1}`, err: "Expecting ':' delimiter: line 1 column 6 (char 5)"},
		{text: `[1 2]`, err: "Expecting ',' delimiter: line 1 column 4 (char 3)"},
		{text: `"abc`, err: "Unterminated string starting at: line 1 column 1 (char 0)"},
		{text: `{"a":1} x`, err: "Extra data: line 1 column 9 (char 8)"},
		{text: `"\q"`, err: `Invalid \escape: line 1 column 2 (char 1)`},
		{text: "\"a\x01\"", err: "Invalid control character at: line 1 column 3 (char 2)"},
		{text: "\ufeff{}", err: "Unexpected UTF-8 BOM (decode using utf-8-sig): line 1 column 1 (char 0)"},
		{text: `[1e400, -1e400, NaN, Infinity, -Infinity]`, ascii: "[\n  Infinity,\n  -Infinity,\n  NaN,\n  Infinity,\n  -Infinity\n]"},
		{text: `{"a":-0, "b":1E2, "c":1.5e-7, "d":1e16, "e": 12345678901234567890}`,
			ascii: "{\n  \"a\": 0,\n  \"b\": 100.0,\n  \"c\": 1.5e-07,\n  \"d\": 1e+16,\n  \"e\": 12345678901234567890\n}"},
		{text: `[0.1, 100.0, 1e-5, 0.0001, 123456789012345678.0, -0.0, 5e-324, 1.7976931348623157e308, 1.0e+2, 3.14159]`,
			ascii: "[\n  0.1,\n  100.0,\n  1e-05,\n  0.0001,\n  1.2345678901234568e+17,\n  -0.0,\n  5e-324,\n  1.7976931348623157e+308,\n  100.0,\n  3.14159\n]"},
		// a repeated key keeps its last value, in its first place; non-ASCII escaped or kept
		{text: `{"a": {"b": [], "c": {}}, "a": 2, "z": "é\u00e9\ud83d\ude00\n\t\"\\/\u007f"}`,
			ascii: "{\n  \"a\": 2,\n  \"z\": \"\\u00e9\\u00e9\\ud83d\\ude00\\n\\t\\\"\\\\/\\u007f\"\n}",
			raw:   "{\n  \"a\": 2,\n  \"z\": \"éé😀\\n\\t\\\"\\\\/\x7f\"\n}"},
		{text: `"\u12"`, err: `Invalid \uXXXX escape: line 1 column 3 (char 2)`},
		{text: `"\u12g4"`, err: `Invalid \uXXXX escape: line 1 column 3 (char 2)`},
		{text: `"\ud83d\uzzzz"`, err: `Invalid \uXXXX escape: line 1 column 9 (char 8)`},
		{text: `{"a"`, err: "Expecting ':' delimiter: line 1 column 5 (char 4)"},
		{text: `{"a":`, err: "Expecting value: line 1 column 6 (char 5)"},
		{text: `{"a":1`, err: "Expecting ',' delimiter: line 1 column 7 (char 6)"},
		{text: `[`, err: "Expecting value: line 1 column 2 (char 1)"},
		{text: `{`, err: "Expecting property name enclosed in double quotes: line 1 column 2 (char 1)"},
		{text: `{1:2}`, err: "Expecting property name enclosed in double quotes: line 1 column 2 (char 1)"},
		{text: "{\n\"a\":\n tru}", err: "Expecting value: line 3 column 2 (char 8)"},
		{text: `01`, err: "Extra data: line 1 column 2 (char 1)"},
		{text: `-`, err: "Expecting value: line 1 column 1 (char 0)"},
		{text: `1.`, err: "Extra data: line 1 column 2 (char 1)"},
		{text: `.5`, err: "Expecting value: line 1 column 1 (char 0)"},
		{text: `1e`, err: "Extra data: line 1 column 2 (char 1)"},
		{text: `[1e5]`, ascii: "[\n  100000.0\n]"},
		{text: `"\`, err: "Unterminated string starting at: line 1 column 1 (char 0)"},
		{text: "\"\u2028\"", ascii: `"\u2028"`, raw: "\"\u2028\""},
		{text: `{"x": [true, false, null, "s", 1, 2.5, {"y": []}]}`,
			ascii: "{\n  \"x\": [\n    true,\n    false,\n    null,\n    \"s\",\n    1,\n    2.5,\n    {\n      \"y\": []\n    }\n  ]\n}"},
		{text: `   [ 1 , 2 ]   `, ascii: "[\n  1,\n  2\n]"},
		{text: "\t\r\n{\"a\":\r\n1}", ascii: "{\n  \"a\": 1\n}"},
	}
	for _, c := range cases {
		v, err := pyLoads([]byte(c.text))
		if c.err != "" {
			if err == nil || err.Error() != c.err {
				t.Errorf("%q: error %v, want %q", c.text, err, c.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.text, err)
			continue
		}
		raw := c.raw
		if raw == "" {
			raw = c.ascii
		}
		if got := pyDumps(v, true); got != c.ascii {
			t.Errorf("%q: dumps %q, want %q", c.text, got, c.ascii)
		}
		if got := pyDumps(v, false); got != raw {
			t.Errorf("%q: dumps without ensure_ascii %q, want %q", c.text, got, raw)
		}
	}
}

func initRecord(t *testing.T, root string) {
	rec := filepath.Join(root, "intent-kit", "record")
	os.MkdirAll(rec, 0o700)
	sh(t, rec, nil, "init", "-q")
}

// The "merge" landing policy, and landing when main isn't checked out anywhere (both policies).
func TestLandMerge(t *testing.T) {
	for _, policy := range []string{"merge", "linear"} {
		t.Run(policy, func(t *testing.T) {
			bothLayouts(t, func(separate bool) []kstep {
				f := &landFixture{t: t, separate: separate}
				merge := policy == "merge"
				setPolicy := func(root, home string) {
					cfg, _ := os.ReadFile(filepath.Join(root, "intent-kit", "config.json"))
					wfile(root, "intent-kit/config.json", strings.Replace(string(cfg), `"landing": "linear"`, `"landing": "`+policy+`"`, 1))
					wfile(root, "intent-kit/config.json", strings.Replace(readStr(root, "intent-kit/config.json"), `"push_on_land": false`, `"push_on_land": true`, 1))
				}
				mainAway := func(root, home string) {
					sh(t, kitRepo(root, separate), gitEnv(root), "checkout", "-q", "-b", "away")
				}
				// landed checks that main holds the branch's work, as the policy lands it
				landed := func(t *testing.T, r kres, branch string) {
					t.Helper()
					if !f.isAncestor(r, branch, "main") || !f.isAncestor(r, f.saved.revs["main"], "main") {
						t.Errorf("main doesn't hold both its own history and %s", branch)
					}
					parents := strings.Fields(sh(t, r.repo(), nil, "rev-list", "--parents", "-n", "1", "main"))
					if merge {
						if len(parents) != 3 || parents[2] != f.rev(r, branch) {
							t.Errorf("main isn't a merge of %s: %v", branch, parents)
						}
						msg := sh(t, r.repo(), nil, "log", "-1", "--format=%B", "main")
						if !strings.HasPrefix(msg, "Merge branch '"+branch+"'") || !strings.Contains(msg, "Session: test-session") {
							t.Errorf("merge commit message %q", msg)
						}
					} else {
						if f.rev(r, "main") != f.rev(r, branch) {
							t.Errorf("main isn't %s fast-forwarded", branch)
						}
						if m := f.merges(r, "main"); len(m) > 0 {
							t.Errorf("main has merge commits: %v", m)
						}
					}
				}
				by := "by " + policy
				return []kstep{
					{tool: "land", args: []string{"b1"}, before: seq(setPolicy, commitIn(t, separate, "policy"), f.addWT("b1"),
						f.inWT("b1", "research/one.md", "1\n"), f.onMain("research/two.md", "2\n"), f.save),
						check: func(t *testing.T, r kres) {
							r.exit(t, 0)
							r.has(t, "land: b1 -> main "+by+" (1 commit(s), 1 new on main)", "land: main is now at ",
								"land: landed locally only")
							if merge {
								r.lacks(t, "sync: rebased")
							} else {
								r.has(t, "sync: rebased 1 commit(s) onto main (1 new commit(s) from main)")
							}
							landed(t, r, "b1")
							// main is checked out in the project folder: its files are the landed ones
							if readStr(r.root, "intent-kit/research/one.md") != "1\n" {
								t.Error("the main checkout wasn't updated")
							}
						}},
					{tool: "sync", dir: f.wt("b2"), before: seq(f.addWT("b2"), f.inWT("b2", "research/three.md", "3\n"),
						f.onMain("research/four.md", "4\n"), f.save),
						check: func(t *testing.T, r kres) {
							r.exit(t, 0)
							if !f.isAncestor(r, "main", "b2") {
								t.Error("b2 doesn't hold main")
							}
							if merge {
								r.has(t, "sync: merged main (1 new commit(s) from main)")
								if len(f.merges(r, "main..b2")) != 1 {
									t.Error("sync didn't merge main into b2")
								}
							} else {
								r.has(t, "sync: rebased 1 commit(s) onto main (1 new commit(s) from main)")
								if len(f.merges(r, "main..b2")) != 0 {
									t.Error("sync made a merge commit")
								}
							}
						}},
					{tool: "land", args: []string{"b2", "--dry-run"}, before: f.save, check: func(t *testing.T, r kres) {
						r.exit(t, 0)
						r.has(t, "land: b2 -> main "+by, "land: dry run; would land, then push to: (none)")
						if merge {
							r.has(t, "(2 commit(s))", "Merge branch 'main' into b2")
						} else {
							r.has(t, "(1 commit(s))")
						}
						f.unchanged(t, r)
					}},
					// main isn't checked out anywhere; landing from the branch's own checkout
					{tool: "land", dir: f.wt("b2"), args: []string{"--no-push"}, before: seq(mainAway, f.save), check: func(t *testing.T, r kres) {
						r.exit(t, 0)
						r.has(t, "land: b2 -> main "+by, "land: main is now at ", "land: landed locally only")
						landed(t, r, "b2")
						if cur := strings.TrimSpace(sh(t, r.repo(), nil, "branch", "--show-current")); cur != "away" {
							t.Errorf("the project folder is on %q now", cur)
						}
						if f.rev(r, "away") != f.saved.revs["away"] {
							t.Error("the checked-out branch moved")
						}
					}},
					// a conflict: nothing changes
					{tool: "land", args: []string{"b3"}, before: seq(f.addWT("b3"), f.inWT("b3", "intent/vision.md", "x\n"),
						func(root, home string) {
							repo := kitRepo(root, separate)
							sh(t, repo, gitEnv(root), "checkout", "-q", "main")
							wfile(root, "intent-kit/intent/vision.md", "y\n")
							sh(t, repo, gitEnv(root), "commit", "-q", "-am", "vision on main")
							sh(t, repo, gitEnv(root), "checkout", "-q", "away")
						}, f.save), check: func(t *testing.T, r kres) {
						r.exit(t, 1)
						r.has(t, "b3 conflicts with main in:\n  "+kitRel(separate, "intent/vision.md")+"\nNothing was changed.")
						if merge {
							r.has(t, "Sync the branch (imgr sync), resolve, and land again.")
						} else {
							r.has(t, "land: FAILED: rebase onto main failed; nothing was changed")
						}
						f.unchanged(t, r)
					}},
					// a remote that can't be pushed to: main keeps the work, and the failure is reported
					{tool: "land", args: []string{"b4"}, before: seq(f.addWT("b4"), f.inWT("b4", "research/five.md", "5\n"),
						func(root, home string) {
							sh(t, kitRepo(root, separate), nil, "remote", "add", "nowhere", filepath.Join(root, "no-such-remote"))
						}, f.save), check: func(t *testing.T, r kres) {
						r.exit(t, 2)
						r.has(t, "land: b4 -> main "+by, "land: main is now at ", "land: push nowhere: FAILED",
							"land: FAILED: landed locally, but pushing to nowhere failed (see above)")
						landed(t, r, "b4")
						if !merge && len(f.merges(r, "main")) > 0 {
							t.Error("main has merge commits")
						}
						if merge && len(f.merges(r, "main")) < 3 {
							t.Errorf("main has %d merge commits, want b1's, b2's and b4's", len(f.merges(r, "main")))
						}
					}},
				}
			})
		})
	}
}

func readStr(root, rel string) string {
	data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	return string(data)
}
