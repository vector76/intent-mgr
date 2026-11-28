package guard

import (
	"regexp"
	"strings"
)

// Inline scripts (python -c, node -e, a here-document fed to ruby, ...). DCG reads these
// with tree-sitter grammars and about eighty structural rules; those weren't ported. This is
// a smaller set of the guard's own: shell commands a script runs are evaluated like any
// other command, and recursive deletes and deletes of protected paths are blocked.

type apiRule struct {
	name   string
	re     *regexp.Regexp
	reason string
}

var (
	// shell-running calls whose first argument is a string literal
	shellCalls = map[string]*regexp.Regexp{
		"python": regexp.MustCompile(`(?:os\.system|os\.popen|subprocess\.(?:run|call|check_call|check_output|Popen|getoutput|getstatusoutput)|commands\.getoutput)\s*\(\s*(?:[rbuf]{0,2})("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|\[[^\]]*\])`),
		"js":     regexp.MustCompile(`(?:\bexec|\bexecSync|\bspawn|\bspawnSync|\bexecFile|\bexecFileSync|Bun\.spawn|Bun\.spawnSync|\$)\s*\(\s*("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|` + "`[^`]*`" + `|\[[^\]]*\])`),
		"ruby":   regexp.MustCompile(`(?:\bsystem|\bexec|\bspawn|IO\.popen|Open3\.\w+|%x)\s*[\(\{\[]?\s*("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')`),
		"perl":   regexp.MustCompile(`(?:\bsystem|\bexec|\bqx)\s*[\(\{]?\s*("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')`),
		"php":    regexp.MustCompile(`(?:shell_exec|\bexec|\bsystem|passthru|popen|proc_open)\s*\(\s*("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')`),
		"lua":    regexp.MustCompile(`(?:os\.execute|io\.popen)\s*\(\s*("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')`),
	}
	backticks = map[string]*regexp.Regexp{
		"ruby": regexp.MustCompile("`([^`]*)`"),
		"perl": regexp.MustCompile("`([^`]*)`"),
		"php":  regexp.MustCompile("`([^`]*)`"),
	}
	// shell-running calls given something other than a literal
	dynamicShell = map[string]*regexp.Regexp{
		"python": regexp.MustCompile(`os\.system\s*\(\s*[A-Za-z_f]|shell\s*=\s*True`),
		"js":     regexp.MustCompile(`\bexecSync\s*\(\s*[A-Za-z_]|\bexec\s*\(\s*[A-Za-z_]`),
	}
	recursiveDeletes = map[string][]apiRule{
		"python": {{"python.shutil-rmtree", regexp.MustCompile(`\brmtree\b`), "shutil.rmtree deletes a directory tree permanently"},
			{"python.os-removedirs", regexp.MustCompile(`os\.removedirs\s*\(`), "os.removedirs deletes directories"}},
		"js": {{"js.fs-rm-recursive", regexp.MustCompile(`\b(?:rmSync|rm|rmdirSync|rmdir)\s*\([^)]*recursive\s*:\s*true`), "fs.rm with recursive deletes a directory tree permanently"},
			{"js.remove-tree", regexp.MustCompile(`\b(?:rimraf(?:\.sync)?|removeSync|fse\.remove|fs\.remove|del(?:\.sync)?|deleteSync)\s*\(`), "this deletes a directory tree permanently"}},
		"ruby": {{"ruby.fileutils-rm-r", regexp.MustCompile(`FileUtils\.(?:rm_rf|rm_r|remove_dir|remove_entry|remove_entry_secure|rmtree)\b`), "FileUtils deletes a directory tree permanently"}},
		"perl": {{"perl.rmtree", regexp.MustCompile(`\b(?:rmtree|remove_tree)\s*\(`), "File::Path deletes a directory tree permanently"}},
		"php":  {},
		"lua":  {},
	}
	deleteCalls = map[string]*regexp.Regexp{
		"python": regexp.MustCompile(`(?:os\.(?:remove|unlink|rmdir)|shutil\.rmtree|\.unlink|\.rmdir)\s*\(\s*(?:[rbuf]{0,2})("[^"]*"|'[^']*')`),
		"js":     regexp.MustCompile(`\b(?:unlinkSync|unlink|rmSync|rm|rmdirSync|rmdir)\s*\(\s*("[^"]*"|'[^']*'|` + "`[^`]*`" + `)`),
		"ruby":   regexp.MustCompile(`(?:File\.(?:delete|unlink)|Dir\.(?:rmdir|delete)|FileUtils\.(?:rm|rm_f|rm_rf|rm_r))\s*\(?\s*("[^"]*"|'[^']*')`),
		"perl":   regexp.MustCompile(`\b(?:unlink|rmdir|rmtree|remove_tree)\s*\(?\s*("[^"]*"|'[^']*')`),
		"php":    regexp.MustCompile(`\b(?:unlink|rmdir)\s*\(\s*("[^"]*"|'[^']*')`),
		"lua":    regexp.MustCompile(`os\.remove\s*\(\s*("[^"]*"|'[^']*')`),
	}
	scriptWrites = regexp.MustCompile(`\b(?:open|fopen|io\.open|codecs\.open)\s*\([^)]*,\s*(?:mode\s*=\s*)?[rbu]?['"][^'"]*[wax+]|\bopen\s*\(\s*\w+\s*,\s*['"](?:>|>>|\+<|\+>)|\bopen\s*\(\s*\w+\s*,\s*['"]?\s*>|\bcreateWriteStream\s*\(|\btruncate\s*\(|\bwrite(?:_text|_bytes|File|FileSync|Sync)?\s*\(|\bappendFile(?:Sync)?\s*\(|File\.(?:write|new)|File\.open\s*\([^)]*,\s*['"][wa]|IO\.write|file_put_contents|\bsysopen\b|copyfile|shutil\.(?:copy|move)|\brename(?:Sync)?\s*\(|\bsymlink`)
	stringLits   = regexp.MustCompile(`"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'`)
	tempHint     = regexp.MustCompile(`tempfile|mkdtemp|TemporaryDirectory|gettempdir|os\.tmpdir\(|Dir\.mktmpdir|Dir\.tmpdir|File::Temp|sys_get_temp_dir`)
)

func unquoteLit(s string) string {
	if len(s) >= 2 {
		s = s[1 : len(s)-1]
	}
	return strings.NewReplacer(`\"`, `"`, `\'`, `'`, `\\`, `\`, `\n`, "\n").Replace(s)
}

// listToCommand turns ['rm', '-rf', '/x'] into rm -rf /x.
func listToCommand(s string) string {
	inner := strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
	var parts []string
	for _, m := range regexp.MustCompile(`"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'`).FindAllString(inner, -1) {
		v := unquoteLit(m)
		if strings.ContainsAny(v, " \t") {
			v = "'" + v + "'"
		}
		parts = append(parts, v)
	}
	return strings.Join(parts, " ")
}

func tempPath(p string) bool {
	for _, t := range []string{"/tmp/", "/var/tmp/", "$TMPDIR/", "${TMPDIR}/"} {
		if strings.HasPrefix(p, t) && !strings.Contains(p, "..") {
			return true
		}
	}
	return false
}

// protectedPath: a root, home, or system path.
func protectedPath(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" || p == "/" || p == "~" || p == "~/" || p == "." || p == ".." || p == "*" || strings.HasPrefix(p, "$HOME") || strings.HasPrefix(p, "${HOME}") {
		return true
	}
	if strings.HasPrefix(p, "~/") && strings.Count(strings.Trim(p, "/"), "/") <= 1 {
		return true
	}
	for _, d := range []string{"/etc", "/usr", "/bin", "/sbin", "/boot", "/lib", "/lib64", "/var", "/home", "/Users", "/root", "/opt", "/sys", "/proc", "/dev", "C:\\", "C:/"} {
		if p == d || strings.HasPrefix(p, d+"/") || strings.HasPrefix(p, d) && strings.HasSuffix(d, "\\") {
			if !tempPath(p) {
				return true
			}
		}
	}
	return false
}

func (c *evalCtx) script(lang, code string, depth int) Result {
	if re := shellCalls[lang]; re != nil {
		for _, m := range re.FindAllStringSubmatch(code, -1) {
			lit := m[1]
			cmd := ""
			if strings.HasPrefix(lit, "[") {
				cmd = listToCommand(lit)
			} else {
				cmd = unquoteLit(lit)
			}
			if r := c.eval(cmd, Posix, depth+1); r.Decision == Denied {
				return r
			}
		}
	}
	if re := backticks[lang]; re != nil {
		for _, m := range re.FindAllStringSubmatch(code, -1) {
			if r := c.eval(m[1], Posix, depth+1); r.Decision == Denied {
				return r
			}
		}
	}
	if re := dynamicShell[lang]; re != nil && re.MatchString(code) {
		c.unsure("an inline " + lang + " script runs a shell command the guard can't see")
	}
	// a credential file or .git internals named in a script that writes files
	if scriptWrites.MatchString(code) {
		for _, lit := range stringLits.FindAllString(code, -1) {
			if r, ok := c.writeTarget(unquoteLit(lit)); ok {
				return r
			}
		}
	}
	hasTemp := tempHint.MatchString(code)
	if re := deleteCalls[lang]; re != nil {
		for _, m := range re.FindAllStringSubmatch(code, -1) {
			if t := unquoteLit(m[1]); protectedPath(t) {
				return inlineFinding("inline."+lang+".delete-protected-path", "an inline "+lang+" script deletes "+t)
			}
		}
	}
	for _, r := range recursiveDeletes[lang] {
		loc := r.re.FindStringIndex(code)
		if loc == nil {
			continue
		}
		// as in DCG, even a literal temp path is blocked (it can be the temp root, or
		// traverse out); only a directory the script got from the tempfile module is fine
		rest := code[loc[1]:]
		lit := regexp.MustCompile(`^\s*\(\s*(?:path\s*=\s*)?(?:[rbuf]{0,2})("[^"]*"|'[^']*')\s*[,)]`).FindStringSubmatch(rest)
		if lit == nil && hasTemp {
			continue
		}
		// a literal path inside a temp directory (not the directory itself, no traversal out)
		if lit != nil && tempTarget(unquoteLit(lit[1])) {
			continue
		}
		if r.name == "python.shutil-rmtree" && !strings.Contains(code, "shutil") {
			continue // some other module's rmtree
		}
		return inlineFinding("inline."+r.name, r.reason+" (in an inline script)")
	}
	return allow
}

func inlineFinding(rule, reason string) Result {
	return Result{Decision: Denied, Pack: "guard", Rule: rule, Severity: "high", Reason: reason}
}

var awkSystem = regexp.MustCompile(`system\s*\(\s*"((?:[^"\\]|\\.)*)"|\|\s*"((?:[^"\\]|\\.)*)"|"((?:[^"\\]|\\.)*)"\s*\|\s*getline`)

func (c *evalCtx) awkProgram(prog string, depth int) Result {
	for _, m := range awkSystem.FindAllStringSubmatch(prog, -1) {
		cmd := m[1] + m[2] + m[3]
		if r := c.eval(unquoteLit(`"`+cmd+`"`), Posix, depth+1); r.Decision == Denied {
			return r
		}
	}
	if strings.Contains(prog, "system(") && !awkSystem.MatchString(prog) {
		c.unsure("an awk program runs a shell command the guard can't see")
	}
	return allow
}
