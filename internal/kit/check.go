package kit

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// kit.py check, ported: every problem it reports, in its order and words, and its notes
// (R-PJP0, D-F3Z4). It works locally, with no hub.

// removedTools are tools the kit no longer has, and what replaced them.
var removedTools = []struct{ name, by string }{{"to_main.py", "entry.py"}}

var entryPartRe = regexp.MustCompile(`^[A-Z]-[0-9A-Z]{3,4}-`)

// recordProblem is kitlib's record_problem: "" if record/ is safely private (ignored by the
// kit's repository and not tracked by it) and, with needRepo, its own git repository.
func (k *Kit) recordProblem(needRepo bool) string {
	rec := k.kp("record")
	where := "the project repository"
	if k.Separate {
		where = "the kit's repository"
	}
	if pyStrip(k.git(k.Main, nil, "ls-files", "--", rec).stdout) != "" {
		return fmt.Sprintf("%s/ is tracked by %s", k.shown(rec), where)
	}
	if !k.git(k.Main, nil, "check-ignore", "-q", "--no-index", k.kp("record/sessions/x.jsonl")).ok() {
		return fmt.Sprintf("%s/ is not ignored (%s should list /record/)", k.shown(rec), k.shown(".gitignore"))
	}
	if needRepo && !exists(filepath.Join(k.recordDir(), ".git")) {
		return fmt.Sprintf("%s/ is not set up as its own git repository (in the main checkout: "+
			"python %s/kit.py record [--remote <private url>])", k.shown(rec), k.toolsRel())
	}
	return ""
}

func (k *Kit) recordAttributesMissing() bool {
	data, err := os.ReadFile(filepath.Join(k.recordDir(), ".gitattributes"))
	return err != nil || !strings.Contains(universal(data), "transcript-dirs.txt merge=union")
}

// transcriptProblem is "" unless Claude Code's transcripts seem to have changed format: the
// latest few hold no typed message the extractor can read, with its time and session.
func (k *Kit) transcriptProblem(latest int) string {
	type file struct {
		mtime time.Time
		path  string
	}
	var files []file
	for _, d := range k.transcriptDirs() {
		for _, p := range filesEnding(d, ".jsonl") {
			if st, err := os.Stat(p); err == nil && st.Size() > 0 {
				files = append(files, file{st.ModTime(), p})
			}
		}
	}
	sort.Slice(files, func(i, j int) bool {
		if !files[i].mtime.Equal(files[j].mtime) {
			return files[i].mtime.After(files[j].mtime)
		}
		return pathLess(files[j].path, files[i].path)
	})
	if len(files) > latest {
		files = files[:latest]
	}
	if len(files) == 0 {
		return ""
	}
	for _, f := range files {
		t, err := readTranscript(f.path)
		if err != nil {
			continue
		}
		msgs := k.humanMessages(t)
		all := len(msgs) > 0
		for _, m := range msgs {
			if m.ts == "" || m.sid == "" {
				all = false
			}
		}
		if all {
			return ""
		}
	}
	return fmt.Sprintf("none of this project's latest Claude Code transcripts (%d checked) yields a typed "+
		"message with its time and session, so intent can't be extracted. Claude Code may have changed its transcript "+
		"format (it isn't documented): compare one with %s/extract_human_messages.py, and look "+
		"for a kit upgrade", len(files), k.toolsRel())
}

// pythonVersion is the (major, minor) version a Python command runs, or ok false.
func (k *Kit) pythonVersion(dir, cmd string) (major, minor int, ok bool) {
	argv := strings.Fields(cmd)
	p := cmd
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	if isFile(p) {
		argv = []string{p}
	}
	if len(argv) == 0 {
		return 0, 0, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, argv[0], append(argv[1:], "-c", "import sys; print(*sys.version_info[:2])")...)
	c.Env, c.Dir = k.env, dir
	out, err := c.Output()
	if err != nil {
		return 0, 0, false
	}
	f := strings.Fields(string(out))
	if len(f) < 2 {
		return 0, 0, false
	}
	a, e1 := strconv.Atoi(f[0])
	b, e2 := strconv.Atoi(f[1])
	return a, b, e1 == nil && e2 == nil
}

// removedToolMentions are the files in the kit folder, and CLAUDE.md, that still name a tool
// the kit no longer has, in git's order, as shown paths with the tools they name.
func (k *Kit) removedToolMentions() ([]string, map[string][]string) {
	args := []string{"ls-files", "--cached", "--others", "--exclude-standard", "--", k.KitDir}
	if !k.Separate {
		args = append(args, "CLAUDE.md")
	}
	var order []string
	out := map[string][]string{}
	for _, rel := range pySplitLines(k.git(k.Repo, nil, args...).stdout) {
		if !(strings.HasSuffix(rel, ".md") || strings.HasSuffix(rel, ".json")) ||
			strings.HasPrefix(rel, k.kp("tools")+"/") || strings.HasPrefix(rel, k.kp("record")+"/") {
			continue
		}
		skip := false
		for _, part := range strings.Split(rel, "/") {
			if entryPartRe.MatchString(part) {
				skip = true
			}
		}
		if skip {
			continue
		}
		data, err := os.ReadFile(k.abs(rel))
		if err != nil || !utf8.Valid(data) {
			continue
		}
		var named []string
		for _, t := range removedTools {
			if strings.Contains(string(data), t.name) {
				named = append(named, t.name)
			}
		}
		if len(named) > 0 {
			s := k.shown(rel)
			order = append(order, s)
			out[s] = named
		}
	}
	return order, out
}

func removedBy(name string) string {
	for _, t := range removedTools {
		if t.name == name {
			return t.by
		}
	}
	return ""
}

// changedEntries are the committed intent entries whose content at HEAD differs from the
// commit that first added them, each with that commit.
func (k *Kit) changedEntries() []string {
	root := k.Repo
	if !k.git(root, nil, "rev-parse", "--verify", "-q", "HEAD").ok() {
		return nil
	}
	log := k.kp("intent/log")
	r := k.git(root, nil, "log", "--diff-filter=A", "--no-renames", "--relative", "--format=%x00%H", "--name-only", "--", log)
	if !r.ok() {
		return nil
	}
	first := map[string]string{}
	for _, chunk := range strings.Split(r.stdout, "\x00")[1:] {
		ls := pySplitLines(pyStrip(chunk))
		if len(ls) == 0 {
			continue
		}
		for _, name := range ls[1:] {
			if strings.HasSuffix(pyStrip(name), ".md") {
				first[pyStrip(name)] = pyStrip(ls[0])
			}
		}
	}
	now := map[string]string{}
	for _, line := range pySplitLines(k.git(root, nil, "ls-tree", "-r", "HEAD", "--", log).stdout) {
		meta, name, _ := strings.Cut(line, "\t")
		if f := strings.Fields(meta); strings.HasSuffix(name, ".md") && len(f) == 3 {
			now[name] = f[2]
		}
	}
	var names []string
	for n := range now {
		if _, ok := first[n]; ok {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil
	}
	args := []string{"rev-parse"}
	for _, n := range names {
		args = append(args, first[n]+":./"+n)
	}
	blobs := strings.Fields(k.git(root, nil, args...).stdout)
	if len(blobs) != len(names) {
		return nil
	}
	var out []string
	for i, n := range names {
		if blobs[i] != now[n] {
			c := first[n]
			if len(c) > 10 {
				c = c[:10]
			}
			out = append(out, fmt.Sprintf("%s (first added in %s)", n, c))
		}
	}
	return out
}

// frontRe is an entry's front matter (its author: line is matched with entry.go's authorRe).
var frontRe = regexp.MustCompile(`(?s)^---\n(.*?)\n---\n`)

// unattributedEntries are the intent entries on main whose front matter names no author.
func (k *Kit) unattributedEntries() []string {
	target := k.Cfg.MainBranch
	r := k.git(k.Main, nil, "ls-tree", "-r", "--name-only", target, "--", k.kp("intent/log"))
	if !r.ok() {
		return nil
	}
	var out []string
	for _, rel := range strings.Fields(r.stdout) {
		if !strings.HasSuffix(rel, ".md") {
			continue
		}
		text := ""
		if s := k.git(k.Main, nil, "show", target+":"+rel); s.ok() {
			text = s.stdout
		}
		if m := frontRe.FindStringSubmatch(text); m != nil && !authorRe.MatchString(m[1]) {
			out = append(out, rel)
		}
	}
	return out
}

func (k *Kit) userSettingsPath() string {
	return filepath.Join(k.homeDir(), ".claude", "settings.json")
}

// retentionIn is the retention period a settings file sets: set false if it sets none,
// unreadable if it isn't valid JSON.
func retentionIn(path string) (days float64, set, unreadable bool) {
	if !isFile(path) {
		return 0, false, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false, true
	}
	v, err := pyLoads(data)
	if err != nil {
		return 0, false, true
	}
	o, ok := v.(*pyObj)
	if !ok {
		return 0, false, false
	}
	x, ok := o.get(retentionKey)
	if !ok {
		return 0, false, false
	}
	f, isNum := pyNumber(x)
	return f, isNum, false
}

// retentionInProject are the project settings files that set the retention period. None
// should: Claude Code's cleanup covers every project on the machine.
func (k *Kit) retentionInProject() []string {
	var out []string
	for _, rel := range []string{".claude/settings.json", ".claude/settings.local.json"} {
		if _, set, _ := retentionIn(filepath.Join(k.Project, filepath.FromSlash(rel))); set {
			out = append(out, rel)
		}
	}
	return out
}

const retentionWhy = "Sessions are meant to be kept for a long time, to learn from later, and a session Claude Code " +
	"has deleted can't be resumed. The record keeps its own copy of each captured session either way."

// pyG is Python's format(x, "g").
func pyG(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	return strconv.FormatFloat(f, 'g', 6, 64)
}

func (k *Kit) retentionNote() string {
	path := k.userSettingsPath()
	days, set, unreadable := retentionIn(path)
	how := fmt.Sprintf("python %s/kit.py retention --set %d", k.toolsRel(), retentionLong)
	switch {
	case unreadable:
		return path + " isn't valid JSON, so how long Claude Code keeps sessions can't be read"
	case !set:
		return fmt.Sprintf("Claude Code deletes session transcripts after %d days unless told otherwise, and "+
			"the user's settings don't say. %s Tell the owner, and with their OK: %s", retentionDefault, retentionWhy, how)
	case days < retentionShort:
		return fmt.Sprintf("Claude Code deletes session transcripts after %s days here (%s in the user's "+
			"settings). %s Tell the owner, and with their OK: %s", pyG(days), retentionKey, retentionWhy, how)
	}
	return ""
}

// openSecretFindings counts the record's possible secrets not yet dealt with (record_secrets.py's
// open_findings).
func (k *Kit) openSecretFindings() int {
	rec := k.recordDir()
	found := newObj()
	if data, err := os.ReadFile(filepath.Join(rec, ".git", "intent-kit-secrets.json")); err == nil {
		if v, err := pyLoads(data); err == nil {
			if o, ok := v.(*pyObj); ok {
				if f, ok := cfgVal(o, "found").(*pyObj); ok {
					found = f
				}
			}
		}
	}
	done := hashesIn(filepath.Join(rec, "redactions.txt"))
	for h := range hashesIn(filepath.Join(rec, "secrets-ignored.txt")) {
		done[h] = true
	}
	n := 0
	for _, h := range found.keys {
		if !done[h] {
			n++
		}
	}
	return n
}

// Check is kit.py check: the notes it prints, and the problems it finds, for the checkout
// this kit is in. dir is the folder it runs from (where a relative Python command is found).
func (k *Kit) Check(dir string, out io.Writer) ([]string, error) {
	var problems, notes []string
	cfgPath := k.abs(k.configName())
	if !isFile(cfgPath) {
		return []string{fmt.Sprintf("no %s: this project isn't set up (run the kit's bootstrap.py)", k.shown(k.configName()))}, nil
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, err
	}
	if _, err := pyLoads(data); err != nil {
		return []string{fmt.Sprintf("%s is not valid JSON: %v", k.shown(k.configName()), err)}, nil
	}
	cfg, err := k.pyConfig(k.Repo)
	if err != nil {
		return nil, err
	}
	t := k.toolsRel()
	git := k.gitShown()
	hooks := k.hooksPath()

	if p := k.recordProblem(true); p != "" {
		problems = append(problems, p)
	} else if k.recordAttributesMissing() {
		problems = append(problems, fmt.Sprintf("%s/ has no .gitattributes telling git to merge transcript-dirs.txt by "+
			"keeping both sides, so pulling another machine's record can conflict "+
			"(python %s/kit.py record adds it)", k.shown(k.kp("record")), t))
	}
	if p := k.transcriptProblem(5); p != "" {
		problems = append(problems, p)
	}
	py := cfgOr(cfg, "python", "python")
	if major, minor, ok := k.pythonVersion(dir, py); !ok {
		problems = append(problems, fmt.Sprintf("%s, the Python command in %s, doesn't run here, so the hooks "+
			"record nothing. Set \"python\" to one that does (python3, python, py -3 or a "+
			"full path) and run python %s/kit.py render", pyRepr(py), k.shown(k.configName()), t))
	} else if major < 3 || major == 3 && minor < 10 {
		problems = append(problems, fmt.Sprintf("%s is Python %d.%d; the tools need 3.10 or later", pyRepr(py), major, minor))
	}
	if pyStrip(k.git(k.Repo, nil, "config", "core.hooksPath").stdout) != hooks {
		problems = append(problems, fmt.Sprintf("core.hooksPath is not %s, so commits get no Session: trailer "+
			"(%s config core.hooksPath %s)", hooks, git, hooks))
	}
	if !isFile(k.abs(k.hookRel())) {
		problems = append(problems, k.shown(k.hookRel())+" is missing")
	}
	if mode := strings.Fields(k.git(k.Repo, nil, "ls-files", "-s", "--", k.hookRel()).stdout); len(mode) > 0 && mode[0] != "100755" {
		problems = append(problems, fmt.Sprintf("%s is tracked as not executable, so git on macOS and Linux "+
			"skips it and commits there get no Session: trailer "+
			"(%s update-index --chmod=+x %s, then commit)", k.shown(k.hookRel()), git, k.hookRel()))
	}
	for _, name := range managedTools {
		if !isFile(k.abs(k.kp("tools") + "/" + name)) {
			problems = append(problems, fmt.Sprintf("%s/%s is missing", t, name))
		}
	}
	var found []captureHook
	for _, rel := range k.hookSettings() {
		settings, ok := readSettings(filepath.Join(k.Project, filepath.FromSlash(rel)))
		if !ok {
			continue
		}
		wrapped := newObj()
		if h, ok := settings.get("hooks"); ok {
			wrapped.set("hooks", h)
		}
		found = append(found, captureHooks(wrapped)...)
	}
	where := strings.Join(k.hookSettings(), " or ")
	for _, event := range hookEvents {
		has := false
		for _, f := range found {
			has = has || f.event == event
		}
		if !has {
			problems = append(problems, fmt.Sprintf("%s has no %s hook running capture_session.py", where, event))
		}
	}
	cmd := k.hookCommand(dir, cfg)
	for _, f := range found {
		if c, _ := f.h.get("command"); !pyEqual(c, cmd) {
			problems = append(problems, fmt.Sprintf("%s hooks don't run %s (python %s/kit.py render)", where, cmd, t))
			break
		}
	}
	for _, f := range found {
		if f.event == "SessionEnd" && hookTimeoutShort(f.h) {
			problems = append(problems, fmt.Sprintf("the SessionEnd hook has Claude Code's default 1.5 s, too little to commit the record "+
				"(python %s/kit.py render sets %d s)", t, sessionEndTimeout))
			break
		}
	}
	text := ""
	if data, err := os.ReadFile(filepath.Join(k.Project, "CLAUDE.md")); err == nil {
		text = universal(data)
	}
	if !k.Separate && k.withImport(text) != text {
		problems = append(problems, fmt.Sprintf("CLAUDE.md doesn't import %s (python %s/kit.py render)", k.shown(k.rulesName()), t))
	}
	if data, err := os.ReadFile(k.abs(k.rulesName())); err != nil {
		problems = append(problems, fmt.Sprintf("%s is missing (python %s/kit.py render)", k.shown(k.rulesName()), t))
	} else if universal(data) != k.RenderRules(cfg) {
		problems = append(problems, fmt.Sprintf("%s is stale or was edited by hand (python %s/kit.py render)", k.shown(k.rulesName()), t))
	}
	if !isFile(k.abs(k.kp("METHOD.md"))) {
		problems = append(problems, k.shown(k.kp("METHOD.md"))+" is missing (the kit's bootstrap.py upgrade restores it)")
	}
	order, mentions := k.removedToolMentions()
	for _, rel := range order {
		var named []string
		for _, n := range mentions[rel] {
			named = append(named, fmt.Sprintf("%s (replaced by %s)", n, removedBy(n)))
		}
		problems = append(problems, rel+" still names "+strings.Join(named, ", ")+
			", which the kit no longer has: agents following it will fail. Update it; the kit's "+
			"starter file of the same name shows the current wording")
	}
	for _, rel := range k.retentionInProject() {
		problems = append(problems, fmt.Sprintf("%s sets %s. Claude Code's cleanup covers every project on the machine, "+
			"with the value of whichever session runs it, so this doesn't protect the project and a "+
			"low value in any project deletes the old sessions of all of them. Take it out, and set it "+
			"in the user's settings only (python %s/kit.py retention)", rel, retentionKey, t))
	}
	vision := k.kp("intent/vision.md")
	if data, err := os.ReadFile(k.abs(vision)); err != nil {
		problems = append(problems, k.shown(vision)+" is missing")
	} else if !strings.Contains(universal(data), "Open questions and tensions") {
		problems = append(problems, k.shown(vision)+" has no 'Open questions and tensions' section")
	}

	problems = append(problems, k.DuplicateProblems()...)
	for _, e := range k.changedEntries() {
		problems = append(problems, fmt.Sprintf("intent entry %s differs from the commit that first added it. An entry is never "+
			"edited: show the owner, who decides whether to put the words back (git log -p -- PATH "+
			"shows what changed); corrections go in a new entry", e))
	}
	target := k.Cfg.MainBranch
	hasMain := k.git(k.Main, nil, "rev-parse", "--verify", "-q", target).ok()
	if !hasMain {
		notes = append(notes, fmt.Sprintf("no %s branch yet: make a first commit", target))
	}
	if len(filesEnding(k.abs(k.kp("intent/log")), ".md")) == 0 {
		notes = append(notes, "no intent entries yet: capture the owner's first words about the project")
	}
	if k.myName() == "" {
		notes = append(notes, fmt.Sprintf("this clone doesn't know who works in it, so sessions and intent can't be attributed "+
			"(python %s/kit.py whoami)", t))
	}
	if hasMain {
		if n := len(k.unattributedEntries()); n > 0 {
			says := "ies name"
			if n == 1 {
				says = "y names"
			}
			notes = append(notes, fmt.Sprintf("%d intent entr%s no author. If one person "+
				"said them all and agrees, python %s/kit.py attribute \"<name>\" names them", n, says, t))
		}
	}
	if p := k.retentionNote(); p != "" {
		notes = append(notes, p)
	}
	if !pyTruthy(cfgVal(cfg, "sources")) {
		notes = append(notes, fmt.Sprintf("%s has no \"sources\": cite the owner's messages that set its choices "+
			"(python %s/kit.py cite ...)", k.shown(k.configName()), t))
	}
	if isDir(filepath.Join(k.recordDir(), ".git")) {
		if n := k.openSecretFindings(); n > 0 {
			notes = append(notes, fmt.Sprintf("the record holds %d possible secret(s) not yet dealt with "+
				"(python %s/record_secrets.py; tell the owner)", n, t))
		}
	}
	for _, n := range notes {
		fmt.Fprintf(out, "kit: note: %s\n", n)
	}
	return problems, nil
}

// filesEnding are the entries of dir whose names end in suffix, as Python's Path(dir).glob("*"
// + suffix) finds them: dir is a folder, not a pattern (it may hold "[" or "*"), and on
// Windows the suffix is matched without regard to case.
func filesEnding(dir, suffix string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if len(name) < len(suffix) {
			continue
		}
		end := name[len(name)-len(suffix):]
		if end == suffix || (runtime.GOOS == "windows" && strings.EqualFold(end, suffix)) {
			out = append(out, filepath.Join(dir, name))
		}
	}
	return out
}
