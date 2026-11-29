package kit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// imgr extract on built transcripts (W-0JJR): the transcripts, and the steps that list and
// capture their messages, each checked for what the requirements ask of it.

func jsonl(t *testing.T, path string, recs ...map[string]any) {
	t.Helper()
	var b bytes.Buffer
	for _, r := range recs {
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func human(ts, sid string, content any) map[string]any {
	return map[string]any{"type": "user", "timestamp": ts, "sessionId": sid, "origin": map[string]any{"kind": "human"},
		"message": map[string]any{"role": "user", "content": content}}
}

func agent(ts, sid, text string, extra ...string) map[string]any {
	r := map[string]any{"type": "assistant", "timestamp": ts, "sessionId": sid,
		"message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}}}}
	for _, f := range extra {
		r[f] = true
	}
	return r
}

const (
	sidA = "aaaa1111-0000-4000-8000-000000000001" // local: in Claude's folders for the project
	sidB = "bbbb2222-0000-4000-8000-000000000002" // forked from A, known from the record
	sidC = "cccc3333-0000-4000-8000-000000000003" // from the record, whose author isn't noted
)

// sessions writes the three sessions for a fixture rooted at root, with home as the user's
// home folder (where Claude keeps its transcripts).
func sessions(t *testing.T, root, home string) {
	ts := func(s string) string { return "2026-11-29T10:" + s + ".000Z" }
	dialog := map[string]any{"type": "user", "timestamp": ts("08:00"), "sessionId": sidA,
		"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "content": "answered"}}},
		"toolUseResult": map[string]any{
			"questions": []any{
				map[string]any{"question": "Which database?", "options": []any{
					map[string]any{"label": "SQLite", "description": "one file"}, map[string]any{"label": "Postgres"}}},
				map[string]any{"question": "Which colors?", "multiSelect": true, "options": []any{
					map[string]any{"label": "Red"}, map[string]any{"label": "Blue"}, map[string]any{"label": "Green"}}},
				map[string]any{"question": "Anything else?", "options": []any{map[string]any{"label": "No"}}},
				map[string]any{"question": "Skipped?", "options": []any{map[string]any{"label": "x"}}},
			},
			"answers": map[string]any{"Which database?": "SQLite", "Which colors?": "Red, Blue", "Anything else?": "Keep it small",
				"Skipped?": "[User did not answer this question]"},
			"annotations": map[string]any{"Which database?": map[string]any{"notes": "small is fine"}},
		}}
	a := filepath.Join(home, ".claude", "projects", mangle(resolve(root)), sidA+".jsonl")
	jsonl(t, a,
		map[string]any{"type": "user", "timestamp": ts("01:00"), "sessionId": sidA,
			"message": map[string]any{"role": "user", "content": "Build the notes tool, as the brief says."}},
		agent(ts("02:00"), sidA, "Which format? Should exports be Markdown or PDF?\nAnd should they\n  be dated?"),
		agent(ts("02:30"), sidA, "Sidechain question?", "isSidechain"),
		human(ts("03:00"), sidA, "Markdown, please."),
		map[string]any{"type": "queue-operation", "operation": "enqueue", "timestamp": ts("04:00"), "sessionId": sidA, "content": "Also keep it fast."},
		map[string]any{"type": "queue-operation", "operation": "remove", "timestamp": ts("04:30"), "sessionId": sidA, "content": "Also keep it fast."},
		map[string]any{"type": "queue-operation", "operation": "enqueue", "timestamp": ts("05:00"), "sessionId": sidA, "content": "yes"},
		human(ts("05:01"), sidA, "yes"),
		map[string]any{"type": "user", "timestamp": ts("06:00"), "sessionId": sidA, "isMeta": true,
			"message": map[string]any{"role": "user", "content": "meta words"}},
		human(ts("07:00"), sidA, "<system-reminder>not the person</system-reminder>"),
		dialog,
		agent(ts("09:00"), sidA, "Did you mean to paste that token?"),
		human(ts("10:00"), sidA, "My token is "+fakeToken()+" for the export service"),
		human(ts("11:00"), sidA, "Use the notes folder at C:\\Users\\someone\\notes for everything we store, um, please"),
		human(ts("12:00"), sidA, "Alice wants dark mode."),
		human(ts("13:00"), sidA, []any{map[string]any{"type": "text", "text": "[Request interrupted by user]"}}),
		map[string]any{"type": "user", "timestamp": ts("14:00"), "sessionId": sidA, "origin": map[string]any{"kind": "task-notification"},
			"message": map[string]any{"role": "user", "content": "A task finished."}},
		map[string]any{"type": "queue-operation", "operation": "enqueue", "timestamp": ts("13:59"), "sessionId": sidA, "content": "A task finished."},
		human(ts("15:00"), sidA, "<div>pasted HTML is the person's</div>"),
		human(ts("16:00"), sidA, "yes"),
		human(ts("17:00"), sidA, "Notes are plain text, \u00e9t\u00e9 included \U0001F600, and the list stays readable when a message runs on well past ninety characters."),
	)
	rec := filepath.Join(root, "intent-kit", "record", "sessions")
	b := filepath.Join(rec, "2026-11-29_"+sidB+".jsonl")
	jsonl(t, b,
		map[string]any{"type": "derived-from", "sessions": []any{map[string]any{"id": sidA, "via": "fork"}, map[string]any{"id": "launcher", "via": "launch"}}},
		human(ts("03:00"), sidB, "Markdown, please."),
		human(ts("12:00"), sidB, "Alice wants dark mode."),
		agent(ts("19:00"), sidB, "Anything more?"),
		human(ts("20:00"), sidB, "And add search."),
	)
	os.WriteFile(filepath.Join(rec, "2026-11-29_"+sidB+".author"), []byte("Owner\n"), 0o600)
	jsonl(t, filepath.Join(rec, "2026-11-29_"+sidC+".jsonl"),
		map[string]any{"type": "user", "timestamp": ts("30:00"), "sessionId": sidC, "promptSource": "sdk",
			"message": map[string]any{"role": "user", "content": "A headless prompt."}},
		human(ts("31:00"), sidC, "Somebody's words."),
	)
}

func goExtract(dir string, env []string, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := Extract(dir, env, args, &out, &errb)
	return code, out.String(), errb.String()
}

func withEnv(env []string, kv ...string) []string {
	out := append([]string(nil), env...)
	return append(out, kv...)
}

// xres is what one imgr extract step did: its exit code and output, and the state of the
// kit's repository (and, in the separate layout, the code repository) just before it ran.
type xres struct {
	code           int
	out, errs      string
	root, repo     string
	separate       bool
	head, codeHead string
	status         string
}

// xListRe is one line of imgr extract --list: number, mark, timestamp, the message as shown.
var xListRe = regexp.MustCompile(`^ *(\d+)([*c ]) (\S+)  (.*)$`)

// listIs checks the list's messages, in order, each as its mark (" ", "*" or "c") followed
// by the message as shown with its labels; the session's author; and the count line.
func (r xres) listIs(t *testing.T, author string, done int, want ...string) {
	t.Helper()
	if r.code != 0 || r.errs != "" {
		t.Fatalf("list: exit %d, %q", r.code, r.errs)
	}
	var got []string
	for _, line := range strings.Split(r.out, "\n") {
		if m := xListRe.FindStringSubmatch(line); m != nil {
			if m[1] != strconv.Itoa(len(got)+1) {
				t.Errorf("list numbers %s after %d", m[1], len(got))
			}
			got = append(got, m[2]+m[4])
		}
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the list:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(r.out, "\nSession author: "+author+"\n") {
		t.Errorf("the list doesn't name the author %q: %s", author, r.out)
	}
	if c := fmt.Sprintf("\n%d of %d message(s) are in an intent entry on main or this branch (*)", done, len(want)); !strings.Contains(r.out, c) {
		t.Errorf("the list lacks %q: %s", c, r.out)
	}
}

// unchanged checks that the step left both repositories as they were.
func (r xres) unchanged(t *testing.T) {
	t.Helper()
	if h := gitOut(t, r.repo, "rev-parse", "HEAD"); h != r.head {
		t.Errorf("a commit was made")
	}
	if s := gitOut(t, r.repo, "status", "--porcelain", "-uall"); s != r.status {
		t.Errorf("the checkout changed: %q, was %q", s, r.status)
	}
	if r.separate {
		if h := gitOut(t, r.root, "rev-parse", "HEAD"); h != r.codeHead {
			t.Errorf("a commit was made in the code repository")
		}
	}
}

// refused checks a refusal: exit 1, nothing on standard output, each of the parts in its
// message, and nothing written or committed.
func (r xres) refused(t *testing.T, parts ...string) {
	t.Helper()
	if r.code != 1 || r.out != "" {
		t.Errorf("exit %d, %q, want a refusal", r.code, r.out)
	}
	for _, p := range parts {
		if !strings.Contains(r.errs, p) {
			t.Errorf("the refusal %q lacks %q", r.errs, p)
		}
	}
	r.unchanged(t)
}

// usage checks a wrong command line: exit 2, the error and where to find the command line.
func (r xres) usage(t *testing.T, part string) {
	t.Helper()
	if r.code != 2 || !strings.Contains(r.errs, "imgr extract: error: "+part) ||
		!strings.Contains(r.errs, "Run 'imgr extract --help' for the command line.") {
		t.Errorf("exit %d, %q, want the usage error %q", r.code, r.errs, part)
	}
	r.unchanged(t)
}

var xEntryRe = regexp.MustCompile(`entry: (committed|wrote) (intent-kit/intent/log/(I-[0-9A-Z]{4})-([a-z0-9-]+)\.md)`)

// committed checks that the step committed one new intent entry with this slug, alone, in
// the kit's repository (never the code repository), as "Capture <id>: <slug>" with this
// test's Session line, and returns its id and text.
func (r xres) committed(t *testing.T, slug string) (string, string) {
	t.Helper()
	m := xEntryRe.FindStringSubmatch(r.out)
	if r.code != 0 || r.errs != "" || m == nil || m[1] != "committed" || m[4] != slug || !strings.Contains(r.out, ".md on main (") {
		t.Fatalf("want %s committed: exit %d, %q, %q", slug, r.code, r.out, r.errs)
	}
	id, rel := m[3], m[2]
	if n := gitOut(t, r.repo, "rev-list", "--count", r.head+"..HEAD"); n != "1" {
		t.Errorf("%s commits, want 1", n)
	}
	if msg := gitOut(t, r.repo, "log", "-1", "--format=%B"); msg != "Capture "+id+": "+slug+"\n\nSession: test-session" {
		t.Errorf("commit message %q", msg)
	}
	inRepo := rel
	if r.separate {
		inRepo = strings.TrimPrefix(rel, "intent-kit/")
	}
	if files := gitOut(t, r.repo, "show", "--name-status", "--format=", "HEAD"); files != "A\t"+inRepo {
		t.Errorf("the commit holds %q, want only the new %s", files, inRepo)
	}
	if s := gitOut(t, r.repo, "status", "--porcelain", "-uall"); s != r.status {
		t.Errorf("the checkout changed besides the commit: %q, was %q", s, r.status)
	}
	if r.separate {
		if h := gitOut(t, r.root, "rev-parse", "HEAD"); h != r.codeHead {
			t.Errorf("the code repository got a commit")
		}
	}
	data, err := os.ReadFile(filepath.Join(r.root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "\nid: "+id+"\n") {
		t.Errorf("the entry doesn't carry its id %s: %s", id, data)
	}
	return id, string(data)
}

const (
	xVerbatim  = "<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->\n"
	xEdited    = "<!-- Human input, lightly edited without changing its meaning (see edits: above); the words as typed are in the session's transcript. Do not edit. Corrections or changes of mind go in a NEW entry. -->\n"
	xNotIntent = "<!-- Not intent: the agent's question(s) these words answer, quoted from the same session so the words above can be understood. -->\n"
)

// entryHas checks an entry's front matter has each field line (in front), that the words
// follow the header comment exactly, and, if quoted is given, that the questions quoted as
// not intent follow the words.
func entryHas(t *testing.T, text string, front []string, header, words, quoted string) {
	t.Helper()
	fm, body, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
	if !strings.HasPrefix(text, "---\n") || !ok {
		t.Fatalf("no front matter: %q", text)
	}
	lines := map[string]bool{}
	for _, l := range strings.Split(fm, "\n") {
		lines[l] = true
	}
	for _, f := range front {
		if !lines[f] {
			t.Errorf("front matter lacks %q:\n%s", f, fm)
		}
	}
	want := "\n" + header + words + "\n"
	if quoted != "" {
		want += "\n" + xNotIntent + "\n" + quoted + "\n"
	}
	if body != want {
		t.Errorf("the entry's body:\n%q\nwant:\n%q", body, want)
	}
}

// imgr extract, step by step, in both layouts (W-0JJR's acceptance checks): the list, marker
// for marker, on built transcripts; the entry and commit that capturing messages with each
// set of options writes (the person's exact words, their author, the session they came
// from); and each refusal, which writes and commits nothing.
func TestExtractSteps(t *testing.T) {
	dir := t.TempDir()
	d := func(name, text string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(text), 0o600)
		return p
	}
	light := d("light.md", "Use the notes folder at [home]\\notes for everything we store, please\n")
	rewrite := d("rewrite.md", "Store everything in one place under the home folder.\n")
	same := d("same.md", "Use the notes folder at C:\\Users\\someone\\notes for everything we store, um, please\n")
	two := d("two.md", "Markdown, please.\n\n---\n\nAlso keep it quick.\n")
	qfile := d("q.md", "Should exports be Markdown or PDF?\r\nAnd should they be dated?\n")
	tok := fakeToken()

	long := []rune("Notes are plain text, \u00e9t\u00e9 included \U0001F600, and the list stays readable when a message runs on well past ninety characters.")
	listA := []string{
		" [program?] Build the notes tool, as the brief says.",
		" Markdown, please.",
		" Also keep it fast.",
		" yes",
		" [dialog] 1. SQLite    Note: small is fine 2. Red, Blue 3. Keep it small",
		" My token is " + tok + " for the export service",
		" Use the notes folder at C:\\Users\\someone\\notes for everything we store, um, please",
		" Alice wants dark mode.",
		" <div>pasted HTML is the person's</div>",
		" yes",
		" " + string(long[:90]),
	}
	marked := func(list []string, nums ...int) []string {
		out := append([]string(nil), list...)
		for _, n := range nums {
			out[n-1] = "*" + out[n-1][1:]
		}
		return out
	}
	listB := []string{" [inherited] Markdown, please.", " [inherited] Alice wants dark mode.", " And add search."}
	listC := []string{" [program?] A headless prompt.", " Somebody's words."}
	programNote := "[program?] marks a message a program probably sent"
	inheritedNote := "[inherited] marks a message copied from the session this one was forked from; capturing it cites that session."
	from := func(sid string) string { return "captured_from: session " + sid }
	at := func(ts ...string) string {
		for i := range ts {
			ts[i] = "2026-11-29T10:" + ts[i] + ".000Z"
		}
		return "message_timestamps: [" + strings.Join(ts, ", ") + "]"
	}
	plain := []string{"supersedes: []", "tags: []"}
	with := func(a []string, more ...string) []string { return append(append([]string(nil), a...), more...) }
	owner := "author: Owner"

	type xstep struct {
		args  []string
		check func(t *testing.T, r xres)
	}
	steps := []xstep{
		// 0-4: the lists, before anything is captured
		{[]string{sidA, "--list"}, func(t *testing.T, r xres) {
			r.listIs(t, "Owner", 0, listA...)
			if !strings.Contains(r.out, programNote) || strings.Contains(r.out, "[inherited] marks") {
				t.Errorf("the notes under the list: %s", r.out)
			}
			// not the person's: a sidechain, meta records, system text, an interruption and a
			// task notification; a queued message sent as its own turn is listed once
			for _, s := range []string{"Sidechain", "meta words", "not the person", "Request interrupted", "A task finished"} {
				if strings.Contains(r.out, s) {
					t.Errorf("the list shows %q", s)
				}
			}
			r.unchanged(t)
		}},
		{[]string{sidA}, func(t *testing.T, r xres) { r.listIs(t, "Owner", 0, listA...); r.unchanged(t) }},
		{[]string{sidB, "--list"}, func(t *testing.T, r xres) {
			r.listIs(t, "Owner", 0, listB...)
			if !strings.Contains(r.out, inheritedNote) {
				t.Errorf("no note on [inherited]: %s", r.out)
			}
		}},
		{[]string{sidC, "--list"}, func(t *testing.T, r xres) { r.listIs(t, "unknown (see --author)", 0, listC...) }},
		{[]string{"--list", "intent-kit/record/sessions/2026-11-29_" + sidC + ".jsonl"}, func(t *testing.T, r xres) {
			r.listIs(t, "unknown (see --author)", 0, listC...)
		}},
		// 5-8: --question, checked against the agent's own words earlier in the session
		{[]string{sidA, "--slug", "markdown", "--msg", "2", "--question", "Should exports be Markdown or PDF?"}, func(t *testing.T, r xres) {
			_, e := r.committed(t, "markdown")
			entryHas(t, e, with(plain, "date: 2026-11-29", from(sidA), owner, at("03:00")), xVerbatim, "Markdown, please.",
				"> Should exports be Markdown or PDF?")
		}},
		{[]string{sidA, "--slug", "bad-q", "--msg", "2", "--question", "Sidechain question?"}, func(t *testing.T, r xres) {
			r.refused(t, "not the agent's words from earlier in this session (quote the question exactly): 'Sidechain question?'")
		}},
		{[]string{sidA, "--slug", "bad-q", "--msg", "2", "--question", "Did you mean to paste that token?"}, func(t *testing.T, r xres) {
			r.refused(t, "not the agent's words from earlier in this session", "'Did you mean to paste that token?'")
		}},
		{[]string{sidA, "--slug", "q-file", "--msg", "3", "--question-file", qfile, "--question", "Which format?"}, func(t *testing.T, r xres) {
			_, e := r.committed(t, "q-file")
			entryHas(t, e, with(plain, from(sidA), owner, at("04:00")), xVerbatim, "Also keep it fast.",
				"> Which format?\n\n> Should exports be Markdown or PDF?\n> And should they be dated?")
		}},
		// 9-10: a message a program probably sent
		{[]string{sidA, "--slug", "brief", "--msg", "1"}, func(t *testing.T, r xres) {
			r.refused(t, "message 1 was probably sent by a program", "run again with --written-by-person")
		}},
		{[]string{sidA, "--slug", "brief", "--msg", "1", "--written-by-person"}, func(t *testing.T, r xres) {
			_, e := r.committed(t, "brief")
			entryHas(t, e, with(plain, from(sidA), owner, at("01:00")), xVerbatim, "Build the notes tool, as the brief says.", "")
		}},
		// 11: a dialog answer brings its questions, quoted as not intent; a skipped one is left out
		{[]string{sidA, "--slug", "database", "--msg", "5"}, func(t *testing.T, r xres) {
			_, e := r.committed(t, "database")
			entryHas(t, e, with(plain, from(sidA), owner, at("08:00")), xVerbatim,
				"1. SQLite\n   Note: small is fine\n2. Red, Blue\n3. Keep it small",
				"> 1. Which database?\n>    Picked \"SQLite\": one file\n> 2. Which colors?\n>    Picked \"Red\"\n>    Picked \"Blue\"\n"+
					"> 3. Anything else?\n>    (answered in their own words)")
			if strings.Contains(e, "Skipped") {
				t.Errorf("an unanswered question is quoted: %s", e)
			}
		}},
		// 12-14: a likely secret: refused naming the kind, never the value; redacted; kept
		{[]string{sidA, "--slug", "token", "--msg", "6"}, func(t *testing.T, r xres) {
			r.refused(t, "entry: FAILED: intent-kit/intent/log/I-", "-token.md would hold 1 possible secret(s): GitHub token ghp_... (44 chars).",
				"nothing was committed", "--redact-secrets", "--keep-secrets")
			if strings.Contains(r.errs, tok) {
				t.Errorf("the refusal shows the secret")
			}
		}},
		{[]string{sidA, "--slug", "token", "--msg", "6", "--redact-secrets"}, func(t *testing.T, r xres) {
			if !strings.Contains(r.out, "entry: redacted 1 possible secret(s) in intent-kit/intent/log/I-") || strings.Contains(r.out, tok) {
				t.Errorf("redact: %q", r.out)
			}
			_, e := r.committed(t, "token")
			entryHas(t, e, with(plain, from(sidA), owner, at("10:00")), xVerbatim,
				"My token is [REDACTED:"+sha(tok)[:12]+"] for the export service", "")
		}},
		{[]string{sidA, "--slug", "token-kept", "--msg", "6", "--keep-secrets", "--no-commit"}, func(t *testing.T, r xres) {
			m := xEntryRe.FindStringSubmatch(r.out)
			if r.code != 0 || m == nil || m[1] != "wrote" || m[4] != "token-kept" ||
				!strings.Contains(r.out, "("+m[3]+"), not committed: `imgr entry docs` commits it with the documents") {
				t.Fatalf("--no-commit: %d %q %q", r.code, r.out, r.errs)
			}
			if h := gitOut(t, r.repo, "rev-parse", "HEAD"); h != r.head {
				t.Errorf("--no-commit made a commit")
			}
		}},
		// 15-21: light edits, and what isn't one
		{[]string{sidA, "--slug", "folder", "--msg", "7", "--edited-file", light, "--edit-note", "a home-directory  path replaced, filler dropped"}, func(t *testing.T, r xres) {
			_, e := r.committed(t, "folder")
			entryHas(t, e, with(plain, from(sidA), owner, at("11:00"), `edits: "a home-directory path replaced, filler dropped"`), xEdited,
				"Use the notes folder at [home]\\notes for everything we store, please", "")
		}},
		{[]string{sidA, "--slug", "folder", "--msg", "7", "--edited-file", rewrite, "--edit-note", "rewritten"}, func(t *testing.T, r xres) {
			r.refused(t, "message 7: ", "rewrite.md reads as a rewrite, not a light edit", "don't paraphrase or summarize")
		}},
		{[]string{sidA, "--slug", "folder", "--msg", "7", "--edited-file", same, "--edit-note", "nothing"}, func(t *testing.T, r xres) {
			r.refused(t, "same.md is the same as what was typed; leave --edited-file out")
		}},
		{[]string{sidA, "--slug", "folder", "--msg", "7", "--edit-note", "no file"}, func(t *testing.T, r xres) {
			r.refused(t, "--edit-note goes with --edited-file")
		}},
		{[]string{sidA, "--slug", "folder", "--msg", "7", "--edited-file", light}, func(t *testing.T, r xres) {
			r.refused(t, "--edited-file needs --edit-note")
		}},
		{[]string{sidA, "--slug", "folder", "--msg", "7", "--edited-file", two, "--edit-note", "count"}, func(t *testing.T, r xres) {
			r.refused(t, "two.md holds 2 message(s) and --msg names 1")
		}},
		{[]string{sidA, "--slug", "two", "--msg", "2", "3", "--edited-file", two, "--edit-note", "fast made quick", "--tags", " a, b ,", "--supersedes", "I-0001"}, func(t *testing.T, r xres) {
			_, e := r.committed(t, "two")
			entryHas(t, e, []string{from(sidA), owner, at("03:00", "04:00"), "supersedes: [I-0001]", "tags: [a, b]", "edits: fast made quick"},
				xEdited, "Markdown, please.\n\n---\n\nAlso keep it quick.", "")
		}},
		// 22-25: whose words, and on whose behalf
		{[]string{sidA, "--slug", "dark-mode", "--msg", "8", "--on-behalf-of", "Alice"}, func(t *testing.T, r xres) {
			_, e := r.committed(t, "dark-mode")
			entryHas(t, e, with(plain, from(sidA), owner, "on_behalf_of: Alice", at("12:00")), xVerbatim, "Alice wants dark mode.", "")
		}},
		{[]string{sidA, "--slug", "dark-mode", "--msg", "8", "--on-behalf-of", "Owner"}, func(t *testing.T, r xres) {
			_, e := r.committed(t, "dark-mode")
			entryHas(t, e, with(plain, from(sidA), owner, at("12:00")), xVerbatim, "Alice wants dark mode.", "")
			if strings.Contains(e, "on_behalf_of") {
				t.Errorf("on behalf of the author themself: %s", e)
			}
		}},
		{[]string{sidA, "--slug", "other", "--msg", "8", "--author", "Some One"}, func(t *testing.T, r xres) {
			r.refused(t, "this session is Owner's; its words can't be recorded as Some One's", "use --on-behalf-of 'Some One'")
		}},
		{[]string{sidA, "--slug", "mine", "--msg", "9", "--author", "Owner", "--tags", "x"}, func(t *testing.T, r xres) {
			_, e := r.committed(t, "mine")
			entryHas(t, e, []string{from(sidA), owner, at("15:00"), "supersedes: []", "tags: [x]"}, xVerbatim,
				"<div>pasted HTML is the person's</div>", "")
		}},
		// 26-28: wrong numbers and slugs
		{[]string{sidA, "--slug", "range", "--msg", "99"}, func(t *testing.T, r xres) { r.refused(t, "--msg numbers run from 1 to 11; see --list") }},
		{[]string{sidA, "--slug", "nomsg"}, func(t *testing.T, r xres) { r.refused(t, "--slug needs --msg") }},
		{[]string{sidA, "--slug", "Bad Slug", "--msg", "4"}, func(t *testing.T, r xres) {
			r.refused(t, "entry: FAILED: a slug is lowercase letters, digits and hyphens")
		}},
		// 29-30: what is captured is marked, in the session and in the one forked from it
		{[]string{sidA, "--list"}, func(t *testing.T, r xres) { r.listIs(t, "Owner", 8, marked(listA, 1, 2, 3, 5, 6, 7, 8, 9)...) }},
		{[]string{sidB, "--list"}, func(t *testing.T, r xres) { r.listIs(t, "Owner", 2, marked(listB, 1, 2)...) }},
		// 31-34: a forked session's messages: inherited ones cite the session they came from
		{[]string{sidB, "--slug", "mixed", "--msg", "1", "3"}, func(t *testing.T, r xres) {
			r.refused(t, "these messages come from more than one session", "[inherited]", "Capture each session's in its own entry")
		}},
		{[]string{sidB, "--slug", "inherited", "--msg", "2"}, func(t *testing.T, r xres) {
			_, e := r.committed(t, "inherited")
			entryHas(t, e, with(plain, from(sidA), owner, at("12:00")), xVerbatim, "Alice wants dark mode.", "")
		}},
		{[]string{sidB, "--slug", "search", "--msg", "3", "--question", "Anything more?"}, func(t *testing.T, r xres) {
			_, e := r.committed(t, "search")
			entryHas(t, e, with(plain, from(sidB), owner, at("20:00")), xVerbatim, "And add search.", "> Anything more?")
		}},
		{[]string{sidB, "--list"}, func(t *testing.T, r xres) { r.listIs(t, "Owner", 3, marked(listB, 1, 2, 3)...) }},
		// 35-38: a session whose author nothing records
		{[]string{sidC, "--slug", "somebody", "--msg", "2"}, func(t *testing.T, r xres) {
			r.refused(t, "whose session is this? Nothing records it", `pass --author "<name>"`)
		}},
		{[]string{sidC, "--slug", "somebody", "--msg", "2", "--author", "Some One"}, func(t *testing.T, r xres) {
			_, e := r.committed(t, "somebody")
			entryHas(t, e, with(plain, from(sidC), "author: Some One", at("31:00")), xVerbatim, "Somebody's words.", "")
		}},
		{[]string{sidC, "--slug", "headless", "--msg", "1", "--author", "Some One"}, func(t *testing.T, r xres) {
			r.refused(t, "message 1 was probably sent by a program")
		}},
		{[]string{sidC, "--list"}, func(t *testing.T, r xres) { r.listIs(t, "unknown (see --author)", 1, listC[0], "*"+listC[1][1:]) }},
		// 39-42: no such transcript, and wrong command lines
		{[]string{"no-such-session", "--list"}, func(t *testing.T, r xres) { r.refused(t, "transcript not found: no-such-session") }},
		{[]string{sidA, "--msg", "x"}, func(t *testing.T, r xres) { r.usage(t, "argument --msg: invalid int value: 'x'") }},
		{[]string{sidA, "--bogus"}, func(t *testing.T, r xres) { r.usage(t, "unrecognized arguments: --bogus") }},
		{[]string{"--list"}, func(t *testing.T, r xres) { r.usage(t, "the following arguments are required: transcript") }},
	}

	for _, separate := range []bool{false, true} {
		t.Run(layoutName(separate), func(t *testing.T) {
			root, env := fixture(t, separate)
			home := t.TempDir()
			sessions(t, root, home)
			env = withEnv(env, "HOME="+home, "USERPROFILE="+home)
			repo := kitRepo(root, separate)
			start := gitOut(t, repo, "rev-parse", "HEAD")
			codeStart := gitOut(t, root, "rev-parse", "HEAD")
			for i, s := range steps {
				r := xres{root: root, repo: repo, separate: separate,
					head: gitOut(t, repo, "rev-parse", "HEAD"), status: gitOut(t, repo, "status", "--porcelain", "-uall"),
					codeHead: gitOut(t, root, "rev-parse", "HEAD")}
				r.code, r.out, r.errs = goExtract(root, env, s.args...)
				t.Run(fmt.Sprintf("step%02d", i), func(t *testing.T) { s.check(t, r) })
			}
			// thirteen entries committed, each on its own, in the kit's repository only
			if n := gitOut(t, repo, "rev-list", "--count", start+"..HEAD"); n != "13" {
				t.Errorf("%s commits, want 13", n)
			}
			if separate && gitOut(t, root, "rev-parse", "HEAD") != codeStart {
				t.Errorf("the code repository got a commit")
			}
			// all that is left uncommitted is the entry written with --no-commit, holding the
			// words as typed, secret and all, since keeping it was asked for
			st := gitOut(t, repo, "status", "--porcelain", "-uall")
			m := regexp.MustCompile(`^\?\? (\S*intent/log/(I-[0-9A-Z]{4})-token-kept\.md)$`).FindStringSubmatch(st)
			if m == nil {
				t.Fatalf("left behind: %q", st)
			}
			data, _ := os.ReadFile(filepath.Join(repo, filepath.FromSlash(m[1])))
			if !strings.Contains(string(data), "\nid: "+m[2]+"\n") {
				t.Errorf("the waiting entry's id: %s", data)
			}
			entryHas(t, string(data), with(plain, "date: 2026-11-29", from(sidA), owner, at("10:00")), xVerbatim,
				"My token is "+tok+" for the export service", "")
		})
	}
}

// The list over each kind of transcript a session leaves (what the parity tests once
// compared on this machine's real transcripts): a forked session and its inherited
// messages, dialog answers, messages queued while the agent worked, a program's prompt in
// a session whose typed messages are labelled, a compacted session's summary, messages
// whose content is a list of blocks, a tool result that isn't a dialog, messages at the
// same moment, a session the record knows only by its file name, setup answers the config
// cites, and the record's copies found by path and by bare session id.
func TestExtractListKinds(t *testing.T) {
	const (
		sidK = "dddd4444-0000-4000-8000-000000000004" // the record's copy: labelled, compacted, cited
		sidE = "eeee5555-0000-4000-8000-000000000005" // no typed message at all
		sidF = "ffff6666-0000-4000-8000-000000000006" // forked from K
	)
	ts := func(s string) string { return "2026-11-29T11:" + s + ".000Z" }
	for _, separate := range []bool{false, true} {
		t.Run(layoutName(separate), func(t *testing.T) {
			root, env := fixture(t, separate)
			home := t.TempDir()
			env = withEnv(env, "HOME="+home, "USERPROFILE="+home)
			rec := filepath.Join(root, "intent-kit", "record", "sessions")
			jsonl(t, filepath.Join(rec, "2026-11-29_"+sidK+".jsonl"),
				// labelled: typed messages carry origin kind human, so one without it is a program's
				map[string]any{"type": "user", "timestamp": ts("00:00"), "sessionId": sidK,
					"message": map[string]any{"role": "user", "content": "Run the nightly job."}},
				human(ts("01:00"), sidK, "Plain words."),
				// a list of blocks: the text blocks are the person's words
				human(ts("02:00"), sidK, []any{map[string]any{"type": "text", "text": "From a list."},
					map[string]any{"type": "image", "source": "x"}}),
				// a tool result that isn't a dialog answer
				map[string]any{"type": "user", "timestamp": ts("03:00"), "sessionId": sidK,
					"message":       map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "content": "ok"}}},
					"toolUseResult": map[string]any{"stdout": "ok"}},
				// queued while the agent worked, then sent as its own turn: listed once
				map[string]any{"type": "queue-operation", "operation": "enqueue", "timestamp": ts("04:00"), "sessionId": sidK, "content": "Also this."},
				human(ts("04:00"), sidK, "Also this."),
				// two at the same moment
				human(ts("05:00"), sidK, "Same time b."),
				human(ts("05:00"), sidK, "Same time a."),
				// queued and absorbed into a compaction summary: neither is listed
				map[string]any{"type": "queue-operation", "operation": "enqueue", "timestamp": ts("06:00"), "sessionId": sidK, "content": "Summarized away."},
				map[string]any{"type": "user", "timestamp": ts("06:00"), "sessionId": sidK, "isCompactSummary": true,
					"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "Summarized away."}}}},
				// a dialog answer
				map[string]any{"type": "user", "timestamp": ts("07:00"), "sessionId": sidK,
					"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "content": "answered"}}},
					"toolUseResult": map[string]any{
						"questions": []any{map[string]any{"question": "Which?", "options": []any{map[string]any{"label": "One"}, map[string]any{"label": "Two"}}}},
						"answers":   map[string]any{"Which?": "Two"}}},
			)
			os.WriteFile(filepath.Join(rec, "2026-11-29_"+sidK+".author"), []byte("Owner\n"), 0o600)
			jsonl(t, filepath.Join(rec, "2026-11-29_"+sidF+".jsonl"),
				map[string]any{"type": "derived-from", "sessions": []any{map[string]any{"id": sidK, "via": "fork"}}},
				human(ts("01:00"), sidF, "Plain words."),
				human(ts("10:00"), sidF, "New in the fork."),
			)
			os.WriteFile(filepath.Join(rec, "2026-11-29_"+sidF+".author"), []byte("Owner\n"), 0o600)
			jsonl(t, filepath.Join(rec, "2026-11-29_"+sidE+".jsonl"), agent(ts("20:00"), sidE, "Only the agent spoke."))
			os.WriteFile(filepath.Join(rec, "2026-11-29_"+sidE+".author"), []byte("Some One\n"), 0o600)
			// the config cites message 2 as a setup answer
			cfg := filepath.Join(root, "intent-kit", "config.json")
			data, _ := os.ReadFile(cfg)
			os.WriteFile(cfg, []byte(strings.Replace(string(data), `"not_human_prefixes": []`,
				`"not_human_prefixes": [], "sources": {"layers": [{"session": "`+sidK+`", "message": "`+ts("01:00")+`"}, "a note"]}`, 1)), 0o600)
			configName := "intent-kit/config.json"
			if separate {
				configName = "config.json"
			}

			listK := []string{" [program?] Run the nightly job.", "cPlain words.", " From a list.", " Also this.",
				" Same time b.", " Same time a.", " [dialog] Two"}
			for _, target := range []string{sidK, "intent-kit/record/sessions/2026-11-29_" + sidK + ".jsonl"} {
				code, out, errs := goExtract(root, env, target, "--list")
				xres{code: code, out: out, errs: errs}.listIs(t, "Owner", 0, listK...)
				if want := ", 1 are cited by " + configName + " as setup answers (c). Not every message is intent"; !strings.Contains(out, want) {
					t.Errorf("%s: no line on the cited message %q: %s", target, want, out)
				}
				if strings.Contains(out, "Summarized away") || strings.Contains(out, "  ok") {
					t.Errorf("%s: the list shows a summary or a tool result: %s", target, out)
				}
			}
			code, out, errs := goExtract(root, env, sidF, "--list")
			xres{code: code, out: out, errs: errs}.listIs(t, "Owner", 0, " [inherited] Plain words.", " New in the fork.")
			// a session with no typed message is known by the id in its file name
			code, out, errs = goExtract(root, env, "intent-kit/record/sessions/2026-11-29_"+sidE+".jsonl", "--list")
			xres{code: code, out: out, errs: errs}.listIs(t, "Some One", 0)
			if st := gitOut(t, kitRepo(root, separate), "status", "--porcelain", "-uall"); strings.Contains(st, "intent/log") {
				t.Errorf("listing wrote an entry: %q", st)
			}
		})
	}
}
