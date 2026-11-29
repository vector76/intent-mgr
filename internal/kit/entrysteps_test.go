package kit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// Acceptance checks 2 and 6 of W-MZ75, as golden files (golden_test.go): what imgr entry
// writes and commits (paths, content, subject, Session line) and prints, refusals included,
// in both layouts, and what imgr kit check then says of it. Identifiers are random, so each
// run's new ones are numbered in the order they appear, and short hashes masked.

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
	before func(root string) // edits made first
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

func TestEntrySteps(t *testing.T) {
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
		t.Run(layoutName(separate), func(t *testing.T) {
			root, env := fixture(t, separate)
			home := t.TempDir() // where check looks for the user's settings and transcripts
			env = withEnv(env, "HOME="+home, "USERPROFILE="+home)
			known := map[string]bool{"D-AAAA": true, "I-0001": true, "R-AB12": true, "R-CD34": true, "I-H4ND": true,
				"I-B4DD": true, "I-B4DE": true, "I-0000": true, "D-ZZZZ": true}
			n := &normalizer{ids: map[string]string{}, known: known, roots: []string{root, dir, home}}
			var b strings.Builder
			for i, s := range steps {
				if s.before != nil {
					s.before(root)
				}
				code, out, errs := goEntry(root, env, s.args...)
				fmt.Fprintf(&b, "== step %d: entry %s: exit %d\n%s\n", i, n.norm(strings.Join(s.args, " ")), code, n.norm(out+"|"+errs))
			}
			repo := kitRepo(root, separate)
			b.WriteString("== history\n" + n.norm(gitOut(t, repo, "log", "-p", "--no-color", "--format=commit%n%B", "--no-renames")))
			b.WriteString("== status\n" + n.norm(gitOut(t, repo, "status", "--porcelain", "-uall")))
			// the stray hand-written entries are a person's business, not the tools'
			os.Remove(filepath.Join(root, "intent-kit/intent/log/I-B4DD-bad.md"))
			os.Remove(filepath.Join(root, "intent-kit/intent/log/I-B4DE-bad.md"))
			var out, errb strings.Builder
			code := KitRun(root, env, []string{"check"}, &out, &errb)
			check := n.norm(out.String() + errb.String())
			fmt.Fprintf(&b, "== imgr kit check: exit %d\n%s", code, check)
			if strings.Contains(check, "differs from the commit") || strings.Contains(check, "used more than once") {
				t.Errorf("imgr kit check finds a problem with the entries: %s", check)
			}
			golden(t, t.Name(), b.String())
		})
	}
}

// The secret detectors' findings, at their places: tricky boundaries, Unicode, overlaps and
// private keys, as the golden file recorded when they were compared with record_secrets.find.
// The texts are built at run time, so no file holds a likely secret; the golden file gives
// each finding's kind, length, place and hash.
func TestSecretFindings(t *testing.T) {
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
		"api_key: \"" + "Q1w2E3r4T5y6U7" + "\"", "PASSWORD=" + "Q1w2E3r4T5y6U7xx", "token = " + "Q1w2E3r4T5y6U7",
		"password = " + "example_example_1", "\\\"secret\\\": \\\"" + "Zz9Yy8Xx7Ww6Vv5" + "\\\"",
		"eyJ" + "abcdefgh12.eyJ" + "ijklmnop34.qrstuvwx56",
		"AIza" + strings.Repeat("Ab1_", 9) + "x",
		key("\n" + strings.Repeat("MIIEow", 10) + "\n"), key("\nshort\n"), key(strings.Repeat("é", 25)),
		key("\n"+strings.Repeat("A", 30)+"\n") + " and " + key("\n"+strings.Repeat("B", 30)+"\n"),
		"-----BEGIN " + "PRIVATE KEY-----" + strings.Repeat("x", 30) + gh + "-----END " + "PRIVATE KEY-----",
		"ü " + gh + " then " + "https://me:" + "Pa55w0rdXyz@host and token=" + "Q1w2E3r4T5y6U7",
	}
	var b strings.Builder
	for i, text := range texts {
		got := [][]any{}
		for _, h := range findSecrets(text) {
			got = append(got, []any{h.kind, utf8.RuneCountInString(h.s), utf8.RuneCountInString(text[:h.start]), sha(h.s)})
		}
		data, _ := json.Marshal(got)
		fmt.Fprintf(&b, "text %d: %s\n", i, data)
	}
	golden(t, t.Name(), b.String())
}
