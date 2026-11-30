package kit

import (
	"embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// imgr init: a new project set up with the kit, integrated or separate, from the kit files
// built into imgr (R-2C9H, D-F3Z4): METHOD.md, the starter documents and READMEs of the
// kit's folders, the config, and the rules, hooks and commit hook rendered as imgr kit render
// renders them. Nothing is read from a copy of intent-kit or downloaded, and nothing needs
// Python: the files written are the imgr-based kit's, and the config names the version of
// the kit files that wrote them (versionKey), which every kit command checks (R-NWN9).

//go:embed files
var builtIn embed.FS

// InitHelp is imgr init's help.
const InitHelp = `imgr init: set a project up with the intent-kit method, from the kit files built into
imgr. It works locally: no hub, no copy of intent-kit, no download and no Python.

  imgr init [DIR] --name NAME [--summary TEXT] [choices...] [--dry-run]
  imgr init --guide      print the onboarding guide for the agent doing the setup
  imgr init --method     print the kit's METHOD.md (the philosophy), as imgr writes it

DIR is the project folder (default: the current one): a new or empty folder, or an existing
repository's main checkout. Everything the kit adds goes in one folder, intent-kit/ unless
--kit-dir names another. It only adds: an existing file is never overwritten, CLAUDE.md and
the Claude Code settings are merged into, and anything in the way stops it before a single
file is written, with a list of what's in the way.

Layouts:
  (default)              integrated: the project's repository tracks the kit folder; CLAUDE.md
                         imports its rules and .claude/settings.json gets the capture hooks.
                         A new folder is made a repository and the scaffold committed on main;
                         in an existing repository it is written but not committed.
  --separate             the kit folder (intent-kit/) is a repository of its own, which the
                         project's repository ignores through .git/info/exclude. Nothing the
                         project's repository tracks is changed: the capture hooks go in
                         .claude/settings.local.json, the commit hook is set in the kit's
                         repository, and the scaffold is committed there.

Choices (imgr init --guide says what each means; the agent asks the owner):
  --visibility confidential|publishable      default confidential
  --layers research,concepts,experiments     default none
  --stances wide-search,forward-plausibility default none
  --landing linear|merge                     default linear
  --no-push                                  don't push main to remotes when landing
  --agents claude-only|any                   default claude-only
  --backplane                                the project uses Backplane
  --main-branch NAME                         default: the repository's current branch, or main
  --kit-dir NAME                             the kit's folder; default intent-kit (integrated only)
  --record-remote URL                        a private git repository for the record: an empty one
                                             gets the record pushed to it; one holding it is checked out
  --me NAME                                  what to call the person setting it up (default: Claude
                                             Code's account name, else git's user.name). Kept in this
                                             clone's git config, not committed
  --commit                                   in an existing repository (integrated), commit what it
                                             wrote, and only that, on the current branch; refused if
                                             changes are already staged, or CLAUDE.md or the settings
                                             file it merges into have uncommitted changes. A new folder
                                             or a separate kit gets its scaffold committed anyway
  --dry-run                                  show what would be added and changed; change nothing

The kit files written are this imgr's: its config.json names their version ("` + versionKey + `"),
the hooks and the rules run imgr, and where imgr isn't installed they do nothing quietly.
`

var (
	initLayers  = []string{"research", "concepts", "experiments"}
	initStances = []string{"wide-search", "forward-plausibility"}
	kitDirRe    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
)

// InitWrites says whether imgr init with these arguments may change anything: all but its
// help, the guide, METHOD.md and a dry run.
// The command line is read as imgr init reads it, so a shortened option counts as what it
// stands for (--me is --me, not --method); one it would refuse changes nothing either.
func InitWrites(args []string) bool {
	p, err := parseOpts(args, initSpecs)
	if err != nil {
		return false
	}
	return !p.has("dry-run") && !p.has("guide") && !p.has("method")
}

// InitStewardRefusal says why a project's steward, in a run the hub started, may not run imgr
// init with these arguments, or "" if it may. The one case a steward sets a project up is
// onboarding from its chat: only in its own project's folder (project, the folder the hub
// started it in), and only while that folder has no intent-kit. dir is where it runs from.
func InitStewardRefusal(args []string, dir, project string) string {
	p, err := parseOpts(args, initSpecs)
	if err != nil {
		return "" // imgr init refuses it anyway, changing nothing
	}
	if project == "" {
		return "the hub didn't say which project this steward is for"
	}
	target := dir
	if len(p.positional) >= 1 {
		target = p.positional[0]
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
	}
	if !samePath(target, project) {
		return "a steward sets up only its own project's folder, " + project
	}
	if d := p.val("kit-dir"); d != "" && d != "intent-kit" {
		return "the hub looks for a project's kit in intent-kit/, so a steward sets one up there (leave out --kit-dir)"
	}
	if HasKit(project) {
		return "this project already has an intent-kit; a steward sets a project up only when it has none"
	}
	return ""
}

// HasKit says whether a project folder has an intent-kit of any kind: in intent-kit/ (set up by
// imgr or by the Python tools), or in the folder its CLAUDE.md imports the rules from.
func HasKit(project string) bool {
	if isFile(filepath.Join(project, "intent-kit", "config.json")) || isKitFolder(filepath.Join(project, "intent-kit")) {
		return true
	}
	if data, err := os.ReadFile(filepath.Join(project, "CLAUDE.md")); err == nil && importLineRe.Match(data) {
		return true // it says it has one; even a broken kit isn't one to set up again
	}
	return false
}

// initSpecs are imgr init's options.
var initSpecs = []option{{"name", true, false}, {"summary", true, false}, {"visibility", true, false},
	{"layers", true, false}, {"stances", true, false}, {"landing", true, false}, {"no-push", false, false},
	{"agents", true, false}, {"backplane", false, false}, {"main-branch", true, false}, {"kit-dir", true, false},
	{"separate", false, false}, {"record-remote", true, false}, {"me", true, false}, {"dry-run", false, false},
	{"commit", false, false},
	{"guide", false, false}, {"method", false, false}}

// InitMain is imgr init, run from the current folder.
func InitMain(args []string) int { return cmdMain(InitRun, args) }

// initChoices are the owner's answers, as the config holds them.
type initChoices struct {
	project, summary, visibility, landing, agents, mainBranch, kitDir, remote, me string
	layers, stances                                                               []string
	push, backplane, separate, dryRun, commit                                     bool
}

// InitRun is imgr init for the folder named on the command line, relative to dir.
func InitRun(dir string, env []string, args []string, stdout, stderr io.Writer) int {
	p, err := parseOpts(args, initSpecs)
	if errors.Is(err, errHelp) {
		fmt.Fprint(stdout, InitHelp)
		return 0
	}
	if err != nil {
		return usageExit(stderr, "init", err)
	}
	for _, x := range []struct{ opt, file string }{{"guide", "files/ONBOARDING.md"}, {"method", "files/METHOD.md"}} {
		if p.has(x.opt) {
			data, _ := builtIn.ReadFile(x.file)
			stdout.Write(data)
			return 0
		}
	}
	if len(p.positional) > 1 {
		return usageExit(stderr, "init", fmt.Errorf("unrecognized arguments: %s", strings.Join(p.positional[1:], " ")))
	}
	target := dir
	if len(p.positional) == 1 {
		target = p.positional[0]
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
	}
	c := initChoices{
		project: p.val("name"), summary: p.val("summary"), visibility: orDefault(p.val("visibility"), "confidential"),
		landing: orDefault(p.val("landing"), "linear"), agents: orDefault(p.val("agents"), "claude-only"),
		mainBranch: p.val("main-branch"), kitDir: orDefault(p.val("kit-dir"), "intent-kit"),
		remote: p.val("record-remote"), me: pyStrip(p.val("me")),
		layers: splitList(p.val("layers")), stances: splitList(p.val("stances")),
		push: !p.has("no-push"), backplane: p.has("backplane"), separate: p.has("separate"), dryRun: p.has("dry-run"),
		commit: p.has("commit"),
	}
	if errs := c.validate(); len(errs) > 0 {
		fmt.Fprintln(stderr, "imgr init: "+strings.Join(errs, "; "))
		return 2
	}
	if err := initProject(target, env, c, stdout); err != nil {
		var f *failure
		if errors.As(err, &f) && f.whole {
			fmt.Fprintln(stderr, f.msg)
		} else {
			fmt.Fprintln(stderr, "imgr init: FAILED: "+err.Error())
		}
		return 1
	}
	return 0
}

// paragraph is text followed by a blank line, or nothing for no text.
func paragraph(text string) string {
	if pyStrip(text) == "" {
		return ""
	}
	return text + "\n\n"
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func splitList(s string) []string {
	out := []string{}
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" && !contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

func (c *initChoices) validate() []string {
	var errs []string
	if pyStrip(c.project) == "" {
		errs = append(errs, "--name is required")
	}
	if c.visibility != "confidential" && c.visibility != "publishable" {
		errs = append(errs, "--visibility is confidential or publishable")
	}
	if c.landing != "linear" && c.landing != "merge" {
		errs = append(errs, "--landing is linear or merge")
	}
	if c.agents != "claude-only" && c.agents != "any" {
		errs = append(errs, "--agents is claude-only or any")
	}
	var bad []string
	for _, l := range c.layers {
		if !contains(initLayers, l) {
			bad = append(bad, l)
		}
	}
	if len(bad) > 0 {
		errs = append(errs, "unknown layers: "+strings.Join(bad, ", "))
	}
	bad = nil
	for _, s := range c.stances {
		if !contains(initStances, s) {
			bad = append(bad, s)
		}
	}
	if len(bad) > 0 {
		errs = append(errs, "unknown stances: "+strings.Join(bad, ", "))
	}
	// One folder name: the tools find a kit by CLAUDE.md's import of <name>/METHOD-RULES.md.
	if !kitDirRe.MatchString(c.kitDir) {
		errs = append(errs, "--kit-dir is one folder name (letters, digits, '.', '_' and '-')")
	} else if c.separate && c.kitDir != "intent-kit" {
		errs = append(errs, "a separate kit's folder is intent-kit (that is where the tools and the hub look for it)")
	}
	if strings.Contains(c.me, "\n") {
		errs = append(errs, "--me is one line of text")
	}
	return errs
}

// fill puts the project's names in a starter file.
func (c *initChoices) fill(text string) string {
	summary := c.summary
	if summary == "" {
		summary = "*(One-paragraph summary to come.)*"
	}
	return strings.NewReplacer("{{PROJECT}}", c.project, "{{SUMMARY}}", summary, "{{KIT}}", c.kitDir).Replace(text)
}

// starterFiles are the files the kit creates once and the project then owns, by their path
// inside the kit folder: the built-in starters, the layers chosen, and the folder's README.
func (c *initChoices) starterFiles() map[string]string {
	out := map[string]string{}
	fsys := builtIn
	for _, rel := range []string{"intent/README.md", "intent/vision.md", "plan/requirements.md",
		"plan/decisions/README.md", "plan/lessons/README.md"} {
		data, _ := fsys.ReadFile("files/starter/" + rel)
		out[rel] = c.fill(string(data))
	}
	for _, l := range c.layers {
		data, _ := fsys.ReadFile("files/starter/" + layerKinds[l].folder + "/README.md")
		out[layerKinds[l].folder+"/README.md"] = c.fill(string(data))
	}
	for name, as := range map[string]string{"gitattributes": ".gitattributes", "gitignore": ".gitignore"} {
		data, _ := fsys.ReadFile("files/starter/" + name)
		out[as] = string(data)
	}
	method, _ := fsys.ReadFile("files/METHOD.md")
	out["METHOD.md"] = string(method)
	out["README.md"] = c.kitReadme()
	return out
}

func (c *initChoices) confidentialHead() string {
	if c.visibility == "confidential" {
		return "**Confidential. Never publish this repository.**\n\n"
	}
	return ""
}

// kitReadme is the kit folder's README: what is in it.
func (c *initChoices) kitReadme() string {
	rows := []string{"intent/log/       people's words, verbatim, append-only, each naming its author (I-xxxx)",
		"intent/vision.md  current view, synthesized from the log",
		"plan/             requirements (R-), decisions (D-), lessons learned (L-)"}
	if contains(c.layers, "research") {
		rows = append(rows, "research/         what is known outside this project, with sources (N-)")
	}
	if contains(c.layers, "concepts") {
		rows = append(rows, "concepts/         candidate designs and hypotheses (C-)")
	}
	if contains(c.layers, "experiments") {
		rows = append(rows, "experiments/      builds, tests and calculations that answer open questions (E-)")
	}
	rows = append(rows, "githooks/         the hook that adds a Session: trailer to each commit (imgr kit commit-msg)",
		"config.json       how this project is run, citing what set each choice",
		"METHOD-RULES.md   working rules for agents, generated from config.json (imgr kit render)",
		"record/           raw session transcripts: a separate private repository, ignored")
	where := "in one folder so it doesn't mix with the project's own files"
	if c.separate {
		where = "in a repository of its own inside the project folder, which the project's repository ignores"
	}
	return "# " + c.project + ": intent and record\n\n" + c.confidentialHead() +
		"Everything the intent-kit method keeps for this project, " + where + ". It is kept with `imgr` " +
		"(Intent Manager); where `imgr` isn't installed, nothing is recorded.\n\n```\n" + strings.Join(rows, "\n") + "\n```\n\n" +
		"People's intent is recorded verbatim, projected into a current vision and plan, and corrected " +
		"by what the work teaches. Commits reference the session that made them by a `Session:` trailer. " +
		"See [METHOD.md](METHOD.md).\n"
}

// config is the new kit's config.json, naming the version of the kit files that wrote it.
func (c *initChoices) config() string {
	o := newObj()
	o.set(versionKey, pyInt(fmt.Sprint(FilesVersion)))
	o.set("project", c.project)
	o.set("summary", c.summary)
	o.set("main_branch", c.mainBranch)
	o.set("visibility", c.visibility)
	o.set("layers", anyList(c.layers))
	o.set("stances", anyList(c.stances))
	o.set("landing", c.landing)
	o.set("push_on_land", c.push)
	o.set("agents", c.agents)
	o.set("backplane", c.backplane)
	o.set("record_commit_every", pyInt("10"))
	prefixes := []any{}
	if c.backplane {
		prefixes = append(prefixes, "[Backplane] ")
	}
	o.set("not_human_prefixes", prefixes)
	o.set("sources", newObj())
	return pyDumps(o, true) + "\n"
}

func anyList(s []string) []any {
	out := make([]any, 0, len(s))
	for _, x := range s {
		out = append(out, x)
	}
	return out
}

// withCaptureHooks is a settings file's text with the capture hooks added for the events
// that have none in it or in others (the settings already read), or "" if none is missing.
func withCaptureHooks(settings *pyObj, others []*pyObj) string {
	has := map[string]bool{}
	for _, s := range append([]*pyObj{settings}, others...) {
		wrapped := newObj()
		if h, ok := s.get("hooks"); ok {
			wrapped.set("hooks", h)
		}
		for _, ch := range captureHooks(wrapped) {
			has[ch.event] = true
		}
	}
	hooks, _ := cfgVal(settings, "hooks").(*pyObj)
	if hooks == nil {
		hooks = newObj()
		settings.set("hooks", hooks)
	}
	changed := false
	for _, event := range hookEvents {
		if has[event] {
			continue
		}
		h := newObj()
		h.set("type", "command")
		h.set("command", hookCommandFor(event))
		if event == "SessionEnd" {
			h.set("timeout", pyInt(fmt.Sprint(sessionEndTimeout)))
		}
		grp := newObj()
		grp.set("hooks", []any{h})
		groups, _ := cfgVal(hooks, event).([]any)
		hooks.set(event, append(groups, grp))
		changed = true
	}
	if !changed {
		return ""
	}
	return pyDumps(settings, true) + "\n"
}

// initGit runs git in dir, with no prompt for a password.
func initGit(env []string, dir string, args ...string) gitResult {
	if env == nil {
		env = os.Environ()
	}
	return (&Kit{env: append(append([]string(nil), env...), "GIT_TERMINAL_PROMPT=0")}).git(dir, nil, args...)
}

func initGitCheck(env []string, dir string, args ...string) error {
	if r := initGit(env, dir, args...); !r.ok() {
		return gitFailed("imgr init", r, args...)
	}
	return nil
}

// initProject sets root up with the kit, or says what is in the way and changes nothing.
func initProject(root string, env []string, c initChoices, out io.Writer) error {
	root = resolve(root)
	if exists(root) && !isDir(root) {
		return failf("%s isn't a folder", root)
	}
	kitHome := filepath.Join(root, c.kitDir)
	isRepo := exists(filepath.Join(root, ".git"))
	var blockers []string
	if isRepo {
		common := pyStrip(initGit(env, root, "rev-parse", "--path-format=absolute", "--git-common-dir").stdout)
		if common == "" || !samePath(common, filepath.Join(root, ".git")) {
			return &failure{msg: fmt.Sprintf("imgr init: %s is a worktree or not a repository's top folder; run this in the main checkout", root), whole: true}
		}
	}
	if !c.separate && c.mainBranch == "" && isRepo {
		c.mainBranch = pyStrip(initGit(env, root, "symbolic-ref", "--short", "-q", "HEAD").stdout)
	}
	if c.mainBranch == "" {
		c.mainBranch = "main"
	}
	if isFile(filepath.Join(kitHome, "config.json")) {
		blockers = append(blockers, c.kitDir+"/config.json exists: this project is already set up (imgr kit render "+
			"brings its rules and hooks up to date)")
	} else if entries, err := os.ReadDir(kitHome); err == nil && len(entries) > 0 {
		blockers = append(blockers, c.kitDir+"/ already exists and isn't empty; choose another folder for the kit with --kit-dir")
	} else if exists(kitHome) && !isDir(kitHome) {
		blockers = append(blockers, c.kitDir+" exists and isn't a folder; choose another folder for the kit with --kit-dir")
	}
	hookRel := c.kitDir + "/githooks/prepare-commit-msg"
	settingsRel := ".claude/settings.json"
	var excludes []string // lines the project's .git/info/exclude needs (a separate kit)
	if isRepo {
		if pyStrip(initGit(env, root, "ls-files", "--", c.kitDir).stdout) != "" {
			blockers = append(blockers, c.kitDir+"/ holds files tracked by this repository; choose another folder with --kit-dir")
		}
	}
	if c.separate {
		settingsRel = ".claude/settings.local.json"
		if isRepo {
			if pyStrip(initGit(env, root, "ls-files", "--", settingsRel).stdout) != "" {
				blockers = append(blockers, settingsRel+" is tracked by this repository, so a separate kit's hooks can't go "+
					"there without changing the project's files")
			}
			for _, x := range []struct{ line, probe string }{{"/" + c.kitDir + "/", c.kitDir + "/x"}, {"/" + settingsRel, settingsRel}} {
				if !initGit(env, root, "check-ignore", "-q", "--no-index", x.probe).ok() {
					excludes = append(excludes, x.line)
				}
			}
		}
	} else if isRepo {
		hp := pyStrip(initGit(env, root, "config", "core.hooksPath").stdout)
		if hp != "" && hp != c.kitDir+"/githooks" {
			blockers = append(blockers, fmt.Sprintf("core.hooksPath is already %s; the Session: trailer hook needs %s/githooks", pyRepr(hp), c.kitDir))
		}
		if c.commit {
			// --commit commits these whole: changes of the owner's own in them would go in too
			for _, rel := range []string{"CLAUDE.md", settingsRel} {
				if pyStrip(initGit(env, root, "status", "--porcelain", "--", rel).stdout) != "" {
					blockers = append(blockers, rel+" has changes not committed (or isn't tracked), which --commit would commit "+
						"with the scaffold; commit or put them aside first, or leave out --commit")
				}
			}
			if pyStrip(initGit(env, root, "diff", "--cached", "--name-only").stdout) != "" {
				blockers = append(blockers, "changes are already staged, which --commit would commit with the scaffold; "+
					"commit or unstage them first, or leave out --commit")
			}
		}
		if isFile(filepath.Join(root, ".git", "hooks", "prepare-commit-msg")) && hp == "" {
			blockers = append(blockers, ".git/hooks/prepare-commit-msg exists and would stop running; merge it into "+
				c.kitDir+"/githooks/ by hand first")
		}
	}
	if c.remote != "" {
		probe := root
		if !isDir(probe) {
			probe = filepath.Dir(probe)
		}
		if !initGit(env, probe, "ls-remote", c.remote).ok() {
			blockers = append(blockers, fmt.Sprintf("can't reach the record remote %s (check the URL and that you can read it)", c.remote))
		}
	}
	// The capture hooks, merged into the settings file they go in.
	settingsPath := filepath.Join(root, filepath.FromSlash(settingsRel))
	settings, newSettings := newObj(), ""
	var others []*pyObj
	if exists(settingsPath) {
		s, ok := readSettings(settingsPath)
		if !ok || s == nil {
			blockers = append(blockers, settingsRel+" isn't valid JSON (or isn't a JSON object)")
		} else {
			settings = s
		}
	}
	if c.separate {
		if s, ok := readSettings(filepath.Join(root, ".claude", "settings.json")); ok && s != nil {
			others = append(others, s)
		}
	}
	if len(blockers) == 0 {
		newSettings = withCaptureHooks(settings, others)
	}
	if len(blockers) > 0 {
		return &failure{msg: "imgr init: nothing was changed. In the way:\n  " + strings.Join(blockers, "\n  "), whole: true}
	}

	// --- plan: project-relative path -> text ---
	writes := map[string]string{}
	for rel, text := range c.starterFiles() {
		writes[c.kitDir+"/"+rel] = text
	}
	writes[c.kitDir+"/config.json"] = c.config()
	writes[hookRel] = CommitHook
	if !c.separate {
		if !isRepo && !exists(filepath.Join(root, "README.md")) {
			writes["README.md"] = "# " + c.project + "\n\n" + c.confidentialHead() + paragraph(c.summary) +
				"The project's intent, plan and record-keeping are in [`" + c.kitDir + "/`](" + c.kitDir + "/README.md).\n"
		}
		if !exists(filepath.Join(root, "CLAUDE.md")) {
			writes["CLAUDE.md"] = "# " + c.project + " — working rules for agents\n\n" + paragraph(c.summary) +
				"## Project rules\n\n*(Project-specific working rules go here.)*\n"
		}
	}
	if newSettings != "" {
		writes[settingsRel] = newSettings
	}
	var rels []string
	for rel := range writes {
		rels = append(rels, rel)
	}
	sort.Strings(rels)

	me := c.me
	suggested := false
	if me == "" {
		probe := root
		if !isDir(probe) {
			probe = filepath.Dir(probe)
		}
		me, suggested = (&Kit{env: env, Main: probe}).suggestedName(), true
	}
	verb := "creating"
	if isRepo {
		verb = "adopting"
	} else if exists(root) {
		verb = "setting up"
	}
	layout := "integrated: the project's repository tracks " + c.kitDir + "/"
	if c.separate {
		layout = "separate: " + c.kitDir + "/ is a repository of its own"
	}
	fmt.Fprintf(out, "imgr init: %s %s (kit files version %d, built into imgr; %s)\n", verb, root, FilesVersion, layout)
	for _, rel := range rels {
		v := "add"
		if exists(filepath.Join(root, filepath.FromSlash(rel))) {
			v = "update"
		}
		fmt.Fprintf(out, "  %-6s %s\n", v, rel)
	}
	if !c.separate {
		fmt.Fprintf(out, "  git config core.hooksPath %s/githooks\n", c.kitDir)
	}
	if c.separate {
		fmt.Fprintf(out, "  %s/ made a git repository of its own (branch %s), with core.hooksPath githooks\n", c.kitDir, c.mainBranch)
		for _, x := range excludes {
			fmt.Fprintf(out, "  exclude %s in the project's .git/info/exclude\n", x)
		}
		if !isRepo {
			fmt.Fprintln(out, "  (the project folder isn't a git repository: nothing of it needs excluding)")
		}
	}
	rec := ", local only (no remote)"
	if c.remote != "" {
		rec = ", remote " + c.remote
	}
	fmt.Fprintf(out, "  %s/record/ as its own git repo%s\n", c.kitDir, rec)
	switch {
	case me == "":
		fmt.Fprintln(out, "  sessions and intent here recorded as: nobody yet (pass --me NAME)")
	case suggested:
		fmt.Fprintf(out, "  sessions and intent here recorded as: %s (suggested; --me to change)\n", me)
	default:
		fmt.Fprintf(out, "  sessions and intent here recorded as: %s\n", me)
	}
	if c.separate {
		fmt.Fprintf(out, "  render %s/METHOD-RULES.md (CLAUDE.md is left alone)\n", c.kitDir)
	} else {
		fmt.Fprintf(out, "  render %s/METHOD-RULES.md and import it from CLAUDE.md (one @%s/METHOD-RULES.md line)\n", c.kitDir, c.kitDir)
	}
	if !c.separate && isRepo {
		if c.commit {
			fmt.Fprintln(out, "  commit what it wrote, on the current branch")
		} else {
			fmt.Fprintln(out, "  (not committed: review it and commit it, or run with --commit)")
		}
	}
	if c.dryRun {
		fmt.Fprintln(out, "imgr init: dry run; nothing was changed")
		return nil
	}

	// --- do it ---
	if err := os.MkdirAll(root, 0o777); err != nil {
		return err
	}
	repoDir := root // the repository holding the kit
	if c.separate {
		repoDir = kitHome
		if err := os.MkdirAll(kitHome, 0o777); err != nil {
			return err
		}
	}
	commitScaffold := c.separate || !isRepo
	if commitScaffold {
		if err := initGitCheck(env, repoDir, "init", "-q", "-b", c.mainBranch); err != nil {
			return err
		}
	}
	for _, rel := range rels {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if rel == hookRel {
			mode = 0o755
		}
		if err := os.WriteFile(p, []byte(writes[rel]), mode); err != nil {
			return err
		}
	}
	if len(excludes) > 0 {
		ex := pyStrip(initGit(env, root, "rev-parse", "--git-path", "info/exclude").stdout)
		if !filepath.IsAbs(ex) {
			ex = filepath.Join(root, filepath.FromSlash(ex))
		}
		old := ""
		if data, err := os.ReadFile(ex); err == nil {
			old = universal(data)
		}
		if old != "" && !strings.HasSuffix(old, "\n") {
			old += "\n"
		}
		text := old + "# intent-kit: a separate kit, a repository of its own (imgr init --separate)\n" + strings.Join(excludes, "\n") + "\n"
		if err := os.MkdirAll(filepath.Dir(ex), 0o777); err != nil {
			return err
		}
		if err := os.WriteFile(ex, []byte(text), 0o644); err != nil {
			return err
		}
	}
	hooksPath := c.kitDir + "/githooks"
	if c.separate {
		hooksPath = "githooks"
	}
	if err := initGitCheck(env, repoDir, "config", "core.hooksPath", hooksPath); err != nil {
		return err
	}
	if me != "" {
		if err := initGitCheck(env, repoDir, "config", "--local", "intent-kit.name", me); err != nil {
			return err
		}
	}
	k, err := Open(kitHome, env)
	if err != nil {
		return err
	}
	if code, err := k.SetupRecord(c.remote, out); err != nil || code != 0 {
		msg := ""
		if err != nil {
			msg = ": " + err.Error()
		}
		fmt.Fprintf(out, "imgr init: the record isn't fully set up%s; fix it, then run imgr kit record%s\n", msg,
			map[bool]string{true: " --remote " + c.remote, false: ""}[c.remote != ""])
	}
	if err := k.Render(root, out); err != nil {
		return err
	}
	kitHookRel := k.hookRel()
	if commitScaffold {
		if err := initGitCheck(env, repoDir, "add", "-A"); err != nil {
			return err
		}
		if err := initGitCheck(env, repoDir, "update-index", "--chmod=+x", "--", kitHookRel); err != nil {
			return err
		}
		if err := initGitCheck(env, repoDir, "commit", "-q", "-m", "Set up "+c.project+" with intent-kit (imgr, kit files version "+
			fmt.Sprint(FilesVersion)+")"); err != nil {
			return err
		}
		where := "on " + c.mainBranch
		if c.separate {
			where += " in " + c.kitDir + "/, the kit's own repository"
		}
		fmt.Fprintf(out, "imgr init: committed the scaffold %s\n", where)
	} else if c.commit {
		// only what init wrote: the kit folder, and CLAUDE.md and the settings it merged into
		paths := []string{c.kitDir}
		for _, rel := range []string{"CLAUDE.md", settingsRel} {
			if exists(filepath.Join(root, filepath.FromSlash(rel))) {
				paths = append(paths, rel)
			}
		}
		if err := initGitCheck(env, repoDir, append([]string{"add", "--"}, paths...)...); err != nil {
			return err
		}
		if err := initGitCheck(env, repoDir, "update-index", "--chmod=+x", "--", kitHookRel); err != nil {
			return err
		}
		msg := "Set up " + c.project + " with intent-kit (imgr, kit files version " + fmt.Sprint(FilesVersion) + ")"
		// nothing else was staged (a blocker otherwise), so the index holds only these, with the
		// hook's executable bit, which commit --only would take from the working tree instead
		if err := initGitCheck(env, repoDir, "commit", "-q", "-m", msg); err != nil {
			return err
		}
		branch := pyStrip(initGit(env, repoDir, "symbolic-ref", "--short", "-q", "HEAD").stdout) // where it went
		fmt.Fprintf(out, "imgr init: committed the scaffold on %s (%s)\n", branch, strings.Join(paths, ", "))
	} else {
		if err := initGitCheck(env, repoDir, "add", "--chmod=+x", "--", kitHookRel); err != nil {
			return err
		}
		fmt.Fprintf(out, "imgr init: staged %s as executable (git skips a hook that isn't, on macOS and Linux)\n", kitHookRel)
	}
	if k, err = Open(kitHome, env); err != nil {
		return err
	}
	problems, err := k.Check(root, out)
	if err != nil {
		return err
	}
	for _, pr := range problems {
		fmt.Fprintf(out, "kit: PROBLEM: %s\n", pr)
	}
	if len(problems) == 0 {
		fmt.Fprintln(out, "kit: check passed")
	}
	fmt.Fprintln(out, "\nimgr init: next steps (imgr init --guide has the detail):")
	if !commitScaffold && !c.commit {
		fmt.Fprintf(out, "  - review and commit the scaffold on %s (git status)\n", c.mainBranch)
	}
	if isRepo {
		fmt.Fprintln(out, "  - sweep this project's earlier sessions into the record: imgr capture-session --all --commit")
	}
	if me == "" {
		fmt.Fprintln(out, "  - ask the owner what to call them, then: imgr kit whoami --set \"<name>\"")
	}
	fmt.Fprintln(out, "  - check how long Claude Code keeps sessions on this machine: imgr kit retention")
	fmt.Fprintf(out, "  - cite the owner's onboarding answers in %s/config.json (not as intent): "+
		"imgr kit cite <session-id> --msg <n> --keys <settings>\n", c.kitDir)
	fmt.Fprintln(out, "  - capture the owner's first words about the project: imgr extract <session-id> --list")
	fmt.Fprintf(out, "  - write %s/intent/vision.md from them, then imgr entry docs -m \"...\"\n", c.kitDir)
	return nil
}
