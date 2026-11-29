package guard

import "strings"

// heredocs handles two ways a here-document's text runs even when it goes to a command
// that only stores it: an unquoted body's substitutions ($(...), backticks) run as the
// shell reads it, and a script written by cat or tee is run later in the same command.
func (c *evalCtx) heredocs(infos []*cmdInfo, depth int) Result {
	written := map[string]string{}
	for _, info := range infos {
		seg := info.seg
		for _, h := range seg.heredocs {
			if h.quoted {
				continue
			}
			for _, sub := range bodySubs(h.body) {
				if r := c.eval(sub, Posix, depth+1); r.Decision == Denied {
					return r
				}
			}
		}
		if len(seg.heredocs) > 0 && len(info.args) > 0 {
			body := seg.heredocs[0].body
			switch strings.ToLower(info.name) {
			case "cat":
				for _, rd := range seg.redirs {
					if op := strings.TrimLeft(rd.op, "0123456789"); op == ">" || op == ">>" || op == ">|" {
						written[rd.target.val] += body
					}
				}
			case "tee":
				for _, t := range positionals(info.args[1:], "", nil) {
					written[t] += body
				}
			}
		}
		if len(written) == 0 || len(info.args) == 0 {
			continue
		}
		// a written script run by a shell, sourced, or run directly
		name := strings.ToLower(info.name)
		var script string
		if lang := langOf(name); lang != "" {
			// a script written for python, node, ... and run by it: judged as that language
			for _, w := range info.args[1:] {
				if !strings.HasPrefix(w.val, "-") {
					if body, ok := lookupWritten(written, w.val); ok {
						if r := c.script(lang, body, depth); r.Decision == Denied {
							return r
						}
					}
					break
				}
			}
			continue
		}
		if posixShells[name] || name == "source" || name == "." {
			for _, w := range info.args[1:] {
				if !strings.HasPrefix(w.val, "-") {
					script = w.val
					break
				}
			}
		} else {
			script = info.args[0].val
		}
		if body, ok := lookupWritten(written, script); ok {
			if r := c.eval(body, Posix, depth+1); r.Decision == Denied {
				return r
			}
		}
	}
	return allow
}

func lookupWritten(written map[string]string, path string) (string, bool) {
	if path == "" {
		return "", false
	}
	if b, ok := written[path]; ok {
		return b, true
	}
	clean := strings.TrimPrefix(path, "./")
	// a target namedTarget spelled with _VAR_ for a folder from an earlier command
	named := plainVar.ReplaceAllString(clean, "_VAR_")
	for k, b := range written {
		if k := strings.TrimPrefix(k, "./"); k == clean || k == named {
			return b, true
		}
	}
	return "", false
}

// bodySubs returns the command substitutions in an unquoted here-document body.
func bodySubs(body string) []string {
	body = strings.ReplaceAll(body, "\\\n", "")
	s := &posixScanner{src: body, p: &parsed{text: body}}
	var b strings.Builder
	var w word
	for s.i < len(body) {
		switch body[s.i] {
		case '\\':
			s.i += 2
		case '$':
			s.dollar(&b, &w, true)
		case '`':
			sub, _ := s.backtick()
			s.p.subs = append(s.p.subs, sub)
		default:
			s.i++
		}
	}
	// ${x:-$(cmd)} and $(( $(cmd) )) hide substitutions inside other expansions
	var out []string
	for _, sub := range s.p.subs {
		out = append(out, sub)
	}
	for _, k := range []string{"${", "$(("} {
		for idx := strings.Index(body, k); idx >= 0; {
			rest := body[idx+len(k):]
			if inner := bodySubs(rest); len(inner) > 0 {
				out = append(out, inner...)
				break
			}
			next := strings.Index(rest, k)
			if next < 0 {
				break
			}
			idx += len(k) + next
		}
	}
	return out
}
