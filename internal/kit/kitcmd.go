package kit

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The command lines of imgr kit (kit.py's check, render, retention, cite, attribute and
// uninstall), imgr land (land.py) and imgr sync (sync.py). They work locally: no hub.

// KitHelp is imgr kit's help.
const KitHelp = `imgr kit: keep this project's intent-kit setup honest. It works locally: no hub is needed.

  imgr kit check       verify the setup; exit 1 if anything is wrong (also: imgr kit)
  imgr kit render      regenerate METHOD-RULES.md from the kit's config.json, make sure
                       CLAUDE.md imports it, and have the capture hooks and the commit
                       hook run imgr (doing nothing where it isn't installed)
  imgr kit convert [--apply]
                       move a project set up with the Python kit onto imgr: what render
                       does, and the kit's guides (README.md files, METHOD.md) pointed at
                       imgr's commands. It lists what it would change; --apply changes it.
                       The record (intent log, vision, plan, entries, record/) and the
                       Python tools are left as they are. Run again, it finds nothing to do
  imgr kit cite SESSION --msg N [N ...] --keys visibility,layers
                       record which of the owner's messages set those choices
                       (numbered as imgr extract --list numbers them)
  imgr kit retention [--set DAYS]
                       show how long Claude Code keeps session transcripts on this machine,
                       or set it, in the user's own settings only and only with their OK
  imgr kit attribute NAME [--apply]
                       name NAME as the author of every intent entry on main that names
                       none; only when NAME says those words are all theirs
  imgr kit uninstall [--apply]
                       take the kit out of this clone: CLAUDE.md's import line, the capture
                       hooks, core.hooksPath and the clone's name; the kit folder is left
  imgr kit whoami [--set NAME]
                       show (or set) the name this clone records sessions and intent under
  imgr kit record [--remote URL]
                       set record/ up as its own git repo (on a fresh clone too), and connect
                       it to a private remote: an empty one gets the record pushed to it, one
                       that already holds the record is checked out
  imgr kit commit-msg MSGFILE [SOURCE [SHA]]
                       the commit hook's work (git's prepare-commit-msg): add the
                       Session: line of the session making the commit

It does what the kit's kit.py did, in either layout
(the kit tracked by the project's repository, or a repository of its own). The kit is
found from the current folder. See also imgr land, imgr sync, imgr capture-session and
imgr record-secrets.
`

// LandHelp is imgr land's help.
const LandHelp = `imgr land: land a branch on main with plain git, by the project's landing policy.
It works locally: no hub is needed.

  imgr land [BRANCH] [--no-push] [--dry-run]

BRANCH defaults to the current branch. "landing": "linear" in the kit's config rebases the
branch onto main, then fast-forwards main to it: no merge commits. "merge" merges it with a
merge commit. Then, if "push_on_land" is on, main is pushed to every remote (--no-push
skips that). Before it changes anything it checks that the branch has new commits, that its
checkout has nothing uncommitted, and that the combined result uses no identifier twice;
if one would be, it stops and changes nothing. It does what the kit's land.py does.
Land when the owner asks.
`

// SyncHelp is imgr sync's help.
const SyncHelp = `imgr sync: bring this branch up to date with main. It works locally: no hub is needed.

  imgr sync [--quiet]

A branch with no commits of its own is fast-forwarded to main; otherwise, by the project's
landing policy, its commits are rebased onto main ("linear") or main is merged into it
("merge"). Uncommitted changes are stashed and restored around it. On a conflict nothing is
changed and the conflicting files are listed. Afterwards it checks that no identifier is
used twice. It does what the kit's sync.py does.
`

// option is one option of a command line read as argparse reads it.
type option struct {
	name  string
	value bool // takes a value
	many  bool // nargs="+"
}

type parsed struct {
	opts       map[string][]string
	positional []string
}

// parseOpts reads a command line as argparse does: long options may be shortened to any
// unambiguous prefix and given as --opt=value.
func parseOpts(args []string, opts []option) (parsed, error) {
	p := parsed{opts: map[string][]string{}}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			p.positional = append(p.positional, args[i+1:]...)
			break
		}
		if arg == "-h" || arg == "--help" {
			return p, errHelp
		}
		if !strings.HasPrefix(arg, "--") || len(arg) == 2 {
			if strings.HasPrefix(arg, "-") && arg != "-" && !negNumRe.MatchString(arg) {
				return p, usageErr{"unrecognized arguments: " + arg}
			}
			p.positional = append(p.positional, arg)
			continue
		}
		n, v, hasVal := strings.Cut(arg[2:], "=")
		var hits []option
		for _, o := range opts {
			if o.name == n {
				hits = []option{o}
				break
			}
			if strings.HasPrefix(o.name, n) {
				hits = append(hits, o)
			}
		}
		if len(hits) == 0 {
			return p, usageErr{"unrecognized arguments: " + arg}
		}
		if len(hits) > 1 {
			return p, usageErr{"ambiguous option: --" + n}
		}
		o := hits[0]
		if !o.value {
			if hasVal {
				return p, usageErr{"argument --" + o.name + ": ignored explicit argument '" + v + "'"}
			}
			p.opts[o.name] = append(p.opts[o.name], "")
			continue
		}
		var vals []string
		if hasVal {
			vals = append(vals, v)
		}
		for (len(vals) == 0 || o.many) && i+1 < len(args) && !optionLike(args[i+1]) {
			i++
			vals = append(vals, args[i])
		}
		if len(vals) == 0 {
			if o.many {
				return p, usageErr{"argument --" + o.name + ": expected at least one argument"}
			}
			return p, usageErr{"argument --" + o.name + ": expected one argument"}
		}
		if o.many {
			p.opts[o.name] = append(p.opts[o.name], vals...)
		} else {
			p.opts[o.name] = vals[len(vals)-1:]
		}
	}
	return p, nil
}

func (p parsed) has(name string) bool { _, ok := p.opts[name]; return ok }
func (p parsed) val(name string) string {
	v := p.opts[name]
	if len(v) == 0 {
		return ""
	}
	return v[len(v)-1]
}

// KitWrites says whether imgr kit with these arguments may change anything: everything but
// its help, check, retention and whoami without --set, and attribute, uninstall or convert
// without --apply.
func KitWrites(args []string) bool {
	if len(args) == 0 {
		return false
	}
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "-h" || a == "--help" {
			return false // help, for any command
		}
	}
	has := func(prefix string) bool {
		for _, a := range args[1:] {
			if a == "--" {
				break
			}
			n, _, _ := strings.Cut(strings.TrimPrefix(a, "--"), "=")
			if strings.HasPrefix(a, "--") && len(n) > 0 && strings.HasPrefix(prefix, n) {
				return true
			}
		}
		return false
	}
	switch args[0] {
	case "check", "help", "--help", "-h", "commit-msg": // commit-msg: the commit hook, in any commit
		return false
	case "retention", "whoami":
		return has("set")
	case "attribute", "uninstall", "convert":
		return has("apply")
	}
	return true
}

// LandWrites says whether imgr land with these arguments may change anything: all but its
// help and --dry-run.
func LandWrites(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "-h" || a == "--help" || (strings.HasPrefix(a, "--d") && strings.HasPrefix("--dry-run", a)) {
			return false
		}
	}
	return true
}

// SyncWrites says whether imgr sync with these arguments may change anything: all but its help.
func SyncWrites(args []string) bool {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			return false
		}
	}
	return true
}

// openKit finds and opens the kit from dir.
func openKit(dir string, env []string) (*Kit, string, error) {
	home, err := Find(dir)
	if err != nil {
		return nil, "", err
	}
	k, err := Open(home, env)
	return k, home, err
}

func cmdMain(run func(dir string, env []string, args []string, stdout, stderr io.Writer) int, args []string) int {
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return run(dir, os.Environ(), args, os.Stdout, os.Stderr)
}

// KitMain is imgr kit, run from the current folder.
func KitMain(args []string) int { return cmdMain(KitRun, args) }

// LandMain is imgr land, run from the current folder.
func LandMain(args []string) int { return cmdMain(LandRun, args) }

// SyncMain is imgr sync, run from the current folder.
func SyncMain(args []string) int { return cmdMain(SyncRun, args) }

// usageExit prints a wrong command line's message and returns 2.
func usageExit(stderr io.Writer, cmd string, err error) int {
	fmt.Fprintf(stderr, "imgr %s: error: %s\nRun 'imgr %s --help' for the command line.\n", cmd, err.Error(), cmd)
	return 2
}

// reportErr prints a refusal as the Python tool prints it, and returns 1.
func reportErr(stderr io.Writer, err error) int {
	var f *failure
	if errors.As(err, &f) && f.whole {
		fmt.Fprintln(stderr, f.msg)
	} else if errors.As(err, &f) {
		fmt.Fprintln(stderr, "kit: FAILED: "+f.msg)
	} else {
		fmt.Fprintln(stderr, "kit: FAILED: "+err.Error())
	}
	return 1
}

// KitRun is imgr kit for the kit found from dir, with env as the environment.
func KitRun(dir string, env []string, args []string, stdout, stderr io.Writer) int {
	cmd := "check"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	if cmd == "help" || cmd == "--help" || cmd == "-h" {
		fmt.Fprint(stdout, KitHelp)
		return 0
	}
	if cmd == "commit-msg" {
		// the commit hook's work: it never stops a commit (R-BY45)
		k, _, err := openKit(dir, env)
		if err != nil {
			fmt.Fprintln(stderr, "imgr kit commit-msg: no Session: line added: "+err.Error())
			return 0
		}
		k.CommitMsg(dir, args, stderr)
		return 0
	}
	var specs []option
	switch cmd {
	case "check", "render":
	case "cite":
		specs = []option{{"msg", true, true}, {"keys", true, false}}
	case "retention":
		specs = []option{{"set", true, false}}
	case "attribute", "uninstall", "convert":
		specs = []option{{"apply", false, false}}
	case "whoami":
		specs = []option{{"set", true, false}}
	case "record":
		specs = []option{{"remote", true, false}}
	default:
		return usageExit(stderr, "kit", fmt.Errorf("no command %q (check, render, convert, cite, retention, attribute, uninstall, whoami, record)", cmd))
	}
	p, err := parseOpts(args, specs)
	if errors.Is(err, errHelp) {
		fmt.Fprint(stdout, KitHelp)
		return 0
	}
	if err != nil {
		return usageExit(stderr, "kit", err)
	}
	want := map[string]int{"check": 0, "render": 0, "cite": 1, "retention": 0, "attribute": 1, "uninstall": 0, "convert": 0, "whoami": 0, "record": 0}[cmd]
	if len(p.positional) > want {
		return usageExit(stderr, "kit", fmt.Errorf("unrecognized arguments: %s", strings.Join(p.positional[want:], " ")))
	}
	if len(p.positional) < want {
		what := map[string]string{"cite": "session", "attribute": "name"}[cmd]
		return usageExit(stderr, "kit", fmt.Errorf("the following arguments are required: %s", what))
	}
	k, home, err := openKit(dir, env)
	if err != nil {
		if home != "" && cmd == "check" {
			// the config isn't valid JSON: that is check's to report
			if data, rerr := os.ReadFile(filepath.Join(home, "config.json")); rerr == nil {
				if _, jerr := pyLoads(data); jerr != nil {
					fmt.Fprintf(stdout, "kit: PROBLEM: %s/config.json is not valid JSON: %v\n", filepath.Base(home), jerr)
					return 1
				}
			}
		}
		if home == "" {
			fmt.Fprintln(stderr, "imgr kit: "+err.Error())
			return 1
		}
		return reportErr(stderr, err)
	}
	switch cmd {
	case "check":
		problems, err := k.Check(dir, stdout)
		if err != nil {
			return reportErr(stderr, err)
		}
		for _, pr := range problems {
			fmt.Fprintf(stdout, "kit: PROBLEM: %s\n", pr)
		}
		if len(problems) > 0 {
			return 1
		}
		fmt.Fprintln(stdout, "kit: check passed")
		return 0
	case "render":
		if err := k.Render(dir, stdout); err != nil {
			return reportErr(stderr, err)
		}
		return 0
	case "cite":
		if !p.has("msg") || !p.has("keys") {
			var miss []string
			for _, n := range []string{"msg", "keys"} {
				if !p.has(n) {
					miss = append(miss, "--"+n)
				}
			}
			return usageExit(stderr, "kit", fmt.Errorf("the following arguments are required: %s", strings.Join(miss, ", ")))
		}
		var msgs []int
		for _, s := range p.opts["msg"] {
			n, err := strconv.Atoi(strings.TrimSpace(s))
			if err != nil {
				return usageExit(stderr, "kit", fmt.Errorf("argument --msg: invalid int value: '%s'", s))
			}
			msgs = append(msgs, n)
		}
		var keys []string
		for _, key := range strings.Split(p.val("keys"), ",") {
			if key = pyStrip(key); key != "" {
				keys = append(keys, key)
			}
		}
		if err := k.Cite(dir, p.positional[0], msgs, keys, stdout); err != nil {
			return reportErr(stderr, err)
		}
		return 0
	case "retention":
		days := 0
		if p.has("set") {
			if days, err = strconv.Atoi(strings.TrimSpace(p.val("set"))); err != nil {
				return usageExit(stderr, "kit", fmt.Errorf("argument --set: invalid int value: '%s'", p.val("set")))
			}
		}
		code, err := k.Retention(days, p.has("set"), stdout)
		if err != nil {
			return reportErr(stderr, err)
		}
		return code
	case "attribute":
		if err := k.Attribute(p.positional[0], p.has("apply"), stdout); err != nil {
			return reportErr(stderr, err)
		}
		return 0
	case "uninstall":
		if err := k.Uninstall(p.has("apply"), stdout); err != nil {
			return reportErr(stderr, err)
		}
		return 0
	case "convert":
		if err := k.Convert(p.has("apply"), stdout); err != nil {
			return reportErr(stderr, err)
		}
		return 0
	case "whoami":
		code, err := k.Whoami(p.val("set"), p.has("set"), stdout)
		if err != nil {
			return reportErr(stderr, err)
		}
		return code
	case "record":
		code, err := k.SetupRecord(p.val("remote"), stdout)
		if err != nil {
			return reportErr(stderr, err)
		}
		return code
	}
	return 2
}

// LandRun is imgr land for the kit found from dir.
func LandRun(dir string, env []string, args []string, stdout, stderr io.Writer) int {
	p, err := parseOpts(args, []option{{"no-push", false, false}, {"dry-run", false, false}})
	if errors.Is(err, errHelp) {
		fmt.Fprint(stdout, LandHelp)
		return 0
	}
	if err != nil {
		return usageExit(stderr, "land", err)
	}
	if len(p.positional) > 1 {
		return usageExit(stderr, "land", fmt.Errorf("unrecognized arguments: %s", strings.Join(p.positional[1:], " ")))
	}
	k, _, err := openKit(dir, env)
	if err != nil {
		fmt.Fprintln(stderr, "land: FAILED: "+err.Error())
		return 1
	}
	o := LandOptions{NoPush: p.has("no-push"), DryRun: p.has("dry-run")}
	if len(p.positional) == 1 {
		o.Branch = p.positional[0]
	}
	return k.Land(o, stdout, stderr)
}

// SyncRun is imgr sync for the checkout dir is in.
func SyncRun(dir string, env []string, args []string, stdout, stderr io.Writer) int {
	p, err := parseOpts(args, []option{{"quiet", false, false}})
	if errors.Is(err, errHelp) {
		fmt.Fprint(stdout, SyncHelp)
		return 0
	}
	if err != nil {
		return usageExit(stderr, "sync", err)
	}
	if len(p.positional) > 0 {
		return usageExit(stderr, "sync", fmt.Errorf("unrecognized arguments: %s", strings.Join(p.positional, " ")))
	}
	k, _, err := openKit(dir, env)
	if err != nil {
		fmt.Fprintln(stderr, "sync: FAILED: "+err.Error())
		return 1
	}
	if k.Sync(k.Repo, p.has("quiet"), stdout, stderr) {
		return 0
	}
	return 1
}
