package guard

import (
	"fmt"
	"maps"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"intent-mgr/internal/guard/dcg"
	"intent-mgr/internal/guard/rx"
)

// Decision is what the engine concluded about a command.
type Decision int

const (
	Allowed    Decision = iota
	Denied              // a rule matched
	Unverified          // the guard couldn't finish deciding; treated as a deny (fails closed)
)

// Result is the engine's finding.
type Result struct {
	Decision    Decision
	Pack        string
	Rule        string
	Severity    string
	Reason      string
	Explanation string
	Instead     []string
}

func (r Result) RuleID() string {
	if r.Pack == "" {
		return r.Rule
	}
	return r.Pack + ":" + r.Rule
}

type crule struct {
	dcg.Rule
	once sync.Once
	re   *rx.Regexp
	err  error
}

func (r *crule) regex() (*rx.Regexp, error) {
	r.once.Do(func() { r.re, r.err = rx.Compile(r.Re) })
	return r.re, r.err
}

type cpack struct {
	dcg.Pack
	safe   []*crule
	destr  []*crule
	byName map[string]*crule
}

// Engine evaluates commands against a chosen set of packs.
type Engine struct {
	packs   []*cpack
	byID    map[string]*cpack
	windows bool // Windows packs apply to POSIX commands too (the guard runs on Windows)
	Timeout time.Duration
	// TempEnv are temp-directory variables (TEMP, TMP, TMPDIR) and their values, filled in
	// where commands use them. Only the hook sets it, from its own environment.
	TempEnv map[string]string
	// KnownShell: the caller knows which shell runs the command (the hook does: Claude Code's
	// Bash tool is always bash, Git Bash on Windows), so a POSIX command isn't also read as
	// PowerShell and cmd. DCG reads a command of unknown dialect all three ways; its own test
	// cases are of that kind, so engines built for them leave this off.
	KnownShell bool
}

// NewEngine builds an engine over the given pack ids, in DCG's evaluation order. Windows
// packs among them apply only to PowerShell and cmd commands unless windowsHost is true.
func NewEngine(ids []string, windowsHost bool) (*Engine, error) {
	data, err := dcg.Load()
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	e := &Engine{byID: map[string]*cpack{}, windows: windowsHost, Timeout: 3 * time.Second}
	for _, p := range data.Packs {
		if !want[p.ID] && !want[p.Category] {
			continue
		}
		cp := &cpack{Pack: p, byName: map[string]*crule{}}
		for _, r := range p.Safe {
			cp.safe = append(cp.safe, &crule{Rule: r})
		}
		for _, r := range p.Destructive {
			c := &crule{Rule: r}
			cp.destr = append(cp.destr, c)
			cp.byName[r.Name] = c
		}
		e.packs = append(e.packs, cp)
		e.byID[p.ID] = cp
	}
	for id := range want {
		if e.byID[id] == nil && !isCategory(data, id) {
			return nil, fmt.Errorf("no pack %q", id)
		}
	}
	return e, nil
}

func isCategory(d *dcg.Data, c string) bool {
	for _, p := range d.Packs {
		if p.Category == c {
			return true
		}
	}
	return false
}

// DefaultPacks is DCG's default set: the core packs, system.disk, and the Windows
// filesystem and system packs (for PowerShell and cmd, and on a Windows host).
func DefaultPacks() []string {
	data, err := dcg.Load()
	if err != nil {
		return nil
	}
	var ids []string
	for _, p := range data.Packs {
		if p.Default || p.Windows || p.Category == "core" {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

var (
	defOnce sync.Once
	defEng  *Engine
	defErr  error
)

func defaultEngine() (*Engine, error) {
	defOnce.Do(func() {
		defEng, defErr = NewEngine(DefaultPacks(), runtime.GOOS == "windows")
		if defEng != nil {
			defEng.TempEnv = tempEnv()
			defEng.KnownShell = true
		}
	})
	return defEng, defErr
}

// evalCtx carries one evaluation's limits and findings.
type evalCtx struct {
	e       *Engine
	project string // the project folder, as projectScope gives it, or ""
	hasMv   bool   // in packPass: some segment of the command being checked runs mv
	// PowerShell variables assigned so far, lower-cased (psAssign); whether psAssign has met a
	// block and follows no more; whether the command sets $env:TEMP or $env:TMP
	psVars      map[string]string
	psOff       bool
	psEnvSet    bool
	deadline    time.Time
	unverified  string
	anySeverity bool // pack-level checks: a rule at any severity counts
}

func (c *evalCtx) unsure(why string) {
	if c.unverified == "" {
		c.unverified = why
	}
}

// Evaluate decides on one command.
func (e *Engine) Evaluate(cmd string, d Dialect) Result {
	return e.EvaluateIn(cmd, d, "")
}

// EvaluateIn decides on one command run in the project folder dir (where the session is),
// which lets recursive deletes inside the project through (projectScope). With dir "",
// nothing counts as inside the project.
func (e *Engine) EvaluateIn(cmd string, d Dialect, dir string) Result {
	c := &evalCtx{e: e, deadline: time.Now().Add(e.Timeout), project: projectScope(dir)}
	r := c.eval(cmd, d, 0)
	if r.Decision == Denied {
		return r
	}
	// A Bash command written in Windows syntax is also read as PowerShell and as cmd would
	// read it (DCG's Unknown dialect fans out the same way); deny wins.
	if d == Posix && !e.KnownShell && windowsShaped.MatchString(cmd) {
		for _, alt := range []Dialect{PowerShell, Cmd} {
			if r := c.eval(cmd, alt, 0); r.Decision == Denied {
				return r
			}
		}
	}
	if c.unverified != "" {
		return Result{Decision: Unverified, Rule: "guard.unverifiable", Severity: "high",
			Reason: "the command guard can't verify this command: " + c.unverified}
	}
	return Result{Decision: Allowed}
}

const maxCommand = 64 << 10

var allow = Result{Decision: Allowed}

func (c *evalCtx) eval(cmd string, d Dialect, depth int) Result {
	if depth > 12 {
		c.unsure("commands are nested too deeply to follow")
		return allow
	}
	if len(cmd) > maxCommand {
		c.unsure("the command is too long to analyze")
		return allow
	}
	if time.Now().After(c.deadline) {
		c.unsure("analysis ran out of time")
		return allow
	}
	if strings.TrimSpace(cmd) == "" {
		return allow
	}
	if d == Posix {
		cmd = pathConversions(cmd)
	}
	var p *parsed
	switch d {
	case PowerShell:
		p = parsePowerShell(cmd)
	case Cmd:
		p = parseCmd(cmd)
	default:
		p = parsePosix(cmd)
	}
	if d == Posix {
		for _, view := range []func(string) (string, bool){braceView, literalView} {
			if alt, ok := view(cmd); ok {
				if r := c.eval(alt, d, depth+1); r.Decision == Denied {
					return r
				}
			}
		}
	}
	// Substitutions run first, as commands of their own.
	for _, sub := range p.subs {
		if r := c.eval(sub, d, depth+1); r.Decision == Denied {
			return r
		}
	}
	vars := map[string]string{}
	if d == Posix {
		for k, v := range c.e.TempEnv {
			vars[k] = v
		}
	}
	infos := make([]*cmdInfo, len(p.segments))
	cwd := ""
	// Variables assigned in this command are filled in only in straight-line code at the top
	// level: inside a payload the outer shell may already have expanded them, and in control
	// flow an assignment may not run.
	resolveVars := d == Posix && depth == 0 && !controlFlow(p)
	blockEnd := -1         // the last segment of the loop, conditional or group being read, if any
	var chainVars []string // variables assigned partway through the current && chain
	var known func(string) (bool, bool)
	// A subshell can't change its parent's variables or directory: what they were when it
	// opened is what they are after it.
	type scope struct {
		vars      map[string]string
		chainVars []string
		cwd       string
	}
	var subshells []scope
	for i := range p.segments {
		for n := 0; n < p.segments[i].opens; n++ {
			subshells = append(subshells, scope{maps.Clone(vars), slices.Clone(chainVars), cwd})
		}
		if resolveVars && i > blockEnd {
			switch j := blockEndAt(p, i); {
			case j >= 0:
				// A loop or conditional may run its body any number of times, or not at all:
				// a variable assigned anywhere in it is unknown from its start, and anything
				// in it that could change variables at large stops resolution before it.
				blockEnd = j
				barrier := false
				for k := i; k <= j && !barrier; k++ {
					barrier = changesVars(resolve(&p.segments[k], d, nil, p.text), &p.segments[k], vars)
				}
				if barrier {
					resolveVars = false
					clear(vars)
				} else {
					for _, n := range assignedIn(p, i, j) {
						delete(vars, n)
					}
				}
			case j == -2:
				resolveVars = false // a block with no end: don't guess
				clear(vars)
			}
		}
		if resolveVars && changesVars(resolve(&p.segments[i], d, nil, p.text), &p.segments[i], vars) {
			// from here on a variable may hold anything
			resolveVars = false
			for k := range vars {
				delete(vars, k)
			}
		}
		info := resolve(&p.segments[i], d, vars, p.text)
		infos[i] = info
		if resolveVars {
			// a redirection into a folder from an earlier command: judge the file it names
			if known == nil {
				known = knownVars(p)
			}
			for k := range info.seg.redirs {
				if strings.Contains(info.seg.redirs[k].op, ">") {
					namedTarget(&info.seg.redirs[k].target, known)
				}
			}
			if strings.EqualFold(info.name, "git") && len(info.args) > 1 && info.args[1].val == "show" {
				// git show ref:scripts/$f > scripts/$f overwrites the file it shows: spell
				// the source as its target was, so that rule still sees the two are one
				for k := range info.args {
					if a := &info.args[k]; a.dynamic && strings.Contains(a.val, ":") && !strings.Contains(a.raw, "$(") {
						a.raw = plainVar.ReplaceAllString(a.raw, "_VAR_")
					}
				}
			}
		}
		for k := range info.seg.redirs {
			if t := &info.seg.redirs[k].target; !t.dynamic && gitExclude.MatchString(t.val) {
				t.raw = "git-info-exclude" // the ignore list: not the repository's state (gitExclude)
			}
		}
		if d == PowerShell {
			for k := range info.seg.redirs {
				if t := &info.seg.redirs[k].target; t.dynamic {
					if v := c.psExpand(t.val, c.psVars); v != "" {
						v = strings.ReplaceAll(v, `\`, "/")
						t.val, t.raw, t.dynamic = v, v, false // > $env:TEMP\x.txt
					}
				}
			}
		}
		info.cwd = cwd
		if d == Posix && len(info.args) > 0 {
			if next, isCd := cdTarget(info, cwd); isCd {
				cwd = next
			}
		}
		if d == PowerShell && depth == 0 {
			// what its targets expand to, as of this statement (an assignment is a statement
			// of its own, so following it first changes nothing here)
			c.psAssign(p, i)
			info.psVars = maps.Clone(c.psVars)
		}
		if d == PowerShell && psMoves[strings.ToLower(info.name)] {
			cwd = unknownDir // PowerShell's location isn't followed: after a move, relative paths are unknown
		}
		if d == Posix {
			if r := c.execAssignments(info, p, depth); r.Decision == Denied {
				return r
			}
		}

		if (info.assignOnly || strings.ToLower(info.name) == "export" && len(info.assigns) == 0) && resolveVars {
			sep := p.segments[i].sep
			unconditional := i > blockEnd && (i == 0 || p.segments[i-1].sep == ";" || p.segments[i-1].sep == "\n") &&
				sep != "|" && sep != "|&" && sep != "&"
			// cd x && S=y && cat > "$S": the assignment may not run, but then nothing after
			// it in the same && chain runs either, so it is known until the chain ends
			inChain := !unconditional && i > blockEnd && sep != "|" && sep != "|&" && sep != "&" && andChained(p, i)
			for _, w := range p.segments[i].words {
				k, v, ok := assignment(w)
				switch {
				case !ok:
				case !(unconditional || inChain) || strings.Contains(v, "..") || strings.ContainsAny(v, "*?[") || specialVars[k]:
					delete(vars, k) // may or may not be set, or may leave the directory: unknown
				case !w.dynamic:
					vars[k] = v
				case mktempSub.MatchString(v):
					vars[k] = "/tmp/guard-mktemp.XXXXXX" // a fresh temp file or directory
				default:
					delete(vars, k)
				}
				if ok && inChain {
					chainVars = append(chainVars, k)
				}
			}
		}
		if p.segments[i].sep == ")" {
			for n := 0; n < 1+p.segments[i].closes && len(subshells) > 0; n++ {
				sc := subshells[len(subshells)-1]
				subshells = subshells[:len(subshells)-1]
				if resolveVars {
					vars, chainVars = sc.vars, sc.chainVars
				}
				cwd = sc.cwd
			}
			// the separator after a subshell isn't kept, so its && chain ends here
		}
		if s := p.segments[i].sep; s != "&&" && s != "|" && s != "|&" {
			// the && chain ends here: what it assigned partway may not have been assigned
			for _, k := range chainVars {
				delete(vars, k)
			}
			chainVars = chainVars[:0]
		}
	}
	if d == Posix {
		if r := c.heredocs(infos, depth); r.Decision == Denied {
			return r
		}
	}
	// Commands this one runs: launchers, inline scripts, stdin fed to a shell.
	for i, info := range infos {
		if r := c.launched(p, i, info, d, depth); r.Decision == Denied {
			return r
		}
	}
	if r := c.packPass(p, infos, d, depth); r.Decision == Denied {
		return r
	}
	// the rules DCG decides in code, after its regex rules
	for _, info := range infos {
		if r := c.semantic(info, d, depth); r.Decision == Denied {
			return r
		}
	}
	return allow
}

// packPass runs the enabled packs over the command's views; deny wins.
func (c *evalCtx) packPass(p *parsed, infos []*cmdInfo, d Dialect, depth int) Result {
	type view struct {
		segs    []string
		whole   string
		fsWhole string // for the filesystem packs: without the deletes allowed before them (rmOK)
	}
	rmOK := make([]bool, len(infos))
	for i, info := range infos {
		rmOK[i] = d == Posix && (rmAllowed(info) || c.rmInProject(info, depth) || c.findOnlyRemovesInProject(info, depth)) ||
			d == PowerShell && c.psRemoveInScope(info, depth)
	}
	defer func(was bool) { c.hasMv = was }(c.hasMv)
	c.hasMv = false
	for _, info := range infos {
		if strings.EqualFold(info.name, "mv") || info.name == "" && len(info.args) > 0 {
			c.hasMv = true // mv, or a command word the guard can't name
		}
	}
	var views []view
	for _, mode := range []int{viewAsWritten, viewArgv, viewFolded} {
		v := view{}
		var whole, fsWhole strings.Builder
		changed := false
		for i, info := range infos {
			t := info.text(mode)
			if mode != viewAsWritten && t != info.text(viewAsWritten) {
				changed = true
			}
			v.segs = append(v.segs, t)
			sep := "\n"
			if s := p.segments[i].sep; s != "" && s != "\n" {
				sep = " " + s + " "
			}
			whole.WriteString(t + sep)
			if !rmOK[i] {
				fsWhole.WriteString(t)
			}
			fsWhole.WriteString(sep)
		}
		if mode != viewAsWritten && !changed {
			continue
		}
		v.whole = strings.TrimRight(whole.String(), "\n ")
		v.fsWhole = strings.TrimRight(fsWhole.String(), "\n ")
		views = append(views, v)
	}
	bash := d == Posix && c.e.KnownShell
	for _, pk := range c.e.packs {
		if pk.Windows && d == Posix && !c.e.windows {
			continue
		}
		for _, v := range views {
			fs := pk.ID == "core.filesystem" || pk.ID == "windows.filesystem" && d == PowerShell
			for i, t := range v.segs {
				if fs && rmOK[i] {
					continue
				}
				if r, ok := c.checkPack(pk, t, infos[i], !c.anySeverity, bash); ok {
					return r
				}
			}
			if len(v.segs) > 1 && pk.ID != "core.git" && pk.ID != "remote.scp" && pk.ID != "system.permissions" {
				whole := v.whole
				if fs {
					whole = v.fsWhole
				}
				if r, ok := c.checkPack(pk, whole, nil, !c.anySeverity, bash); ok {
					return r
				}
			}
		}
	}
	return allow
}

// checkPack is DCG's per-pack check on one text: keyword gate, safe patterns (which skip
// the pack), then the destructive patterns in order. With blocking, only a rule whose
// severity blocks counts, and later rules are still tried (DCG re-runs with a warn-level
// rule granted, so it can't hide a later deny).
// bash: the text is known to run in bash (KnownShell), so rules for PowerShell and cmd
// built-ins don't apply.
func (c *evalCtx) checkPack(pk *cpack, text string, info *cmdInfo, blocking, bash bool) (Result, bool) {
	if !mightMatch(pk, text) {
		return allow, false
	}
	for _, r := range pk.safe {
		if c.match(r, text) {
			if pk.ID == "database.mongodb" || pk.ID == "database.redis" {
				break // here a destructive match vetoes the safe one
			}
			return allow, false
		}
	}
	for _, r := range pk.destr {
		if r.Semantic {
			continue
		}
		if blocking && !blocks(r.Severity) {
			continue
		}
		if bash && pk.ID == "windows.filesystem" && notInBash[r.Name] {
			continue
		}
		if len(r.Executables) > 0 {
			if info == nil || !execMatches(r.Executables, info.name) {
				continue
			}
		}
		if c.match(r, text) {
			if pk.ID == "core.git" && (r.Name == "branch-delete" || r.Name == "branch-force-delete") && info != nil && safeBranchDelete(info) {
				continue
			}
			// mv's rule is about mv: git mv moves files git tracks, which git can undo
			if pk.ID == "core.filesystem" && r.Name == "mv-dynamic-path" && (info != nil && !strings.EqualFold(info.name, "mv") || info == nil && !c.hasMv) {
				continue
			}
			if traceMatch != nil {
				traceMatch(pk.ID+":"+r.Name, text)
			}
			return found(pk, r), true
		}
	}
	return allow, false
}

// traceMatch, when a test sets it, is told which text each denying rule matched.
var traceMatch func(rule, text string)

// notInBash are the Windows filesystem rules about PowerShell cmdlets and aliases, .NET
// calls and cmd's built-in commands. None of them can run in bash (Git Bash's rm and rmdir
// are the GNU ones, judged by core.filesystem), so they don't apply to a command known to
// run in bash; a PowerShell or cmd it starts is read in its own dialect. format (format.com)
// is a real program Git Bash can start, so format-drive still applies.
var notInBash = map[string]bool{"windows-filesystem-semantic-unverified": true, "del-recursive": true, "rd-recursive": true,
	"remove-item-recurse-force": true, "remove-item-recurse": true, "clear-content": true, "clear-recyclebin": true,
	"dotnet-directory-delete-recursive": true, "dotnet-directory-delete": true, "directoryinfo-delete-recursive": true}

func (c *evalCtx) match(r *crule, text string) bool {
	re, err := r.regex()
	if err != nil {
		c.unsure(fmt.Sprintf("rule %s can't be compiled (%v)", r.Name, err))
		return false
	}
	ok, err := re.MatchString(text)
	if err != nil {
		c.unsure(fmt.Sprintf("rule %s ran out of matching budget", r.Name))
		return false
	}
	return ok
}

func found(pk *cpack, r *crule) Result {
	return Result{Decision: Denied, Pack: pk.ID, Rule: r.Name, Severity: r.Severity,
		Reason: r.Reason, Explanation: r.Explanation, Instead: r.Instead}
}

// named returns a pack's rule by name as a finding, if that pack is enabled.
func (c *evalCtx) named(pack, rule string) (Result, bool) {
	pk := c.e.byID[pack]
	if pk == nil {
		return allow, false
	}
	r := pk.byName[rule]
	if r == nil {
		return allow, false
	}
	return found(pk, r), true
}

// blocks reports whether a severity denies by default: critical and high deny; medium
// warns and low logs, which here means the command runs.
func blocks(sev string) bool { return sev == "critical" || sev == "high" || sev == "" }

func mightMatch(pk *cpack, text string) bool {
	if len(pk.Keywords) == 0 {
		return true
	}
	if pk.ID == "core.git" && strings.Contains(strings.ToLower(text), "git") {
		return true
	}
	for _, k := range pk.Keywords {
		if strings.Contains(text, k) {
			return true
		}
	}
	return false
}

// execMatches is DCG's executable scope: the segment's command name, lower-cased and
// without a path or a .exe/.cmd/.bat/.com suffix, is in the list; "name*" is a prefix.
func execMatches(list []string, name string) bool {
	n := strings.ToLower(name)
	if n == "" {
		return false
	}
	for _, x := range list {
		if strings.HasSuffix(x, "*") {
			pre := strings.TrimSuffix(x, "*")
			if strings.HasPrefix(n, pre) && len(n) > len(pre) {
				return true
			}
		} else if n == x {
			return true
		}
	}
	return false
}

var windowsShaped = regexp.MustCompile(`\b(?:Remove|Clear|Format|Set|New|Get|Invoke|Start|Stop|Copy|Move|Rename|Out|Write|Add|Initialize|Reset|Restore|Disable|Enable|Uninstall)-[A-Z][A-Za-z]+\b|(?i)\[\s*(?:system\s*\.\s*)?io\s*\.|\$env:|(?i)\b[a-z]:[\\/]|(?i)(?:^|[\s&|(])(?:rd|rmdir|del|erase|format|vssadmin|wmic|diskpart|bcdedit|cipher|wbadmin|takeown|icacls|reg)(?:\.exe)?\s+/|(?i)\b(?:powershell|pwsh|cmd)(?:\.exe)?\b|%[A-Za-z_]+%|\.Delete\s*\(\s*\$true`)

// cygpathSub is Git Bash's path conversion of one literal path: `$(cygpath -m /tmp)`.
var cygpathSub = regexp.MustCompile("\\$\\(\\s*cygpath(?:\\s+-[amuwlp]+)*\\s+([A-Za-z0-9_./~:-]+)\\s*\\)|`\\s*cygpath(?:\\s+-[amuwlp]+)*\\s+([A-Za-z0-9_./~:-]+)\\s*`")

// pathConversions replaces each cygpath of a literal path with the path itself. cygpath
// only changes how a path is spelled (Windows or POSIX), not which file it names, so every
// rule then judges the real path: `$(cygpath -m /tmp)/x` is /tmp/x, a temp path, while
// `$(cygpath -m /etc)/passwd` is still /etc/passwd. Workers on Windows write it often.
func pathConversions(cmd string) string {
	if !strings.Contains(cmd, "cygpath") {
		return cmd
	}
	return cygpathSub.ReplaceAllStringFunc(cmd, func(m string) string {
		sm := cygpathSub.FindStringSubmatch(m)
		return sm[1] + sm[2]
	})
}

// mktemp with no directory of its own (no -p, no --tmpdir=, no template with a slash)
var mktempSub = regexp.MustCompile("^(?:\\$\\(|`)\\s*mktemp(?:\\s+(?:-[dqtu]+|[^\\s/)`-][^\\s/)`]*))*\\s*(?:\\)|`)$")

// variables the shell itself sets or reads specially
var specialVars = map[string]bool{"PWD": true, "OLDPWD": true, "_": true, "IFS": true, "PATH": true, "HOME": true,
	"CDPATH": true, "BASH_ENV": true, "ENV": true, "SHELLOPTS": true, "BASHOPTS": true, "GLOBIGNORE": true}

// changesVars: a command that can set or change shell variables, or run something that can.
func changesVars(info *cmdInfo, seg *segment, vars map[string]string) bool {
	// named file descriptors ({S}>file), arithmetic assignments ($((S=0))), default
	// assignments (${S:=x}), and command substitutions, which can also change the filesystem
	// a path resolves through (a symbolic link) unless all they run only reads
	for _, w := range append(append([]word{}, seg.words...), redirTargets(seg)...) {
		if len(w.val) > 2 && w.val[0] == '{' && w.val[len(w.val)-1] == '}' || strings.Contains(w.raw, "$((") || defaultAssign.MatchString(w.raw) {
			return true
		}
		if strings.Contains(w.raw, "$(") || strings.Contains(w.raw, "`") {
			if info.assignOnly && len(seg.redirs) == 0 {
				continue // NAME=$(...) is read as an assignment
			}
			if !readOnlySubs(w.raw) {
				return true
			}
		}
	}
	if info.assignOnly {
		return false
	}
	if len(info.args) == 0 {
		return info.noCommand
	}
	if a := info.args[0]; programPath(a) {
		// "$SP/run.sh" or "/c/Program Files/x.exe": a program in a file, run as a process of
		// its own, which can't change this shell's variables
	} else if a.dynamic {
		// a known variable as the command word ($d reset): resolved, so judge what it names
		k := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(a.raw, "${"), "$"), "}")
		if _, ok := vars[k]; !ok {
			return true
		}
		if v := vars[k]; v != "" {
			info.name = baseName(v)
		}
	} else if info.args[0].quoted {
		return true
	}
	if strings.ToLower(info.name) == "cd" {
		// a cd changes only PWD and OLDPWD, wherever it goes (a substitution in its target,
		// which could change more, was caught above); the directory itself is tracked
		// separately, for relative paths, and a cd to a place the guard can't see leaves
		// it unknown
		delete(vars, "PWD")
		delete(vars, "OLDPWD")
		return len(info.assigns) > 0
	}
	switch strings.ToLower(info.name) {
	case "read", "unset", "declare", "typeset", "local", "readonly", "eval", "source", ".",
		"pushd", "popd", "shopt", "alias", "mapfile", "readarray", "getopts", "let", "trap", "command",
		"builtin", "exec", "enable", "hash", "unalias":
		return true
	case "export":
		// export NAME or NAME=value written out is an assignment (exportAssigns); anything
		// else may set what the guard can't see
		if len(info.assigns) > 0 {
			return true // S=x export ...: S persists, as before any special built-in
		}
		for _, w := range info.args[1:] {
			if k, _, ok := assignment(w); w.dynamic || strings.HasPrefix(w.val, "-") || ok && (specialVars[k] || tempVars[k]) {
				return true
			}
		}
		return false
	case "set", "shift":
		return false // options and positional parameters only, which the guard doesn't resolve
	case "printf":
		for _, w := range info.args[1:] {
			if strings.HasPrefix(w.val, "-v") {
				return true
			}
		}
	}
	// NAME=x cmd sets NAME for cmd only; before a special built-in, POSIX shells keep it
	return len(info.assigns) > 0 && specialBuiltins[strings.ToLower(info.name)]
}

// the POSIX special built-ins not handled above, before which an assignment persists
var specialBuiltins = map[string]bool{":": true, "break": true, "continue": true, "exit": true, "return": true,
	"set": true, "shift": true, "times": true, "export": true}

var defaultAssign = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*:?=`)

// readers are programs that only read and print, as commonly run in a substitution:
// IMGR_HOME=$(cygpath -w "$W") prog, echo "n=$(wc -l < f)".
var readers = map[string]bool{"cygpath": true, "date": true, "basename": true, "dirname": true, "pwd": true,
	"cat": true, "wc": true, "head": true, "tail": true, "grep": true, "ls": true, "printf": true, "echo": true,
	"realpath": true, "readlink": true, "uname": true, "id": true, "seq": true, "cut": true, "tr": true,
	"sort": true, "uniq": true, "whoami": true, "hostname": true, "expr": true, "test": true}

var subStart = regexp.MustCompile("\\$\\(\\s*([^\\s()|;&<>`$]*)|`\\s*([^\\s|;&<>`$]*)")

// readOnlySubs: every command substitution in the word runs a single reader (no pipes or
// lists), or git rev-parse, git log or git show.
func readOnlySubs(raw string) bool {
	ms := subStart.FindAllStringSubmatchIndex(raw, -1)
	if len(ms) == 0 {
		return false
	}
	for _, m := range ms {
		var name string
		end := -1
		if m[2] >= 0 {
			name = raw[m[2]:m[3]]
			if b, ok := balancedBody(raw, m[0]+1); ok {
				end = m[0] + 2 + len(b)
				if strings.ContainsAny(b, ";&|`") || strings.Contains(b, "$(") || strings.Contains(b, ">") {
					return false
				}
				if name == "git" {
					f := strings.Fields(b)
					if len(f) < 2 || (f[1] != "rev-parse" && f[1] != "log" && f[1] != "show") {
						return false
					}
				}
			}
		} else {
			return false // backticks: not followed
		}
		if end < 0 || !(readers[baseName(name)] || name == "git") {
			return false
		}
	}
	return true
}

// balancedBody returns what is inside the parentheses opening at raw[i].
func balancedBody(raw string, i int) (string, bool) {
	depth := 0
	for j := i; j < len(raw); j++ {
		switch raw[j] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return raw[i+1 : j], true
			}
		}
	}
	return "", false
}

// programPath: a command word that names a program by its path, with a file name written
// out at its end ("$SP/cc.sh", "/c/Program Files/x/y.exe"), so it can't be a shell
// built-in or function.
func programPath(a word) bool {
	v := a.val
	i := strings.LastIndexAny(v, `/\`)
	if i < 0 || i == len(v)-1 || strings.Contains(a.raw, "$(") || strings.Contains(a.raw, "`") {
		return false
	}
	return !strings.ContainsAny(v[i+1:], "$*?[{}")
}

func redirTargets(seg *segment) []word {
	var out []word
	for _, r := range seg.redirs {
		out = append(out, r.target)
	}
	return out
}

// andChained: segment i is reached only through && from the start of its list (the
// command's start, or a ; or newline), with no || or & on the way, and isn't its first.
func andChained(p *parsed, i int) bool {
	for k := i - 1; k >= 0; k-- {
		switch p.segments[k].sep {
		case "&&":
			if k == 0 {
				return true
			}
		case ";", "\n":
			return k < i-1
		default:
			return false
		}
	}
	return false
}

// controlFlow: the command has functions, case or traps, where assignments may run out of
// order or not at all. Loops, conditionals and groups are read block by block (blockEndAt),
// and subshells as scopes of their own.
func controlFlow(p *parsed) bool {
	for _, s := range p.segments {
		if s.sep == "(" { // name ( ): a function
			return true
		}
		if len(s.words) > 0 {
			switch s.words[0].val {
			case "case", "esac", "function", "trap":
				return true
			}
			if strings.HasSuffix(s.words[0].val, "()") {
				return true
			}
		}
	}
	return false
}

var blockOpen = map[string]bool{"if": true, "for": true, "while": true, "until": true, "select": true, "{": true}
var blockClose = map[string]bool{"fi": true, "done": true, "}": true}

// blockEndAt returns the last segment of the loop, conditional or group that segment i
// opens: -1 if it opens none, -2 if it has no end.
func blockEndAt(p *parsed, i int) int {
	first := func(k int) string {
		if len(p.segments[k].words) == 0 {
			return ""
		}
		return p.segments[k].words[0].val
	}
	if !blockOpen[first(i)] {
		return -1
	}
	depth := 0
	for k := i; k < len(p.segments); k++ {
		if w := first(k); blockOpen[w] {
			depth++
		} else if blockClose[w] {
			depth--
		}
		if depth <= 0 {
			return k
		}
	}
	return -2
}

// assignedIn lists every variable a block may assign: NAME=... anywhere in it, and the loop
// variables of for and select. Counting too many only leaves fewer variables known.
func assignedIn(p *parsed, i, j int) []string {
	var out []string
	for k := i; k <= j; k++ {
		ws := p.segments[k].words
		for n, w := range ws {
			if name, _, ok := assignment(w); ok {
				out = append(out, name)
			}
			if (w.val == "for" || w.val == "select") && n+1 < len(ws) {
				out = append(out, ws[n+1].val)
			}
		}
	}
	return out
}

// tempEnv returns the temp-directory variables of this environment that really point at a
// temp directory, with Windows paths in the form Git Bash uses.
func tempEnv() map[string]string {
	out := map[string]string{}
	for _, k := range []string{"TEMP", "TMP", "TMPDIR"} {
		v := os.Getenv(k)
		if v == "" {
			continue
		}
		v = strings.TrimRight(strings.ReplaceAll(v, `\`, "/"), "/")
		if looksTemp(v+"/x") && !strings.ContainsAny(v, "$`\"' ") {
			out[k] = v
		}
	}
	return out
}
