package kit

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// imgr kit convert: a project set up with the Python intent-kit moved onto imgr (R-M8ZR,
// D-F3Z4), in either layout. It does what imgr kit render does for the rules, CLAUDE.md's
// import, the capture hooks, the commit hook and the config's imgr_kit_version, and also
// points the kit's own guides (its README.md files and METHOD.md) at imgr's commands, as
// the switch did for this project. The record is left exactly as it is: the intent log,
// the vision, the plan, every entry and the record repository are never read for
// rewriting, let alone written. The Python tools themselves stay where they are, unused.

// pyTools are the Python kit's tools and the imgr commands that replace them.
var pyTools = map[string]string{
	"extract_human_messages": "imgr extract",
	"entry":                  "imgr entry",
	"kit":                    "imgr kit",
	"land":                   "imgr land",
	"sync":                   "imgr sync",
	"capture_session":        "imgr capture-session",
	"record_secrets":         "imgr record-secrets",
}

// pyToolCallRe is a call of one of the Python tools as the kit's guides write it: the Python
// command (python, python3, py -3, a path to one), then the tool's path, plain or quoted,
// relative or under $CLAUDE_PROJECT_DIR.
var pyToolCallRe = func() *regexp.Regexp {
	names := make([]string, 0, len(pyTools))
	for n := range pyTools {
		names = append(names, n)
	}
	sort.Strings(names)
	tool := `(?:\$\{?CLAUDE_PROJECT_DIR\}?/)?(?:[\w.-]+/)*tools/(` + strings.Join(names, "|") + `)\.py`
	py := `(?:[\w./\\:-]*\bpy(?:thon[0-9.]*)?(?:\.exe)?(?:[ \t]+-3)?[ \t]+)?`
	return regexp.MustCompile(py + `(?:"` + tool + `"|` + tool + `)`)
}()

// pyToolNameRe is any mention of a Python tool by its file name, left after the calls are
// rewritten: prose that names one, for a person to reword.
var pyToolNameRe = regexp.MustCompile(`\b(?:extract_human_messages|entry|kit|kitlib|land|sync|capture_session|record_secrets|to_main)\.py\b`)

// pyToolSpanRe is a code span that starts with a tool's bare file name and goes on with its
// arguments ("`entry.py docs -m ...`"): a call written short.
var pyToolSpanRe = regexp.MustCompile("`(capture_session|entry|extract_human_messages|kit|land|record_secrets|sync)\\.py([ \\t][^`\\n]*)`")

// toImgrCalls is text with every call of a Python tool replaced by the imgr command.
func toImgrCalls(text string) string {
	text = pyToolCallRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := pyToolCallRe.FindStringSubmatch(m)
		name := sub[1]
		if name == "" {
			name = sub[2]
		}
		return pyTools[name]
	})
	return pyToolSpanRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := pyToolSpanRe.FindStringSubmatch(m)
		return "`" + pyTools[sub[1]] + sub[2] + "`"
	})
}

// guideWant is a kit guide's text pointing at imgr: its tool calls rewritten and, in the
// intent log's guide, the two passages of the Python kit's starter text that only make
// sense with its tools.
func (k *Kit) guideWant(rel, text string) string {
	out := toImgrCalls(text)
	if rel == k.kp("intent/README.md") {
		out = strings.ReplaceAll(out, "Extract it from the session transcript; never retype or paraphrase it:",
			"Extract it from the session transcript with `imgr`; never retype or paraphrase it. Where\n"+
				"`imgr` isn't installed nothing is captured: see `"+k.shown(k.rulesName())+"`.")
		out = strings.ReplaceAll(out, "(either tool)", "(`imgr extract` or `imgr entry intent`)")
	}
	return out
}

// kitGuides are the kit's guides, repo-relative: METHOD.md and every README.md in the kit
// folder, outside the record (record/, the intent log, an entry's own folder), the tools
// and anything hidden.
func (k *Kit) kitGuides() ([]string, error) {
	root := filepath.Join(k.Repo, filepath.FromSlash(k.KitDir))
	skip := map[string]bool{k.kp("record"): true, k.kp("tools"): true, k.kp("intent/log"): true}
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(k.Repo, p)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			// an entry's own folder (an experiment's files, say) is the record too
			if p != root && (skip[rel] || strings.HasPrefix(d.Name(), ".") || d.Name() == "__pycache__" ||
				entryPartRe.MatchString(d.Name())) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && (d.Name() == "README.md" || rel == k.kp("METHOD.md")) {
			out = append(out, rel)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

// Convert is imgr kit convert: what moving this project from the Python kit's tools onto
// imgr changes, listed, and with apply done. Run again, it finds nothing to do.
func (k *Kit) Convert(apply bool, out io.Writer) error {
	cfg, err := k.pyConfig(k.Repo)
	if err != nil {
		return failf("%s is not valid JSON: %v", k.shown(k.configName()), err)
	}
	type step struct {
		what string
		path string
		text string
		mode os.FileMode
	}
	var steps []step
	add := func(what, path, text string, mode os.FileMode) {
		steps = append(steps, step{what, path, text, mode})
	}

	rules := k.abs(k.rulesName())
	if want := k.RenderRules(cfg); !sameFile(rules, want) {
		add(k.shown(k.rulesName())+": render it from "+k.shown(k.configName())+", naming imgr's commands",
			rules, want, 0o644)
	}
	if !k.Separate {
		if path, old, want := k.claudeWant(cfg); want != old {
			add("CLAUDE.md: import "+k.shown(k.rulesName()), path, want, 0o644)
		}
	}
	for _, rel := range k.hookSettings() {
		sp := filepath.Join(k.Project, filepath.FromSlash(rel))
		if text, fixed := k.settingsWant(sp); fixed {
			add(fmt.Sprintf("%s: have the capture hooks run imgr capture-session (doing nothing where imgr "+
				"isn't installed), with %ds to commit at session end", rel, sessionEndTimeout), sp, text, 0o644)
		}
	}
	hook := k.abs(k.hookRel())
	if data, err := os.ReadFile(hook); err != nil || universal(data) != CommitHook {
		add(k.shown(k.hookRel())+": have imgr kit commit-msg add the Session: line (nothing where imgr isn't installed)",
			hook, CommitHook, 0o755)
	}
	guides, err := k.kitGuides()
	if err != nil {
		return err
	}
	var leftover []string
	for _, rel := range guides {
		data, err := os.ReadFile(k.abs(rel))
		if err != nil {
			return err
		}
		have := universal(data)
		want := k.guideWant(rel, have)
		if want != have {
			add(k.shown(rel)+": name imgr's commands instead of the Python tools", k.abs(rel), want, 0o644)
		}
		if names := pyToolNameRe.FindAllString(want, -1); len(names) > 0 {
			leftover = append(leftover, k.shown(rel)+" ("+strings.Join(uniq(names), ", ")+")")
		}
	}
	// the owner's own rules are theirs to reword: named, not changed
	owned := []string{filepath.Join(k.Project, "CLAUDE.md")}
	if k.Separate {
		owned = []string{k.abs(k.kp("PROJECT-RULES.md"))}
	}
	for _, p := range owned {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		text := universal(data)
		if !k.Separate {
			_, _, want := k.claudeWant(cfg)
			text = strings.ReplaceAll(want, k.claudePointer(), "")
		}
		if names := pyToolNameRe.FindAllString(text, -1); len(names) > 0 {
			rel, _ := filepath.Rel(k.Project, p)
			leftover = append(leftover, filepath.ToSlash(rel)+" ("+strings.Join(uniq(names), ", ")+")")
		}
	}
	// last, so that a conversion stopped part way isn't taken for a finished one
	if text, changed, err := k.versionedConfig(); err != nil {
		return err
	} else if changed {
		add(fmt.Sprintf("%s: say its kit files are imgr's (%q: %d); the rest of it is left as it is",
			k.shown(k.configName()), versionKey, FilesVersion), k.abs(k.configName()), text, 0o644)
	}

	if len(steps) == 0 {
		fmt.Fprintln(out, "kit: nothing to convert; this project's hooks and rules already run imgr")
	} else if !apply {
		fmt.Fprintln(out, "kit: converting this project from the Python kit's tools to imgr would change these files, and nothing in the record:")
	}
	for _, s := range steps {
		if apply {
			if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(s.path, []byte(s.text), s.mode); err != nil {
				return err
			}
			if s.mode&0o100 != 0 { // WriteFile keeps an existing file's mode
				if err := os.Chmod(s.path, s.mode); err != nil {
					return err
				}
			}
		}
		how := "would"
		if apply {
			how = "done"
		}
		fmt.Fprintf(out, "kit: %s: %s\n", how, s.what)
	}
	for _, l := range leftover {
		fmt.Fprintf(out, "kit: note: %s still names a Python tool in prose; reword it by hand\n", l)
	}
	if len(steps) > 0 && isDir(k.abs(k.kp("tools"))) {
		fmt.Fprintf(out, "kit: note: %s/ (the Python tools) is left in place; nothing runs it now\n", k.toolsRel())
	}
	switch {
	case len(steps) > 0 && !apply:
		fmt.Fprintln(out, "kit: run imgr kit convert --apply to make these changes")
	case len(steps) > 0:
		fmt.Fprintf(out, "kit: converted; commit these files (%s commit -- PATH ...), then imgr kit check\n", k.gitShown())
	}
	return nil
}

// uniq is list with repeats taken out, in order.
func uniq(list []string) []string {
	var out []string
	for _, s := range list {
		if !contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// sameFile says whether the file at p holds text (line endings aside).
func sameFile(p, text string) bool {
	data, err := os.ReadFile(p)
	return err == nil && universal(data) == text
}
