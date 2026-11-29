package kit

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// Acceptance checks 2 and 6: on the same input, the Go code writes the same files and makes
// the same commits (paths, content, subject, Session line) as the kit's entry.py, and prints
// the same, refusals included; kit.py check says the same of both. Identifiers are random,
// so each run's new ones are numbered in the order they appear, and short hashes masked.

func findPython() string {
	for _, p := range []string{"python", "python3", "py"} {
		if path, err := exec.LookPath(p); err == nil {
			return path
		}
	}
	return ""
}

// normalizer replaces a run's drawn identifiers, in the order it first meets them, its
// folders and its commits' short hashes.
type normalizer struct {
	ids   map[string]string
	known map[string]bool
	roots []string
}

var (
	anyIDRe  = regexp.MustCompile(`\b[A-Z]-[0-9A-Z]{4}\b`)
	shortSHA = regexp.MustCompile(`\([0-9a-f]{9}\)`)
	indexRe  = regexp.MustCompile(`(?m)^index [0-9a-f]+\.\.[0-9a-f]+.*\n`)
)

func (n *normalizer) norm(s string) string {
	for _, r := range n.roots {
		s = strings.ReplaceAll(s, r, "<ROOT>")
		s = strings.ReplaceAll(s, filepath.ToSlash(r), "<ROOT>")
	}
	s = anyIDRe.ReplaceAllStringFunc(s, func(id string) string {
		if n.known[id] {
			return id
		}
		if _, ok := n.ids[id]; !ok {
			n.ids[id] = fmt.Sprintf("<%c%d>", id[0], len(n.ids)+1)
		}
		return n.ids[id]
	})
	s = shortSHA.ReplaceAllString(s, "(SHA)")
	return indexRe.ReplaceAllString(s, "")
}

type step struct {
	args   []string
	before func(root string) // edits made first, the same in both runs
}

func appendTo(rel, text string) func(string) {
	return func(root string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		old, _ := os.ReadFile(p)
		os.WriteFile(p, append(old, []byte(text)...), 0o600)
	}
}

func writeTo(rel, text string) func(string) {
	return func(root string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte(text), 0o600)
	}
}

func TestParityWithEntryPy(t *testing.T) {
	py := findPython()
	if py == "" {
		t.Skip("python is needed to compare with entry.py")
	}
	if _, err := os.Stat(filepath.Join("..", "..", "intent-kit", "tools", "entry.py")); err != nil {
		t.Skip("this project's entry.py isn't here")
	}
	dir := t.TempDir()
	d := func(name, text string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(text), 0o600)
		return p
	}
	tok := fakeToken()
	intent := d("intent.md", "---\nid: {ID}\ndate: 2026-11-29\ncaptured_from: hub\ntags: []\n---\n\n<!-- Verbatim human input. Do not edit. -->\nKeep it simple.\n")
	intentAuthor := d("intent-author.md", "---\nid: {ID}\nauthor: \"Some One\"\ndate: 2026-11-29\n---\n\nAnd fast.\n")
	intentCRLF := d("intent-crlf.md", "---\r\nid: {ID}\r\ndate: 2026-11-29\r\n---\r\n\r\nWindows line ends.\r\n")
	decision := d("decision.md", "---\nid: {ID}\ndate: 2026-11-29\nstatus: active\nfrom: [I-0001]\nagreed_by: [Owner]\nreplaces: D-AAAA\n---\n# Pick one\n\n**Decision:** {ID} picks.\n")
	lesson := d("lesson.md", "---\nid: {ID}\nfound_by: [Owner]\n---\n# Learned\n")
	research := d("research.md", "---\nid: {ID}\n---\n# A note on {ID}\n")
	concept := d("concept.md", "---\nid: {ID}\n---\n# A concept\n")
	experiment := d("experiment.md", "---\nid: {ID}\n---\n# An experiment\n")
	leak := d("leak.md", "---\nid: {ID}\nfound_by: [Owner]\n---\nThe key was "+tok+" and https://me:"+"Pa55w0rdXyz@host.\n")
	leakIntent := d("leak-intent.md", "---\nid: {ID}\n---\n\nMy token = "+"Q1w2E3r4T5y6U7\n")
	noAgreed := d("no-agreed.md", "---\nid: {ID}\n---\n# x\n")
	badReplaces := d("bad-replaces.md", "---\nid: {ID}\nagreed_by: []\nreplaces: [D-ZZZZ]\n---\n# x\n")
	noID := d("no-id.md", "---\nid: X\nfound_by: [Owner]\n---\n")

	steps := []step{
		{args: []string{"id", "R"}},
		{args: []string{"intent", "--slug", "keep-simple", "--file", intent}},
		{args: []string{"intent", "--slug", "and-fast", "--file", intentAuthor, "--no-commit"}},
		{args: []string{"decision", "--slug", "pick-one", "--file", decision, "--no-commit"}},
		{args: []string{"lesson", "--slug", "learned", "--file", lesson, "-m", "Lesson {ID}: learned"}},
		{args: []string{"research", "--slug", "a-note", "--file", research}},
		{args: []string{"concept", "--slug", "a-concept", "--file", concept}},
		{args: []string{"experiment", "--slug", "an-experiment", "--file", experiment}},
		{args: []string{"docs", "-m", "Vision and R-AB12: simple and fast"},
			before: func(root string) {
				appendTo("intent-kit/intent/vision.md", "- Simple and fast.\n")(root)
				appendTo("intent-kit/plan/requirements.md", "- **R-CD34** (target) Fast.\n")(root)
			}},
		{args: []string{"intent", "--slug", "crlf", "--file", intentCRLF, "--no-commit"}},
		{args: []string{"docs", "--entries-only"}},
		{args: []string{"docs", "--no-entries", "-m", "Vision: tidy"}, before: appendTo("intent-kit/intent/vision.md", "Tidy.\n")},
		{args: []string{"docs", "-m", "nothing"}},
		{args: []string{"docs", "--entries-only"}},
		{args: []string{"lesson", "--slug", "leak", "--file", leak}},
		{args: []string{"lesson", "--slug", "leak", "--file", leak, "--redact-secrets"}},
		{args: []string{"intent", "--slug", "kept", "--file", leakIntent, "--keep-secrets"}},
		{args: []string{"intent", "--slug", "kept-waiting", "--file", leakIntent, "--keep-secrets", "--no-commit"}},
		{args: []string{"docs", "--entries-only"}},
		{args: []string{"docs", "--entries-only", "--keep-secrets"}},
		{args: []string{"docs", "-m", "Vision: leak"}, before: appendTo("intent-kit/intent/vision.md", "password: "+"Q1w2E3r4T5y6U7\n")},
		{args: []string{"docs", "-m", "Vision: kept", "--keep-secrets"}},
		{args: []string{"decision", "--slug", "x", "--file", noAgreed}},
		{args: []string{"decision", "--slug", "x", "--file", badReplaces}},
		{args: []string{"lesson", "--slug", "Bad", "--file", lesson}},
		{args: []string{"lesson", "--slug", "x", "--file", noID}},
		{args: []string{"lesson", "--slug", "x", "--file", lesson, "--no-commit"}},
		{args: []string{"docs", "--redact-secrets"}},
		{args: []string{"docs", "--no-entries", "--entry", "x"}},
		{args: []string{"research", "--slug", "x", "--file", research, "--entry", "x"}},
		// a waiting entry named, with no document changes: committed alone
		{args: []string{"intent", "--slug", "named", "--file", intent, "--no-commit"}},
		{args: []string{"docs", "-m", "unused", "--entry", "intent-kit/intent/log/I-H4ND-by-hand.md"},
			before: writeTo("intent-kit/intent/log/I-H4ND-by-hand.md", "---\nid: I-H4ND\nauthor: Owner\n---\n\nBy hand.\n")},
		{args: []string{"docs", "-m", "Vision: the rest"}, before: appendTo("intent-kit/intent/vision.md", "The rest.\n")},
		// a waiting entry whose front matter is wrong is refused
		{args: []string{"docs", "-m", "x", "--entry", "intent-kit/intent/log/I-B4DD-bad.md"},
			before: writeTo("intent-kit/intent/log/I-B4DD-bad.md", "---\nid: I-B4DD\n---\n\nNo author.\n")},
		{args: []string{"docs", "-m", "x", "--entry", "intent-kit/intent/log/I-B4DE-bad.md"},
			before: writeTo("intent-kit/intent/log/I-B4DE-bad.md", "---\nid: I-0000\nauthor: x\n---\n")},
		{args: []string{"docs", "--entry", "intent-kit/plan/requirements.md"}},
	}

	for _, separate := range []bool{false, true} {
		name := "tracked"
		if separate {
			name = "separate"
		}
		t.Run(name, func(t *testing.T) {
			pyRoot, env := fixture(t, separate)
			goRoot, _ := fixture(t, separate)
			known := map[string]bool{"D-AAAA": true, "I-0001": true, "R-AB12": true, "R-CD34": true, "I-H4ND": true,
				"I-B4DD": true, "I-B4DE": true, "I-0000": true, "D-ZZZZ": true}
			for _, id := range anyIDRe.FindAllString(readAll(t, filepath.Join(pyRoot, "intent-kit", "tools")), -1) {
				known[id] = true
			}
			pn := &normalizer{ids: map[string]string{}, known: known, roots: []string{pyRoot, dir}}
			gn := &normalizer{ids: map[string]string{}, known: known, roots: []string{goRoot, dir}}
			for i, s := range steps {
				if s.before != nil {
					s.before(pyRoot)
					s.before(goRoot)
				}
				cmd := exec.Command(py, append([]string{filepath.Join("intent-kit", "tools", "entry.py")}, s.args...)...)
				cmd.Dir, cmd.Env = pyRoot, env
				var pout, perr strings.Builder
				cmd.Stdout, cmd.Stderr = &pout, &perr
				err := cmd.Run()
				pcode := 0
				if ee, ok := err.(*exec.ExitError); ok {
					pcode = ee.ExitCode()
				} else if err != nil {
					t.Fatal(err)
				}
				gcode, gout, gerr := goEntry(goRoot, env, s.args...)
				if pcode != gcode {
					t.Errorf("step %d %v: exit %d from entry.py, %d from Go\npy: %s%s\ngo: %s%s", i, s.args, pcode, gcode, pout.String(), perr.String(), gout, gerr)
					continue
				}
				if pcode == 2 {
					continue // a wrong command line: argparse's wording isn't kept
				}
				po, ge := pn.norm(asImgr(universal([]byte(pout.String()))+"|"+universal([]byte(perr.String())))), gn.norm(gout+"|"+gerr)
				t.Logf("step %d %v: %d %s", i, s.args, pcode, po)
				if po != ge {
					t.Errorf("step %d %v:\nentry.py: %q\nGo:       %q", i, s.args, po, ge)
				}
			}
			pRepo, gRepo := kitRepo(pyRoot, separate), kitRepo(goRoot, separate)
			logArgs := []string{"log", "-p", "--no-color", "--format=commit%n%B", "--no-renames"}
			if pl, gl := pn.norm(gitOut(t, pRepo, logArgs...)), gn.norm(gitOut(t, gRepo, logArgs...)); pl != gl {
				t.Errorf("the histories differ:\n--- entry.py:\n%s\n--- Go:\n%s", pl, gl)
			}
			if ps, gs := gitOut(t, pRepo, "status", "--porcelain", "-uall"), gitOut(t, gRepo, "status", "--porcelain", "-uall"); pn.norm(ps) != gn.norm(gs) {
				t.Errorf("the checkouts differ: %q, %q", ps, gs)
			}
			// kit.py check says the same of both
			check := func(root string, n *normalizer) (int, string) {
				cmd := exec.Command(py, filepath.Join("intent-kit", "tools", "kit.py"), "check")
				cmd.Dir, cmd.Env = root, env
				out, err := cmd.CombinedOutput()
				code := 0
				if ee, ok := err.(*exec.ExitError); ok {
					code = ee.ExitCode()
				}
				return code, n.norm(universal(out))
			}
			// the stray hand-written entries are a person's business, not the tools'
			for _, root := range []string{pyRoot, goRoot} {
				os.Remove(filepath.Join(root, "intent-kit/intent/log/I-B4DD-bad.md"))
				os.Remove(filepath.Join(root, "intent-kit/intent/log/I-B4DE-bad.md"))
			}
			pc, po := check(pyRoot, pn)
			gc, gout := check(goRoot, gn)
			if pc != gc || po != gout {
				t.Errorf("kit.py check differs:\nentry.py's (%d): %s\nGo's (%d): %s", pc, po, gc, gout)
			}
			if strings.Contains(gout, "differs from the commit") || strings.Contains(gout, "used more than once") {
				t.Errorf("kit.py check finds a problem with the Go code's entries: %s", gout)
			}
		})
	}
}

func readAll(t *testing.T, dir string) string {
	var b strings.Builder
	files, _ := filepath.Glob(filepath.Join(dir, "*.py"))
	for _, f := range files {
		data, _ := os.ReadFile(f)
		b.Write(data)
	}
	return b.String()
}

// The secret detectors find what record_secrets.find finds, at the same places: tricky
// boundaries, Unicode, overlaps and private keys. The texts are built at run time, so no
// file holds a likely secret.
func TestSecretsParityWithPython(t *testing.T) {
	py := findPython()
	tools, _ := filepath.Abs(filepath.Join("..", "..", "intent-kit", "tools"))
	if py == "" || !isFile(filepath.Join(tools, "record_secrets.py")) {
		t.Skip("python and the kit's record_secrets.py are needed")
	}
	gh := "gh" + "p_" + strings.Repeat("a1B2c3D4e5", 4)
	key := func(body string) string {
		return "-----BEGIN " + "RSA PRIVATE KEY-----" + body + "-----END " + "RSA PRIVATE KEY-----"
	}
	texts := []string{
		"plain words",
		"x " + gh + " y", "é" + gh, "_" + gh, "-" + gh, gh + "é",
		"AKIA" + "ABCDEFGHIJKLMNOP", "AKIA" + "ABCDEFGHIJKLMNOPé", "AKIA" + "ABCDEFGHIJKLMNOP-AKIA" + "QRSTUVWXYZ234567",
		"sk-" + "ant-" + strings.Repeat("x", 30), "sk-" + strings.Repeat("ab12", 9), "sk-" + "proj-" + strings.Repeat("Zx9", 12),
		"https://user:" + "s3cr3tPassw0rd@host", "postgres://u:" + "aaaaaaaa@h",
		"api_key: \"" + "Q1w2E3r4T5y6U7" + "\"", "PASSWORD=" + "Q1w2E3r4T5y6U7xx", "token = " + "Q1w2E3r4T5y6U7",
		"password = " + "example_example_1", "\\\"secret\\\": \\\"" + "Zz9Yy8Xx7Ww6Vv5" + "\\\"",
		"eyJ" + "abcdefgh12.eyJ" + "ijklmnop34.qrstuvwx56",
		"AIza" + strings.Repeat("Ab1_", 9) + "x",
		key("\n" + strings.Repeat("MIIEow", 10) + "\n"), key("\nshort\n"), key(strings.Repeat("é", 25)),
		key("\n"+strings.Repeat("A", 30)+"\n") + " and " + key("\n"+strings.Repeat("B", 30)+"\n"),
		"-----BEGIN " + "PRIVATE KEY-----" + strings.Repeat("x", 30) + gh + "-----END " + "PRIVATE KEY-----",
		"ü " + gh + " then " + "https://me:" + "Pa55w0rdXyz@host and token=" + "Q1w2E3r4T5y6U7",
	}
	data, _ := json.Marshal(texts)
	script := "import json, sys\nsys.path.insert(0, sys.argv[1])\nimport record_secrets as rs\n" +
		"texts = json.loads(sys.stdin.buffer.read().decode('utf-8'))\n" +
		"print(json.dumps([[[k, len(s), len(t[:a]), rs.sha(s)] for k, s, a, b in rs.find(t)] for t in texts]))\n"
	cmd := exec.Command(py, "-I", "-c", script, tools)
	cmd.Stdin = strings.NewReader(string(data))
	cmd.Env = append(os.Environ(), "PYTHONUTF8=1", "PYTHONDONTWRITEBYTECODE=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("python: %v", err)
	}
	var want [][][]any
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatalf("python said %s: %v", out, err)
	}
	for i, text := range texts {
		var got [][]any
		for _, h := range findSecrets(text) {
			got = append(got, []any{h.kind, float64(utf8.RuneCountInString(h.s)), float64(utf8.RuneCountInString(text[:h.start])), sha(h.s)})
		}
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want[i])
		if string(g) != string(w) && !(len(got) == 0 && len(want[i]) == 0) {
			t.Errorf("text %d: Go %s, Python %s", i, g, w)
		}
	}
}

// asImgr is what a Python tool prints with the tools it names given as imgr's commands, which
// imgr names since the switch to imgr (R-BY45): the rest is compared as it was.
func asImgr(s string) string {
	tools := `[\w./-]*tools/`
	for _, r := range [][2]string{
		{`python ` + tools + `kit\.py `, "imgr kit "},
		{`python ` + tools + `record_secrets\.py`, "imgr record-secrets"},
		{`python ` + tools + `entry\.py `, "imgr entry "},
		{tools + `entry\.py docs`, "imgr entry docs"},
		{"`entry[.]py docs`", "`imgr entry docs`"},
		{tools + `kit\.py whoami`, "imgr kit whoami"},
		{`\(` + tools + `sync\.py\)`, "(imgr sync)"},
		{`see extract_human_messages\.py --list`, "see imgr extract --list"},
		{`compare one with ` + tools + `extract_human_messages\.py, and look for a kit upgrade`,
			"compare one with what imgr extract reads, and look for an imgr update"},
		{"`capture_session[.]py` hooks", "`imgr capture-session` hooks"},
		{`\(replaced by entry\.py\)`, "(replaced by imgr entry)"},
	} {
		s = regexp.MustCompile(r[0]).ReplaceAllLiteralString(s, r[1])
	}
	return s
}
