package guard

import (
	"regexp"
	"strings"
)

// cmdInfo is a segment with its command resolved: wrappers (sudo, env, timeout, ...) and
// leading assignments stripped, and the command word reduced to a bare name.
type cmdInfo struct {
	seg        *segment
	cmd        string // the whole command text
	d          Dialect
	assigns    []word            // leading NAME=value words
	args       []word            // the command word and its arguments
	name       string            // the command name: no path, no .exe/.cmd/.bat/.com
	assignOnly bool              // nothing but assignments
	envSplit   []word            // env -S strings, run as commands
	noCommand  bool              // a wrapper that runs nothing (command -v, sudo -e, ...)
	viaXargs   bool              // run by xargs: its targets come from standard input
	cwd        string            // the working directory, when a static cd earlier in the command set it
	psVars     map[string]string // PowerShell: the variables psAssign knew before this statement
}

const (
	viewAsWritten = iota // the command name normalized, arguments as written
	viewArgv             // the same without redirections
	viewFolded           // the command name lower-cased
)

func assignment(w word) (string, string, bool) {
	eq := strings.IndexByte(w.raw, '=')
	if eq <= 0 {
		return "", "", false
	}
	for i := 0; i < eq; i++ {
		c := w.raw[i]
		if !(isNameChar(c)) || (i == 0 && c >= '0' && c <= '9') {
			return "", "", false
		}
	}
	k := w.raw[:eq]
	v := strings.TrimPrefix(w.val, k+"=")
	return k, v, true
}

// baseName strips a path and an executable suffix.
func baseName(s string) string {
	if i := strings.LastIndexAny(s, `/\`); i >= 0 {
		s = s[i+1:]
	}
	l := strings.ToLower(s)
	for _, ext := range []string{".exe", ".cmd", ".bat", ".com"} {
		if strings.HasSuffix(l, ext) && len(s) > len(ext) {
			return s[:len(s)-len(ext)]
		}
	}
	return s
}

// wrapper option grammars: letters that take an argument, long options that take one.
type wrapSpec struct {
	short   string
	long    []string
	special func(ws []word, i int, info *cmdInfo) (int, bool) // returns the next index; false: no command
}

var posixWrappers = map[string]wrapSpec{
	"sudo":    {short: "ugCDhprtTU", long: []string{"--user", "--group", "--chdir", "--host", "--prompt", "--role", "--type", "--other-user", "--close-from", "--command-timeout"}},
	"doas":    {short: "uC"},
	"pkexec":  {long: []string{"--user"}},
	"run0":    {long: []string{"--user", "--unit", "--property", "--description", "--slice", "--chdir", "--setenv", "--nice"}},
	"nohup":   {},
	"setsid":  {},
	"builtin": {},
	"exec":    {short: "a"},
	"nice":    {short: "n", long: []string{"--adjustment"}},
	"ionice":  {short: "cnp"},
	"stdbuf":  {short: "ioe", long: []string{"--input", "--output", "--error"}},
	"time":    {short: "fo", long: []string{"--format", "--output"}},
	"busybox": {},
	"xargs":   {short: "IiLlnPsdEa", long: []string{"--max-args", "--max-procs", "--max-lines", "--max-chars", "--delimiter", "--eof", "--arg-file", "--replace", "--process-slot-var"}},
	"npx":     {short: "p", long: []string{"--package", "--call"}},
	"bunx":    {short: "p", long: []string{"--package"}},
	"pnpx":    {},
	"command": {special: func(ws []word, i int, info *cmdInfo) (int, bool) {
		for i < len(ws) && strings.HasPrefix(ws[i].val, "-") {
			if strings.ContainsAny(ws[i].val, "vV") {
				return i, false
			}
			i++
			if ws[i-1].val == "--" {
				break
			}
		}
		return i, true
	}},
	"env": {special: func(ws []word, i int, info *cmdInfo) (int, bool) {
		for i < len(ws) {
			v := ws[i].val
			switch {
			case v == "--":
				return i + 1, true
			case v == "-u" || v == "-C" || v == "--unset" || v == "--chdir":
				i += 2
			case v == "-S" || v == "--split-string":
				if i+1 < len(ws) {
					info.envSplit = append(info.envSplit, ws[i+1])
				}
				return len(ws), true
			case strings.HasPrefix(v, "-S") || strings.HasPrefix(v, "--split-string="):
				w := ws[i]
				w.val = strings.TrimPrefix(strings.TrimPrefix(v, "--split-string="), "-S")
				info.envSplit = append(info.envSplit, w)
				return len(ws), true
			case strings.HasPrefix(v, "-"):
				i++
			default:
				if _, _, ok := assignment(ws[i]); ok {
					info.assigns = append(info.assigns, ws[i])
					i++
					continue
				}
				return i, true
			}
		}
		return i, true
	}},
	"timeout": {short: "sk", long: []string{"--signal", "--kill-after"}, special: func(ws []word, i int, info *cmdInfo) (int, bool) {
		i = skipOpts(ws, i, "sk", []string{"--signal", "--kill-after"})
		return i + 1, true // the duration
	}},
	"chrt": {special: func(ws []word, i int, info *cmdInfo) (int, bool) {
		for i < len(ws) && strings.HasPrefix(ws[i].val, "-") {
			if ws[i].val == "-p" || ws[i].val == "--pid" {
				return i, false
			}
			i++
		}
		return i + 1, true // the priority
	}},
	"taskset": {special: func(ws []word, i int, info *cmdInfo) (int, bool) {
		for i < len(ws) && strings.HasPrefix(ws[i].val, "-") {
			if strings.Contains(ws[i].val, "p") {
				return i, false
			}
			i++
		}
		return i + 1, true // the mask or list
	}},
	"mise": {special: func(ws []word, i int, info *cmdInfo) (int, bool) {
		if i < len(ws) && (ws[i].val == "exec" || ws[i].val == "x") {
			for j := i; j < len(ws); j++ {
				if ws[j].val == "--" {
					return j + 1, true
				}
			}
		}
		return i - 1, true // not a wrapper use: mise itself is the command
	}},
}

var reservedWords = map[string]bool{"!": true, "{": true, "then": true, "do": true, "else": true, "elif": true, "if": true, "while": true, "until": true}

func skipOpts(ws []word, i int, short string, long []string) int {
	i = skipOptsRaw(ws, i, short, long)
	if i > len(ws) {
		return len(ws)
	}
	return i
}

func skipOptsRaw(ws []word, i int, short string, long []string) int {
	for i < len(ws) {
		v := ws[i].val
		if v == "--" {
			return i + 1
		}
		if !strings.HasPrefix(v, "-") || v == "-" {
			return i
		}
		if strings.HasPrefix(v, "--") {
			takes := false
			for _, l := range long {
				if v == l {
					takes = true
				}
			}
			i++
			if takes {
				i++
			}
			continue
		}
		// a cluster: the first letter that takes an argument takes the rest, or the next word
		i++
		for k := 1; k < len(v); k++ {
			if strings.IndexByte(short, v[k]) >= 0 {
				if k == len(v)-1 {
					i++
				}
				break
			}
		}
	}
	return i
}

func resolve(seg *segment, d Dialect, vars map[string]string, text string) *cmdInfo {
	info := &cmdInfo{seg: seg, d: d, cmd: text}
	ws := seg.words
	i := 0
	if d == Posix && len(vars) > 0 {
		for k := range ws {
			if ws[k].dynamic {
				expandVars(&ws[k], vars)
			}
		}
		for k := range seg.redirs {
			if seg.redirs[k].target.dynamic {
				expandVars(&seg.redirs[k].target, vars)
			}
		}
	}
	switch d {
	case Posix:
		for n := 0; n < 24 && i < len(ws); n++ {
			if _, _, ok := assignment(ws[i]); ok {
				info.assigns = append(info.assigns, ws[i])
				i++
				continue
			}
			name := strings.ToLower(baseName(ws[i].val))
			if reservedWords[ws[i].val] {
				i++
				continue
			}
			if ws[i].val == "time" && i+1 < len(ws) && ws[i+1].val == "-p" {
				i += 2
				continue
			}
			spec, ok := posixWrappers[name]
			if !ok {
				break
			}
			if name == "xargs" {
				info.viaXargs = true
			}
			if spec.special != nil {
				next, has := spec.special(ws, i+1, info)
				if !has {
					info.noCommand = true
					i = len(ws)
					break
				}
				if next == i {
					break
				}
				i = next
				continue
			}
			if name == "sudo" {
				for _, w := range ws[i+1:] {
					if w.val == "-e" || w.val == "--edit" || w.val == "-l" || w.val == "--list" || w.val == "-v" || w.val == "-k" || w.val == "-K" {
						info.noCommand = true
					}
					if !strings.HasPrefix(w.val, "-") {
						break
					}
				}
			}
			i = skipOpts(ws, i+1, spec.short, spec.long)
		}
	case PowerShell:
		for k := range seg.redirs {
			windowsTarget(&seg.redirs[k].target, d)
		}
		for i < len(ws) && (ws[i].val == "&" || ws[i].val == ".") {
			i++
		}
	case Cmd:
		for k := range seg.redirs {
			windowsTarget(&seg.redirs[k].target, d)
		}
		for i < len(ws) {
			v := strings.ToLower(ws[i].val)
			if v == "@" || v == "call" {
				i++
				continue
			}
			if strings.HasPrefix(v, "@") && len(v) > 1 {
				ws[i].val = ws[i].val[1:]
			}
			break
		}
	}
	if i >= len(ws) {
		info.assignOnly = len(info.assigns) > 0 && !info.noCommand && len(info.envSplit) == 0
		return info
	}
	info.args = ws[i:]
	v := ws[i].val
	if ws[i].dynamic && d == Posix {
		// straight-line variables: d=docker; $d system prune
		k := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(v, "${"), "$"), "}")
		if r, ok := vars[k]; ok {
			v = r
		}
	}
	info.name = baseName(v)
	if d != Posix && info.name != "" && (strings.HasPrefix(info.name, "&") || strings.HasPrefix(info.name, ".")) && len(info.name) > 1 && info.name[1] != '.' && info.name[1] != '/' && info.name[1] != '\\' {
		info.name = strings.TrimLeft(info.name, "&.")
	}
	return info
}

var plainVar = regexp.MustCompile(`\$(?:\{(?:[A-Za-z_][A-Za-z0-9_]*|[0-9])\}|[A-Za-z_][A-Za-z0-9_]*|[0-9])`)

// namedTarget rewrites a POSIX redirection target that the guard can't resolve, but whose
// file name it can see, so the rules judge the name: "$S/out.log", out/${p}_z.txt and
// fuzz$s.out each name a file whose name is written out, in a folder from an earlier
// command. Only variables the command itself never mentions except to expand them count
// (inherited reports whether it does): a variable the command assigns, reads, loops over or
// unsets is the command's own, and if the guard couldn't resolve it, it stays unknown. The rules then still catch what is named (.git/..., .bashrc, .ssh/,
// a root or home path written out), while a target that is wholly unknown stays dynamic and
// denied: "$F" alone, a substitution, a glob, ~, $HOME, an expansion with an operator
// (${x%y}), a variable as the last part ($d/$f), or a path that climbs (..). Each variable
// is replaced by the placeholder _VAR_ (D-9H1N's tuning, W-N438).
func namedTarget(w *word, known func(string) (bool, bool)) {
	v := w.val
	if !w.dynamic || strings.ContainsAny(v, "`*?[~\\\"'") || strings.Contains(v, "$(") {
		return
	}
	locs := plainVar.FindAllStringIndex(v, -1)
	if len(locs) == 0 || strings.Contains(plainVar.ReplaceAllString(v, ""), "$") {
		return
	}
	lastPlain := false
	for _, l := range locs {
		name := strings.Trim(v[l[0]+1:l[1]], "{}")
		ok, plain := known(name)
		if specialVars[name] || tempVars[name] || !ok {
			return
		}
		lastPlain = plain
	}
	tail := v[locs[len(locs)-1][1]:]
	if strings.Contains(tail, "/") {
		tail = tail[strings.LastIndex(tail, "/")+1:]
	} else if lastPlain {
		tail = "x" // the name ends in a loop variable over plain file names: it is a name
	}
	if strings.Trim(tail, ".") == "" {
		return // the file's own name is (partly) unknown at its end, or it is a folder
	}
	for _, part := range strings.Split(v, "/") {
		if part == ".." {
			return
		}
	}
	n := plainVar.ReplaceAllString(v, "_VAR_")
	w.val, w.raw, w.dynamic = n, n, false
	if strings.ContainsAny(n, " 	") {
		w.raw = "'" + n + "'"
	}
}

// the temp-directory variables: DCG holds that they can point anywhere unless the guard
// knows their value (Engine.TempEnv fills them in where it does)
var tempVars = map[string]bool{"TMPDIR": true, "TMP": true, "TEMP": true}

// knownVars returns, for a variable, whether namedTarget may treat it as a name it can't
// see but can bound, and whether its values are plain file names. A variable the command
// only ever expands came from an earlier command; one it assigns, reads, unsets or
// otherwise names (S=..., read S, ${S:=x}) is its own and stays unknown. The exception is a
// for loop over words written out that are plain names (no /, no .., no expansion), as in
// for f in a b c: the variable is one of those names.
func knownVars(p *parsed) func(string) (bool, bool) {
	cmd := []byte(p.text)
	plain := map[string]bool{}
	mixed := map[string]bool{}
	for _, s := range p.segments {
		ws := s.words
		if len(ws) < 3 || ws[0].val != "for" || ws[2].val != "in" {
			continue
		}
		name, ok := ws[1].val, true
		for _, w := range ws[3:] {
			if w.dynamic || strings.ContainsAny(w.val, "/\\~$`*?[") || strings.Trim(w.val, ".") == "" || strings.HasPrefix(w.val, "-") {
				ok = false
			}
		}
		if ok {
			plain[name] = true
			for k := ws[1].start; k < ws[1].end && k < len(cmd); k++ {
				cmd[k] = ' ' // this mention only names the loop's variable
			}
		} else {
			mixed[name] = true
		}
	}
	text := string(cmd)
	return func(name string) (bool, bool) {
		if mixed[name] {
			return false, false
		}
		for i := 0; ; {
			j := strings.Index(text[i:], name)
			if j < 0 {
				return true, plain[name]
			}
			j += i
			end := j + len(name)
			wordStart := j == 0 || !isNameChar(text[j-1])
			wordEnd := end >= len(text) || !isNameChar(text[end])
			if wordStart && wordEnd {
				expanded := j > 0 && text[j-1] == '$' || j > 1 && text[j-1] == '{' && text[j-2] == '$' && end < len(text) && text[end] == '}'
				if !expanded {
					return false, false
				}
			}
			i = end
		}
	}
}

// windowsTarget spells a PowerShell or cmd redirection target the way the rules read paths.
// The rules are written for POSIX shells, where a backslash escapes and $ expands; in
// PowerShell and cmd a backslash only separates directories, and PowerShell's $null is its
// null device. So 2>$null reads as 2>/dev/null and > out\x.log as > out/x.log, while a
// target that really expands ($p, $env:X, %X%, !X!, a subexpression) is left as written.
func windowsTarget(w *word, d Dialect) {
	switch {
	case w.raw == "":
	case d == PowerShell && strings.EqualFold(w.raw, "$null"):
		w.raw, w.val, w.dynamic = "/dev/null", "/dev/null", false
	case w.dynamic || strings.ContainsAny(w.val, "$`%!^"):
	default:
		p := strings.ReplaceAll(w.val, `\`, "/")
		w.val = p
		if strings.ContainsAny(p, " \t'\"") {
			p = "'" + strings.ReplaceAll(p, "'", "") + "'"
		}
		w.raw = p
	}
}

// expandVars fills in variables assigned earlier in the same command (D=/etc; rm "$D/x").
func expandVars(w *word, vars map[string]string) {
	sub := func(s string) string {
		var b strings.Builder
		for i := 0; i < len(s); i++ {
			if s[i] != '$' || i+1 >= len(s) {
				b.WriteByte(s[i])
				continue
			}
			j, name := i+1, ""
			if s[j] == '{' {
				end := strings.IndexByte(s[j:], '}')
				if end < 0 {
					b.WriteByte(s[i])
					continue
				}
				name = s[j+1 : j+end]
				j += end + 1
			} else {
				for j < len(s) && isNameChar(s[j]) {
					j++
				}
				name = s[i+1 : j]
			}
			v, ok := vars[name]
			if !ok || name == "" {
				b.WriteByte(s[i])
				continue
			}
			b.WriteString(v)
			i = j - 1
		}
		return b.String()
	}
	val, raw := sub(w.val), sub(w.raw)
	if strings.Contains(val, "/..") || strings.Contains(val, `\..`) {
		return // the path climbs out of what the variable named: leave it unresolved
	}
	w.val, w.raw = val, raw
	if !strings.ContainsAny(w.val, "$`") {
		w.dynamic = false
	}
}

func (info *cmdInfo) argVals() []string {
	var out []string
	for _, w := range info.args {
		out = append(out, w.val)
	}
	return out
}

// text builds the segment's text for pack matching in one of the views, with data
// arguments blanked so their words can't match rules.
func (info *cmdInfo) text(mode int) string {
	seg := info.seg
	if len(info.args) == 0 {
		if mode == viewArgv || info.assignOnly || info.noCommand {
			return "" // assignments store data; what they run is evaluated on its own
		}
		return strings.TrimSpace(info.gap(seg.start, seg.end))
	}
	name := info.name
	if mode == viewFolded {
		name = strings.ToLower(name)
	}
	masks := info.dataSpans()
	literal := strings.EqualFold(info.name, "find")
	var b strings.Builder
	b.WriteString(name)
	first := info.args[0]
	if mode == viewArgv {
		for _, w := range info.args[1:] {
			b.WriteByte(' ')
			b.WriteString(maskWord(w, masks, literal, info.d))
		}
		return b.String()
	}
	// the rest as written, from after the command word to the end of the segment
	pos := first.end
	var tail strings.Builder
	for _, w := range info.args[1:] {
		tail.WriteString(info.gap(pos, w.start))
		tail.WriteString(maskWord(w, masks, literal, info.d))
		pos = w.end
	}
	tail.WriteString(info.gap(pos, seg.end))
	b.WriteString(tail.String())
	// redirections written before the command word
	for _, r := range seg.redirs {
		if r.start < first.start {
			b.WriteString(" " + info.src(r.start, maxInt(r.target.end, r.start+len(r.op))))
		}
	}
	return strings.TrimRight(b.String(), " \t\r")
}

// gap is the command text between words, with here-string bodies blanked: a here-string
// is data unless a shell reads it, which launched() evaluates on its own.
func (info *cmdInfo) gap(a, b int) string {
	var out strings.Builder
	pos := a
	for _, r := range info.seg.redirs {
		t := r.target
		if t.end <= pos || t.start >= b || t.end <= t.start {
			continue
		}
		s, e := maxInt(t.start, pos), minInt(t.end, b)
		out.WriteString(info.src(pos, s))
		switch {
		case strings.TrimLeft(r.op, "0123456789") == "<<<":
			out.WriteString(strings.Repeat(" ", e-s))
		case t.raw != info.src(t.start, t.end):
			out.WriteString(t.raw) // with the variables expandVars filled in
		default:
			out.WriteString(info.src(s, e))
		}
		pos = e
	}
	out.WriteString(info.src(pos, b))
	return out.String()
}
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (info *cmdInfo) src(a, b int) string {
	t := info.cmd
	if a < 0 {
		a = 0
	}
	if b > len(t) {
		b = len(t)
	}
	if a >= b {
		return ""
	}
	return t[a:b]
}

func maskWord(w word, masks map[int]bool, literalArgs bool, d Dialect) string {
	if masks[w.start] {
		return strings.Repeat(" ", len(w.raw))
	}
	// a quoted or escaped option is read as the shell reads it: rm -r''f is rm -rf
	// (not for find, whose quoted words are patterns: -name '-delete')
	if w.quoted && !w.dynamic && !literalArgs && strings.HasPrefix(w.val, "-") && !strings.ContainsAny(w.val, " \t\n'\"") {
		return w.val
	}
	// a substitution inside a quoted word is evaluated as a command of its own (p.subs); in
	// the outer command it is only a value, so its text is blanked: "n=$(wc -l < f 2>&1)"
	// is no redirection of the outer command
	raw := w.raw
	if w.quoted && strings.Contains(raw, "$(") {
		b, ok := blankSubs(raw)
		if !ok {
			return raw
		}
		raw = b
	}
	// a separator inside quotes is data; rules that stop at separators must see past it (in
	// bash a backtick would run a command; in PowerShell it only escapes)
	if w.quoted && strings.ContainsAny(raw, ";&|<>()") && (d != Posix || !strings.Contains(raw, "`")) {
		return strings.Map(func(r rune) rune {
			if strings.ContainsRune(";&|<>()", r) {
				return '_'
			}
			return r
		}, raw)
	}
	return raw
}

// dataCommands are commands whose quoted arguments are only data.
var dataCommands = map[string]bool{
	"echo": true, "printf": true, "grep": true, "egrep": true, "fgrep": true, "rg": true, "ag": true,
	"ack": true, "jq": true, "yq": true, "write-host": true, "write-output": true, "write-error": true,
	"write-warning": true, "write-verbose": true, "write-information": true, "select-string": true,
	"sls": true, "findstr": true,
}

// flagData are options whose value is data (DCG's safe-string registry, in part).
var flagData = map[string]map[string]bool{
	"git":  {"-m": true, "--message": true, "--grep": true},
	"gh":   {"-t": true, "--title": true, "-b": true, "--body": true, "-m": true, "-S": true, "--search": true},
	"glab": {"-t": true, "--title": true, "-d": true, "--description": true, "-m": true, "--message": true},
	"grep": {"-e": true, "--regexp": true},
	"rg":   {"-e": true, "--regexp": true},
	"bd":   {"--description": true, "-d": true, "--title": true, "-t": true, "--notes": true},
	"br":   {"--description": true, "-d": true, "--title": true, "-t": true, "--notes": true},
}

// dataSpans returns the start offsets of argument words that are data.
func (info *cmdInfo) dataSpans() map[int]bool {
	m := map[int]bool{}
	name := strings.ToLower(info.name)
	runs := func(w word) bool { return strings.Contains(w.raw, "$(") || strings.Contains(w.raw, "`") }
	args := info.args[1:]
	switch {
	case name == "alias":
		// a definition stores text; DCG evaluates alias bodies only where they're used
		for _, w := range args {
			m[w.start] = true
		}
		return m
	case name == "parallel":
		// arguments after ::: are inputs to the command before them (with no command, the
		// inputs are the commands, evaluated in launched)
		after, hasCmd := false, false
		for _, w := range args {
			if w.val == ":::" || w.val == "::::" {
				after = true
				continue
			}
			if !after && !strings.HasPrefix(w.val, "-") {
				hasCmd = true
			}
			if after && hasCmd {
				m[w.start] = true
			}
		}
		return m
	case posixShells[name] || langOf(name) != "":
		// an inline program is evaluated on its own (launched); here it's data
		for j, w := range args {
			v := w.val
			if strings.HasPrefix(v, "-") && !strings.HasPrefix(v, "--") && strings.ContainsAny(v[1:], "ceEpr") && j+1 < len(args) {
				m[args[j+1].start] = true
				break
			}
			if v == "--eval" || v == "--print" {
				if j+1 < len(args) {
					m[args[j+1].start] = true
				}
				break
			}
		}
		return m
	}
	if dataCommands[name] {
		for _, w := range info.args[1:] {
			if (w.quoted || name == "echo" || name == "printf" || strings.HasPrefix(name, "write-")) && !runs(w) {
				m[w.start] = true
			}
		}
		return m
	}
	flags := flagData[name]
	if flags == nil {
		return m
	}
	for j := 0; j < len(args); j++ {
		v := args[j].val
		if eq := strings.IndexByte(v, '='); eq > 0 && flags[v[:eq]] && !runs(args[j]) {
			m[args[j].start] = true
			continue
		}
		if flags[v] && j+1 < len(args) && !runs(args[j+1]) {
			m[args[j+1].start] = true
			j++
		}
	}
	return m
}

// blankSubs replaces the body of each $(...) in a word with underscores, keeping "$(" and
// ")" so the word still reads as dynamic; false if a body doesn't close.
func blankSubs(raw string) (string, bool) {
	b := []byte(raw)
	for i := 0; i+1 < len(b); i++ {
		if b[i] != '$' || b[i+1] != '(' {
			continue
		}
		depth, j := 0, i+1
		for ; j < len(b); j++ {
			if b[j] == '(' {
				depth++
			} else if b[j] == ')' {
				depth--
				if depth == 0 {
					break
				}
			}
		}
		if j >= len(b) {
			return raw, false
		}
		for k := i + 2; k < j; k++ {
			b[k] = '_'
		}
		i = j
	}
	return string(b), true
}
