package rx

import (
	"strings"
	"unicode"
)

type rng struct{ lo, hi rune }

type ckind uint8

const (
	cUnion ckind = iota
	cAnd
	cSub
	cXor
)

// cset is a character set. A union holds ranges, tables and child sets;
// the binary kinds combine kids[0] and kids[1]. With fold, the set also
// holds every simple case variant of its members; neg is applied last.
type cset struct {
	kind   ckind
	ranges []rng
	tables []*unicode.RangeTable
	kids   []*cset
	fold   bool
	neg    bool
}

func (c *cset) has(r rune) bool {
	if c.fold {
		if c.raw(r) {
			return !c.neg
		}
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if c.raw(f) {
				return !c.neg
			}
		}
		return c.neg
	}
	return c.raw(r) != c.neg
}

func (c *cset) raw(r rune) bool {
	switch c.kind {
	case cAnd:
		return c.kids[0].has(r) && c.kids[1].has(r)
	case cSub:
		return c.kids[0].has(r) && !c.kids[1].has(r)
	case cXor:
		return c.kids[0].has(r) != c.kids[1].has(r)
	}
	for _, x := range c.ranges {
		if r >= x.lo && r <= x.hi {
			return true
		}
	}
	for _, t := range c.tables {
		if unicode.Is(t, r) {
			return true
		}
	}
	for _, k := range c.kids {
		if k.has(r) {
			return true
		}
	}
	return false
}

// asciiOnly reports whether the set surely holds no rune above 0x7f.
func (c *cset) asciiOnly() bool {
	if c.neg {
		return false
	}
	if c.fold {
		for _, r := range []rune{'k', 'K', 's', 'S'} {
			if c.raw(r) {
				return false
			}
		}
	}
	switch c.kind {
	case cAnd:
		return c.kids[0].asciiOnly() || c.kids[1].asciiOnly()
	case cSub:
		return c.kids[0].asciiOnly()
	case cXor:
		return c.kids[0].asciiOnly() && c.kids[1].asciiOnly()
	}
	if len(c.tables) > 0 {
		return false
	}
	for _, x := range c.ranges {
		if x.hi > 0x7f {
			return false
		}
	}
	for _, k := range c.kids {
		if !k.asciiOnly() {
			return false
		}
	}
	return true
}

// class is a compiled set with a bitmap for ASCII.
type class struct {
	set       *cset
	bits      [2]uint64
	asciiOnly bool
}

func newClass(s *cset) *class {
	c := &class{set: s, asciiOnly: s.asciiOnly()}
	for r := rune(0); r < 128; r++ {
		if s.has(r) {
			c.bits[r>>6] |= 1 << (uint(r) & 63)
		}
	}
	return c
}

func (c *class) match(r rune) bool {
	if r < 128 && r >= 0 {
		return c.bits[r>>6]&(1<<(uint(r)&63)) != 0
	}
	if c.asciiOnly {
		return false
	}
	return c.set.has(r)
}

var wordTables = []*unicode.RangeTable{
	unicode.L, unicode.M, unicode.Nd, unicode.Pc, unicode.Nl,
	unicode.Other_Alphabetic, unicode.Join_Control,
}

func perlClass(c byte, ascii bool) *cset {
	var s *cset
	switch c | 0x20 {
	case 'd':
		if ascii {
			s = &cset{ranges: []rng{{'0', '9'}}}
		} else {
			s = &cset{tables: []*unicode.RangeTable{unicode.Nd}}
		}
	case 's':
		if ascii {
			s = &cset{ranges: []rng{{'\t', '\n'}, {'\f', '\r'}, {' ', ' '}}}
		} else {
			s = &cset{tables: []*unicode.RangeTable{unicode.White_Space}}
		}
	default:
		s = &cset{ranges: []rng{{'0', '9'}, {'A', 'Z'}, {'_', '_'}, {'a', 'z'}}}
		if !ascii {
			s.tables = wordTables
		}
	}
	s.neg = c >= 'A' && c <= 'Z'
	return s
}

func isWord(r rune, ascii bool) bool {
	if r < 128 {
		return r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
	}
	if ascii {
		return false
	}
	for _, t := range wordTables {
		if unicode.Is(t, r) {
			return true
		}
	}
	return false
}

// hasFold reports whether r has other simple case variants.
func hasFold(r rune) bool { return unicode.SimpleFold(r) != r }

// orbit returns r and its simple case variants.
func orbit(r rune) []rune {
	out := []rune{r}
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		out = append(out, f)
	}
	return out
}

var categoryLong = map[string]string{
	"letter": "L", "uppercaseletter": "Lu", "lowercaseletter": "Ll", "titlecaseletter": "Lt",
	"modifierletter": "Lm", "otherletter": "Lo", "mark": "M", "combiningmark": "M",
	"nonspacingmark": "Mn", "spacingmark": "Mc", "enclosingmark": "Me", "number": "N",
	"decimalnumber": "Nd", "digit": "Nd", "letternumber": "Nl", "othernumber": "No",
	"punctuation": "P", "punct": "P", "connectorpunctuation": "Pc", "dashpunctuation": "Pd",
	"openpunctuation": "Ps", "closepunctuation": "Pe", "initialpunctuation": "Pi",
	"finalpunctuation": "Pf", "otherpunctuation": "Po", "symbol": "S", "mathsymbol": "Sm",
	"currencysymbol": "Sc", "modifiersymbol": "Sk", "othersymbol": "So", "separator": "Z",
	"spaceseparator": "Zs", "lineseparator": "Zl", "paragraphseparator": "Zp", "other": "C",
	"control": "Cc", "cntrl": "Cc", "format": "Cf", "surrogate": "Cs", "privateuse": "Co",
}

func normName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == ' ' || r == '_' || r == '-' {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

var unicodeNames map[string]*unicode.RangeTable

func init() {
	unicodeNames = map[string]*unicode.RangeTable{}
	for k, t := range unicode.Properties {
		unicodeNames[normName(k)] = t
	}
	for k, t := range unicode.Scripts {
		unicodeNames[normName(k)] = t
	}
	for k, t := range unicode.Categories {
		unicodeNames[normName(k)] = t
	}
	for k, v := range categoryLong {
		unicodeNames[k] = unicode.Categories[v]
	}
}

// unicodeClass returns a fresh set for a \p name, or nil if unknown.
func unicodeClass(name string) *cset {
	n := normName(name)
	if i := strings.IndexAny(n, "=:"); i >= 0 {
		key := n[:i]
		switch key {
		case "gc", "generalcategory", "sc", "script", "scx", "scriptextensions":
			n = n[i+1:]
		default:
			return nil
		}
	}
	switch n {
	case "any":
		return &cset{ranges: []rng{{0, unicode.MaxRune}}}
	case "ascii":
		return &cset{ranges: []rng{{0, 0x7f}}}
	case "assigned":
		return &cset{tables: []*unicode.RangeTable{unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Z, unicode.C}}
	}
	t := unicodeNames[n]
	if t == nil {
		return nil
	}
	return &cset{tables: []*unicode.RangeTable{t}}
}
