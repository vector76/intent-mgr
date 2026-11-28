package rx

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Kinds of backtrack frame.
const (
	fPC       uint8 = iota // resume at pc, pos
	fReg                   // restore regs[pc] = a
	fCap                   // restore caps[pc] = a
	fCaps                  // restore all captures from snapshot a
	fStar                  // give back one character of a greedy star
	fStarLazy              // take one more character of a lazy star
)

type frame struct {
	kind uint8
	pc   int
	pos  int
	a    int
}

type machine struct {
	re       *Regexp
	s        string
	stack    []frame
	regs     []int
	caps     []int
	capStack []int
	budget   int
	err      error
}

func (m *machine) reset(s string, budget int) {
	m.s = s
	m.stack = m.stack[:0]
	m.capStack = m.capStack[:0]
	for i := range m.regs {
		m.regs[i] = 0
	}
	for i := range m.caps {
		m.caps[i] = -1
	}
	m.budget = budget
	m.err = nil
}

func decode(s string, pos int) (rune, int) {
	if c := s[pos]; c < utf8.RuneSelf {
		return rune(c), 1
	}
	return utf8.DecodeRuneInString(s[pos:])
}

func decodeLast(s string, pos int) (rune, int) {
	if c := s[pos-1]; c < utf8.RuneSelf {
		return rune(c), 1
	}
	return utf8.DecodeLastRuneInString(s[:pos])
}

func (m *machine) spend() bool {
	m.budget--
	if m.budget < 0 {
		m.err = ErrBudget
		return false
	}
	return true
}

// run matches program pi at pos. With target >= 0 the match must end there.
// It returns the end of the match.
func (m *machine) run(pi int, pos int, target int) (int, bool) {
	prog := m.re.progs[pi]
	s := m.s
	base := len(m.stack)
	capBase := len(m.capStack)
	pc := 0
	for {
		in := &prog[pc]
		ok := true
		switch in.op {
		case opMatch:
			if target >= 0 && pos != target {
				ok = false
				break
			}
			m.stack = m.stack[:base]
			m.capStack = m.capStack[:capBase]
			return pos, true
		case opChar:
			if pos >= len(s) {
				ok = false
				break
			}
			r, w := decode(s, pos)
			if !in.m.match(r) {
				ok = false
				break
			}
			pos += w
			pc++
		case opStr:
			if !strings.HasPrefix(s[pos:], in.str) {
				ok = false
				break
			}
			pos += len(in.str)
			pc++
		case opSplit:
			m.stack = append(m.stack, frame{kind: fPC, pc: in.y, pos: pos})
			pc = in.x
		case opJmp:
			pc = in.x
		case opAssert:
			if !m.assert(in, pos) {
				ok = false
				break
			}
			pc++
		case opSave:
			m.stack = append(m.stack, frame{kind: fCap, pc: in.n, a: m.caps[in.n]})
			m.caps[in.n] = pos
			pc++
		case opMark:
			m.stack = append(m.stack, frame{kind: fReg, pc: in.n, a: m.regs[in.n]})
			m.regs[in.n] = pos
			pc++
		case opProgress:
			// As in Rust's regex, x{n,} runs like x{n-1} followed by an
			// x+ loop: the loop's first iteration may be empty but then
			// ends the loop; a later empty iteration fails.
			c := m.regs[in.n2]
			switch {
			case pos != m.regs[in.n] || c < in.min:
				pc++
			case c == in.min:
				pc = in.x
			default:
				ok = false
			}
		case opCInit:
			m.stack = append(m.stack, frame{kind: fReg, pc: in.n, a: m.regs[in.n]})
			m.regs[in.n] = 0
			pc++
		case opCLoop:
			c := m.regs[in.n]
			switch {
			case c < in.min:
				pc++
			case in.max >= 0 && c >= in.max:
				pc = in.x
			case in.greedy:
				m.stack = append(m.stack, frame{kind: fPC, pc: in.x, pos: pos})
				pc++
			default:
				m.stack = append(m.stack, frame{kind: fPC, pc: pc + 1, pos: pos})
				pc = in.x
			}
		case opCInc:
			m.stack = append(m.stack, frame{kind: fReg, pc: in.n, a: m.regs[in.n]})
			m.regs[in.n]++
			pc++
		case opStar:
			if in.greedy {
				p, count := pos, 0
				for (in.max < 0 || count < in.max) && p < len(s) {
					r, w := decode(s, p)
					if !in.m.match(r) {
						break
					}
					p += w
					count++
				}
				if count < in.min {
					ok = false
					break
				}
				if count > in.min {
					m.stack = append(m.stack, frame{kind: fStar, pc: pc, pos: p, a: count})
				}
				pos = p
				pc++
			} else {
				p := pos
				for count := 0; count < in.min; count++ {
					if p >= len(s) {
						ok = false
						break
					}
					r, w := decode(s, p)
					if !in.m.match(r) {
						ok = false
						break
					}
					p += w
				}
				if !ok {
					break
				}
				if in.max < 0 || in.min < in.max {
					m.stack = append(m.stack, frame{kind: fStarLazy, pc: pc, pos: p, a: in.min})
				}
				pos = p
				pc++
			}
		case opLook:
			ok = m.look(in, pos)
			if m.err != nil {
				return -1, false
			}
			if ok {
				pc++
			}
		case opAtomic:
			snap := m.snapshot()
			end, matched := m.run(in.sub, pos, -1)
			if m.err != nil {
				return -1, false
			}
			if !matched {
				m.dropSnapshot(snap)
				ok = false
				break
			}
			if snap >= 0 {
				m.stack = append(m.stack, frame{kind: fCaps, a: snap})
			}
			pos = end
			pc++
		case opBackref:
			end, matched := m.backref(in, pos)
			if !matched {
				ok = false
				break
			}
			pos = end
			pc++
		}
		if ok {
			continue
		}
		// Backtrack.
		for {
			if len(m.stack) <= base {
				m.stack = m.stack[:base]
				return -1, false
			}
			f := m.stack[len(m.stack)-1]
			m.stack = m.stack[:len(m.stack)-1]
			switch f.kind {
			case fReg:
				m.regs[f.pc] = f.a
				continue
			case fCap:
				m.caps[f.pc] = f.a
				continue
			case fCaps:
				copy(m.caps, m.capStack[f.a:f.a+len(m.caps)])
				m.capStack = m.capStack[:f.a]
				continue
			}
			if !m.spend() {
				m.stack = m.stack[:base]
				return -1, false
			}
			switch f.kind {
			case fPC:
				pc, pos = f.pc, f.pos
			case fStar:
				st := &prog[f.pc]
				_, w := decodeLast(s, f.pos)
				pos = f.pos - w
				if f.a-1 > st.min {
					m.stack = append(m.stack, frame{kind: fStar, pc: f.pc, pos: pos, a: f.a - 1})
				}
				pc = f.pc + 1
			case fStarLazy:
				st := &prog[f.pc]
				if f.pos >= len(s) {
					continue
				}
				r, w := decode(s, f.pos)
				if !st.m.match(r) {
					continue
				}
				pos = f.pos + w
				if st.max < 0 || f.a+1 < st.max {
					m.stack = append(m.stack, frame{kind: fStarLazy, pc: f.pc, pos: pos, a: f.a + 1})
				}
				pc = f.pc + 1
			}
			break
		}
	}
}

// snapshot saves the captures and returns its index, or -1 without captures.
func (m *machine) snapshot() int {
	if len(m.caps) == 0 {
		return -1
	}
	at := len(m.capStack)
	m.capStack = append(m.capStack, m.caps...)
	return at
}

// dropSnapshot restores captures from snap and discards it.
func (m *machine) dropSnapshot(snap int) {
	if snap < 0 {
		return
	}
	copy(m.caps, m.capStack[snap:snap+len(m.caps)])
	m.capStack = m.capStack[:snap]
}

func (m *machine) look(in *inst, pos int) bool {
	snap := m.snapshot()
	ok := false
	switch in.look {
	case lAhead, lAheadNeg:
		_, ok = m.run(in.sub, pos, -1)
	default:
		p, k := pos, 0
		for {
			if k >= in.min {
				if !m.spend() {
					break
				}
				_, ok = m.run(in.sub, p, pos)
				if ok || m.err != nil {
					break
				}
			}
			if (in.max >= 0 && k >= in.max) || p == 0 {
				break
			}
			_, w := decodeLast(m.s, p)
			p -= w
			k++
		}
	}
	if m.err != nil {
		return false
	}
	neg := in.look == lAheadNeg || in.look == lBehindNeg
	if neg || !ok {
		m.dropSnapshot(snap)
		return ok != neg
	}
	if snap >= 0 {
		m.stack = append(m.stack, frame{kind: fCaps, a: snap})
	}
	return true
}

func (m *machine) backref(in *inst, pos int) (int, bool) {
	lo, hi := m.caps[2*in.n], m.caps[2*in.n+1]
	if lo < 0 || hi < lo {
		return 0, false
	}
	ref := m.s[lo:hi]
	rest := m.s[pos:]
	if !in.fold {
		if strings.HasPrefix(rest, ref) {
			return pos + len(ref), true
		}
		return 0, false
	}
	p := 0
	for _, r := range ref {
		if p >= len(rest) {
			return 0, false
		}
		t, w := decode(rest, p)
		if t != r && !foldEq(t, r) {
			return 0, false
		}
		p += w
	}
	return pos + p, true
}

func foldEq(a, b rune) bool {
	for f := unicode.SimpleFold(a); f != a; f = unicode.SimpleFold(f) {
		if f == b {
			return true
		}
	}
	return false
}

func (m *machine) assert(in *inst, pos int) bool {
	s := m.s
	switch in.as {
	case aBeginText:
		return pos == 0
	case aEndText:
		return pos == len(s)
	case aBeginLine:
		return pos == 0 || s[pos-1] == '\n'
	case aEndLine:
		return pos == len(s) || s[pos] == '\n'
	case aBeginLineCRLF:
		if pos == 0 || s[pos-1] == '\n' {
			return true
		}
		return s[pos-1] == '\r' && (pos == len(s) || s[pos] != '\n')
	case aEndLineCRLF:
		if pos == len(s) || s[pos] == '\r' {
			return true
		}
		return s[pos] == '\n' && (pos == 0 || s[pos-1] != '\r')
	case aEndTextNL, aEndTextNLCRLF:
		for i := pos; i < len(s); i++ {
			if s[i] != '\n' && !(in.as == aEndTextNLCRLF && s[i] == '\r') {
				return false
			}
		}
		return true
	}
	before, after := false, false
	if pos > 0 {
		r, _ := decodeLast(s, pos)
		before = isWord(r, in.ascii)
	}
	if pos < len(s) {
		r, _ := decode(s, pos)
		after = isWord(r, in.ascii)
	}
	switch in.as {
	case aWordB:
		return before != after
	case aNotWordB:
		return before == after
	case aWordStart:
		return !before && after
	case aWordEnd:
		return before && !after
	case aWordStartHalf:
		return !before
	case aWordEndHalf:
		return !after
	}
	return false
}
