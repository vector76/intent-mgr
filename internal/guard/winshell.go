package guard

import (
	"strings"
)

// parsePowerShell splits a PowerShell command. Script blocks, subexpressions and groups
// ({ }, $( ), ( )) are separators, so the commands inside them are segments of their own.
func parsePowerShell(cmd string) *parsed {
	p := &parsed{text: cmd}
	var seg *segment
	end := func(sep string, at int) {
		if seg != nil {
			seg.end = at
			seg.sep = sep
			if len(seg.words) > 0 || len(seg.redirs) > 0 {
				p.segments = append(p.segments, *seg)
			}
			seg = nil
		}
	}
	src := cmd
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case isSpace(c):
			i++
		case c == '`' && i+1 < len(src) && (src[i+1] == '\n' || src[i+1] == '\r'):
			i += 2
		case c == '\n':
			end("\n", i)
			i++
		case c == '<' && strings.HasPrefix(src[i:], "<#"):
			e := strings.Index(src[i:], "#>")
			if e < 0 {
				i = len(src)
			} else {
				i += e + 2
			}
		case c == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == ';' || c == '{' || c == '}':
			end(string(c), i)
			i++
		case c == '(' || c == ')':
			// grouping and method-call parentheses: word boundaries, not separators, so a
			// .NET call like [IO.Directory]::Delete($p, $true) stays one segment
			i++
		case c == '$' && i+1 < len(src) && src[i+1] == '(':
			end("$(", i)
			i += 2
		case c == '@' && i+1 < len(src) && (src[i+1] == '(' || src[i+1] == '{'):
			end("@", i)
			i += 2
		case c == '&' && strings.HasPrefix(src[i:], "&&"):
			end("&&", i)
			i += 2
		case c == '|' && strings.HasPrefix(src[i:], "||"):
			end("||", i)
			i += 2
		case c == '|':
			end("|", i)
			i++
		case (c == '>' || (c >= '1' && c <= '6' && i+1 < len(src) && src[i+1] == '>') || c == '*' && i+1 < len(src) && src[i+1] == '>'):
			if seg == nil {
				seg = &segment{start: i}
			}
			start := i
			for i < len(src) && (src[i] == '>' || src[i] == '&' || (src[i] >= '1' && src[i] <= '6') || src[i] == '*') {
				i++
			}
			op := src[start:i]
			for i < len(src) && isSpace(src[i]) {
				i++
			}
			var t word
			if i < len(src) && strings.IndexByte(";|{}()\n", src[i]) < 0 {
				t, i = psWord(src, i, p)
			}
			seg.redirs = append(seg.redirs, redir{op: op, target: t, start: start})
		default:
			if seg == nil {
				seg = &segment{start: i}
			}
			var w word
			w, i = psWord(src, i, p)
			if w.end == w.start {
				i++
				continue
			}
			seg.words = append(seg.words, w)
		}
	}
	end("", len(src))
	return p
}

// psWord reads one PowerShell word from i.
func psWord(src string, i int, p *parsed) (word, int) {
	w := word{start: i}
	var val strings.Builder
	for i < len(src) {
		c := src[i]
		if isSpace(c) || strings.IndexByte(";|{}()\n", c) >= 0 {
			break
		}
		if c == '>' {
			break
		}
		switch c {
		case '`':
			if i+1 < len(src) {
				val.WriteByte(src[i+1])
				i += 2
			} else {
				i++
			}
			w.quoted = true
		case '\'':
			w.quoted = true
			i++
			for i < len(src) {
				if src[i] == '\'' {
					if i+1 < len(src) && src[i+1] == '\'' {
						val.WriteByte('\'')
						i += 2
						continue
					}
					i++
					break
				}
				val.WriteByte(src[i])
				i++
			}
		case '"':
			w.quoted = true
			i++
			for i < len(src) && src[i] != '"' {
				if src[i] == '`' && i+1 < len(src) {
					val.WriteByte(src[i+1])
					i += 2
					continue
				}
				if src[i] == '$' {
					w.dynamic = true
					if i+1 < len(src) && src[i+1] == '(' {
						// a subexpression inside a string runs first
						j, depth := i+1, 0
						for j < len(src) {
							if src[j] == '(' {
								depth++
							} else if src[j] == ')' {
								depth--
								if depth == 0 {
									break
								}
							}
							j++
						}
						if j < len(src) {
							p.subs = append(p.subs, src[i+2:j])
						}
					}
				}
				val.WriteByte(src[i])
				i++
			}
			i++
		case '$':
			if i+1 < len(src) && src[i+1] == '(' {
				goto done
			}
			w.dynamic = true
			val.WriteByte(c)
			i++
		default:
			val.WriteByte(c)
			i++
		}
	}
done:
	if i > len(src) {
		i = len(src)
	}
	w.end = i
	w.raw = src[w.start:w.end]
	w.val = val.String()
	return w, i
}

// parseCmd splits a cmd.exe command: & && || | and newlines separate; ^ escapes; "..." quotes.
func parseCmd(cmd string) *parsed {
	p := &parsed{text: cmd}
	var seg *segment
	end := func(sep string, at int) {
		if seg != nil {
			seg.end = at
			seg.sep = sep
			if len(seg.words) > 0 || len(seg.redirs) > 0 {
				p.segments = append(p.segments, *seg)
			}
			seg = nil
		}
	}
	src := cmd
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case isSpace(c):
			i++
		case c == '\n':
			end("\n", i)
			i++
		case c == '&':
			at := i
			i++
			if i < len(src) && src[i] == '&' {
				i++
				end("&&", at)
			} else {
				end("&", at)
			}
		case c == '|':
			at := i
			i++
			if i < len(src) && src[i] == '|' {
				i++
				end("||", at)
			} else {
				end("|", at)
			}
		case c == '(' || c == ')':
			end(string(c), i)
			i++
		case c == '>' || c == '<' || ((c >= '0' && c <= '9') && i+1 < len(src) && (src[i+1] == '>' || src[i+1] == '<')):
			if seg == nil {
				seg = &segment{start: i}
			}
			start := i
			for i < len(src) && strings.IndexByte("<>&0123456789", src[i]) >= 0 {
				i++
			}
			op := src[start:i]
			for i < len(src) && isSpace(src[i]) {
				i++
			}
			var t word
			if i < len(src) {
				t, i = cmdWord(src, i)
			}
			seg.redirs = append(seg.redirs, redir{op: op, target: t, start: start})
		default:
			if seg == nil {
				seg = &segment{start: i}
			}
			var w word
			w, i = cmdWord(src, i)
			if w.end == w.start {
				i++
				continue
			}
			seg.words = append(seg.words, w)
		}
	}
	end("", len(src))
	return p
}

func cmdWord(src string, i int) (word, int) {
	w := word{start: i}
	var val strings.Builder
	inq := false
	for i < len(src) {
		c := src[i]
		if !inq && (isSpace(c) || strings.IndexByte("&|<>()\n", c) >= 0) {
			break
		}
		switch c {
		case '^':
			if !inq && i+1 < len(src) {
				val.WriteByte(src[i+1])
				i += 2
				w.quoted = true
				continue
			}
			val.WriteByte(c)
		case '"':
			inq = !inq
			w.quoted = true
		case '%', '!':
			if strings.IndexByte(src[i+1:], c) > 0 {
				w.dynamic = true
			}
			val.WriteByte(c)
		default:
			val.WriteByte(c)
		}
		i++
	}
	w.end = i
	w.raw = src[w.start:w.end]
	w.val = val.String()
	return w, i
}
