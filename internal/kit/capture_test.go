package kit

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// With no hub and no Python: a session is listed with its marks, a message is captured with
// its author, and words holding a likely secret commit nothing and name the kind, never the value.
func TestExtractWithoutHub(t *testing.T) {
	for _, separate := range []bool{false, true} {
		root, env := fixture(t, separate)
		home := t.TempDir()
		sessions(t, root, home)
		env = withEnv(env, "HOME="+home, "USERPROFILE="+home)
		code, out, errs := goExtract(root, env, sidA, "--list")
		if code != 0 || !strings.Contains(out, "[program?] Build the notes tool") || !strings.Contains(out, "[dialog] 1. SQLite") ||
			!strings.Contains(out, "Session author: Owner") || !strings.Contains(out, "0 of 11 message(s)") {
			t.Fatalf("list: %d %s%s", code, out, errs)
		}
		code, out, errs = goExtract(root, env, sidA, "--slug", "token", "--msg", "6")
		if code != 1 || !strings.Contains(errs, "GitHub token") || strings.Contains(errs, fakeToken()) || strings.Contains(out, fakeToken()) {
			t.Fatalf("a secret: %d %s%s", code, out, errs)
		}
		if st := gitOut(t, kitRepo(root, separate), "status", "--porcelain", "-uall"); st != "" {
			t.Fatalf("a refused secret left %q", st)
		}
		code, out, errs = goExtract(root, env, sidA, "--slug", "token", "--msg", "6", "--redact-secrets")
		if code != 0 || !strings.Contains(out, "redacted 1 possible secret(s)") {
			t.Fatalf("redacted: %d %s%s", code, out, errs)
		}
		code, out, errs = goExtract(root, env, sidB, "--slug", "inherited", "--msg", "1")
		if code != 0 {
			t.Fatalf("inherited: %d %s%s", code, out, errs)
		}
		body := gitOut(t, kitRepo(root, separate), "show", "HEAD")
		if !strings.Contains(body, "captured_from: session "+sidA) || !strings.Contains(body, "author: Owner") ||
			!strings.Contains(body, "Capture I-") || !strings.Contains(body, "Session: test-session") {
			t.Fatalf("the inherited entry: %s", body)
		}
		code, out, _ = goExtract(root, env, sidB, "--list")
		if code != 0 || !strings.Contains(out, "  1* ") {
			t.Fatalf("after capture: %s", out)
		}
	}
}

func TestExtractWrites(t *testing.T) {
	for args, want := range map[string]bool{
		"s --list": false, "s": false, "s --slug x --msg 1": true, "s --sl x --msg 1": true, "s --slug x --list": false, "--help": false,
	} {
		if got := ExtractWrites(strings.Fields(args)); got != want {
			t.Errorf("%q: %v, want %v", args, got, want)
		}
	}
}

// lightEdit and the difflib port (difflib.SequenceMatcher's opcodes, autojunk off), over
// edits of every size: the opcodes always rebuild the edited words from the original, and a
// light edit is one that keeps most words or changes only a few (R-PJP0's light edits).
func TestLightEdit(t *testing.T) {
	names := map[byte]string{'r': "replace", 'd': "delete", 'i': "insert", 'e': "equal"}
	show := func(ops []opcode) string {
		var parts []string
		for _, o := range ops {
			parts = append(parts, fmt.Sprintf("%s %d %d %d %d", names[o.tag], o.a1, o.a2, o.b1, o.b2))
		}
		return strings.Join(parts, "; ")
	}
	// opcodes are contiguous, cover both lists, say equal only of equal words, and rebuild b
	valid := func(a, b []string, ops []opcode) string {
		i, j := 0, 0
		var rebuilt []string
		for n, o := range ops {
			if o.a1 != i || o.b1 != j || o.a2 < o.a1 || o.b2 < o.b1 {
				return fmt.Sprintf("opcode %d doesn't follow on", n)
			}
			if n > 0 && o.tag == ops[n-1].tag {
				return fmt.Sprintf("opcodes %d and %d are both %s", n-1, n, names[o.tag])
			}
			switch o.tag {
			case 'e':
				if o.a2-o.a1 != o.b2-o.b1 || o.a2 == o.a1 || strings.Join(a[o.a1:o.a2], " ") != strings.Join(b[o.b1:o.b2], " ") {
					return fmt.Sprintf("opcode %d says equal of %q and %q", n, a[o.a1:o.a2], b[o.b1:o.b2])
				}
			case 'r':
				if o.a2 == o.a1 || o.b2 == o.b1 {
					return fmt.Sprintf("opcode %d replaces nothing", n)
				}
			case 'd':
				if o.a2 == o.a1 || o.b2 != o.b1 {
					return fmt.Sprintf("opcode %d isn't a deletion", n)
				}
			case 'i':
				if o.a2 != o.a1 || o.b2 == o.b1 {
					return fmt.Sprintf("opcode %d isn't an insertion", n)
				}
			default:
				return fmt.Sprintf("opcode %d has tag %q", n, o.tag)
			}
			rebuilt = append(rebuilt, b[o.b1:o.b2]...)
			i, j = o.a2, o.b2
		}
		if i != len(a) || j != len(b) {
			return fmt.Sprintf("the opcodes end at %d, %d of %d, %d", i, j, len(a), len(b))
		}
		if strings.Join(rebuilt, " ") != strings.Join(b, " ") {
			return "the opcodes don't rebuild the edited words"
		}
		return ""
	}

	// difflib's own answers for small cases (the first is its documentation's example)
	for _, c := range []struct{ a, b, want string }{
		{"q a b x c d", "a b y c d f", "delete 0 1 0 0; equal 1 3 0 2; replace 3 4 2 3; equal 4 6 3 5; insert 6 6 5 6"},
		{"a b", "", "delete 0 2 0 0"},
		{"", "x", "insert 0 0 0 1"},
		{"", "", ""},
		{"x y z", "x q z", "equal 0 1 0 1; replace 1 2 1 2; equal 2 3 2 3"},
		{"a b c d", "b c d e", "delete 0 1 0 0; equal 1 4 0 3; insert 4 4 3 4"},
		{"a b a b", "b a b a", "insert 0 0 0 1; equal 0 3 1 4; delete 3 4 4 4"},
	} {
		if got := show(opcodes(strings.Fields(c.a), strings.Fields(c.b))); got != c.want {
			t.Errorf("opcodes(%q, %q) = %s, want %s", c.a, c.b, got, c.want)
		}
	}

	// the words compared: lowercase, edge punctuation dropped, a redaction marker as one word
	if got := strings.Join(editWords(`Keep it (simple), PLEASE... [home]\notes [REDACTED:ab12] --- é`), " "); got != "keep it simple please [] [] é" {
		t.Errorf("editWords: %q", got)
	}

	for _, c := range []struct {
		original, edited string
		light            bool
	}{
		{"Keep it simple.", "Keep it simple.", true},
		{"Keep it simple.", "keep it simple", true},                                  // case and punctuation don't count
		{"Keep it simple.", "", false},                                               // nothing left
		{"Keep it simple.", "...", false},                                            // no words left
		{"Keep the notes simple, um, please", "Keep the notes simple, please", true}, // filler dropped
		{"Keep teh notes simple and fast", "Keep the notes simple and fast", true},   // a typo fixed
		{`Use the notes folder at C:\Users\someone\notes for everything we store, um, please`,
			`Use the notes folder at [home]\notes for everything we store, please`, true}, // a path redacted
		{"My token is abc123 for the export service", "My token is [REDACTED:ab12] for the export service", true},
		{`Use the notes folder at C:\Users\someone\notes for everything we store, um, please`,
			"Store everything in one place under the home folder.", false}, // a rewrite
		{"a b c d e f g h", "a b c d w x y z", false},                                // four of eight changed, and more than three
		{"a b c d e f g h i j k l", "a b c d e f g h i x y z", true},                 // three changed
		{"a b c d e f g h i j k l m n o p", "a b c d e f g h i j k l w x y z", true}, // three quarters kept
		{"Markdown please", "PDF and Markdown, dated and fast", false},
	} {
		if got := lightEdit(c.original, c.edited); got != c.light {
			t.Errorf("lightEdit(%q, %q) = %v, want %v", c.original, c.edited, got, c.light)
		}
	}

	// random edits of every size
	vocab := strings.Fields("the a notes export fast slow keep it simple [home] [REDACTED:ab12] please, Markdown. um uh x y z é ü (paren) --- ...")
	rng := rand.New(rand.NewPCG(7, 11))
	sentence := func(n int) []string {
		w := make([]string, n)
		for i := range w {
			w[i] = vocab[rng.IntN(len(vocab))]
		}
		return w
	}
	light := 0
	for i := 0; i < 400; i++ {
		a := sentence(rng.IntN(30))
		b := append([]string(nil), a...)
		for e := rng.IntN(1 + len(a)/2 + 3); e > 0; e-- {
			switch p := rng.IntN(len(b) + 1); rng.IntN(3) {
			case 0:
				b = append(b[:p], append([]string{vocab[rng.IntN(len(vocab))]}, b[p:]...)...)
			case 1:
				if p < len(b) {
					b = append(b[:p], b[p+1:]...)
				}
			default:
				if p < len(b) {
					b[p] = vocab[rng.IntN(len(vocab))]
				}
			}
		}
		orig, edited := strings.Join(a, " "), strings.Join(b, " ")
		wa, wb := editWords(orig), editWords(edited)
		ops := opcodes(wa, wb)
		if msg := valid(wa, wb, ops); msg != "" {
			t.Errorf("pair %d %q -> %q: %s (%s)", i, orig, edited, msg, show(ops))
		}
		// as many words kept in place as the longest common subsequence allows, at most
		kept := 0
		for _, o := range ops {
			if o.tag == 'e' {
				kept += o.a2 - o.a1
			}
		}
		if lcs := lcsLen(wa, wb); kept > lcs {
			t.Errorf("pair %d: %d words equal, more than the %d in common", i, kept, lcs)
		}
		le := lightEdit(orig, edited)
		if le {
			light++
		}
		if strings.Join(wa, " ") == strings.Join(wb, " ") && len(wb) > 0 && !le {
			t.Errorf("pair %d: the same words aren't a light edit", i)
		}
		if len(wb) == 0 && le {
			t.Errorf("pair %d: no words is a light edit", i)
		}
	}
	if light == 0 || light == 400 {
		t.Fatalf("the cases are all one way: %d of 400 light", light)
	}
}

// lcsLen is the length of the longest common subsequence of a and b.
func lcsLen(a, b []string) int {
	prev := make([]int, len(b)+1)
	for i := range a {
		cur := make([]int, len(b)+1)
		for j := range b {
			if a[i] == b[j] {
				cur[j+1] = prev[j] + 1
			} else {
				cur[j+1] = max(cur[j], prev[j+1])
			}
		}
		prev = cur
	}
	return prev[len(b)]
}
