package rx

import (
	"fmt"
	"strconv"
	"unicode/utf8"
)

// maxDepth bounds group nesting so deep patterns cannot exhaust the stack.
const maxDepth = 500

// maxCount bounds repetition counts.
const maxCount = 1_000_000

type nkind uint8

const (
	nEmpty nkind = iota
	nLit
	nClass
	nAny
	nAssert
	nConcat
	nAlt
	nRepeat
	nGroup
	nLook
	nAtomic
	nBackref
)

type assertKind uint8

const (
	aBeginText assertKind = iota
	aEndText
	aBeginLine
	aEndLine
	aBeginLineCRLF
	aEndLineCRLF
	aWordB
	aNotWordB
	aWordStart
	aWordEnd
	aWordStartHalf
	aWordEndHalf
	aEndTextNL
	aEndTextNLCRLF
)

type lookKind uint8

const (
	lAhead lookKind = iota
	lAheadNeg
	lBehind
	lBehindNeg
)

// Kinds of '.'.
const (
	anyAll uint8 = iota
	anyNotNL
	anyNotCRLF
)

type node struct {
	kind       nkind
	r          rune
	fold       bool
	cls        *cset
	any        uint8
	as         assertKind
	look       lookKind
	subs       []*node
	min, max   int // max < 0 means unbounded
	greedy     bool
	possessive bool
	cap        int // capture group index, or backref target
	refName    string
	ascii      bool // word-boundary assertions use ASCII words
}

type flags struct {
	i, m, s, x, U, R bool
}

type parser struct {
	src      string
	pos      int
	fl       flags
	ncap     int
	names    map[string]int
	backrefs []*node
	depth    int
	ascii    bool
	// flagGroup is set when the last atom was a bare flag group like (?i).
	flagGroup bool
}

func parse(src string, ascii bool) (*node, *parser, error) {
	if !utf8.ValidString(src) {
		return nil, nil, fmt.Errorf("rx: pattern is not valid UTF-8")
	}
	p := &parser{src: src, names: map[string]int{}, ascii: ascii}
	n, err := p.parseAlt()
	if err != nil {
		return nil, nil, err
	}
	if p.pos < len(src) {
		return nil, nil, p.errorf("unmatched ')'")
	}
	for _, br := range p.backrefs {
		if br.refName != "" {
			idx, ok := p.names[br.refName]
			if !ok {
				return nil, nil, fmt.Errorf("rx: unknown group name %q in backreference", br.refName)
			}
			br.cap = idx
		}
		if br.cap < 1 || br.cap > p.ncap {
			return nil, nil, fmt.Errorf("rx: invalid backreference to group %d", br.cap)
		}
	}
	return n, p, nil
}

func (p *parser) errorf(format string, args ...any) error {
	return fmt.Errorf("rx: at offset %d: %s", p.pos, fmt.Sprintf(format, args...))
}

func (p *parser) eof() bool { return p.pos >= len(p.src) }

func (p *parser) peek() byte { return p.src[p.pos] }

// skipX skips whitespace and comments in verbose mode.
func (p *parser) skipX() {
	if !p.fl.x {
		return
	}
	for p.pos < len(p.src) {
		switch c := p.src[p.pos]; c {
		case ' ', '\t', '\n', '\r', '\v', '\f':
			p.pos++
		case '#':
			for p.pos < len(p.src) && p.src[p.pos] != '\n' {
				p.pos++
			}
		default:
			return
		}
	}
}

func (p *parser) parseAlt() (*node, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxDepth {
		return nil, p.errorf("pattern nests too deeply")
	}
	var alts []*node
	for {
		c, err := p.parseConcat()
		if err != nil {
			return nil, err
		}
		alts = append(alts, c)
		if !p.eof() && p.peek() == '|' {
			p.pos++
			continue
		}
		break
	}
	if len(alts) == 1 {
		return alts[0], nil
	}
	return &node{kind: nAlt, subs: alts}, nil
}

func (p *parser) parseConcat() (*node, error) {
	var items []*node
	for {
		p.skipX()
		if p.eof() || p.peek() == '|' || p.peek() == ')' {
			break
		}
		n, err := p.parsePiece()
		if err != nil {
			return nil, err
		}
		if n.kind != nEmpty {
			items = append(items, n)
		}
	}
	switch len(items) {
	case 0:
		return &node{kind: nEmpty}, nil
	case 1:
		return items[0], nil
	}
	return &node{kind: nConcat, subs: items}, nil
}

func (p *parser) parsePiece() (*node, error) {
	p.flagGroup = false
	atom, err := p.parseAtom()
	if err != nil {
		return nil, err
	}
	isFlagGroup := p.flagGroup
	p.skipX()
	if p.eof() {
		return atom, nil
	}
	min, max, ok, err := p.parseQuantifier()
	if err != nil {
		return nil, err
	}
	if !ok {
		return atom, nil
	}
	if isFlagGroup {
		return nil, p.errorf("repetition of a flag group")
	}
	greedy := true
	possessive := false
	if !p.eof() {
		switch p.peek() {
		case '?':
			greedy = false
			p.pos++
		case '+':
			possessive = true
			p.pos++
		}
	}
	if p.fl.U && !possessive {
		greedy = !greedy
	}
	rep := &node{kind: nRepeat, subs: []*node{atom}, min: min, max: max, greedy: greedy, possessive: possessive}
	p.skipX()
	if !p.eof() {
		save := p.pos
		_, _, ok2, err2 := p.parseQuantifier()
		p.pos = save
		if err2 == nil && ok2 {
			return nil, p.errorf("nested repetition operator")
		}
	}
	return rep, nil
}

// parseQuantifier reads * + ? or a valid {..}; ok is false if none is present.
func (p *parser) parseQuantifier() (min, max int, ok bool, err error) {
	switch p.peek() {
	case '*':
		p.pos++
		return 0, -1, true, nil
	case '+':
		p.pos++
		return 1, -1, true, nil
	case '?':
		p.pos++
		return 0, 1, true, nil
	case '{':
		return p.parseRepeat()
	}
	return 0, 0, false, nil
}

// parseRepeat parses {n}, {n,}, {n,m} or {,m}. Anything else leaves '{' as a literal.
func (p *parser) parseRepeat() (min, max int, ok bool, err error) {
	i := p.pos + 1
	skip := func() {
		if p.fl.x {
			for i < len(p.src) && (p.src[i] == ' ' || p.src[i] == '\t' || p.src[i] == '\n' || p.src[i] == '\r') {
				i++
			}
		}
	}
	num := func() (int, bool, error) {
		j := i
		for i < len(p.src) && p.src[i] >= '0' && p.src[i] <= '9' {
			i++
		}
		if i == j {
			return 0, false, nil
		}
		v, e := strconv.Atoi(p.src[j:i])
		if e != nil || v > maxCount {
			return 0, true, p.errorf("repetition count too large")
		}
		return v, true, nil
	}
	skip()
	lo, haveLo, err := num()
	if err != nil {
		return 0, 0, false, err
	}
	skip()
	if i >= len(p.src) {
		return 0, 0, false, nil
	}
	hi := lo
	switch p.src[i] {
	case '}':
		if !haveLo {
			return 0, 0, false, nil
		}
	case ',':
		i++
		skip()
		var haveHi bool
		hi, haveHi, err = num()
		if err != nil {
			return 0, 0, false, err
		}
		skip()
		if i >= len(p.src) || p.src[i] != '}' {
			return 0, 0, false, nil
		}
		if !haveLo && !haveHi {
			return 0, 0, false, nil
		}
		if !haveHi {
			hi = -1
		}
	default:
		return 0, 0, false, nil
	}
	if hi >= 0 && hi < lo {
		return 0, 0, false, p.errorf("invalid repetition range {%d,%d}", lo, hi)
	}
	p.pos = i + 1
	return lo, hi, true, nil
}

func (p *parser) litNode(r rune) *node {
	n := &node{kind: nLit, r: r}
	if p.fl.i && hasFold(r) {
		n.fold = true
	}
	return n
}

func (p *parser) parseAtom() (*node, error) {
	c := p.peek()
	switch c {
	case '(':
		return p.parseGroup()
	case '[':
		cs, err := p.parseBracket()
		if err != nil {
			return nil, err
		}
		return &node{kind: nClass, cls: cs}, nil
	case '.':
		p.pos++
		k := anyNotNL
		if p.fl.s {
			k = anyAll
		} else if p.fl.R {
			k = anyNotCRLF
		}
		return &node{kind: nAny, any: k}, nil
	case '^':
		p.pos++
		k := aBeginText
		if p.fl.m {
			k = aBeginLine
			if p.fl.R {
				k = aBeginLineCRLF
			}
		}
		return &node{kind: nAssert, as: k}, nil
	case '$':
		p.pos++
		k := aEndText
		if p.fl.m {
			k = aEndLine
			if p.fl.R {
				k = aEndLineCRLF
			}
		}
		return &node{kind: nAssert, as: k}, nil
	case '\\':
		return p.parseEscape()
	case '*', '+', '?':
		return nil, p.errorf("repetition operator missing expression")
	}
	r, w := utf8.DecodeRuneInString(p.src[p.pos:])
	p.pos += w
	return p.litNode(r), nil
}

func isNameStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isNameChar(c byte) bool {
	return isNameStart(c) || (c >= '0' && c <= '9')
}

// parseName reads a group name ending with term.
func (p *parser) parseName(term byte) (string, error) {
	j := p.pos
	if j >= len(p.src) || !isNameStart(p.src[j]) {
		return "", p.errorf("invalid group name")
	}
	for j < len(p.src) && isNameChar(p.src[j]) {
		j++
	}
	if j >= len(p.src) || p.src[j] != term {
		return "", p.errorf("invalid group name")
	}
	name := p.src[p.pos:j]
	p.pos = j + 1
	return name, nil
}

// groupBody parses the inside of a group and its closing parenthesis,
// restoring the flags in force before the group.
func (p *parser) groupBody(fl flags) (*node, error) {
	saved := p.fl
	p.fl = fl
	n, err := p.parseAlt()
	p.fl = saved
	if err != nil {
		return nil, err
	}
	if p.eof() || p.peek() != ')' {
		return nil, p.errorf("missing ')'")
	}
	p.pos++
	return n, nil
}

func (p *parser) parseGroup() (*node, error) {
	p.pos++ // '('
	rest := p.src[p.pos:]
	if len(rest) == 0 || rest[0] != '?' {
		p.ncap++
		idx := p.ncap
		inner, err := p.groupBody(p.fl)
		if err != nil {
			return nil, err
		}
		return &node{kind: nGroup, cap: idx, subs: []*node{inner}}, nil
	}
	look := func(k lookKind, skip int) (*node, error) {
		p.pos += skip
		inner, err := p.groupBody(p.fl)
		if err != nil {
			return nil, err
		}
		return &node{kind: nLook, look: k, subs: []*node{inner}}, nil
	}
	switch {
	case hasPrefix(rest, "?:"):
		p.pos += 2
		return p.groupBody(p.fl)
	case hasPrefix(rest, "?="):
		return look(lAhead, 2)
	case hasPrefix(rest, "?!"):
		return look(lAheadNeg, 2)
	case hasPrefix(rest, "?<="):
		return look(lBehind, 3)
	case hasPrefix(rest, "?<!"):
		return look(lBehindNeg, 3)
	case hasPrefix(rest, "?>"):
		p.pos += 2
		inner, err := p.groupBody(p.fl)
		if err != nil {
			return nil, err
		}
		return &node{kind: nAtomic, subs: []*node{inner}}, nil
	case hasPrefix(rest, "?P<") || hasPrefix(rest, "?<"):
		if rest[1] == 'P' {
			p.pos += 3
		} else {
			p.pos += 2
		}
		name, err := p.parseName('>')
		if err != nil {
			return nil, err
		}
		if _, dup := p.names[name]; dup {
			return nil, p.errorf("duplicate group name %q", name)
		}
		p.ncap++
		idx := p.ncap
		p.names[name] = idx
		inner, err := p.groupBody(p.fl)
		if err != nil {
			return nil, err
		}
		return &node{kind: nGroup, cap: idx, subs: []*node{inner}}, nil
	case hasPrefix(rest, "?P="):
		p.pos += 3
		name, err := p.parseName(')')
		if err != nil {
			return nil, err
		}
		n := &node{kind: nBackref, refName: name, fold: p.fl.i}
		p.backrefs = append(p.backrefs, n)
		return n, nil
	}
	return p.parseFlags()
}

func hasPrefix(s, pre string) bool { return len(s) >= len(pre) && s[:len(pre)] == pre }

// parseFlags handles (?flags) and (?flags:...); p.pos is at '?'.
func (p *parser) parseFlags() (*node, error) {
	p.pos++
	nf := p.fl
	neg := false
	any := false
	for !p.eof() {
		c := p.peek()
		p.pos++
		switch c {
		case '-':
			if neg {
				return nil, p.errorf("repeated '-' in flags")
			}
			neg = true
			continue
		case 'i':
			nf.i = !neg
		case 'm':
			nf.m = !neg
		case 's':
			nf.s = !neg
		case 'x':
			nf.x = !neg
		case 'U':
			nf.U = !neg
		case 'R':
			nf.R = !neg
		case 'u':
			if neg {
				return nil, p.errorf("disabling Unicode mode is not supported")
			}
		case ':':
			return p.groupBody(nf)
		case ')':
			if neg && !any {
				return nil, p.errorf("empty negated flags")
			}
			p.fl = nf
			p.flagGroup = true
			return &node{kind: nEmpty}, nil
		default:
			p.pos--
			return nil, p.errorf("unknown group flag or syntax %q", c)
		}
		any = true
	}
	return nil, p.errorf("missing ')'")
}

func isAlnum(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// parseEscape parses an escape outside a class; p.pos is at '\'.
func (p *parser) parseEscape() (*node, error) {
	p.pos++
	if p.eof() {
		return nil, p.errorf("trailing backslash")
	}
	c := p.peek()
	if c >= '0' && c <= '9' {
		j := p.pos
		for j < len(p.src) && p.src[j] >= '0' && p.src[j] <= '9' {
			j++
		}
		v, err := strconv.Atoi(p.src[p.pos:j])
		if err != nil || v > maxCount {
			return nil, p.errorf("invalid backreference")
		}
		p.pos = j
		n := &node{kind: nBackref, cap: v, fold: p.fl.i}
		p.backrefs = append(p.backrefs, n)
		return n, nil
	}
	switch c {
	case 'k':
		p.pos++
		if p.eof() || p.peek() != '<' {
			return nil, p.errorf("invalid \\k escape")
		}
		p.pos++
		j := p.pos
		for j < len(p.src) && p.src[j] >= '0' && p.src[j] <= '9' {
			j++
		}
		if j > p.pos && j < len(p.src) && p.src[j] == '>' {
			v, err := strconv.Atoi(p.src[p.pos:j])
			if err != nil || v > maxCount {
				return nil, p.errorf("invalid backreference")
			}
			p.pos = j + 1
			n := &node{kind: nBackref, cap: v, fold: p.fl.i}
			p.backrefs = append(p.backrefs, n)
			return n, nil
		}
		name, err := p.parseName('>')
		if err != nil {
			return nil, err
		}
		n := &node{kind: nBackref, refName: name, fold: p.fl.i}
		p.backrefs = append(p.backrefs, n)
		return n, nil
	case 'A':
		p.pos++
		return &node{kind: nAssert, as: aBeginText}, nil
	case 'z':
		p.pos++
		return &node{kind: nAssert, as: aEndText}, nil
	case 'Z':
		p.pos++
		k := aEndTextNL
		if p.fl.R {
			k = aEndTextNLCRLF
		}
		return &node{kind: nAssert, as: k}, nil
	case 'b':
		p.pos++
		k := aWordB
		if !p.eof() && p.peek() == '{' {
			rest := p.src[p.pos:]
			switch {
			case hasPrefix(rest, "{start}"):
				k, p.pos = aWordStart, p.pos+7
			case hasPrefix(rest, "{end}"):
				k, p.pos = aWordEnd, p.pos+5
			case hasPrefix(rest, "{start-half}"):
				k, p.pos = aWordStartHalf, p.pos+12
			case hasPrefix(rest, "{end-half}"):
				k, p.pos = aWordEndHalf, p.pos+10
			}
		}
		return &node{kind: nAssert, as: k, ascii: p.ascii}, nil
	case 'B':
		p.pos++
		return &node{kind: nAssert, as: aNotWordB, ascii: p.ascii}, nil
	case '<':
		p.pos++
		return &node{kind: nAssert, as: aWordStart, ascii: p.ascii}, nil
	case '>':
		p.pos++
		return &node{kind: nAssert, as: aWordEnd, ascii: p.ascii}, nil
	case 'd', 'D', 's', 'S', 'w', 'W':
		p.pos++
		return &node{kind: nClass, cls: perlClass(c, p.ascii)}, nil
	case 'h', 'H':
		p.pos++
		cs := &cset{ranges: []rng{{'0', '9'}, {'A', 'F'}, {'a', 'f'}}, neg: c == 'H'}
		return &node{kind: nClass, cls: cs}, nil
	case 'p', 'P':
		cs, err := p.parseUnicodeClass()
		if err != nil {
			return nil, err
		}
		return &node{kind: nClass, cls: cs}, nil
	case 'N':
		p.pos++
		return &node{kind: nAny, any: anyNotNL}, nil
	case 'O':
		p.pos++
		return &node{kind: nAny, any: anyAll}, nil
	case 'R':
		p.pos++
		crlf := &node{kind: nConcat, subs: []*node{{kind: nLit, r: '\r'}, {kind: nLit, r: '\n'}}}
		one := &node{kind: nClass, cls: &cset{ranges: []rng{{'\n', '\r'}, {0x85, 0x85}, {0x2028, 0x2029}}}}
		return &node{kind: nAtomic, subs: []*node{{kind: nAlt, subs: []*node{crlf, one}}}}, nil
	case 'K', 'G':
		return nil, p.errorf("\\%c is not supported", c)
	}
	r, err := p.parseSimpleEscape()
	if err != nil {
		return nil, err
	}
	return p.litNode(r), nil
}

// parseSimpleEscape parses an escape that stands for one character; p.pos is
// at the character after '\'.
func (p *parser) parseSimpleEscape() (rune, error) {
	c := p.peek()
	switch c {
	case 'x':
		p.pos++
		return p.parseHex(2)
	case 'u':
		p.pos++
		return p.parseHex(4)
	case 'U':
		p.pos++
		return p.parseHex(8)
	case 'n':
		p.pos++
		return '\n', nil
	case 'r':
		p.pos++
		return '\r', nil
	case 't':
		p.pos++
		return '\t', nil
	case 'f':
		p.pos++
		return '\f', nil
	case 'v':
		p.pos++
		return '\v', nil
	case 'a':
		p.pos++
		return 7, nil
	case 'e':
		p.pos++
		return 0x1b, nil
	}
	if c >= 0x80 {
		r, w := utf8.DecodeRuneInString(p.src[p.pos:])
		p.pos += w
		return r, nil
	}
	if c >= 0x20 && c <= 0x7e && !isAlnum(c) {
		p.pos++
		return rune(c), nil
	}
	return 0, p.errorf("invalid escape \\%c", c)
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

func (p *parser) parseHex(n int) (rune, error) {
	var v int
	if !p.eof() && p.peek() == '{' {
		j := p.pos + 1
		k := j
		for k < len(p.src) && p.src[k] != '}' {
			if hexVal(p.src[k]) < 0 || k-j >= 8 {
				return 0, p.errorf("invalid hex escape")
			}
			v = v*16 + hexVal(p.src[k])
			k++
		}
		if k >= len(p.src) || k == j {
			return 0, p.errorf("invalid hex escape")
		}
		p.pos = k + 1
	} else {
		if p.pos+n > len(p.src) {
			return 0, p.errorf("invalid hex escape")
		}
		for i := 0; i < n; i++ {
			h := hexVal(p.src[p.pos+i])
			if h < 0 {
				return 0, p.errorf("invalid hex escape")
			}
			v = v*16 + h
		}
		p.pos += n
	}
	if v > utf8.MaxRune || (v >= 0xD800 && v <= 0xDFFF) {
		return 0, p.errorf("invalid code point in escape")
	}
	return rune(v), nil
}

// parseUnicodeClass parses \pX, \p{Name} and \P forms; p.pos is at 'p' or 'P'.
func (p *parser) parseUnicodeClass() (*cset, error) {
	neg := p.peek() == 'P'
	p.pos++
	if p.eof() {
		return nil, p.errorf("missing Unicode class name")
	}
	var name string
	if p.peek() == '{' {
		j := p.pos + 1
		for j < len(p.src) && p.src[j] != '}' {
			j++
		}
		if j >= len(p.src) {
			return nil, p.errorf("unclosed Unicode class")
		}
		name = p.src[p.pos+1 : j]
		p.pos = j + 1
		if len(name) > 0 && name[0] == '^' {
			neg = !neg
			name = name[1:]
		}
	} else {
		r, w := utf8.DecodeRuneInString(p.src[p.pos:])
		p.pos += w
		name = string(r)
	}
	cs := unicodeClass(name)
	if cs == nil {
		return nil, p.errorf("unknown Unicode class %q", name)
	}
	cs.fold = p.fl.i
	cs.neg = neg
	return cs, nil
}

// parseBracket parses a bracketed class; p.pos is at '['.
func (p *parser) parseBracket() (*cset, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxDepth {
		return nil, p.errorf("class nests too deeply")
	}
	p.pos++
	neg := false
	if !p.eof() && p.peek() == '^' {
		neg = true
		p.pos++
	}
	cur := &cset{}
	var lhs *cset
	var op ckind
	first := true
	for {
		if p.eof() {
			return nil, p.errorf("unclosed character class")
		}
		c := p.peek()
		if c == ']' && !first {
			p.pos++
			break
		}
		if first && (c == ']' || c == '-') {
			p.pos++
			cur.ranges = append(cur.ranges, rng{rune(c), rune(c)})
			first = false
			continue
		}
		first = false
		if p.pos+1 < len(p.src) {
			two := p.src[p.pos : p.pos+2]
			var nop ckind
			switch two {
			case "&&":
				nop = cAnd
			case "--":
				nop = cSub
			case "~~":
				nop = cXor
			}
			if nop != cUnion {
				p.pos += 2
				operand := &cset{kids: []*cset{cur}, fold: p.fl.i}
				if lhs == nil {
					lhs = operand
				} else {
					lhs = &cset{kids: []*cset{{kind: op, kids: []*cset{lhs, operand}}}, fold: p.fl.i}
				}
				op = nop
				cur = &cset{}
				continue
			}
		}
		if c == '[' {
			if cs, ok := p.parsePosix(); ok {
				cur.kids = append(cur.kids, cs)
				continue
			}
			cs, err := p.parseBracket()
			if err != nil {
				return nil, err
			}
			cur.kids = append(cur.kids, cs)
			continue
		}
		if err := p.parseClassRange(cur); err != nil {
			return nil, err
		}
	}
	var res *cset
	if lhs == nil {
		res = cur
	} else {
		operand := &cset{kids: []*cset{cur}, fold: p.fl.i}
		res = &cset{kind: op, kids: []*cset{lhs, operand}}
		res = &cset{kids: []*cset{res}}
	}
	res.fold = p.fl.i
	res.neg = neg
	return res, nil
}

var posixNames = map[string][]rng{
	"alnum":  {{'0', '9'}, {'A', 'Z'}, {'a', 'z'}},
	"alpha":  {{'A', 'Z'}, {'a', 'z'}},
	"ascii":  {{0, 0x7f}},
	"blank":  {{'\t', '\t'}, {' ', ' '}},
	"cntrl":  {{0, 0x1f}, {0x7f, 0x7f}},
	"digit":  {{'0', '9'}},
	"graph":  {{'!', '~'}},
	"lower":  {{'a', 'z'}},
	"print":  {{' ', '~'}},
	"punct":  {{'!', '/'}, {':', '@'}, {'[', '`'}, {'{', '~'}},
	"space":  {{'\t', '\r'}, {' ', ' '}},
	"upper":  {{'A', 'Z'}},
	"word":   {{'0', '9'}, {'A', 'Z'}, {'a', 'z'}, {'_', '_'}},
	"xdigit": {{'0', '9'}, {'A', 'F'}, {'a', 'f'}},
}

// parsePosix tries [:name:] or [:^name:] at p.pos; it leaves p.pos alone on failure.
func (p *parser) parsePosix() (*cset, bool) {
	rest := p.src[p.pos:]
	if !hasPrefix(rest, "[:") {
		return nil, false
	}
	i := 2
	neg := false
	if i < len(rest) && rest[i] == '^' {
		neg = true
		i++
	}
	j := i
	for j < len(rest) && rest[j] >= 'a' && rest[j] <= 'z' {
		j++
	}
	if !hasPrefix(rest[j:], ":]") {
		return nil, false
	}
	rs, ok := posixNames[rest[i:j]]
	if !ok {
		return nil, false
	}
	p.pos += j + 2
	return &cset{ranges: rs, fold: p.fl.i, neg: neg}, true
}

// classAtom is one item inside a class: a single character or a class.
type classAtom struct {
	r   rune
	set *cset
}

func (p *parser) parseClassAtom() (classAtom, error) {
	c := p.peek()
	if c != '\\' {
		r, w := utf8.DecodeRuneInString(p.src[p.pos:])
		p.pos += w
		return classAtom{r: r}, nil
	}
	p.pos++
	if p.eof() {
		return classAtom{}, p.errorf("trailing backslash")
	}
	c = p.peek()
	switch c {
	case 'd', 'D', 's', 'S', 'w', 'W':
		p.pos++
		return classAtom{set: perlClass(c, p.ascii)}, nil
	case 'h', 'H':
		p.pos++
		return classAtom{set: &cset{ranges: []rng{{'0', '9'}, {'A', 'F'}, {'a', 'f'}}, neg: c == 'H'}}, nil
	case 'p', 'P':
		cs, err := p.parseUnicodeClass()
		if err != nil {
			return classAtom{}, err
		}
		return classAtom{set: cs}, nil
	}
	r, err := p.parseSimpleEscape()
	if err != nil {
		return classAtom{}, err
	}
	return classAtom{r: r}, nil
}

// parseClassRange parses a character, a range or a class escape into cur.
func (p *parser) parseClassRange(cur *cset) error {
	a, err := p.parseClassAtom()
	if err != nil {
		return err
	}
	if p.pos+1 < len(p.src) && p.src[p.pos] == '-' && p.src[p.pos+1] != ']' && p.src[p.pos+1] != '-' {
		if a.set != nil {
			return p.errorf("invalid class range")
		}
		p.pos++
		if p.peek() == '[' {
			return p.errorf("invalid class range")
		}
		b, err := p.parseClassAtom()
		if err != nil {
			return err
		}
		if b.set != nil || b.r < a.r {
			return p.errorf("invalid class range")
		}
		cur.ranges = append(cur.ranges, rng{a.r, b.r})
		return nil
	}
	if a.set != nil {
		cur.kids = append(cur.kids, a.set)
	} else {
		cur.ranges = append(cur.ranges, rng{a.r, a.r})
	}
	return nil
}
