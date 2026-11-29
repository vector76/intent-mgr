package kit

import (
	"fmt"
	"io"
	"strconv"
	"strings"
)

// land.py and sync.py, ported (R-PJP0, D-F3Z4): landing a branch on main by the project's
// policy (linear: rebase onto main, then fast-forward, never a merge commit), refusing before
// it changes anything when the combined result would use an identifier twice; and bringing a
// branch up to date with main, changing nothing on a conflict.

func (k *Kit) count(dir, rng string) int {
	n, _ := strconv.Atoi(pyStrip(k.git(dir, nil, "rev-list", "--count", rng).stdout))
	return n
}

func firstOf(r gitResult) string {
	if s := pyStrip(r.stderr); s != "" {
		return s
	}
	return pyStrip(r.stdout)
}

// Sync is sync.py's sync: bring the branch checked out in dir up to date with main. It says
// what it did on out (unless quiet) and what failed on errOut, and reports whether the
// branch now has main with no identifier used twice.
func (k *Kit) Sync(dir string, quiet bool, out, errOut io.Writer) bool {
	cfg, _ := k.pyConfig()
	target := k.Cfg.MainBranch
	say := func(format string, a ...any) {
		if !quiet {
			fmt.Fprintf(out, format+"\n", a...)
		}
	}
	branch := k.currentBranch(dir)
	if branch == "" || branch == target {
		on := branch
		if on == "" {
			on = "a detached HEAD"
		}
		say("sync: on %s; nothing to do", on)
		return true
	}
	if !k.git(dir, nil, "rev-parse", "--verify", "-q", target).ok() {
		say("sync: no %s branch yet; nothing to do", target)
		return true
	}
	behind := k.count(dir, branch+".."+target)
	if behind == 0 {
		say("sync: %s already has everything on %s", branch, target)
		return true
	}
	ahead := k.count(dir, target+".."+branch)
	var r gitResult
	var how string
	var abort []string
	switch {
	case ahead == 0:
		r = k.git(dir, nil, "merge", "--ff-only", "--autostash", target)
		how = "fast-forwarded to"
	case cfg != nil && pyEqual(cfgVal(cfg, "landing"), "merge"):
		r = k.git(dir, nil, "merge", "--no-edit", "--autostash", target)
		how, abort = "merged", []string{"merge", "--abort"}
	default:
		r = k.git(dir, nil, "rebase", "--autostash", target)
		how, abort = fmt.Sprintf("rebased %d commit(s) onto", ahead), []string{"rebase", "--abort"}
	}
	if !r.ok() {
		files := strings.Fields(k.git(dir, nil, "diff", "--name-only", "--diff-filter=U").stdout)
		if abort != nil && len(files) > 0 {
			k.git(dir, nil, abort...)
		}
		detail := ":\n" + firstOf(r)
		if len(files) > 0 {
			detail = " in:\n  " + strings.Join(files, "\n  ")
		}
		fmt.Fprintf(errOut, "sync: FAILED: %s conflicts with %s%s\nNothing was changed. Resolve by hand, or ask the owner.\n", branch, target, detail)
		return false
	}
	say("sync: %s %s (%d new commit(s) from %s)", how, target, behind, target)
	ids, dups := k.DuplicateIDs("", dir)
	for _, id := range ids {
		fmt.Fprintf(errOut, "sync: PROBLEM: %s\n", k.DuplicateProblem(id, dups[id], branch))
	}
	return len(ids) == 0
}

// LandOptions are land.py's command line.
type LandOptions struct {
	Branch         string
	NoPush, DryRun bool
}

// landFail is land.py's fail: "land: FAILED: ..." on stderr, with its exit code.
type landFail struct {
	msg  string
	code int
}

func (e *landFail) Error() string { return e.msg }

// Land is land.py: land a branch on main by the project's landing policy, then push main to
// every remote if the project says so. It returns the exit code; what fails is on errOut.
func (k *Kit) Land(o LandOptions, out, errOut io.Writer) int {
	err := k.land(o, out, errOut)
	if err == nil {
		return 0
	}
	code := 1
	if lf, ok := err.(*landFail); ok && lf.code != 0 {
		code = lf.code
	}
	fmt.Fprintf(errOut, "land: FAILED: %s\n", err.Error())
	return code
}

func (k *Kit) land(o LandOptions, out, errOut io.Writer) error {
	const tool = "land"
	cfg, err := k.pyConfig()
	if err != nil {
		cfg = configDefaults()
	}
	target := k.Cfg.MainBranch
	policy := "linear"
	if v, ok := cfg.get("landing"); ok {
		policy = pyStr(v)
	}
	g := func(dir string, input *string, args ...string) (gitResult, error) {
		if dir == "" {
			dir = k.Main
		}
		r := k.git(dir, input, args...)
		if !r.ok() {
			return r, &landFail{msg: fmt.Sprintf("git %s failed:\n%s", strings.Join(args, " "), firstOf(r))}
		}
		return r, nil
	}
	o1 := func(dir string, args ...string) (string, error) {
		r, err := g(dir, nil, args...)
		return pyStrip(r.stdout), err
	}

	branch := o.Branch
	if branch == "" {
		branch = k.currentBranch(k.Repo)
	}
	if branch == "" || branch == target {
		return &landFail{msg: fmt.Sprintf("name the branch to land (or run this on that branch, not on %s)", target)}
	}
	if !k.git(k.Main, nil, "rev-parse", "--verify", "-q", "refs/heads/"+branch+"^{commit}").ok() {
		return &landFail{msg: "no local branch " + pyRepr(branch)}
	}
	commits, err := o1("", "log", "--reverse", "--format=%h %s", target+".."+branch)
	if err != nil {
		return err
	}
	if commits == "" {
		fmt.Fprintf(out, "%s: nothing to land: %s has no commits that %s lacks\n", tool, branch, target)
		return nil
	}
	if combined := k.git(k.Main, nil, "merge-tree", "--write-tree", "--no-messages", target, branch); combined.ok() {
		// on a conflict, the steps below report it
		if f := strings.Fields(combined.stdout); len(f) > 0 {
			ids, dups := k.DuplicateIDs(f[0], k.Main)
			if len(ids) > 0 {
				var ps []string
				for _, id := range ids {
					ps = append(ps, k.DuplicateProblem(id, dups[id], target+" with "+branch))
				}
				return &landFail{msg: "landing would use an identifier twice; nothing was changed.\n  " + strings.Join(ps, "\n  ")}
			}
		}
	}
	wt := k.checkoutOf(branch)
	if wt != "" {
		st, err := o1(wt, "status", "--porcelain")
		if err != nil {
			return err
		}
		if st != "" {
			return &landFail{msg: fmt.Sprintf("%s has uncommitted changes in %s; they would not be landed. Commit them first.", branch, wt)}
		}
	}
	behindS, err := o1("", "rev-list", "--count", branch+".."+target)
	if err != nil {
		return err
	}
	behind, _ := strconv.Atoi(behindS)
	if policy == "linear" && behind > 0 && wt == "" {
		return &landFail{msg: fmt.Sprintf("%s is %d commit(s) behind %s and isn't checked out anywhere to rebase it", branch, behind, target)}
	}
	mainWT := k.checkoutOf(target)

	var remotes []string
	pushOn := true
	if v, ok := cfg.get("push_on_land"); ok {
		pushOn = pyTruthy(v)
	}
	if pushOn && !o.NoPush {
		rs, err := o1("", "remote")
		if err != nil {
			return err
		}
		remotes = strings.Fields(rs)
	}
	lines := pySplitLines(commits)
	extra := ""
	if behind > 0 {
		extra = fmt.Sprintf(", %d new on %s", behind, target)
	}
	fmt.Fprintf(out, "%s: %s -> %s by %s (%d commit(s)%s)\n", tool, branch, target, policy, len(lines), extra)
	for _, c := range lines {
		fmt.Fprintf(out, "  %s\n", c)
	}
	if pyTruthy(cfgVal(cfg, "backplane")) {
		rs, err := o1("", "remote")
		if err != nil {
			return err
		}
		if contains(strings.Fields(rs), "origin") {
			fmt.Fprintf(out, "%s: WARNING: a remote named 'origin' exists. Backplane branches new threads from "+
				"origin's default branch, not local main. Rename it (git remote rename origin <name>).\n", tool)
		}
	}
	if o.DryRun {
		to := strings.Join(remotes, ", ")
		if to == "" {
			to = "(none)"
		}
		fmt.Fprintf(out, "%s: dry run; would land, then push to: %s\n", tool, to)
		return nil
	}

	old, err := o1("", "rev-parse", target)
	if err != nil {
		return err
	}
	if policy == "linear" {
		if behind > 0 && !k.Sync(wt, false, out, errOut) {
			return &landFail{msg: fmt.Sprintf("rebase onto %s failed; nothing was changed (see above)", target)}
		}
		if mainWT != "" {
			if r := k.git(mainWT, nil, "merge", "--ff-only", branch); !r.ok() {
				return &landFail{msg: fmt.Sprintf("fast-forward failed; %s is unchanged:\n%s", target, firstOf(r))}
			}
		} else {
			tip, err := o1("", "rev-parse", branch)
			if err != nil {
				return err
			}
			if !k.git(k.Main, nil, "merge-base", "--is-ancestor", old, tip).ok() {
				return &landFail{msg: fmt.Sprintf("%s is not on top of %s; sync it first", branch, target)}
			}
			if _, err := g("", nil, "update-ref", "-m", tool+": fast-forward to "+branch, "refs/heads/"+target, tip, old); err != nil {
				return err
			}
		}
	} else {
		msg := k.withTrailer("Merge branch '" + branch + "'")
		if mainWT != "" {
			if r := k.git(mainWT, nil, "merge", "--no-ff", "-m", pyRStrip(msg), branch); !r.ok() {
				k.git(mainWT, nil, "merge", "--abort")
				return &landFail{msg: fmt.Sprintf("merge failed; %s is unchanged:\n%s", target, firstOf(r))}
			}
		} else {
			r := k.git(k.Main, nil, "merge-tree", "--write-tree", "--name-only", "--no-messages", target, branch)
			if !r.ok() {
				ls := pySplitLines(pyStrip(r.stdout))
				if len(ls) > 0 {
					ls = ls[1:]
				}
				return &landFail{msg: fmt.Sprintf("%s conflicts with %s in:\n  %s\nNothing was changed. "+
					"Sync the branch (%s/sync.py), resolve, and land again.", branch, target, strings.Join(ls, "\n  "), k.toolsRel())}
			}
			tree := strings.Fields(r.stdout)
			if len(tree) == 0 {
				return &landFail{msg: "git merge-tree wrote no tree"}
			}
			nr, err := g("", &msg, "commit-tree", tree[0], "-p", old, "-p", branch, "-F", "-")
			if err != nil {
				return err
			}
			if _, err := g("", nil, "update-ref", "-m", tool+": merge "+branch, "refs/heads/"+target, pyStrip(nr.stdout), old); err != nil {
				return err
			}
		}
	}
	short, err := o1("", "rev-parse", "--short", target)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s: %s is now at %s\n", tool, target, short)

	var failed []string
	for _, rem := range remotes {
		p := k.git(k.Main, nil, "push", rem, target+":"+target)
		res := "ok"
		if !p.ok() {
			res = "FAILED"
		}
		fmt.Fprintf(out, "%s: push %s: %s\n", tool, rem, res)
		if !p.ok() {
			failed = append(failed, rem)
			fmt.Fprintln(errOut, "  "+strings.ReplaceAll(firstOf(p), "\n", "\n  "))
		}
	}
	if len(remotes) == 0 {
		fmt.Fprintf(out, "%s: landed locally only\n", tool)
	}
	if pyTruthy(cfgVal(cfg, "backplane")) {
		fmt.Fprintf(out, "%s: settle the thread in Backplane (it does not see local merges).\n", tool)
	}
	if len(failed) > 0 {
		return &landFail{msg: fmt.Sprintf("landed locally, but pushing to %s failed (see above)", strings.Join(failed, ", ")), code: 2}
	}
	return nil
}
