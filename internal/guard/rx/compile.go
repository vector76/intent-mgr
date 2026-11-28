package rx

import (
	"strings"
	"unicode/utf8"
)

type opcode uint8

const (
	opMatch opcode = iota
	opChar
	opStr
	opSplit    // try x, then y
	opJmp      // goto x
	opAssert   // zero-width assertion as
	opSave     // caps[n] = pos
	opMark     // regs[n] = pos
	opProgress // empty-iteration check for loop counter n2, see exec
	opCInit    // regs[n] = 0
	opCLoop    // counted loop head; exit is x
	opCInc     // regs[n]++
	opStar     // repeat a single-character matcher
	opLook     // lookaround running sub-program sub
	opAtomic   // atomic group running sub-program sub
	opBackref  // match the text of group n
)

// Kinds of single-character matcher.
const (
	mLit uint8 = iota
	mFold
	mClass
	mAny
	mAnyNotNL
	mAnyNotCRLF
)

type charm struct {
	kind  uint8
	r     rune
	orbit []rune
	cls   *class
}

func (c *charm) match(r rune) bool {
	switch c.kind {
	case mLit:
		return r == c.r
	case mFold:
		for _, o := range c.orbit {
			if o == r {
				return true
			}
		}
		return false
	case mClass:
		return c.cls.match(r)
	case mAny:
		return true
	case mAnyNotNL:
		return r != '\n'
	default:
		return r != '\n' && r != '\r'
	}
}

type inst struct {
	op       opcode
	m        charm
	str      string
	x, y     int
	n, n2    int
	min, max int
	greedy   bool
	as       assertKind
	ascii    bool
	look     lookKind
	sub      int
	fold     bool
}

type compiler struct {
	progs [][]inst
	nreg  int
	caps  bool
}

func (c *compiler) compileProg(n *node) int {
	idx := len(c.progs)
	c.progs = append(c.progs, nil)
	var code []inst
	c.gen(&code, n)
	code = append(code, inst{op: opMatch})
	c.progs[idx] = code
	return idx
}

func (c *compiler) newReg() int {
	c.nreg++
	return c.nreg - 1
}

// single returns a character matcher for n if n matches exactly one character.
func single(n *node) (charm, bool) {
	switch n.kind {
	case nLit:
		if n.fold {
			return charm{kind: mFold, r: n.r, orbit: orbit(n.r)}, true
		}
		return charm{kind: mLit, r: n.r}, true
	case nClass:
		return charm{kind: mClass, cls: newClass(n.cls)}, true
	case nAny:
		switch n.any {
		case anyAll:
			return charm{kind: mAny}, true
		case anyNotNL:
			return charm{kind: mAnyNotNL}, true
		}
		return charm{kind: mAnyNotCRLF}, true
	}
	return charm{}, false
}

func (c *compiler) gen(code *[]inst, n *node) {
	emit := func(in inst) int {
		*code = append(*code, in)
		return len(*code) - 1
	}
	switch n.kind {
	case nEmpty:
	case nLit, nClass, nAny:
		m, _ := single(n)
		if m.kind == mLit {
			emit(inst{op: opStr, str: string(m.r)})
		} else {
			emit(inst{op: opChar, m: m})
		}
	case nAssert:
		emit(inst{op: opAssert, as: n.as, ascii: n.ascii})
	case nConcat:
		for i := 0; i < len(n.subs); i++ {
			s := n.subs[i]
			if s.kind == nLit && !s.fold {
				var b strings.Builder
				for i < len(n.subs) && n.subs[i].kind == nLit && !n.subs[i].fold {
					b.WriteRune(n.subs[i].r)
					i++
				}
				i--
				emit(inst{op: opStr, str: b.String()})
				continue
			}
			c.gen(code, s)
		}
	case nAlt:
		var jumps []int
		for i, s := range n.subs {
			if i < len(n.subs)-1 {
				sp := emit(inst{op: opSplit})
				(*code)[sp].x = sp + 1
				c.gen(code, s)
				jumps = append(jumps, emit(inst{op: opJmp}))
				(*code)[sp].y = len(*code)
			} else {
				c.gen(code, s)
			}
		}
		for _, j := range jumps {
			(*code)[j].x = len(*code)
		}
	case nRepeat:
		c.genRepeat(code, n)
	case nGroup:
		if c.caps {
			emit(inst{op: opSave, n: 2 * n.cap})
			c.gen(code, n.subs[0])
			emit(inst{op: opSave, n: 2*n.cap + 1})
		} else {
			c.gen(code, n.subs[0])
		}
	case nLook:
		lo, hi := width(n.subs[0])
		sub := c.compileProg(n.subs[0])
		emit(inst{op: opLook, look: n.look, sub: sub, min: lo, max: hi})
	case nAtomic:
		sub := c.compileProg(n.subs[0])
		emit(inst{op: opAtomic, sub: sub})
	case nBackref:
		emit(inst{op: opBackref, n: n.cap, fold: n.fold})
	}
}

func (c *compiler) genRepeat(code *[]inst, n *node) {
	emit := func(in inst) int {
		*code = append(*code, in)
		return len(*code) - 1
	}
	body := n.subs[0]
	if n.possessive {
		inner := &node{kind: nRepeat, subs: n.subs, min: n.min, max: n.max, greedy: true}
		sub := c.compileProg(inner)
		emit(inst{op: opAtomic, sub: sub})
		return
	}
	if n.max == 0 {
		return
	}
	if m, ok := single(body); ok {
		emit(inst{op: opStar, m: m, min: n.min, max: n.max, greedy: n.greedy})
		return
	}
	nullable := minWidth(body) == 0
	switch {
	case n.min == 0 && n.max == 1:
		sp := emit(inst{op: opSplit})
		c.gen(code, body)
		end := len(*code)
		if n.greedy {
			(*code)[sp].x, (*code)[sp].y = sp+1, end
		} else {
			(*code)[sp].x, (*code)[sp].y = end, sp+1
		}
	case !nullable && n.min == 0 && n.max < 0:
		loop := emit(inst{op: opSplit})
		c.gen(code, body)
		emit(inst{op: opJmp, x: loop})
		end := len(*code)
		if n.greedy {
			(*code)[loop].x, (*code)[loop].y = loop+1, end
		} else {
			(*code)[loop].x, (*code)[loop].y = end, loop+1
		}
	case !nullable && n.min == 1 && n.max < 0:
		loop := len(*code)
		c.gen(code, body)
		sp := emit(inst{op: opSplit})
		end := len(*code)
		if n.greedy {
			(*code)[sp].x, (*code)[sp].y = loop, end
		} else {
			(*code)[sp].x, (*code)[sp].y = end, loop
		}
	default:
		// Counted loop. An unbounded loop over a body that can match empty
		// gets an empty-iteration check (see opProgress).
		cnt := c.newReg()
		mark := -1
		if nullable && n.max < 0 {
			mark = c.newReg()
		}
		emit(inst{op: opCInit, n: cnt})
		head := emit(inst{op: opCLoop, n: cnt, min: n.min, max: n.max, greedy: n.greedy})
		if mark >= 0 {
			emit(inst{op: opMark, n: mark})
		}
		c.gen(code, body)
		prog := -1
		if mark >= 0 {
			first := n.min - 1
			if first < 0 {
				first = 0
			}
			prog = emit(inst{op: opProgress, n: mark, n2: cnt, min: first})
		}
		emit(inst{op: opCInc, n: cnt})
		emit(inst{op: opJmp, x: head})
		end := len(*code)
		(*code)[head].x = end
		if prog >= 0 {
			(*code)[prog].x = end
		}
	}
}

// width returns the minimum and maximum number of characters n can match;
// max is -1 when unbounded.
func width(n *node) (int, int) {
	switch n.kind {
	case nLit, nClass, nAny:
		return 1, 1
	case nEmpty, nAssert, nLook:
		return 0, 0
	case nConcat:
		lo, hi := 0, 0
		for _, s := range n.subs {
			a, b := width(s)
			lo = satAdd(lo, a)
			if hi >= 0 {
				if b < 0 {
					hi = -1
				} else {
					hi = satAdd(hi, b)
				}
			}
		}
		return lo, hi
	case nAlt:
		lo, hi := -1, 0
		for _, s := range n.subs {
			a, b := width(s)
			if lo < 0 || a < lo {
				lo = a
			}
			if hi >= 0 && (b < 0 || b > hi) {
				hi = b
			}
		}
		return lo, hi
	case nRepeat:
		a, b := width(n.subs[0])
		lo := satMul(a, n.min)
		hi := -1
		if n.max >= 0 && b >= 0 {
			hi = satMul(b, n.max)
		}
		return lo, hi
	case nGroup, nAtomic:
		return width(n.subs[0])
	}
	return 0, -1 // backreference
}

const satLimit = 1 << 40

func satAdd(a, b int) int {
	if a+b > satLimit {
		return satLimit
	}
	return a + b
}

func satMul(a, b int) int {
	if a != 0 && b > satLimit/a {
		return satLimit
	}
	return a * b
}

func minWidth(n *node) int {
	lo, _ := width(n)
	return lo
}

// firstBytes adds to set every byte that can start a match of n and
// reports whether n can match without consuming anything.
func firstBytes(n *node, set *[256]bool) bool {
	addRune := func(r rune) {
		var buf [utf8.UTFMax]byte
		utf8.EncodeRune(buf[:], r)
		set[buf[0]] = true
	}
	high := func() {
		for b := 0x80; b < 0x100; b++ {
			set[b] = true
		}
	}
	switch n.kind {
	case nLit:
		addRune(n.r)
		if n.fold {
			for _, r := range orbit(n.r) {
				addRune(r)
			}
		}
		return false
	case nClass:
		cl := newClass(n.cls)
		for b := 0; b < 128; b++ {
			if cl.match(rune(b)) {
				set[b] = true
			}
		}
		if !cl.asciiOnly {
			high()
		}
		return false
	case nAny:
		for b := 0; b < 256; b++ {
			if (b == '\n' && n.any != anyAll) || (b == '\r' && n.any == anyNotCRLF) {
				continue
			}
			set[b] = true
		}
		return false
	case nEmpty, nAssert, nLook:
		return true
	case nConcat:
		for _, s := range n.subs {
			if !firstBytes(s, set) {
				return false
			}
		}
		return true
	case nAlt:
		nullable := false
		for _, s := range n.subs {
			if firstBytes(s, set) {
				nullable = true
			}
		}
		return nullable
	case nRepeat:
		if n.max == 0 {
			return true
		}
		return firstBytes(n.subs[0], set) || n.min == 0
	case nGroup, nAtomic:
		return firstBytes(n.subs[0], set)
	}
	for b := 0; b < 256; b++ {
		set[b] = true
	}
	return true
}

// reqLit is a literal that must appear in any text the pattern matches.
type reqLit struct {
	s    string
	fold bool // compare ASCII letters case-insensitively
}

func better(a, b reqLit) reqLit {
	if len(b.s) > len(a.s) || (len(b.s) == len(a.s) && a.fold && !b.fold) {
		return b
	}
	return a
}

// foldASCII reports whether r folds only to ASCII runes, returning its lower case.
func foldASCII(r rune) (byte, bool) {
	for _, o := range orbit(r) {
		if o >= 0x80 {
			return 0, false
		}
	}
	b := byte(r)
	if b >= 'A' && b <= 'Z' {
		b += 'a' - 'A'
	}
	return b, true
}

func required(n *node) reqLit {
	switch n.kind {
	case nLit:
		if !n.fold {
			return reqLit{s: string(n.r)}
		}
		if b, ok := foldASCII(n.r); ok {
			return reqLit{s: string(b), fold: true}
		}
	case nConcat:
		var best reqLit
		var run []byte
		var runFold bool
		var runRunes []rune
		flush := func() {
			if len(run) > 0 {
				var r reqLit
				if runFold {
					r = reqLit{s: string(run), fold: true}
				} else {
					r = reqLit{s: string(runRunes)}
				}
				best = better(best, r)
			}
			run, runRunes, runFold = nil, nil, false
		}
		for _, s := range n.subs {
			if s.kind == nLit {
				if !s.fold {
					run = utf8.AppendRune(run, lowerASCII(s.r))
					runRunes = append(runRunes, s.r)
					continue
				}
				if b, ok := foldASCII(s.r); ok {
					run = append(run, b)
					runRunes = append(runRunes, s.r)
					runFold = true
					continue
				}
			}
			flush()
			best = better(best, required(s))
		}
		flush()
		return best
	case nRepeat:
		if n.min >= 1 {
			return required(n.subs[0])
		}
	case nGroup, nAtomic:
		return required(n.subs[0])
	case nLook:
		if n.look == lAhead || n.look == lBehind {
			return required(n.subs[0])
		}
	}
	return reqLit{}
}

func lowerASCII(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + 'a' - 'A'
	}
	return r
}

// containsFold reports whether s contains lit, ignoring ASCII case; lit is lower case.
func containsFold(s, lit string) bool {
	n := len(lit)
	if n == 0 {
		return true
	}
	c0 := lit[0]
	u0 := c0
	if c0 >= 'a' && c0 <= 'z' {
		u0 = c0 - ('a' - 'A')
	}
	for i := 0; i+n <= len(s); i++ {
		b := s[i]
		if b != c0 && b != u0 {
			continue
		}
		j := 1
		for ; j < n; j++ {
			x := s[i+j]
			if x >= 'A' && x <= 'Z' {
				x += 'a' - 'A'
			}
			if x != lit[j] {
				break
			}
		}
		if j == n {
			return true
		}
	}
	return false
}

// anchoredStart reports whether every match must begin at offset 0.
func anchoredStart(n *node) bool {
	switch n.kind {
	case nAssert:
		return n.as == aBeginText
	case nConcat:
		for _, s := range n.subs {
			if anchoredStart(s) {
				return true
			}
			if minWidthZeroNoAdvance(s) {
				continue
			}
			return false
		}
	case nGroup, nAtomic:
		return anchoredStart(n.subs[0])
	case nAlt:
		for _, s := range n.subs {
			if !anchoredStart(s) {
				return false
			}
		}
		return true
	}
	return false
}

// minWidthZeroNoAdvance reports whether n never consumes input.
func minWidthZeroNoAdvance(n *node) bool {
	_, hi := width(n)
	return hi == 0
}
