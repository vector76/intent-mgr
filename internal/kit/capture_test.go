package kit

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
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

// lightEdit and the difflib port agree with the kit's light_edit, which uses Python's
// difflib.SequenceMatcher, over edits of every size.
func TestLightEditParityWithPython(t *testing.T) {
	py := findPython()
	tools, _ := filepath.Abs(filepath.Join("..", "..", "intent-kit", "tools"))
	if py == "" || !isFile(filepath.Join(tools, "extract_human_messages.py")) {
		t.Skip("python and the kit's extract_human_messages.py are needed")
	}
	vocab := strings.Fields("the a notes export fast slow keep it simple [home] [REDACTED:ab12] please, Markdown. um uh x y z é ü (paren) --- ...")
	rng := rand.New(rand.NewPCG(7, 11))
	sentence := func(n int) []string {
		w := make([]string, n)
		for i := range w {
			w[i] = vocab[rng.IntN(len(vocab))]
		}
		return w
	}
	var pairs [][2]string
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
		pairs = append(pairs, [2]string{strings.Join(a, " "), strings.Join(b, " ")})
	}
	data, _ := json.Marshal(pairs)
	script := "import json, sys, os\nsys.path.insert(0, sys.argv[1])\nos.chdir(sys.argv[1])\nimport extract_human_messages as x\n" +
		"pairs = json.loads(sys.stdin.buffer.read().decode('utf-8'))\n" +
		"print(json.dumps([[x.light_edit(a, b), x.difflib.SequenceMatcher(None, x._words(a), x._words(b), autojunk=False).get_opcodes()] for a, b in pairs]))\n"
	cmd := exec.Command(py, "-I", "-c", script, tools)
	cmd.Stdin = strings.NewReader(string(data))
	cmd.Env = append(os.Environ(), "PYTHONUTF8=1", "PYTHONDONTWRITEBYTECODE=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("python: %v", err)
	}
	var want [][]any
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatalf("python said %.200s: %v", out, err)
	}
	light := 0
	for _, w := range want {
		if w[0] == true {
			light++
		}
	}
	if light == 0 || light == len(want) {
		t.Fatalf("the cases are all one way: %d of %d light", light, len(want))
	}
	names := map[byte]string{'r': "replace", 'd': "delete", 'i': "insert", 'e': "equal"}
	for i, p := range pairs {
		var ops [][]any
		for _, o := range opcodes(editWords(p[0]), editWords(p[1])) {
			ops = append(ops, []any{names[o.tag], o.a1, o.a2, o.b1, o.b2})
		}
		if ops == nil {
			ops = [][]any{}
		}
		got, _ := json.Marshal([]any{lightEdit(p[0], p[1]), ops})
		wn, _ := json.Marshal(want[i])
		if string(got) != string(wn) {
			t.Errorf("%q -> %q: Go %s, Python %s", p[0], p[1], got, wn)
		}
	}
}
