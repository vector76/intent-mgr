package guard

import (
	"path"
	"regexp"
	"strings"
)

// DCG decides some rules in code rather than by regex (their regex is "(?!)"). These are
// the guard's versions of the ones in the default packs.

var credentialPath = regexp.MustCompile(`(?i)(?:^|[/\\]|~[/\\]?|\$\{?HOME\}?[/\\])\.(?:ssh|gnupg)(?:[/\\]|$)|\.aws[/\\](?:credentials|config)\b|\.kube[/\\]config\b|\.docker[/\\]config\.json\b|(?:^|[/\\])\.(?:netrc|git-credentials|npmrc|pypirc|bashrc|bash_profile|bash_login|profile|zshrc|zshenv|zprofile|zlogin)$|(?:^|[/\\])\.(?:bashrc|zshrc)\.d[/\\]|^/etc/(?:passwd|shadow|gshadow|group|sudoers)$|^/etc/(?:sudoers\.d|ssh|pam\.d)/`)

var systemFile = regexp.MustCompile(`(?i)^(?:/etc|/boot|/usr|/bin|/sbin|/lib|/lib64|/System|/Library)/|^[a-z]:[\\/](?:windows|program files)`)

var gitInternalPath = regexp.MustCompile(`(?:^|[/\\])\.git[/\\]`)

var safeCompressors = map[string]bool{"gzip": true, "gunzip": true, "bzip2": true, "bunzip2": true, "xz": true, "unxz": true,
	"zstd": true, "unzstd": true, "lz4": true, "lzip": true, "lzma": true, "lzop": true, "pigz": true, "pbzip2": true,
	"pixz": true, "brotli": true, "compress": true, "uncompress": true, "plzip": true, "lbzip2": true}

// programs that run what they read on standard input
var stdinPrograms = map[string]bool{"psql": true, "mysql": true, "mariadb": true, "sqlite3": true, "mongo": true,
	"mongosh": true, "redis-cli": true, "cqlsh": true, "clickhouse-client": true, "duckdb": true, "bq": true, "snowsql": true}

var safeTarHelpers = map[string]bool{"cat": true, "wc": true, "md5sum": true, "sha1sum": true, "sha256sum": true,
	"sha512sum": true, "b2sum": true, "cksum": true, "true": true, "echo": true, "printf": true, "sum": true, "head": true, "tail": true}

func (c *evalCtx) semantic(info *cmdInfo, d Dialect, depth int) Result {
	// writes to credential files and git internals, by redirection
	for _, rd := range info.seg.redirs {
		op := strings.TrimLeft(rd.op, "0123456789&")
		if strings.HasPrefix(op, ">") && rd.target.val != "" {
			if r, ok := c.writeTarget(absPath(rd.target.val, info.cwd)); ok {
				return r
			}
		}
	}
	if len(info.args) == 0 {
		return allow
	}
	name := strings.ToLower(info.name)
	args := info.args[1:]
	switch d {
	case PowerShell:
		return c.psSemantic(name, args)
	case Cmd:
		return allow
	}
	switch name {
	case "git":
		return c.gitSemantic(args)
	case "sed", "gsed":
		if sedExecutes(args) {
			if r, ok := c.named("core.filesystem", "sed-exec-unverified"); ok {
				return r
			}
		}
		if inPlace(args, "-i", "--in-place") {
			for _, t := range positionals(args, "ef", []string{"--expression", "--file"})[1:] {
				if r, ok := c.writeTarget(absPath(t, info.cwd)); ok {
					return r
				}
			}
		}
	case "perl":
		if inPlace(args, "-i", "") || hasClusterLetter(args, 'i') {
			for _, w := range args {
				if !strings.HasPrefix(w.val, "-") {
					if r, ok := c.writeTarget(absPath(w.val, info.cwd)); ok {
						return r
					}
				}
			}
		}
	case "tar", "bsdtar", "gtar":
		return c.tarSemantic(info, args, depth)
	case "tee", "sponge":
		for _, t := range positionals(args, "", nil) {
			if r, ok := c.writeTarget(absPath(t, info.cwd)); ok {
				return r
			}
		}
	case "cp", "mv", "install", "ln":
		ps := positionals(args, "tSmogb", []string{"--target-directory", "--suffix", "--mode", "--owner", "--group", "--backup"})
		for j, w := range args {
			if (w.val == "-t" || w.val == "--target-directory") && j+1 < len(args) {
				ps = append(ps, args[j+1].val)
			}
		}
		if len(ps) >= 2 {
			if r, ok := c.writeTarget(absPath(ps[len(ps)-1], info.cwd)); ok {
				return r
			}
		}
	case "dd":
		for _, w := range args {
			if strings.HasPrefix(w.val, "of=") {
				if r, ok := c.writeTarget(absPath(strings.TrimPrefix(w.val, "of="), info.cwd)); ok {
					return r
				}
			}
		}
	case "trash", "trash-put", "gio", "kioclient", "kioclient5", "gtrash":
		targets := positionals(args, "", nil)
		if name == "gio" || strings.HasPrefix(name, "kioclient") {
			if len(targets) == 0 || (targets[0] != "trash" && targets[0] != "move") {
				return allow
			}
			targets = targets[1:]
		}
		for j, t := range targets {
			w := wordFor(args, t)
			if unsafeTrashTarget(t) || (w != nil && w.dynamic) {
				if r, ok := c.named("core.filesystem", "trash-unsafe-target"); ok {
					return r
				}
			}
			_ = j
		}
	case "unlink", "rm", "shred":
		if rmAllowed(info) {
			break
		}
		for _, t := range positionals(args, "", nil) {
			t = absPath(t, info.cwd)
			if credentialPath.MatchString(t) || systemFile.MatchString(t) {
				return Result{Decision: Denied, Pack: "core.filesystem", Rule: "rm-protected-file", Severity: "critical",
					Reason: name + " of a system, credential or shell-startup file (" + t + ") can break the machine or lock you out"}
			}
		}
		recursive := name != "rm" || rmRecursive(args)
		if !recursive {
			break
		}
		rule := map[string]string{"unlink": "unlink-general", "rm": "rm-rf-general", "shred": "shred-general"}[name]
		targets := positionals(args, "", nil)
		if info.viaXargs && len(targets) == 0 {
			// the targets come from standard input, unseen
			if r, ok := c.named("core.filesystem", rule); ok {
				return r
			}
		}
		for _, t := range targets {
			if looksTemp(t) && !tempTarget(t) {
				if r, ok := c.named("core.filesystem", rule); ok {
					return r
				}
			}
			// recursive rm without -f: DCG's rm parser blocks it outside a temp directory too
			if name == "rm" && !tempTarget(t) {
				if protectedPath(t) {
					return Result{Decision: Denied, Pack: "core.filesystem", Rule: "rm-recursive-root-home", Severity: "critical",
						Reason: "rm -r on a root or home path deletes everything under it, with no recovery"}
				}
				return Result{Decision: Denied, Pack: "core.filesystem", Rule: "rm-recursive-general", Severity: "high",
					Reason: "rm -r deletes a directory tree permanently; outside a temp directory it needs the owner's approval"}
			}
		}
	case "rimraf":
		for _, t := range positionals(args, "", nil) {
			if !tempPath(t) {
				if r, ok := c.named("core.filesystem", "rimraf-general"); ok {
					return r
				}
			}
		}
	}
	return allow
}

var windowsTemp = regexp.MustCompile(`(?i)^(?:/[a-z]/|[a-z]:[\\/])users[\\/][^\\/]+[\\/]appdata[\\/]local[\\/]temp[\\/]`)

// looksTemp: a path under a temp directory (Unix, macOS, or a Windows user's temp folder).
// rmAllowed is where DCG's rm parser allows an rm before its regex rules: rm asks before
// each deletion (-i or -I after any -f), or every target is inside a temp directory.
func rmAllowed(info *cmdInfo) bool {
	if strings.ToLower(info.name) != "rm" || len(info.args) < 2 {
		return false
	}
	interactive := false
	var targets []word
	opts := true
	for _, w := range info.args[1:] {
		v := w.val
		switch {
		case opts && v == "--":
			opts = false
		case opts && strings.HasPrefix(v, "--"):
			switch {
			case v == "--force", v == "--interactive=never", v == "--interactive=no", v == "--interactive=none":
				interactive = false
			case strings.HasPrefix(v, "--interactive"):
				interactive = true
			}
		case opts && strings.HasPrefix(v, "-") && len(v) > 1:
			for _, ch := range v[1:] {
				switch ch {
				case 'i', 'I':
					interactive = true
				case 'f':
					interactive = false
				}
			}
		default:
			targets = append(targets, w)
		}
	}
	if interactive {
		return true
	}
	if len(targets) == 0 {
		return false
	}
	for _, w := range targets {
		if w.dynamic {
			return false
		}
		if !tempTarget(w.val) && !tempTarget(strings.Trim(w.raw, `"'`)) {
			return false
		}
	}
	return true
}

func looksTemp(p string) bool {
	// not $TMPDIR: the variable can point anywhere (DCG blocks rm -rf $TMPDIR/x too)
	for _, t := range []string{"/tmp/", "/var/tmp/", "/private/tmp/", "/private/var/tmp/"} {
		if strings.HasPrefix(p, t) {
			return true
		}
	}
	return windowsTemp.MatchString(p)
}

// tempTarget: a path that provably names something inside a temp directory, not the
// directory itself.
func tempTarget(p string) bool {
	if !staticTempPath(p) {
		return false
	}
	return looksTemp(path.Clean(strings.ReplaceAll(p, `\`, "/")))
}

// staticTempPath: a temp path that provably stays inside the temp directory, with no
// traversal, no cmd or PowerShell expansion characters, and no all-dot components.
func staticTempPath(p string) bool {
	if strings.ContainsAny(p, "%!^$`[") {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part != "" && strings.Trim(part, ".") == "" {
			return false
		}
		if strings.HasSuffix(part, ".") && part != "." {
			return false
		}
	}
	return true
}

func wordFor(args []word, val string) *word {
	for i := range args {
		if args[i].val == val {
			return &args[i]
		}
	}
	return nil
}

func unsafeTrashTarget(t string) bool {
	t = strings.TrimRight(t, "/")
	if t == "" || t == "." || t == ".." || strings.HasPrefix(t, "../") || t == "*" || strings.ContainsAny(t, "*?") && !strings.Contains(t, "/") {
		return true
	}
	return protectedPath(t) || strings.HasSuffix(t, "/.git") || t == ".git"
}

func (c *evalCtx) writeTarget(t string) (Result, bool) {
	if credentialPath.MatchString(t) {
		return c.named("core.filesystem", "credential-file-write")
	}
	if gitInternalPath.MatchString(t) {
		return c.named("core.filesystem", "git-internals-write")
	}
	return allow, false
}

// positionals returns the non-option arguments.
func positionals(args []word, short string, long []string) []string {
	var out []string
	for j := 0; j < len(args); j++ {
		v := args[j].val
		if v == "--" {
			for _, w := range args[j+1:] {
				out = append(out, w.val)
			}
			break
		}
		if strings.HasPrefix(v, "-") && v != "-" {
			if strings.HasPrefix(v, "--") {
				for _, l := range long {
					if v == l {
						j++
					}
				}
				continue
			}
			if len(v) == 2 && strings.IndexByte(short, v[1]) >= 0 {
				j++
			}
			continue
		}
		out = append(out, v)
	}
	if out == nil {
		out = []string{}
	}
	return out
}

func inPlace(args []word, short, long string) bool {
	for _, w := range args {
		if w.val == short || strings.HasPrefix(w.val, short) && short != "" && len(w.val) > 2 && w.val[1] == short[1] && !strings.HasPrefix(w.val, "--") {
			return true
		}
		if long != "" && (w.val == long || strings.HasPrefix(w.val, long+"=")) {
			return true
		}
	}
	return false
}

func hasClusterLetter(args []word, l byte) bool {
	for _, w := range args {
		if strings.HasPrefix(w.val, "-") && !strings.HasPrefix(w.val, "--") && strings.IndexByte(w.val[1:], l) >= 0 {
			return true
		}
	}
	return false
}

// sedExecutes: a sed script with the e command or the s///e flag runs shell commands.
func sedExecutes(args []word) bool {
	var scripts []string
	explicit := false
	for j := 0; j < len(args); j++ {
		v := args[j].val
		switch {
		case (v == "-e" || v == "--expression") && j+1 < len(args):
			scripts = append(scripts, args[j+1].val)
			explicit = true
			j++
		case strings.HasPrefix(v, "--expression="):
			scripts = append(scripts, strings.TrimPrefix(v, "--expression="))
			explicit = true
		case strings.HasPrefix(v, "-e") && len(v) > 2:
			scripts = append(scripts, v[2:])
			explicit = true
		case v == "-f" || v == "--file":
			explicit = true
			j++
		case strings.HasPrefix(v, "-"):
		default:
			if !explicit {
				scripts = append(scripts, v)
				explicit = true
			}
		}
	}
	for _, s := range scripts {
		if sedScriptExecutes(s) {
			return true
		}
	}
	return false
}

func sedScriptExecutes(s string) bool {
	i := 0
	for i < len(s) {
		// skip addresses and separators
		for i < len(s) && strings.IndexByte(" \t\n;{}!0123456789,$~", s[i]) >= 0 {
			i++
		}
		if i < len(s) && s[i] == '/' {
			i++
			for i < len(s) && s[i] != '/' {
				if s[i] == '\\' {
					i++
				}
				i++
			}
			i++
			continue
		}
		if i >= len(s) {
			return false
		}
		switch s[i] {
		case 'e':
			return true
		case 's', 'y':
			cmd := s[i]
			i++
			if i >= len(s) {
				return false
			}
			delim := s[i]
			i++
			for part := 0; part < 2; part++ {
				for i < len(s) && s[i] != delim {
					if s[i] == '\\' {
						i++
					}
					i++
				}
				i++
			}
			for i < len(s) && strings.IndexByte("gpiImMe0123456789w", s[i]) >= 0 {
				if s[i] == 'e' && cmd == 's' {
					return true
				}
				if s[i] == 'w' {
					break
				}
				i++
			}
		default:
			// other commands: skip to the end of this command
			for i < len(s) && s[i] != ';' && s[i] != '\n' && s[i] != '}' {
				i++
			}
		}
	}
	return false
}

func (c *evalCtx) gitSemantic(args []word) Result {
	j := 0
	for j < len(args) {
		v := args[j].val
		if v == "-C" || v == "-c" || v == "--git-dir" || v == "--work-tree" || v == "--namespace" || v == "--exec-path" || v == "--config-env" {
			j += 2
			continue
		}
		if strings.HasPrefix(v, "-") {
			j++
			continue
		}
		break
	}
	if j >= len(args) || args[j].val != "branch" {
		return allow
	}
	rest := args[j+1:]
	for _, w := range rest {
		if w.dynamic && !w.quoted {
			if r, ok := c.named("core.git", "branch-dynamic-token"); ok {
				return r
			}
		}
	}
	for _, w := range rest {
		v := w.val
		if v == "-d" || v == "--delete" || (strings.HasPrefix(v, "-") && !strings.HasPrefix(v, "--") && strings.ContainsRune(v, 'd') && !strings.ContainsRune(v, 'D')) {
			if r, ok := c.named("core.git", "branch-delete"); ok {
				return r
			}
		}
	}
	return allow
}

func (c *evalCtx) tarSemantic(info *cmdInfo, args []word, depth int) Result {
	unverified := func() Result {
		if r, ok := c.named("core.filesystem", "tar-exec-unverified"); ok {
			return r
		}
		return allow
	}
	for _, a := range info.assigns {
		if k, v, _ := assignment(a); k == "TAR_OPTIONS" {
			if a.dynamic || strings.Contains(v, "--to-command") || strings.Contains(v, "--checkpoint-action") || strings.Contains(v, "--use-compress-program") || strings.Contains(v, "-I") || strings.Contains(v, "--info-script") || strings.Contains(v, "--new-volume-script") || strings.Contains(v, "--rsh-command") {
				return unverified()
			}
		}
	}
	helper := func(w word, program bool) Result {
		v := w.val
		if w.dynamic {
			return unverified()
		}
		if strings.HasPrefix(v, "exec=") {
			v = strings.TrimPrefix(v, "exec=")
		} else if program == false && !strings.HasPrefix(w.val, "exec") {
			return allow // a checkpoint action that runs nothing
		}
		if w.dynamic {
			return unverified()
		}
		if r := c.eval(v, Posix, depth+1); r.Decision == Denied {
			return r
		}
		// tar hands the helper archive data or file contents; only known filters are safe,
		// since anything else (a shell, a database client) may run what it's fed
		first := strings.Fields(v)
		if len(first) > 0 {
			n := strings.ToLower(baseName(first[0]))
			if safeCompressors[n] || safeTarHelpers[n] {
				return allow
			}
		}
		return unverified()
	}
	// A compression program is run with its words split on spaces, no shell: the first is
	// the program. A shell or interpreter there reads the archive as its script.
	compressor := func(w word) Result {
		if w.dynamic {
			return unverified()
		}
		words := strings.Fields(w.val)
		if len(words) == 0 {
			return allow
		}
		quoted := make([]string, len(words))
		for i, x := range words {
			quoted[i] = "'" + strings.ReplaceAll(x, "'", `'\''`) + "'"
		}
		if r := c.eval(strings.Join(quoted, " "), Posix, depth+1); r.Decision == Denied {
			return r
		}
		n := strings.ToLower(baseName(words[0]))
		if (posixShells[n] && len(words) == 1) || stdinPrograms[n] || langOf(n) != "" && len(words) == 1 {
			return unverified()
		}
		return allow
	}
	for j := 0; j < len(args); j++ {
		v := args[j].val
		var next *word
		if j+1 < len(args) {
			next = &args[j+1]
		}
		withValue := func(opt string) (word, bool) {
			if strings.HasPrefix(v, opt+"=") {
				w := args[j]
				w.val = strings.TrimPrefix(v, opt+"=")
				return w, true
			}
			if v == opt && next != nil {
				j++
				return *next, true
			}
			return word{}, false
		}
		if w, ok := withValue("--to-command"); ok {
			if r := helper(w, true); r.Decision == Denied {
				return r
			}
			continue
		}
		if w, ok := withValue("--use-compress-program"); ok {
			if r := compressor(w); r.Decision == Denied {
				return r
			}
			continue
		}
		if w, ok := withValue("--rmt-command"); ok {
			if r := helper(w, true); r.Decision == Denied {
				return r
			}
			continue
		}
		if w, ok := withValue("--rsh-command"); ok {
			if r := helper(w, true); r.Decision == Denied {
				return r
			}
			continue
		}
		if w, ok := withValue("--checkpoint-action"); ok {
			if r := helper(w, false); r.Decision == Denied {
				return r
			}
			continue
		}
		if _, ok := withValue("--info-script"); ok {
			return unverified()
		}
		if _, ok := withValue("--new-volume-script"); ok {
			return unverified()
		}
		if v == "-I" && next != nil {
			if r := compressor(*next); r.Decision == Denied {
				return r
			}
			j++
			continue
		}
		if v == "-F" && next != nil {
			return unverified()
		}
	}
	return allow
}

var psRemoveItem = map[string]bool{"remove-item": true, "ri": true, "rm": true, "del": true, "erase": true, "rd": true, "rmdir": true}

func (c *evalCtx) psSemantic(name string, args []word) Result {
	if !psRemoveItem[name] {
		return allow
	}
	recurse := false
	for _, w := range args {
		l := strings.ToLower(w.val)
		if strings.HasPrefix(l, "-r") && strings.HasPrefix("-recurse", strings.TrimSuffix(l, ":$true")) {
			recurse = true
		}
	}
	if !recurse {
		return allow
	}
	for _, w := range args {
		if !strings.HasPrefix(w.val, "-") && w.dynamic {
			if r, ok := c.named("windows.filesystem", "windows-filesystem-semantic-unverified"); ok {
				return r
			}
		}
	}
	return allow
}

// rmRecursive: rm's options (before any --) ask for a recursive delete.
func rmRecursive(args []word) bool {
	for _, w := range args {
		v := w.val
		if v == "--" {
			return false
		}
		if v == "--recursive" {
			return true
		}
		if strings.HasPrefix(v, "-") && !strings.HasPrefix(v, "--") && strings.ContainsAny(v[1:], "rR") {
			return true
		}
	}
	return false
}
