package guard

import (
	"encoding/base64"
	"strings"
	"unicode/utf16"
)

var posixShells = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true,
	"mksh": true, "ash": true, "fish": true, "csh": true, "tcsh": true, "yash": true, "posh": true}

var interpreters = map[string]string{"python": "python", "python2": "python", "python3": "python", "py": "python",
	"pypy": "python", "pypy3": "python", "node": "js", "nodejs": "js", "deno": "js", "bun": "js",
	"ruby": "ruby", "perl": "perl", "php": "php", "lua": "lua"}

func isPythonName(n string) bool {
	if strings.HasPrefix(n, "python") {
		rest := strings.TrimPrefix(n, "python")
		return strings.Trim(rest, "0123456789.") == ""
	}
	return false
}

func langOf(name string) string {
	n := strings.ToLower(name)
	if isPythonName(n) {
		return "python"
	}
	return interpreters[n]
}

// onlyExpansion reports whether a payload is nothing but an expansion ("$X", "$(curl ...)").
func onlyExpansion(w word) bool {
	v := strings.TrimSpace(w.val)
	if !w.dynamic || v == "" {
		return false
	}
	if strings.HasPrefix(v, "$(") && strings.HasSuffix(v, ")") {
		return true
	}
	if strings.HasPrefix(v, "`") && strings.HasSuffix(v, "`") {
		return true
	}
	if strings.HasPrefix(v, "$") && !strings.ContainsAny(v, " \t") {
		return true
	}
	return false
}

// launched evaluates the commands a segment runs: a shell's -c payload, eval, ssh's remote
// command, find -exec, powershell -Command and -EncodedCommand, cmd /c, here-documents
// and here-strings fed to a shell, text piped into a shell, and inline scripts.
func (c *evalCtx) launched(p *parsed, i int, info *cmdInfo, d Dialect, depth int) Result {
	for _, w := range info.envSplit {
		if r := c.payload(w, Posix, depth); r.Decision == Denied {
			return r
		}
	}
	if len(info.args) == 0 {
		return allow
	}
	name := strings.ToLower(info.name)
	args := info.args[1:]
	stdinLang := "" // what reads this segment's standard input as code: posix, powershell, cmd, or a script language
	switch {
	case posixShells[name]:
		stdinLang = "posix"
		for j := 0; j < len(args); j++ {
			v := args[j].val
			if v == "--" || v == "-" {
				break
			}
			if strings.HasPrefix(v, "--") {
				if v == "--rcfile" || v == "--init-file" {
					j++
				}
				continue
			}
			if strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+") {
				if strings.ContainsRune(v[1:], 'c') {
					stdinLang = ""
					k := j + 1
					for k < len(args) && (args[k].val == "--" || (strings.HasPrefix(args[k].val, "-") && len(args[k].val) > 1 && !strings.ContainsAny(args[k].val, " \t"))) {
						k++
					}
					if k < len(args) {
						return c.payload(args[k], Posix, depth)
					}
					return allow
				}
				if strings.ContainsAny(v[1:], "o") && j+1 < len(args) {
					j++ // -o option
				}
				continue
			}
			if len(v) > 2 && v[0] == '{' && v[len(v)-1] == '}' {
				continue // {fd}>file: a named file descriptor
			}
			if v == "/dev/stdin" || v == "/dev/fd/0" || v == "/proc/self/fd/0" {
				break // the script is standard input
			}
			stdinLang = "" // a script file: not something the guard can read
			break
		}
	case name == "eval" && d == Posix:
		return c.joined(args, Posix, depth)
	case name == "watch" && d == Posix:
		// watch runs its arguments, joined, with sh -c
		j := skipOpts(args, 0, "nq", []string{"--interval", "--equexit"})
		return c.joined(args[j:], Posix, depth)
	case name == "ssh":
		host := -1
		for j := 0; j < len(args); j++ {
			v := args[j].val
			if strings.HasPrefix(v, "-") && host < 0 {
				if v == "-o" && j+1 < len(args) {
					if r := c.sshOption(args[j+1], depth); r.Decision == Denied {
						return r
					}
				} else if strings.HasPrefix(v, "-o") {
					w := args[j]
					w.val = v[2:]
					if r := c.sshOption(w, depth); r.Decision == Denied {
						return r
					}
				}
				if len(v) == 2 && strings.IndexByte("bcDEeFIiJLlmOoPpQRSWw", v[1]) >= 0 {
					j++
				}
				continue
			}
			if host < 0 {
				host = j
				continue
			}
			// the remote command; a remote shell with no -c reads its commands from stdin
			if posixShells[strings.ToLower(baseName(v))] && !hasClusterLetter(args[j+1:], 'c') {
				break
			}
			return c.joined(args[j:], Posix, depth)
		}
		if host >= 0 {
			stdinLang = "posix"
		}
	case name == "su" || name == "runuser":
		for j, w := range args {
			if (w.val == "-c" || w.val == "--command") && j+1 < len(args) {
				return c.payload(args[j+1], Posix, depth)
			}
			if strings.HasPrefix(w.val, "--command=") {
				w.val = strings.TrimPrefix(w.val, "--command=")
				return c.payload(w, Posix, depth)
			}
		}
	case name == "flock":
		for j, w := range args {
			if (w.val == "-c" || w.val == "--command") && j+1 < len(args) {
				return c.payload(args[j+1], Posix, depth)
			}
		}
		// flock [opts] FILE cmd...
		j := skipOpts(args, 0, "wE", []string{"--timeout", "--conflict-exit-code"})
		if j+1 < len(args) {
			return c.joined(args[j+1:], Posix, depth)
		}
	case name == "find":
		for j := 0; j < len(args); j++ {
			v := args[j].val
			if v == "-exec" || v == "-execdir" || v == "-ok" || v == "-okdir" {
				k := j + 1
				for k < len(args) && args[k].val != ";" && args[k].val != "+" {
					k++
				}
				if c.findRemovesInProject(info, args, args[j+1:k], depth) {
					j = k
					continue
				}
				if r := c.joined(args[j+1:k], Posix, depth); r.Decision == Denied {
					return r
				}
				j = k
			}
		}
	case name == "powershell" || name == "pwsh":
		stdinLang = ""
		if len(args) == 0 {
			stdinLang = "powershell"
		}
		for j := 0; j < len(args); j++ {
			v := strings.ToLower(args[j].val)
			if !(strings.HasPrefix(v, "-") || strings.HasPrefix(v, "/")) {
				return c.joined(args[j:], PowerShell, depth)
			}
			if j == len(args)-1 && !strings.HasPrefix(strings.TrimLeft(v, "-/"), "c") && !strings.HasPrefix(strings.TrimLeft(v, "-/"), "e") && !strings.HasPrefix(strings.TrimLeft(v, "-/"), "f") {
				stdinLang = "powershell" // only flags: it reads commands from standard input
			}
			opt := strings.TrimLeft(v, "-/")
			switch {
			case opt == "":
				continue
			case strings.HasPrefix("command", opt) && opt != "co" && opt != "con" && opt != "conf" && opt != "config":
				if j+1 < len(args) && args[j+1].val == "-" {
					stdinLang = "powershell"
					break
				}
				return c.joined(args[j+1:], PowerShell, depth)
			case strings.HasPrefix("encodedcommand", opt) || opt == "ec":
				if j+1 >= len(args) {
					return allow
				}
				text, ok := decodeUTF16Base64(args[j+1].val)
				if !ok {
					c.unsure("an encoded PowerShell command can't be decoded")
					return allow
				}
				return c.eval(text, PowerShell, depth+1)
			case strings.HasPrefix("file", opt) && opt != "":
				return allow
			case strings.HasPrefix("executionpolicy", opt) || opt == "ep" || opt == "ex" || strings.HasPrefix("windowstyle", opt) ||
				strings.HasPrefix("configurationname", opt) || strings.HasPrefix("workingdirectory", opt) || opt == "wd" ||
				strings.HasPrefix("outputformat", opt) || opt == "of" || strings.HasPrefix("inputformat", opt) || opt == "if" ||
				strings.HasPrefix("settingsfile", opt) || strings.HasPrefix("version", opt) || strings.HasPrefix("psconsolefile", opt) ||
				strings.HasPrefix("encodedarguments", opt) || opt == "ea":
				j++
			}
		}
	case name == "docker" || name == "podman" || name == "nerdctl" || name == "kubectl" || name == "oc":
		if len(args) == 0 || args[0].val != "exec" {
			break
		}
		for j := 1; j < len(args); j++ {
			if posixShells[strings.ToLower(baseName(args[j].val))] {
				for k := j + 1; k < len(args); k++ {
					if strings.HasPrefix(args[k].val, "-") && strings.ContainsRune(args[k].val[1:], 'c') && k+1 < len(args) {
						return c.payload(args[k+1], Posix, depth)
					}
				}
				stdinLang = "posix"
				break
			}
			if args[j].val == "--" && j+1 < len(args) {
				if posixShells[strings.ToLower(baseName(args[j+1].val))] {
					continue
				}
				return c.joined(args[j+1:], Posix, depth)
			}
		}
	case name == "parallel":
		j := skipOpts(args, 0, "SjPXIaLn", []string{"--sshlogin", "--jobs", "--arg-file", "--colsep", "--delimiter", "--transfer-file", "--basefile", "--workdir"})
		rest := args[j:]
		var inputs []word
		for k, w := range rest {
			if w.val == ":::" || w.val == "::::" {
				inputs = rest[k+1:]
				rest = rest[:k]
				break
			}
		}
		if len(rest) > 0 {
			return c.joined(rest, Posix, depth)
		}
		if inputs != nil {
			for _, w := range inputs {
				if w.val == ":::" || w.val == "::::" {
					continue
				}
				if r := c.payload(w, Posix, depth); r.Decision == Denied {
					return r
				}
			}
			return allow
		}
		stdinLang = "posix" // each input line is a command
	case name == "cmd":
		stdinLang = "cmd"
		for j := 0; j < len(args); j++ {
			v := strings.ToLower(args[j].val)
			if v == "/c" || v == "/k" || v == "/r" || v == "//c" || v == "//k" {
				return c.cmdPayload(info, j+2, depth)
			}
			if (strings.HasPrefix(v, "/c") || strings.HasPrefix(v, "/k")) && len(v) > 2 && v[2] != ':' {
				w := args[j]
				w.val = args[j].val[2:]
				rest := append([]word{w}, args[j+1:]...)
				return c.joined(rest, Cmd, depth)
			}
			if !strings.HasPrefix(v, "/") {
				break
			}
		}
	case name == "start-process" || name == "saps" || name == "start" && d == PowerShell:
		file, list := "", ""
		for j := 0; j < len(args); j++ {
			v := strings.ToLower(args[j].val)
			switch {
			case strings.HasPrefix(v, "-f") && j+1 < len(args):
				file = args[j+1].val
				j++
			case (strings.HasPrefix(v, "-a") || v == "-args") && j+1 < len(args):
				list = args[j+1].val
				j++
			case strings.HasPrefix(v, "-"):
				if j+1 < len(args) && !strings.HasPrefix(args[j+1].val, "-") && (strings.HasPrefix(v, "-wo") || strings.HasPrefix(v, "-wi") || strings.HasPrefix(v, "-v") || strings.HasPrefix(v, "-redirect")) {
					j++
				}
			case file == "":
				file = args[j].val
			case list == "":
				list = args[j].val
			}
		}
		if file != "" {
			return c.eval(quoteIfSpaced(file)+" "+list, PowerShell, depth+1)
		}
	case name == "invoke-expression" || name == "iex":
		return c.joined(args, PowerShell, depth)
	case name == "awk" || name == "gawk" || name == "mawk" || name == "nawk":
		for j, w := range args {
			if (w.val == "-f" || w.val == "--file") && j+1 < len(args) && (args[j+1].val == "-" || args[j+1].val == "/dev/stdin") {
				stdinLang = "awk"
				break
			}
			if w.val == "-f" || w.val == "-v" || w.val == "-F" {
				continue
			}
			if !strings.HasPrefix(w.val, "-") {
				if r := c.awkProgram(w.val, depth); r.Decision == Denied {
					return r
				}
				break
			}
		}
	default:
		if lang := langOf(name); lang != "" {
			code, seen := inlineCode(name, args)
			if seen {
				return c.script(lang, code, depth)
			}
			if bunShell(name, args) != nil {
				return c.payload(*bunShell(name, args), Posix, depth)
			}
			if readsStdinScript(args) {
				stdinLang = lang
			}
		}
	}
	if d == PowerShell && (name == "powershell" || name == "pwsh") && stdinLang == "" {
		// powershell reading commands from a pipe: -Command -
	}
	if stdinLang == "" {
		return allow
	}
	// Here-documents and here-strings fed to it.
	seg := info.seg
	for _, rd := range seg.redirs {
		if op := strings.TrimLeft(rd.op, "0123456789"); op == "<" && rd.target.val != "" {
			c.unsure(info.name + " reads its commands from a file the guard can't see (" + rd.target.val + ")")
			return allow
		}
	}
	for _, h := range seg.heredocs {
		if r := c.stdinText(stdinLang, h.body, depth); r.Decision == Denied {
			return r
		}
	}
	for _, rd := range seg.redirs {
		if strings.TrimLeft(rd.op, "0123456789") == "<<<" {
			if r := c.stdinText(stdinLang, rd.target.val, depth); r.Decision == Denied {
				return r
			}
		}
	}
	// Text piped in from the previous segment.
	if i > 0 && (p.segments[i-1].sep == "|" || p.segments[i-1].sep == "|&") {
		k := i - 1
		prev := resolve(&p.segments[k], d, map[string]string{}, p.text)
		// tee passes its input on
		for k > 0 && strings.ToLower(prev.name) == "tee" && (p.segments[k-1].sep == "|" || p.segments[k-1].sep == "|&") {
			k--
			prev = resolve(&p.segments[k], d, map[string]string{}, p.text)
		}
		text, ok := producedText(prev)
		if !ok {
			c.unsure("text the guard can't see is piped into " + info.name)
			return allow
		}
		return c.stdinText(stdinLang, text, depth)
	}
	return allow
}

func quoteIfSpaced(s string) string {
	if strings.ContainsAny(s, " \t") {
		return "'" + s + "'"
	}
	return s
}

func (c *evalCtx) stdinText(lang, text string, depth int) Result {
	switch lang {
	case "posix":
		return c.eval(text, Posix, depth+1)
	case "powershell":
		return c.eval(text, PowerShell, depth+1)
	case "cmd":
		return c.eval(text, Cmd, depth+1)
	case "awk":
		return c.awkProgram(text, depth)
	}
	return c.script(lang, text, depth)
}

// producedText is what a pipeline's producer writes, when the guard can know it.
func producedText(prev *cmdInfo) (string, bool) {
	name := strings.ToLower(prev.name)
	switch name {
	case "echo", "write-output", "write-host":
		vals := prev.argVals()[1:]
		for len(vals) > 0 && name == "echo" && (vals[0] == "-e" || vals[0] == "-n" || vals[0] == "-E" || vals[0] == "-ne" || vals[0] == "-en") {
			vals = vals[1:]
		}
		return strings.Join(vals, " "), true
	case "printf":
		vals := prev.argVals()[1:]
		if len(vals) > 0 && vals[0] == "--" {
			vals = vals[1:]
		}
		out := strings.Join(vals, " ")
		out = strings.ReplaceAll(out, `\n`, "\n")
		return strings.ReplaceAll(out, "%s", ""), true
	case "cat":
		var b strings.Builder
		for _, h := range prev.seg.heredocs {
			b.WriteString(h.body)
		}
		for _, rd := range prev.seg.redirs {
			if strings.TrimLeft(rd.op, "0123456789") == "<<<" {
				b.WriteString(rd.target.val + "\n")
			}
		}
		if len(prev.args) == 1 && b.Len() > 0 {
			return b.String(), true
		}
		return "", false
	}
	if len(prev.args) == 0 && len(prev.seg.heredocs) > 0 {
		return prev.seg.heredocs[0].body, true
	}
	return "", false
}

// payload evaluates one word as a command.
func (c *evalCtx) payload(w word, d Dialect, depth int) Result {
	if onlyExpansion(w) {
		c.unsure("a shell runs a command made from an expansion the guard can't see (" + w.raw + ")")
		return allow
	}
	return c.eval(w.val, d, depth+1)
}

// joined evaluates several words as one command line.
func (c *evalCtx) joined(ws []word, d Dialect, depth int) Result {
	if len(ws) == 0 {
		return allow
	}
	if len(ws) == 1 {
		return c.payload(ws[0], d, depth)
	}
	parts := make([]string, len(ws))
	for i, w := range ws {
		parts[i] = w.val
		if strings.ContainsAny(w.val, " \t") && !strings.ContainsAny(w.val, "'\"") {
			parts[i] = "'" + w.val + "'"
		}
		if d != Posix && strings.ContainsAny(w.val, " \t") {
			parts[i] = `"` + w.val + `"`
		}
	}
	return c.eval(strings.Join(parts, " "), d, depth+1)
}

// cmdPayload evaluates cmd /c's command: the rest of the segment as written.
func (c *evalCtx) cmdPayload(info *cmdInfo, from int, depth int) Result {
	if from >= len(info.args) {
		return allow
	}
	text := info.src(info.args[from].start, info.seg.end)
	t := strings.TrimSpace(text)
	if len(t) >= 2 && t[0] == '"' && t[len(t)-1] == '"' {
		t = t[1 : len(t)-1]
	} else if len(t) >= 2 && t[0] == '\'' && t[len(t)-1] == '\'' && info.d == Posix {
		t = t[1 : len(t)-1]
	}
	return c.eval(t, Cmd, depth+1)
}

func (c *evalCtx) sshOption(w word, depth int) Result {
	v := w.val
	l := strings.ToLower(v)
	for _, k := range []string{"proxycommand=", "localcommand=", "remotecommand=", "knownhostscommand="} {
		if strings.HasPrefix(l, k) {
			return c.eval(v[len(k):], Posix, depth+1)
		}
	}
	return allow
}

func decodeUTF16Base64(s string) (string, bool) {
	s = strings.TrimSpace(s)
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		b, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
		if err != nil {
			return "", false
		}
	}
	if len(b)%2 == 1 {
		b = b[:len(b)-1]
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return string(utf16.Decode(u)), true
}

// inlineCode finds an interpreter's inline program (python -c, node -e, ruby -e, ...).
func inlineCode(name string, args []word) (string, bool) {
	n := strings.ToLower(name)
	var flags []string
	switch langOf(n) {
	case "python":
		flags = []string{"-c"}
	case "js":
		flags = []string{"-e", "--eval", "-p", "--print"}
		if n == "deno" && len(args) > 1 && args[0].val == "eval" {
			return args[1].val, true
		}
	case "ruby", "lua":
		flags = []string{"-e"}
	case "perl":
		flags = []string{"-e", "-E"}
	case "php":
		flags = []string{"-r"}
	}
	var code []string
	for j := 0; j < len(args); j++ {
		v := args[j].val
		for _, f := range flags {
			if v == f && j+1 < len(args) {
				code = append(code, args[j+1].val)
				j++
				break
			}
			if len(f) == 2 && strings.HasPrefix(v, f) && len(v) > 2 && !strings.HasPrefix(v, "--") {
				code = append(code, v[2:])
				break
			}
		}
		if len(code) > 0 && langOf(n) != "perl" {
			break
		}
	}
	return strings.Join(code, "\n"), len(code) > 0
}

// bunShell is `bun exec "<shell command>"`.
func bunShell(name string, args []word) *word {
	if strings.ToLower(name) == "bun" && len(args) > 1 && args[0].val == "exec" {
		return &args[1]
	}
	return nil
}

// readsStdinScript: an interpreter with no script argument, or "-", reads its program
// from standard input.
func readsStdinScript(args []word) bool {
	for _, w := range args {
		if w.val == "-" {
			return true
		}
		if !strings.HasPrefix(w.val, "-") {
			return false
		}
	}
	return true
}

// findRemovesInProject: find ... -exec rm -rf {} + that can only reach what is named, under
// start folders inside the project (or the project itself) or a temp directory, as in
// find . -name __pycache__ -type d -exec rm -rf {} +. The expression may only select by an
// exact name or *.ext, type, depth, emptiness or age, and prune; find must not follow
// symbolic links. Anything else is judged as the rm it runs (W-N438).
func (c *evalCtx) findRemovesInProject(info *cmdInfo, args, exec []word, depth int) bool {
	if depth != 0 || len(exec) < 2 || strings.ToLower(baseName(exec[0].val)) != "rm" {
		return false
	}
	for _, w := range exec[1:] {
		if w.val != "{}" && !strings.HasPrefix(w.val, "-") {
			return false
		}
		if w.dynamic {
			return false
		}
	}
	if exec[len(exec)-1].val != "{}" {
		return false
	}
	i := 0
	for i < len(args) && (args[i].val == "-P") {
		i++
	}
	var starts []word
	for ; i < len(args) && !strings.HasPrefix(args[i].val, "-") && args[i].val != "(" && args[i].val != "!"; i++ {
		starts = append(starts, args[i])
	}
	if len(starts) == 0 {
		starts = []word{{val: "."}}
	}
	named := false
	for ; i < len(args); i++ {
		v := args[i].val
		switch v {
		case "-exec", "-execdir":
			for i < len(args) && args[i].val != ";" && args[i].val != "+" {
				i++
			}
		case "-name", "-iname":
			if i+1 >= len(args) || !simpleFindName(args[i+1]) {
				return false
			}
			named = true
			i++
		case "-type", "-maxdepth", "-mindepth", "-mtime", "-mmin", "-newer":
			if i+1 >= len(args) || args[i+1].dynamic {
				return false
			}
			i++
		case "-prune", "-empty", "-print", "-a", "-and":
		default:
			return false
		}
	}
	if !named {
		return false
	}
	for _, s := range starts {
		if s.dynamic {
			return false
		}
		t := strings.ReplaceAll(s.val, `\`, "/")
		if t != "/" {
			t = strings.TrimRight(t, "/")
		}
		switch {
		case t == ".":
			if info.cwd != "" || c.project == "" {
				if !tempTarget(absPath("x", info.cwd)) {
					return false
				}
			}
		case c.insideProject(t, info.cwd), tempTarget(absPath(t, info.cwd)):
		case c.project != "" && sameDir(absPath(t, info.cwd), c.project, c.e.windows):
		default:
			return false
		}
	}
	return true
}

// simpleFindName: an exact name or *.ext, nothing that matches every file.
func simpleFindName(w word) bool {
	v := w.val
	if w.dynamic || v == "" || strings.ContainsAny(v, "/[]?") {
		return false
	}
	if strings.HasPrefix(v, "*.") {
		return !strings.ContainsAny(v[2:], "*") && len(v) > 2
	}
	return !strings.Contains(v, "*") && strings.Trim(v, ".") != ""
}

func sameDir(a, b string, fold bool) bool {
	if driveAbs.MatchString(a) {
		a = posixDrive(a)
	}
	a = strings.TrimRight(a, "/")
	if fold {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// findOnlyRemovesInProject: a find whose every -exec is an rm findRemovesInProject allows,
// so the filesystem pack's rm rules don't apply to its text either.
func (c *evalCtx) findOnlyRemovesInProject(info *cmdInfo, depth int) bool {
	if strings.ToLower(info.name) != "find" || len(info.args) < 2 {
		return false
	}
	args := info.args[1:]
	n := 0
	for j := 0; j < len(args); j++ {
		v := args[j].val
		if v == "-delete" || v == "-ok" || v == "-okdir" || v == "-fprint" || v == "-fprintf" || v == "-fls" {
			return false
		}
		if v == "-exec" || v == "-execdir" {
			k := j + 1
			for k < len(args) && args[k].val != ";" && args[k].val != "+" {
				k++
			}
			if !c.findRemovesInProject(info, args, args[j+1:k], depth) {
				return false
			}
			n++
			j = k
		}
	}
	return n > 0
}
