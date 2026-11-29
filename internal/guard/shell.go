package guard

import (
	"strings"
)

// Dialect is the shell a command is written for.
type Dialect int

const (
	Posix Dialect = iota
	PowerShell
	Cmd
)

func (d Dialect) String() string {
	switch d {
	case PowerShell:
		return "powershell"
	case Cmd:
		return "cmd"
	}
	return "posix"
}

// word is one shell word of a segment.
type word struct {
	raw        string // as written
	val        string // with quotes and escapes removed; expansions left as written
	start, end int    // byte offsets in the command
	dynamic    bool   // contains an expansion the guard can't resolve ($X, $(...), `...`)
	quoted     bool   // some part was quoted
}

// redir is a redirection: its operator and target.
type redir struct {
	op     string // >, >>, <, <<, <<<, &>, >&, 2>, ...
	target word
	start  int // offset of the operator
}

// heredoc is a here-document's body.
type heredoc struct {
	body   string
	quoted bool // the delimiter was quoted: no expansion in the body
}

// segment is one simple command: the text between separators.
type segment struct {
	start, end int // offsets in the command
	words      []word
	redirs     []redir
	heredocs   []heredoc
	sep        string // the separator after it: ; && || | |& & newline ( ) or ""
	opens      int    // subshells that open just before it: ( ( cmd
	closes     int    // with sep ")", the subshells that end after it beyond the first: cmd ) )
}

// parsed is a command split into segments, with the bodies of substitutions that run
// first ($(...), backticks, <(...), >(...)) collected for evaluation on their own.
type parsed struct {
	text     string
	segments []segment
	subs     []string
	bodies   [][2]int // heredoc body spans, blanked in the whole-command view
	broken   bool     // an unterminated quote or substitution
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\r' }

// parsePosix splits a POSIX shell command.
func parsePosix(cmd string) *parsed {
	p := &parsed{text: cmd}
	s := &posixScanner{src: cmd, p: p}
	s.run()
	return p
}

type posixScanner struct {
	src     string
	i       int
	p       *parsed
	seg     *segment
	pending []pendingDoc
	opens   int // subshells opened since the last segment
}

type pendingDoc struct {
	delim  string
	strip  bool // <<- strips leading tabs
	quoted bool
	seg    int
}

func (s *posixScanner) startSeg() {
	if s.seg == nil {
		s.seg = &segment{start: s.i, opens: s.opens}
		s.opens = 0
	}
}

func (s *posixScanner) endSeg(sep string, at int) {
	if s.seg == nil {
		switch n := len(s.p.segments); {
		case sep == "(":
			s.opens++
		case sep == ")" && n > 0 && s.p.segments[n-1].sep == ")":
			s.p.segments[n-1].closes++ // ( ... ( ... ) ): one more subshell ends here
		}
		if n := len(s.p.segments); sep != "" && n > 0 {
			last := &s.p.segments[n-1].sep
			// a group piped on: ( ... ) | consumer
			if *last == "" || (*last == ")" || *last == "\n") && (sep == "|" || sep == "|&") {
				*last = sep
			}
		}
		return
	}
	s.seg.end = at
	s.seg.sep = sep
	if len(s.seg.words) > 0 || len(s.seg.redirs) > 0 {
		s.p.segments = append(s.p.segments, *s.seg)
	}
	s.seg = nil
}

func (s *posixScanner) run() {
	src := s.src
	for s.i < len(src) {
		c := src[s.i]
		switch {
		case isSpace(c):
			s.i++
		case c == '\\' && s.i+1 < len(src) && src[s.i+1] == '\n':
			s.i += 2
		case c == '\n':
			s.endSeg("\n", s.i)
			s.i++
			s.readHeredocs()
		case c == '#' && s.atWordStart():
			for s.i < len(src) && src[s.i] != '\n' {
				s.i++
			}
		case c == ';':
			at := s.i
			s.i++
			if s.i < len(src) && src[s.i] == ';' {
				s.i++
				if s.i < len(src) && src[s.i] == '&' {
					s.i++
				}
			} else if s.i < len(src) && src[s.i] == '&' {
				s.i++
			}
			s.endSeg(";", at)
		case c == '&':
			at := s.i
			if strings.HasPrefix(src[s.i:], "&&") {
				s.i += 2
				s.endSeg("&&", at)
			} else if strings.HasPrefix(src[s.i:], "&>") {
				s.redirect()
			} else {
				s.i++
				s.endSeg("&", at)
			}
		case c == '|':
			at := s.i
			if strings.HasPrefix(src[s.i:], "||") {
				s.i += 2
				s.endSeg("||", at)
			} else if strings.HasPrefix(src[s.i:], "|&") {
				s.i += 2
				s.endSeg("|&", at)
			} else {
				s.i++
				s.endSeg("|", at)
			}
		case c == '(' || c == ')':
			if c == '(' && strings.HasPrefix(src[s.i:], "((") {
				// arithmetic command: (( ... ))
				end := strings.Index(src[s.i:], "))")
				if end < 0 {
					s.p.broken = true
					s.i = len(src)
					break
				}
				s.i += end + 2
				break
			}
			at := s.i
			s.i++
			s.endSeg(string(c), at)
		case c == '<' || c == '>':
			if (c == '<' || c == '>') && s.i+1 < len(src) && src[s.i+1] == '(' {
				s.word()
			} else {
				s.redirect()
			}
		case c >= '0' && c <= '9' && s.fdRedirect():
			s.redirect()
		default:
			s.word()
		}
	}
	s.endSeg("", s.i)
	s.readHeredocs()
}

func (s *posixScanner) atWordStart() bool {
	return s.i == 0 || isSpace(s.src[s.i-1]) || strings.IndexByte(";&|()\n", s.src[s.i-1]) >= 0
}

// fdRedirect reports whether digits at i are a file-descriptor prefix of a redirection (2>).
func (s *posixScanner) fdRedirect() bool {
	if !s.atWordStart() {
		return false
	}
	j := s.i
	for j < len(s.src) && s.src[j] >= '0' && s.src[j] <= '9' {
		j++
	}
	return j < len(s.src) && (s.src[j] == '>' || s.src[j] == '<')
}

func (s *posixScanner) redirect() {
	s.startSeg()
	start := s.i
	for s.i < len(s.src) && s.src[s.i] >= '0' && s.src[s.i] <= '9' {
		s.i++
	}
	ops := []string{"<<<", "<<-", "&>>", "<<", ">>", ">&", "<&", "&>", ">|", "<>", ">", "<"}
	op := ""
	for _, o := range ops {
		if strings.HasPrefix(s.src[s.i:], o) {
			op = o
			break
		}
	}
	if op == "" {
		s.i++
		return
	}
	s.i += len(op)
	op = s.src[start:s.i]
	for s.i < len(s.src) && isSpace(s.src[s.i]) {
		s.i++
	}
	var target word
	if s.i < len(s.src) && strings.IndexByte(";&|()<>\n", s.src[s.i]) < 0 {
		target = s.readWord()
	}
	s.seg.redirs = append(s.seg.redirs, redir{op: op, target: target, start: start})
	base := strings.TrimLeft(op, "0123456789")
	if base == "<<" || base == "<<-" {
		s.pending = append(s.pending, pendingDoc{delim: target.val, strip: base == "<<-", quoted: target.quoted, seg: len(s.p.segments)})
	}
}

func (s *posixScanner) word() {
	s.startSeg()
	w := s.readWord()
	s.seg.words = append(s.seg.words, w)
}

// readHeredocs reads the bodies of here-documents started on the line just ended.
func (s *posixScanner) readHeredocs() {
	for len(s.pending) > 0 {
		d := s.pending[0]
		s.pending = s.pending[1:]
		start := s.i
		var body strings.Builder
		found := false
		for s.i < len(s.src) {
			end := strings.IndexByte(s.src[s.i:], '\n')
			line := s.src[s.i:]
			next := len(s.src)
			if end >= 0 {
				line = s.src[s.i : s.i+end]
				next = s.i + end + 1
			}
			cmp := strings.TrimRight(line, "\r")
			if d.strip {
				cmp = strings.TrimLeft(cmp, "\t")
			}
			s.i = next
			if cmp == d.delim {
				found = true
				break
			}
			body.WriteString(line)
			body.WriteByte('\n')
		}
		_ = found
		s.p.bodies = append(s.p.bodies, [2]int{start, s.i})
		if d.seg < len(s.p.segments) {
			s.p.segments[d.seg].heredocs = append(s.p.segments[d.seg].heredocs, heredoc{body: body.String(), quoted: d.quoted})
		}
	}
}

// readWord reads one word starting at s.i.
func (s *posixScanner) readWord() word {
	src := s.src
	w := word{start: s.i}
	var val strings.Builder
	for s.i < len(src) {
		c := src[s.i]
		if isSpace(c) || c == '\n' || c == ';' || c == '&' || c == '|' || c == ')' {
			break
		}
		if c == '(' {
			break
		}
		if (c == '<' || c == '>') && !(s.i+1 < len(src) && src[s.i+1] == '(') {
			break
		}
		switch c {
		case '\\':
			if s.i+1 < len(src) {
				if src[s.i+1] == '\n' {
					s.i += 2
					continue
				}
				val.WriteByte(src[s.i+1])
				w.quoted = true
				s.i += 2
			} else {
				s.i++
			}
		case '\'':
			end := strings.IndexByte(src[s.i+1:], '\'')
			w.quoted = true
			if end < 0 {
				s.p.broken = true
				val.WriteString(src[s.i+1:])
				s.i = len(src)
			} else {
				val.WriteString(src[s.i+1 : s.i+1+end])
				s.i += end + 2
			}
		case '"':
			w.quoted = true
			s.i++
			s.double(&val, &w)
		case '`':
			body, ok := s.backtick()
			if !ok {
				s.p.broken = true
			}
			s.p.subs = append(s.p.subs, body)
			val.WriteString("`" + body + "`")
			w.dynamic = true
		case '$':
			s.dollar(&val, &w, false)
		case '<', '>':
			// process substitution <( ... ) or >( ... )
			s.i++
			body, ok := s.balanced()
			if !ok {
				s.p.broken = true
			}
			s.p.subs = append(s.p.subs, body)
			val.WriteString(string(c) + "(" + body + ")")
			w.dynamic = true
		default:
			val.WriteByte(c)
			s.i++
		}
	}
	if s.i > len(src) {
		s.i = len(src)
	}
	w.end = s.i
	w.raw = src[w.start:w.end]
	w.val = val.String()
	return w
}

// double reads a double-quoted string after its opening quote.
func (s *posixScanner) double(val *strings.Builder, w *word) {
	src := s.src
	for s.i < len(src) {
		c := src[s.i]
		switch c {
		case '"':
			s.i++
			return
		case '\\':
			if s.i+1 < len(src) && strings.IndexByte("$`\"\\\n", src[s.i+1]) >= 0 {
				if src[s.i+1] != '\n' {
					val.WriteByte(src[s.i+1])
				}
				s.i += 2
			} else {
				val.WriteByte(c)
				s.i++
			}
		case '`':
			body, ok := s.backtick()
			if !ok {
				s.p.broken = true
			}
			s.p.subs = append(s.p.subs, body)
			val.WriteString("`" + body + "`")
			w.dynamic = true
		case '$':
			s.dollar(val, w, true)
		default:
			val.WriteByte(c)
			s.i++
		}
	}
	s.p.broken = true
}

// dollar reads an expansion starting at '$'.
func (s *posixScanner) dollar(val *strings.Builder, w *word, inDouble bool) {
	src := s.src
	if s.i+1 >= len(src) {
		val.WriteByte('$')
		s.i++
		return
	}
	n := src[s.i+1]
	switch {
	case n == '(' && s.i+2 < len(src) && src[s.i+2] == '(':
		start := s.i
		s.i += 1
		_, ok := s.balanced()
		if !ok {
			s.p.broken = true
		}
		s.fix()
		val.WriteString(src[start:s.i])
		w.dynamic = true
	case n == '(':
		s.i++
		body, ok := s.balanced()
		if !ok {
			s.p.broken = true
		}
		s.p.subs = append(s.p.subs, body)
		val.WriteString("$(" + body + ")")
		w.dynamic = true
	case n == '{':
		start := s.i
		depth := 0
		for s.i < len(src) {
			if src[s.i] == '{' {
				depth++
			} else if src[s.i] == '}' {
				depth--
				if depth == 0 {
					s.i++
					break
				}
			}
			s.i++
		}
		s.fix()
		val.WriteString(src[start:s.i])
		w.dynamic = true
	case n == '\'' && !inDouble:
		s.i += 2
		w.quoted = true
		for s.i < len(src) && src[s.i] != '\'' {
			if src[s.i] == '\\' && s.i+1 < len(src) {
				r, k := ansiEscape(src[s.i+1:])
				val.WriteString(r)
				s.i += 1 + k
				continue
			}
			val.WriteByte(src[s.i])
			s.i++
		}
		s.i++
	case n == '"' && !inDouble:
		s.i += 2
		w.quoted = true
		s.double(val, w)
	case isNameStart(n) || strings.IndexByte("0123456789@*#?$!-", n) >= 0:
		start := s.i
		s.i++
		if isNameStart(n) {
			for s.i < len(src) && isNameChar(src[s.i]) {
				s.i++
			}
		} else {
			s.i++
		}
		s.fix()
		val.WriteString(src[start:s.i])
		w.dynamic = true
	default:
		val.WriteByte('$')
		s.i++
	}
}

// balanced reads from an opening '(' at s.i to its matching ')', returning the body.
func (s *posixScanner) balanced() (string, bool) {
	src := s.src
	if s.i >= len(src) || src[s.i] != '(' {
		return "", false
	}
	start := s.i + 1
	depth := 0
	for s.i < len(src) {
		c := src[s.i]
		switch c {
		case '\\':
			s.i += 2
			continue
		case '\'':
			end := strings.IndexByte(src[s.i+1:], '\'')
			if end < 0 {
				s.i = len(src)
				return src[start:], false
			}
			s.i += end + 2
			continue
		case '"':
			s.i++
			for s.i < len(src) && src[s.i] != '"' {
				if src[s.i] == '\\' {
					s.i++
				}
				s.i++
			}
			s.i++
			continue
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				body := src[start:s.i]
				s.i++
				return body, true
			}
		}
		s.i++
	}
	return src[start:], false
}

func (s *posixScanner) backtick() (string, bool) {
	src := s.src
	s.i++
	var b strings.Builder
	for s.i < len(src) {
		c := src[s.i]
		if c == '\\' && s.i+1 < len(src) {
			b.WriteByte(src[s.i+1])
			s.i += 2
			continue
		}
		if c == '`' {
			s.i++
			return b.String(), true
		}
		b.WriteByte(c)
		s.i++
	}
	return b.String(), false
}

func isNameStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
func isNameChar(c byte) bool { return isNameStart(c) || (c >= '0' && c <= '9') }

// ansiEscape decodes one backslash escape of a $'...' string; s starts after the backslash.
func ansiEscape(s string) (string, int) {
	if s == "" {
		return "\\", 0
	}
	switch s[0] {
	case 'n':
		return "\n", 1
	case 't':
		return "\t", 1
	case 'r':
		return "\r", 1
	case 'a':
		return "\a", 1
	case 'b':
		return "\b", 1
	case 'e', 'E':
		return "\x1b", 1
	case 'f':
		return "\f", 1
	case 'v':
		return "\v", 1
	case '\\', '\'', '"', '?':
		return s[:1], 1
	case 'x':
		n, k := hexRun(s[1:], 2)
		if k == 0 {
			return "\\x", 1
		}
		return string(rune(n)), 1 + k
	case 'u':
		n, k := hexRun(s[1:], 4)
		if k == 0 {
			return "\\u", 1
		}
		return string(rune(n)), 1 + k
	case 'U':
		n, k := hexRun(s[1:], 8)
		if k == 0 {
			return "\\U", 1
		}
		return string(rune(n)), 1 + k
	}
	if s[0] >= '0' && s[0] <= '7' {
		n, k := 0, 0
		for k < 3 && k < len(s) && s[k] >= '0' && s[k] <= '7' {
			n = n*8 + int(s[k]-'0')
			k++
		}
		return string(rune(n)), k
	}
	return "\\" + s[:1], 1
}

func hexRun(s string, max int) (int, int) {
	n, k := 0, 0
	for k < max && k < len(s) {
		c := s[k]
		var d int
		switch {
		case c >= '0' && c <= '9':
			d = int(c - '0')
		case c >= 'a' && c <= 'f':
			d = int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = int(c-'A') + 10
		default:
			return n, k
		}
		n = n*16 + d
		k++
	}
	return n, k
}

// fix keeps the position inside the text after a skip past its end.
func (s *posixScanner) fix() {
	if s.i > len(s.src) {
		s.i = len(s.src)
	}
}
