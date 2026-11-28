package guard

import (
	"path"
	"regexp"
	"strings"
)

// Extra readings of a POSIX command, each evaluated in full; deny wins (DCG's views).

var braceList = regexp.MustCompile(`\{([^{}\s'"$]*,[^{}\s'"$]*)\}`)

// braceView expands brace lists: {git,reset,--hard} is git reset --hard.
func braceView(cmd string) (string, bool) {
	if !braceList.MatchString(cmd) {
		return "", false
	}
	out := braceList.ReplaceAllStringFunc(cmd, func(m string) string {
		return strings.Join(strings.Split(m[1:len(m)-1], ","), " ")
	})
	return out, out != cmd
}

var literalSub = regexp.MustCompile("\\$\\((?:echo|printf)\\s+([^()$`;|&<>]*)\\)|`(?:echo|printf)\\s+([^`$;|&<>]*)`")

// literalView replaces substitutions that only print a literal with their output:
// g$(printf it) reset is git reset, "$(echo git)" reset is git reset.
func literalView(cmd string) (string, bool) {
	if !literalSub.MatchString(cmd) {
		return "", false
	}
	out := literalSub.ReplaceAllStringFunc(cmd, func(m string) string {
		sm := literalSub.FindStringSubmatch(m)
		v := strings.TrimSpace(sm[1] + sm[2])
		v = strings.TrimPrefix(strings.TrimPrefix(v, "-n "), "-e ")
		return strings.Trim(v, `'"`)
	})
	return out, out != cmd
}

// variables whose value bash runs as a command, or sources as a script
var execVars = map[string]bool{"PROMPT_COMMAND": true, "PS0": true, "PS1": true, "PS2": true, "PS4": true}
var sourcedVars = map[string]bool{"BASH_ENV": true, "ENV": true}

// execAssignments evaluates what assignments to bash's hook variables will run.
func (c *evalCtx) execAssignments(info *cmdInfo, p *parsed, depth int) Result {
	ws := info.assigns
	if info.assignOnly {
		ws = info.seg.words
	}
	for _, w := range ws {
		k, v, ok := assignment(w)
		if !ok {
			continue
		}
		switch {
		case k == "PROMPT_COMMAND":
			if r := c.eval(v, Posix, depth+1); r.Decision == Denied {
				return r
			}
		case execVars[k]:
			// prompts run their substitutions each time they're shown
			for _, sub := range bodySubs(v) {
				if r := c.eval(sub, Posix, depth+1); r.Decision == Denied {
					return r
				}
			}
		case sourcedVars[k]:
			body := strings.TrimSpace(v)
			if strings.HasPrefix(body, "<(") && strings.HasSuffix(body, ")") {
				inner := parsePosix(body[2 : len(body)-1])
				if len(inner.segments) == 1 {
					prev := resolve(&inner.segments[0], Posix, map[string]string{}, inner.text)
					if text, ok := producedText(prev); ok {
						if r := c.eval(text, Posix, depth+1); r.Decision == Denied {
							return r
						}
						continue
					}
				}
				c.unsure("bash sources a script the guard can't see (" + k + ")")
			}
		}
	}
	return allow
}

// cwdTracker follows static cd commands so relative paths can be resolved.
func cdTarget(info *cmdInfo, cwd string) (string, bool) {
	if strings.ToLower(info.name) != "cd" && strings.ToLower(info.name) != "pushd" {
		return cwd, false
	}
	ps := positionals(info.args[1:], "", nil)
	if len(ps) == 0 {
		return "", true // cd alone: home
	}
	t := ps[0]
	w := wordFor(info.args[1:], t)
	if w != nil && w.dynamic {
		return "", true
	}
	if strings.HasPrefix(t, "/") {
		return path.Clean(t), true
	}
	if cwd != "" {
		return path.Join(cwd, t), true
	}
	return "", true
}

// absPath resolves a relative path against a known working directory.
func absPath(t, cwd string) string {
	if cwd == "" || t == "" || strings.HasPrefix(t, "/") || strings.HasPrefix(t, "~") || strings.HasPrefix(t, "$") {
		return t
	}
	return path.Join(cwd, t)
}
