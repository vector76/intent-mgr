package rx

import (
	"errors"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

type findCase struct {
	pat  string
	text string
	want []int // nil means no match
}

func loc(a, b int) []int { return []int{a, b} }

func runFind(t *testing.T, cases []findCase) {
	t.Helper()
	for _, c := range cases {
		re, err := Compile(c.pat)
		if err != nil {
			t.Errorf("Compile(%q): %v", c.pat, err)
			continue
		}
		got, err := re.FindIndex(c.text)
		if err != nil {
			t.Errorf("%q on %q: %v", c.pat, c.text, err)
			continue
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q on %q: got %v, want %v", c.pat, c.text, got, c.want)
		}
	}
}

func TestLiteralsAndEscapes(t *testing.T) {
	runFind(t, []findCase{
		{`abc`, "xxabcxx", loc(2, 5)},
		{`a\.b`, "a.b", loc(0, 3)},
		{`a\.b`, "axb", nil},
		{`\\`, `a\b`, loc(1, 2)},
		{`\t\n\r`, "x\t\n\r", loc(1, 4)},
		{`\x41`, "zA", loc(1, 2)},
		{`\x{263A}`, "a☺", loc(1, 4)},
		{`\u{263A}`, "☺", loc(0, 3)},
		{`☺`, "☺", loc(0, 3)},
		{`\U0000263A`, "☺", loc(0, 3)},
		{"☺", "☺", loc(0, 3)},
		{`\*\+\?\(\)\[\]\{\}\|\^\$`, "*+?()[]{}|^$", loc(0, 12)},
		{`\-\/\"\'\;\ `, `-/"'; `, loc(0, 6)},
		{`\e\a\f\v`, "\x1b\a\f\v", loc(0, 4)},
		{`a{`, "a{", loc(0, 2)},
		{`a{x}`, "a{x}", loc(0, 4)},
		{`a{,2}`, "aaa", loc(0, 2)},
		{`}`, "}", loc(0, 1)},
		{"é", "café", loc(3, 5)},
	})
}

func TestDotAndClasses(t *testing.T) {
	runFind(t, []findCase{
		{`.`, "\n", nil},
		{`(?s).`, "\n", loc(0, 1)},
		{`\N`, "\na", loc(1, 2)},
		{`.`, "☺", loc(0, 3)},
		{`[a-c]+`, "xxabcz", loc(2, 5)},
		{`[^a-c]+`, "abxyc", loc(2, 4)},
		{`[]a]+`, "x]a]", loc(1, 4)},
		{`[^]a]`, "]ab", loc(2, 3)},
		{`[a-]+`, "x-a-", loc(1, 4)},
		{`[-a]+`, "x-a-", loc(1, 4)},
		{`[\d\s]+`, "ab1 2c", loc(2, 5)},
		{`[\w-]+`, "!foo-bar!", loc(1, 8)},
		{`[\]\[]+`, "x[]y", loc(1, 3)},
		{`[\x41-\x43]+`, "zABCD", loc(1, 4)},
		{`[[:alpha:]]+`, "12ab3", loc(2, 4)},
		{`[[:^alpha:]]+`, "ab1;c", loc(2, 4)},
		{`[[:digit:][:upper:]]+`, "ab1Cd", loc(2, 4)},
		{`[[:xdigit:]]+`, "xyz0aFg", loc(3, 6)},
		{`[[:punct:]]+`, "ab!-~c", loc(2, 5)},
		{`[[:word:]]+`, "  a_1 ", loc(2, 5)},
		{`[[:space:]]+`, "a \t\v\fb", loc(1, 5)},
		{`[[:alnum:]]`, "é", nil},
		{`[\w&&[^\d]]+`, "12ab", loc(2, 4)},
		{`[a-z&&b-y]+`, "abyz", loc(1, 3)},
		{`[a-z--[aeiou]]+`, "aabcd", loc(2, 5)},
		{`[a-c~~b-d]+`, "bcad", loc(2, 4)},
		{`[a[0-9]]+`, "-a1-", loc(1, 3)},
		{`[^[a-c]]+`, "abxy", loc(2, 4)},
		{`\h+`, "xyz0aFg", loc(3, 6)},
		{`\pL+`, "12éa3", loc(2, 5)},
		{`\p{Greek}+`, "aαβb", loc(1, 5)},
		{`\P{L}+`, "ab12c", loc(2, 4)},
		{`\p{Lu}`, "aB", loc(1, 2)},
		{`[\p{Nd}]+`, "x12y", loc(1, 3)},
	})
}

func TestUnicodePerlClasses(t *testing.T) {
	runFind(t, []findCase{
		{`\w+`, "café!", loc(0, 5)},
		{`\w`, "́", loc(0, 2)}, // combining mark
		{`\w`, "_", loc(0, 1)},
		{`\W`, "é!", loc(2, 3)},
		{`\d`, "x٣", loc(1, 3)}, // Arabic-Indic digit three
		{`\D`, "1٣a", loc(3, 4)},
		{`\s`, "a ", loc(1, 3)},
		{`\s`, "a ", loc(1, 4)},
		{`\s`, "\v", loc(0, 1)},
		{`\S+`, "  ab ", loc(3, 5)},
		{`\bé`, " é", loc(1, 3)},
		{`a\b`, "aé", nil},
		{`a\B`, "aé", loc(0, 1)},
	})
}

func TestAnchors(t *testing.T) {
	runFind(t, []findCase{
		{`^a`, "ba", nil},
		{`^a`, "ab", loc(0, 1)},
		{`(?m)^a`, "b\na", loc(2, 3)},
		{`^a`, "b\na", nil},
		{`a$`, "a\n", nil},
		{`a$`, "ba", loc(1, 2)},
		{`(?m)a$`, "a\nb", loc(0, 1)},
		{`(?m)^$`, "a\n", loc(2, 2)},
		{`\Aa`, "a", loc(0, 1)},
		{`(?m)\Aa`, "b\na", nil},
		{`a\z`, "a\n", nil},
		{`(?m)a\z`, "a\na", loc(2, 3)},
		{`a\Z`, "a\n\n", loc(0, 1)},
		{`a\Z`, "a\nb", nil},
		{`\bfoo\b`, "afoo foo", loc(5, 8)},
		{`\Boo\B`, "foo xfoox", loc(6, 8)},
		{`\<foo\>`, "afoo foo", loc(5, 8)},
		{`\b{start}x`, "ax x", loc(3, 4)},
		{`x\b{end}`, "xa x", loc(3, 4)},
		{`\b{start-half}x`, "ax x", loc(3, 4)},
		{`(?mR)a$`, "a\r\nb", loc(0, 1)},
		{`(?mR)^b`, "a\r\nb", loc(3, 4)},
		{`(?R).`, "\r", nil},
		{`(?m)$`, "\r\n", loc(1, 1)},
		{`(?mR)$`, "a\r\n", loc(1, 1)},
	})
}

func TestGroupsAndFlags(t *testing.T) {
	runFind(t, []findCase{
		{`(a)(?:b)(?P<n>c)(?<m>d)`, "xabcd", loc(1, 5)},
		{`(?i)abc`, "xABC", loc(1, 4)},
		{`a(?i)b`, "aB", loc(0, 2)},
		{`a(?i)b`, "AB", nil},
		{`(?i:a)b`, "Ab", loc(0, 2)},
		{`(?i:a)b`, "AB", nil},
		{`(?i)a(?-i)b`, "Ab", loc(0, 2)},
		{`(?i)a(?-i)b`, "AB", nil},
		{`(?i)a(?-i:b)c`, "AbC", loc(0, 3)},
		{`(?:(?i)a)b`, "Ab", loc(0, 2)},
		{`(?:(?i)a)b`, "AB", nil},
		{`a(?i)b|c`, "C", loc(0, 1)},
		{`(?x) a b # comment` + "\n" + ` c`, "abc", loc(0, 3)},
		{`(?x)a\ b`, "a b", loc(0, 3)},
		{`(?x)[ ]`, "a b", loc(1, 2)},
		{`(?x)a #c` + "\n" + `{2}`, "aa", loc(0, 2)},
		{`(?U)a+`, "aaa", loc(0, 1)},
		{`(?U)a+?`, "aaa", loc(0, 3)},
		{`(?is)A.B`, "a\nb", loc(0, 3)},
		{`(?i)[a-c]+`, "xABC", loc(1, 4)},
		{`(?i)[^a]`, "Ab", loc(1, 2)},
		{`(?i)[[:upper:]]+`, "abC", loc(0, 3)},
		{`(?i)\p{Lu}`, "a", loc(0, 1)},
	})
}

func TestCaseFolding(t *testing.T) {
	runFind(t, []findCase{
		{`(?i)k`, "K", loc(0, 3)},                  // Kelvin sign
		{"(?i)K", "k", loc(0, 1)},                  // and back
		{`(?i)[a-z]`, "K", loc(0, 3)},              // range folds too
		{`(?i)[^k]`, "K", nil},                     // negation after folding
		{`(?i)s`, "ſ", loc(0, 2)},                  // long s
		{"(?i)ß", "ẞ", loc(0, 3)},                  // capital sharp s
		{"(?i)σ", "Σς", loc(0, 2)},                 // sigma
		{"(?i)ς", "σ", loc(0, 2)},                  // final sigma
		{"(?i)straße", "STRASSE", nil},             // no full folding
		{"(?i)é", "É", loc(0, 2)},                  // Latin-1
		{`(?i)[[:^lower:]]`, "a", nil},             // fold then negate
		{`(?i)[\W]`, "K", nil},                     // \W folded stays non-word
		{`(?i)GIT\s+PUSH`, "git  push", loc(0, 9)}, // ASCII
	})
}

func TestAlternationAndQuantifiers(t *testing.T) {
	runFind(t, []findCase{
		{`a|ab`, "ab", loc(0, 1)},
		{`ab|a`, "ab", loc(0, 2)},
		{`x(?:a|ab)c`, "xabc", loc(0, 4)},
		{`a*`, "baa", loc(0, 0)},
		{`a+`, "baa", loc(1, 3)},
		{`a+?`, "baa", loc(1, 2)},
		{`a*?b`, "aab", loc(0, 3)},
		{`a??b`, "ab", loc(0, 2)},
		{`a{2}`, "aaa", loc(0, 2)},
		{`a{2,}`, "aaaa", loc(0, 4)},
		{`a{2,3}`, "aaaa", loc(0, 3)},
		{`a{2,3}?`, "aaaa", loc(0, 2)},
		{`a{2,}?`, "aaaa", loc(0, 2)},
		{`(?:ab){2,3}`, "abababab", loc(0, 6)},
		{`(?:ab){2,3}?c`, "ababc", loc(0, 5)},
		{`(?:a|bc){2}x`, "abcx", loc(0, 4)},
		{`a*+a`, "aaa", nil},
		{`a++b`, "aab", loc(0, 3)},
		{`(?:a|ab)++c`, "abc", nil},
		{`a?+a`, "a", nil},
		{`a{1,2}+a`, "aa", nil},
		{`.*foo`, "xfooyfoo", loc(0, 8)},
		{`.*?foo`, "xfooyfoo", loc(0, 4)},
		{`[^ ]* x`, "ab x", loc(0, 4)},
	})
}

func TestLargeRepeats(t *testing.T) {
	long := strings.Repeat("a", 3000)
	runFind(t, []findCase{
		{`a{0,4000}b`, long + "b", loc(0, 3001)},
		{`^a{0,2000}$`, long, nil},
		{`^a{3000}$`, long, loc(0, 3000)},
		{`^(?:ab){1500}$`, strings.Repeat("ab", 1500), loc(0, 3000)},
		{`^(?:ab){1501}$`, strings.Repeat("ab", 1500), nil},
		{`(?:a|b){5000,}`, long, nil},
		{`x[^y]{0,4000}y`, "x" + long + "y", loc(0, 3002)},
	})
}

func TestLookaround(t *testing.T) {
	runFind(t, []findCase{
		{`foo(?=bar)`, "foobaz foobar", loc(7, 10)},
		{`foo(?!bar)`, "foobar foobaz", loc(7, 10)},
		{`(?<=a)b`, "cb ab", loc(4, 5)},
		{`(?<!a)b`, "ab cb", loc(4, 5)},
		{`(?<![\w-])rm\b`, "farm x-rm rm", loc(10, 12)},
		{`(?<=ab|abcd)x`, "abcdx", loc(4, 5)},
		{`(?<=a+)b`, "aaab", loc(3, 4)},
		{`(?<=^\s*)x`, "  x x", loc(2, 3)},
		{`(?<=\bfoo )bar`, "afoo bar foo bar", loc(13, 16)},
		{"(?<=é)x", "éx", loc(2, 3)},
		{`(?<!^)a`, "aa", loc(1, 2)},
		{`(?=.*b)a`, "xab", loc(1, 2)},
		{`(?=.*b)a`, "xa", nil},
		{`^(?!.*--force).*push`, "git push", loc(0, 8)},
		{`^(?!.*--force).*push`, "git push --force", nil},
		{`(?!)`, "anything", nil},
		{`a|(?!)`, "xa", loc(1, 2)},
		{`x(?=(?<=x)y)`, "xy", loc(0, 1)},
		{`(?=(a+))a*b`, "aab", loc(0, 3)},
		{`(?<=(?=b)..)c`, "abc", nil},
		{`(?<=(?=a).)c`, "ac", loc(1, 2)},
		{`a(?=b|$)`, "ac a", loc(3, 4)},
	})
}

func TestAtomicAndBackrefs(t *testing.T) {
	runFind(t, []findCase{
		{`(?>a+)b`, "aab", loc(0, 3)},
		{`(?>a|ab)c`, "abc", nil},
		{`(?:a|ab)c`, "abc", loc(0, 3)},
		{`(?>a*)a`, "aaa", nil},
		{`(a+)b\1`, "aabaa", loc(0, 5)},
		{`(a+)b\1`, "aaba", loc(1, 4)},
		{`(?P<x>ab)\k<x>`, "xabab", loc(1, 5)},
		{`(?<x>ab)\k<1>`, "abab", loc(0, 4)},
		{`(?P<x>a)(?P=x)`, "aa", loc(0, 2)},
		{`(?i)(a)\1`, "aA", loc(0, 2)},
		{`(a)\1`, "aA", nil},
		{`(a)?b\1`, "b", nil},
		{`(\w+) \1`, "the the", loc(0, 7)},
		{`(['"])(.*?)\1`, `say "hi" 'x'`, loc(4, 8)},
		{`(?=(\w))\1x`, "ax", loc(0, 2)},
		{`(?>(a))\1`, "aa", loc(0, 2)},
		{`(?:(a)|b)*\1`, "aba", loc(0, 3)},
		{`(a)|\1`, "b", nil},
	})
}

func TestEmptyLoops(t *testing.T) {
	runFind(t, []findCase{
		{`(a*)*b`, "aaac", nil},
		{`(a*)*b`, "aab", loc(0, 3)},
		{`(?:)*`, "", loc(0, 0)},
		{`(?:a?)+b`, "aab", loc(0, 3)},
		{`(?:\b)*x`, "x", loc(0, 1)},
		{`(?:a|)*b`, "aab", loc(0, 3)},
		{`(?:|a)*`, "aa", loc(0, 0)},
		{`(?:|a)+`, "aa", loc(0, 0)},
		{`(?:a|)+`, "aa", loc(0, 2)},
		{`(?:a*?)*?b`, "aab", loc(0, 3)},
		{`(?:(?=a))*a`, "a", loc(0, 1)},
		{`(?:a*){3,}b`, "aab", loc(0, 3)},
		{`(?:a?){2,5}b`, "ab", loc(0, 2)},
		{`(?:x*)*y`, strings.Repeat("x", 50), nil},
	})
}

func TestInvalidUTF8Text(t *testing.T) {
	runFind(t, []findCase{
		{`.`, "\xff", loc(0, 1)},
		{`a`, "\xffa", loc(1, 2)},
		{`[^a]`, "\xff", loc(0, 1)},
		{"ÿ", "\xff", nil},
		{`\w`, "\xff", nil},
		{`\bx`, "\xffx", loc(1, 2)},
		{`.+`, "a\xe2\x82b", loc(0, 4)},
		{`(?<=\xff?)a`, "\xe2a", loc(1, 2)},
		{`.*b`, "\xe2\x82\xe2\x82\xacb", loc(0, 6)},
	})
}

func TestMatchString(t *testing.T) {
	re, err := Compile(`(?i)\bgit\s+reset\s+--hard\b`)
	if err != nil {
		t.Fatal(err)
	}
	for s, want := range map[string]bool{
		"git reset --hard":      true,
		"GIT  RESET --HARD ok":  true,
		"git reset --hardly":    false,
		"agit reset --hard":     false,
		"echo git reset --soft": false,
	} {
		got, err := re.MatchString(s)
		if err != nil || got != want {
			t.Errorf("MatchString(%q) = %v, %v; want %v", s, got, err, want)
		}
	}
	if re.String() != `(?i)\bgit\s+reset\s+--hard\b` {
		t.Errorf("String() = %q", re.String())
	}
}

func TestCompileErrors(t *testing.T) {
	for _, p := range []string{
		`(`, `)`, `a)`, `[a`, `[]`, `a**`, `a*{2}`, `*a`, `+`, `?`, `a|*`, `\y`, `\`,
		`(?<=a`, `\1`, `(a)\2`, `\k<nope>`, `x{3,2}`, `(?z)`, `(?-u)`, `\K`, `\G`,
		`[z-a]`, `\x{110000}`, `\x{D800}`, `\xZZ`, `\p{NoSuchClass}`, `(?P<1a>x)`,
		`(?P<a>x)(?P<a>y)`, `(?i)*`, `[\d-z]`, `x{2000000}`, "\xff",
		strings.Repeat("(", 1000) + strings.Repeat(")", 1000),
	} {
		if _, err := Compile(p); err == nil {
			t.Errorf("Compile(%q) succeeded, want error", p)
		}
	}
	for _, p := range []string{`(?!)`, `(?:)`, ``, `a{0}`, `(?i)`, `()`, `(?:){3}`, `[[:alpha:]-]`, `\b{start}`} {
		if _, err := Compile(p); err != nil {
			t.Errorf("Compile(%q): %v", p, err)
		}
	}
}

func TestBudget(t *testing.T) {
	re, err := Compile(`(a|a)*b`)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Repeat("a", 40) + "cb"
	got, err := re.FindIndex(s)
	if !errors.Is(err, ErrBudget) || got != nil {
		t.Fatalf("got %v, %v; want ErrBudget", got, err)
	}
	if _, err := re.MatchString(s); !errors.Is(err, ErrBudget) {
		t.Fatalf("MatchString: %v", err)
	}

	old := DefaultBudget
	defer func() { DefaultBudget = old }()
	DefaultBudget = 50
	re2, _ := Compile(`(?=.*z)x`)
	if _, err := re2.FindIndex("z" + strings.Repeat("x", 100)); !errors.Is(err, ErrBudget) {
		t.Errorf("lookahead steps should count against the budget, got %v", err)
	}
	re3, _ := Compile(`(?<=a.*)b`)
	if _, err := re3.FindIndex("a\n" + strings.Repeat("c", 100) + "b"); !errors.Is(err, ErrBudget) {
		t.Errorf("lookbehind steps should count against the budget, got %v", err)
	}
	DefaultBudget = 1_000_000
	if got, err := re.FindIndex("aab"); err != nil || !slices.Equal(got, []int{0, 3}) {
		t.Errorf("small input: %v, %v", got, err)
	}
}

func TestConcurrentUse(t *testing.T) {
	re, err := Compile(`(\w+)@(?=\w)(\w+)\.\1`)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan bool)
	for g := 0; g < 8; g++ {
		go func() {
			ok := true
			for i := 0; i < 2000; i++ {
				l, err := re.FindIndex("mail ab@cd.ab x")
				if err != nil || !slices.Equal(l, []int{5, 13}) {
					ok = false
				}
			}
			done <- ok
		}()
	}
	for g := 0; g < 8; g++ {
		if !<-done {
			t.Error("wrong result under concurrent use")
		}
	}
}

// TestNoPanic feeds random byte strings as patterns and texts.
func TestNoPanic(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	alphabet := []byte(`()[]{}?*+|\^$.-:=!<>&~,aAbB01 #ipsxUR` + "\n\xff\xe2")
	old := DefaultBudget
	DefaultBudget = 20000
	defer func() { DefaultBudget = old }()
	for i := 0; i < 50000; i++ {
		p := make([]byte, r.Intn(16))
		for j := range p {
			p[j] = alphabet[r.Intn(len(alphabet))]
		}
		re, err := Compile(string(p))
		if err != nil {
			continue
		}
		for k := 0; k < 3; k++ {
			s := make([]byte, r.Intn(20))
			for j := range s {
				s[j] = alphabet[r.Intn(len(alphabet))]
			}
			re.FindIndex(string(s))
		}
	}
}

func FuzzFindIndex(f *testing.F) {
	f.Add(`(?<=a+)b(?!c)`, "aab")
	f.Add(`(a|b)*?\1{2,}`, "abbb")
	f.Add(`[[:^alpha:]&&\d]+`, "a12")
	f.Fuzz(func(t *testing.T, pat, s string) {
		re, err := Compile(pat)
		if err != nil {
			return
		}
		got, err := re.FindIndex(s)
		if err == nil && got != nil && (got[0] < 0 || got[1] < got[0] || got[1] > len(s)) {
			t.Fatalf("bad location %v", got)
		}
	})
}
