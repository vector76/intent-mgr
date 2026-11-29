package kit

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// Acceptance checks 2 and 6 of W-MZ75, checked directly, in both layouts: what imgr entry
// writes and commits (paths, content, subject, Session line, the repository it lands in) and
// prints, refusals included, and what imgr kit check then says of it (R-PJP0, R-CB47).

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

// entryRun is one layout's run of the steps: the identifiers drawn so far, by name, and
// what the step being checked did.
type entryRun struct {
	t              *testing.T
	root, repo     string
	separate       bool
	ids            map[string]string
	code           int
	out, errs      string
	headBefore     string
	statusBefore   string
	commitsInOrder []string // the subjects of the commits the steps made, oldest first
}

// sub replaces {name} with the identifier drawn under that name.
func (r *entryRun) sub(s string) string {
	for name, id := range r.ids {
		s = strings.ReplaceAll(s, "{"+name+"}", id)
	}
	return s
}

// rel is a path in the project as the kit's repository names it.
func (r *entryRun) rel(path string) string {
	if r.separate {
		return strings.TrimPrefix(path, "intent-kit/")
	}
	return path
}

func (r *entryRun) read(path string) string {
	data, err := os.ReadFile(filepath.Join(r.root, filepath.FromSlash(r.sub(path))))
	if err != nil {
		r.t.Errorf("%s: %v", r.sub(path), err)
	}
	return string(data)
}

// committed checks that the step made one commit in the kit's repository, with this subject,
// the Session line, and exactly these files (paths in the project, {name}s allowed).
func (r *entryRun) committed(subject string, files ...string) {
	r.t.Helper()
	subject = r.sub(subject)
	if n := gitOut(r.t, r.repo, "rev-list", "--count", r.headBefore+"..HEAD"); n != "1" {
		r.t.Errorf("%s commits, want 1", n)
		return
	}
	if msg := gitOut(r.t, r.repo, "log", "-1", "--format=%B"); msg != subject+"\n\nSession: test-session" {
		r.t.Errorf("commit message %q, want %q and the Session line", msg, subject)
	}
	var want []string
	for _, f := range files {
		want = append(want, r.rel(r.sub(f)))
	}
	got := gitOut(r.t, r.repo, "diff-tree", "--no-commit-id", "--name-only", "-r", "--no-renames", "HEAD")
	if strings.Join(strings.Fields(got), " ") != strings.Join(sorted(want), " ") {
		r.t.Errorf("the commit holds %q, want %q", got, sorted(want))
	}
	r.commitsInOrder = append(r.commitsInOrder, subject)
}

// unchanged checks that the step committed nothing, staged nothing and left the checkout
// as it was.
func (r *entryRun) unchanged() {
	r.t.Helper()
	if head := gitOut(r.t, r.repo, "rev-parse", "HEAD"); head != r.headBefore {
		r.t.Errorf("a commit was made")
	}
	if st := gitOut(r.t, r.repo, "status", "--porcelain", "-uall"); st != r.statusBefore {
		r.t.Errorf("the checkout changed: %q, was %q", st, r.statusBefore)
	}
}

// waiting checks that the step wrote one entry, left uncommitted, and nothing else.
func (r *entryRun) waiting(path string) {
	r.t.Helper()
	if head := gitOut(r.t, r.repo, "rev-parse", "HEAD"); head != r.headBefore {
		r.t.Errorf("a commit was made")
	}
	want := strings.TrimSpace(r.statusBefore + "\n?? " + r.rel(r.sub(path)))
	if st := gitOut(r.t, r.repo, "status", "--porcelain", "-uall"); !sameLines(st, want) {
		r.t.Errorf("the checkout is %q, want %q", st, want)
	}
}

func sorted(list []string) []string {
	out := slices.Clone(list)
	slices.Sort(out)
	return out
}

func sameLines(a, b string) bool {
	return strings.Join(sorted(strings.Split(strings.TrimSpace(a), "\n")), "\n") ==
		strings.Join(sorted(strings.Split(strings.TrimSpace(b), "\n")), "\n")
}

// refused checks a refusal: exit 1, nothing on stdout, this on stderr, nothing changed.
func refused(wantErr string) func(r *entryRun) {
	return func(r *entryRun) {
		r.t.Helper()
		if r.code != 1 || r.out != "" || r.errs != r.sub(wantErr)+"\n" {
			r.t.Errorf("exit %d, %q %q; want 1 and %q", r.code, r.out, r.errs, r.sub(wantErr))
		}
		r.unchanged()
	}
}

// says checks exit 0 and the lines the step prints.
func (r *entryRun) says(lines ...string) {
	r.t.Helper()
	want := ""
	for _, l := range lines {
		want += r.sub(l) + "\n"
	}
	if r.code != 0 || r.out != want || r.errs != "" {
		r.t.Errorf("exit %d, %q %q; want 0 and %q", r.code, r.out, r.errs, want)
	}
}

// drew saves the identifier the step drew under name: the first one it prints. It must be
// new: not one the fixture or an earlier step holds.
func (r *entryRun) drew(name, prefix string) {
	r.t.Helper()
	id := drawnRe.FindString(r.out)
	if !strings.HasPrefix(id, prefix+"-") {
		r.t.Fatalf("no %s- identifier drawn: %q %q", prefix, r.out, r.errs)
	}
	if regexp.MustCompile(`^[A-Z]-[0-9]{4}$`).MatchString(id) {
		r.t.Errorf("%s is all digits", id)
	}
	for n, old := range r.ids {
		if old == id {
			r.t.Errorf("%s drawn again (it is %s's)", id, n)
		}
	}
	for _, used := range []string{"D-AAAA", "I-0001", "R-AB12", "R-CD34", "I-H4ND", "I-B4DD", "I-B4DE", "D-ZZZZ"} {
		if id == used {
			r.t.Errorf("%s is already used", id)
		}
	}
	r.ids[name] = id
}

func TestEntrySteps(t *testing.T) {
	dir := t.TempDir()
	d := func(name, text string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(text), 0o600)
		return p
	}
	tok := fakeToken()
	pw, urlPW := "Q1w2E3r4T5y6U7", "Pa55w0rdXyz"
	intent := d("intent.md", "---\nid: {ID}\ndate: 2026-11-29\ncaptured_from: hub\ntags: []\n---\n\n<!-- Verbatim human input. Do not edit. -->\nKeep it simple.\n")
	intentAuthor := d("intent-author.md", "---\nid: {ID}\nauthor: \"Some One\"\ndate: 2026-11-29\n---\n\nAnd fast.\n")
	intentCRLF := d("intent-crlf.md", "---\r\nid: {ID}\r\ndate: 2026-11-29\r\n---\r\n\r\nWindows line ends.\r\n")
	decision := d("decision.md", "---\nid: {ID}\ndate: 2026-11-29\nstatus: active\nfrom: [I-0001]\nagreed_by: [Owner]\nreplaces: D-AAAA\n---\n# Pick one\n\n**Decision:** {ID} picks.\n")
	lesson := d("lesson.md", "---\nid: {ID}\nfound_by: [Owner]\n---\n# Learned\n")
	research := d("research.md", "---\nid: {ID}\n---\n# A note on {ID}\n")
	concept := d("concept.md", "---\nid: {ID}\n---\n# A concept\n")
	experiment := d("experiment.md", "---\nid: {ID}\n---\n# An experiment\n")
	leak := d("leak.md", "---\nid: {ID}\nfound_by: [Owner]\n---\nThe key was "+tok+" and https://me:"+urlPW+"@host.\n")
	leakIntent := d("leak-intent.md", "---\nid: {ID}\n---\n\nMy token = "+pw+"\n")
	noAgreed := d("no-agreed.md", "---\nid: {ID}\n---\n# x\n")
	badReplaces := d("bad-replaces.md", "---\nid: {ID}\nagreed_by: []\nreplaces: [D-ZZZZ]\n---\n# x\n")
	noID := d("no-id.md", "---\nid: X\nfound_by: [Owner]\n---\n")
	notCommitted := " not committed: `imgr entry docs` commits it with the documents"
	tellOwner := "The project repository is shared more widely than the private record (it may have a remote), " +
		"so nothing was committed. Tell the owner what was found (never the value) and ask."

	type estep struct {
		step
		check func(r *entryRun)
	}
	steps := []estep{
		{step{args: []string{"id", "R"}}, func(r *entryRun) {
			r.drew("R", "R")
			r.says("{R}")
			r.unchanged()
		}},
		{step{args: []string{"intent", "--slug", "keep-simple", "--file", intent}}, func(r *entryRun) {
			r.drew("keep", "I")
			r.says("entry: committed intent-kit/intent/log/{keep}-keep-simple.md on main (" + gitOut(r.t, r.repo, "rev-parse", "--short=9", "HEAD") + ")")
			r.committed("Add {keep}: keep-simple", "intent-kit/intent/log/{keep}-keep-simple.md")
			// the clone's name as author, right after the id; the rest of the draft as written
			if got := r.read("intent-kit/intent/log/{keep}-keep-simple.md"); got != r.sub("---\nid: {keep}\nauthor: Owner\ndate: 2026-11-29\ncaptured_from: hub\ntags: []\n---\n\n<!-- Verbatim human input. Do not edit. -->\nKeep it simple.\n") {
				r.t.Errorf("the entry: %q", got)
			}
		}},
		{step{args: []string{"intent", "--slug", "and-fast", "--file", intentAuthor, "--no-commit"}}, func(r *entryRun) {
			r.drew("fast", "I")
			r.says("entry: wrote intent-kit/intent/log/{fast}-and-fast.md ({fast})," + notCommitted)
			r.waiting("intent-kit/intent/log/{fast}-and-fast.md")
			// an author the draft names is kept
			if got := r.read("intent-kit/intent/log/{fast}-and-fast.md"); got != r.sub("---\nid: {fast}\nauthor: \"Some One\"\ndate: 2026-11-29\n---\n\nAnd fast.\n") {
				r.t.Errorf("the entry: %q", got)
			}
		}},
		{step{args: []string{"decision", "--slug", "pick-one", "--file", decision, "--no-commit"}}, func(r *entryRun) {
			r.drew("pick", "D")
			r.says("entry: wrote intent-kit/plan/decisions/{pick}-pick-one.md ({pick})," + notCommitted)
			r.waiting("intent-kit/plan/decisions/{pick}-pick-one.md")
			// every {ID} is the drawn one; the decision it replaces is left alone
			if got := r.read("intent-kit/plan/decisions/{pick}-pick-one.md"); !strings.Contains(got, r.sub("id: {pick}\n")) ||
				!strings.Contains(got, r.sub("**Decision:** {pick} picks.")) || !strings.Contains(got, "replaces: D-AAAA\n") {
				r.t.Errorf("the decision: %q", got)
			}
		}},
		{step{args: []string{"lesson", "--slug", "learned", "--file", lesson, "-m", "Lesson {ID}: learned"}}, func(r *entryRun) {
			r.drew("learned", "L")
			r.committed("Lesson {learned}: learned", "intent-kit/plan/lessons/{learned}-learned.md")
			if r.code != 0 || !strings.HasPrefix(r.out, r.sub("entry: committed intent-kit/plan/lessons/{learned}-learned.md on main (")) {
				r.t.Errorf("%d %q %q", r.code, r.out, r.errs)
			}
		}},
		{step{args: []string{"research", "--slug", "a-note", "--file", research}}, func(r *entryRun) {
			r.drew("note", "N")
			r.committed("Add {note}: a-note", "intent-kit/research/{note}-a-note.md")
			if got := r.read("intent-kit/research/{note}-a-note.md"); got != r.sub("---\nid: {note}\n---\n# A note on {note}\n") {
				r.t.Errorf("the note: %q", got)
			}
		}},
		{step{args: []string{"concept", "--slug", "a-concept", "--file", concept}}, func(r *entryRun) {
			r.drew("concept", "C")
			r.committed("Add {concept}: a-concept", "intent-kit/concepts/{concept}-a-concept.md")
		}},
		{step{args: []string{"experiment", "--slug", "an-experiment", "--file", experiment}}, func(r *entryRun) {
			r.drew("exp", "E")
			// an experiment is a folder with its README
			r.committed("Add {exp}: an-experiment", "intent-kit/experiments/{exp}-an-experiment/README.md")
		}},
		{step{args: []string{"docs", "-m", "Vision and R-AB12: simple and fast"},
			before: func(root string) {
				appendTo("intent-kit/intent/vision.md", "- Simple and fast.\n")(root)
				appendTo("intent-kit/plan/requirements.md", "- **R-CD34** (target) Fast.\n")(root)
			}}, func(r *entryRun) {
			// the waiting entry and decision go in with the documents, named in the subject
			if r.code != 0 || !strings.HasPrefix(r.out, r.sub("entry: committed {fast}, {pick} and the documents on main (")) {
				r.t.Errorf("%d %q %q", r.code, r.out, r.errs)
			}
			r.committed("Add {fast}, {pick}; Vision and R-AB12: simple and fast", "intent-kit/intent/log/{fast}-and-fast.md",
				"intent-kit/plan/decisions/{pick}-pick-one.md", "intent-kit/intent/vision.md", "intent-kit/plan/requirements.md")
		}},
		{step{args: []string{"intent", "--slug", "crlf", "--file", intentCRLF, "--no-commit"}}, func(r *entryRun) {
			r.drew("crlf", "I")
			r.says("entry: wrote intent-kit/intent/log/{crlf}-crlf.md ({crlf})," + notCommitted)
			r.waiting("intent-kit/intent/log/{crlf}-crlf.md")
			// Windows line ends become plain ones; the words are the same
			if got := r.read("intent-kit/intent/log/{crlf}-crlf.md"); got != r.sub("---\nid: {crlf}\nauthor: Owner\ndate: 2026-11-29\n---\n\nWindows line ends.\n") {
				r.t.Errorf("the entry: %q", got)
			}
		}},
		{step{args: []string{"docs", "--entries-only"}}, func(r *entryRun) {
			if r.code != 0 || !strings.HasPrefix(r.out, r.sub("entry: committed {crlf} on main (")) {
				r.t.Errorf("%d %q %q", r.code, r.out, r.errs)
			}
			r.committed("Add {crlf}: crlf", "intent-kit/intent/log/{crlf}-crlf.md")
		}},
		{step{args: []string{"docs", "--no-entries", "-m", "Vision: tidy"}, before: appendTo("intent-kit/intent/vision.md", "Tidy.\n")}, func(r *entryRun) {
			if r.code != 0 || !strings.HasPrefix(r.out, "entry: committed the documents on main (") {
				r.t.Errorf("%d %q %q", r.code, r.out, r.errs)
			}
			r.committed("Vision: tidy", "intent-kit/intent/vision.md")
		}},
		{step{args: []string{"docs", "-m", "nothing"}}, func(r *entryRun) {
			r.says("entry: no document changes")
			r.unchanged()
		}},
		{step{args: []string{"docs", "--entries-only"}}, func(r *entryRun) {
			r.says("entry: no intent entries waiting")
			r.unchanged()
		}},
		{step{args: []string{"lesson", "--slug", "leak", "--file", leak}}, func(r *entryRun) {
			// refused, naming each kind and never the value; nothing written
			if r.code != 1 || r.out != "" || !strings.Contains(r.errs, "entry: FAILED: intent-kit/plan/lessons/") ||
				!strings.Contains(r.errs, "-leak.md would hold 2 possible secret(s): GitHub token ghp_... (44 chars); password in a URL Pa55... (11 chars). "+tellOwner) ||
				!strings.Contains(r.errs, "--redact-secrets") || !strings.Contains(r.errs, "--keep-secrets") {
				r.t.Errorf("%d %q %q", r.code, r.out, r.errs)
			}
			r.unchanged()
		}},
		{step{args: []string{"lesson", "--slug", "leak", "--file", leak, "--redact-secrets"}}, func(r *entryRun) {
			r.drew("leak", "L")
			if r.code != 0 || !strings.HasPrefix(r.out, r.sub("entry: redacted 2 possible secret(s) in intent-kit/plan/lessons/{leak}-leak.md\n"+
				"entry: committed intent-kit/plan/lessons/{leak}-leak.md on main (")) {
				r.t.Errorf("%d %q %q", r.code, r.out, r.errs)
			}
			r.committed("Add {leak}: leak", "intent-kit/plan/lessons/{leak}-leak.md")
			want := "The key was [REDACTED:" + sha(tok)[:12] + "] and https://me:[REDACTED:" + sha(urlPW)[:12] + "]@host.\n"
			if got := r.read("intent-kit/plan/lessons/{leak}-leak.md"); !strings.HasSuffix(got, "---\n"+want) {
				r.t.Errorf("the redacted lesson: %q", got)
			}
		}},
		{step{args: []string{"intent", "--slug", "kept", "--file", leakIntent, "--keep-secrets"}}, func(r *entryRun) {
			r.drew("kept", "I")
			r.committed("Add {kept}: kept", "intent-kit/intent/log/{kept}-kept.md")
			// kept as asked: the words as typed
			if got := r.read("intent-kit/intent/log/{kept}-kept.md"); got != r.sub("---\nid: {kept}\nauthor: Owner\n---\n\nMy token = "+pw+"\n") {
				r.t.Errorf("the kept entry: %q", got)
			}
		}},
		{step{args: []string{"intent", "--slug", "kept-waiting", "--file", leakIntent, "--keep-secrets", "--no-commit"}}, func(r *entryRun) {
			r.drew("waiting", "I")
			r.says("entry: wrote intent-kit/intent/log/{waiting}-kept-waiting.md ({waiting})," + notCommitted)
			r.waiting("intent-kit/intent/log/{waiting}-kept-waiting.md")
		}},
		{step{args: []string{"docs", "--entries-only"}}, func(r *entryRun) {
			// the waiting entry's secret stops its commit too, and the entry is not edited
			if r.code != 1 || r.out != "" || !strings.HasPrefix(r.errs, "entry: FAILED: the waiting intent entries hold 1 possible secret(s): assigned secret Q1w2... (14 chars). "+tellOwner) ||
				!strings.Contains(r.errs, "An intent entry is never edited.") {
				r.t.Errorf("%d %q %q", r.code, r.out, r.errs)
			}
			r.unchanged()
		}},
		{step{args: []string{"docs", "--entries-only", "--keep-secrets"}}, func(r *entryRun) {
			if r.code != 0 || !strings.HasPrefix(r.out, r.sub("entry: committed {waiting} on main (")) {
				r.t.Errorf("%d %q %q", r.code, r.out, r.errs)
			}
			r.committed("Add {waiting}: kept-waiting", "intent-kit/intent/log/{waiting}-kept-waiting.md")
		}},
		{step{args: []string{"docs", "-m", "Vision: leak"}, before: appendTo("intent-kit/intent/vision.md", "password: "+pw+"\n")}, func(r *entryRun) {
			if r.code != 1 || r.out != "" || !strings.HasPrefix(r.errs, "entry: FAILED: the documents would gain 1 possible secret(s): assigned secret Q1w2... (14 chars). "+tellOwner) {
				r.t.Errorf("%d %q %q", r.code, r.out, r.errs)
			}
			r.unchanged() // the edit is left in the checkout, unstaged
			if st := gitOut(r.t, r.repo, "diff", "--cached", "--name-only"); st != "" {
				r.t.Errorf("left staged: %q", st)
			}
		}},
		{step{args: []string{"docs", "-m", "Vision: kept", "--keep-secrets"}}, func(r *entryRun) {
			r.committed("Vision: kept", "intent-kit/intent/vision.md")
		}},
		{step{args: []string{"decision", "--slug", "x", "--file", noAgreed}},
			refused("entry: FAILED: a decision says who agreed to it: add `agreed_by: [<name>, ...]` to the draft's front matter")},
		{step{args: []string{"decision", "--slug", "x", "--file", badReplaces}},
			refused("entry: FAILED: the draft replaces D-ZZZZ, and there is no such decision in intent-kit/plan/decisions/")},
		{step{args: []string{"lesson", "--slug", "Bad", "--file", lesson}},
			refused("entry: FAILED: a slug is lowercase letters, digits and hyphens")},
		{step{args: []string{"lesson", "--slug", "x", "--file", noID}},
			refused("entry: FAILED: the draft has no {ID} placeholder")},
		{step{args: []string{"lesson", "--slug", "x", "--file", lesson, "--no-commit"}},
			refused("entry: FAILED: --no-commit is for intent entries and decisions")},
		{step{args: []string{"docs", "--redact-secrets"}},
			refused("entry: FAILED: --redact-secrets is for entries; edit a secret out of a document yourself")},
		{step{args: []string{"docs", "--no-entries", "--entry", "x"}},
			refused("entry: FAILED: --no-entries leaves the entries out; --entry and --entries-only put them in")},
		{step{args: []string{"research", "--slug", "x", "--file", research, "--entry", "x"}},
			refused("entry: FAILED: --entry, --entries-only and --no-entries are for docs")},
		// a waiting entry named, with no document changes: committed alone
		{step{args: []string{"intent", "--slug", "named", "--file", intent, "--no-commit"}}, func(r *entryRun) {
			r.drew("named", "I")
			r.waiting("intent-kit/intent/log/{named}-named.md")
		}},
		{step{args: []string{"docs", "-m", "unused", "--entry", "intent-kit/intent/log/I-H4ND-by-hand.md"},
			before: writeTo("intent-kit/intent/log/I-H4ND-by-hand.md", "---\nid: I-H4ND\nauthor: Owner\n---\n\nBy hand.\n")}, func(r *entryRun) {
			if r.code != 0 || !strings.HasPrefix(r.out, "entry: committed I-H4ND on main (") {
				r.t.Errorf("%d %q %q", r.code, r.out, r.errs)
			}
			// only the entry named: the other waiting one stays out, and -m isn't used
			r.committed("Add I-H4ND: by-hand", "intent-kit/intent/log/I-H4ND-by-hand.md")
		}},
		{step{args: []string{"docs", "-m", "Vision: the rest"}, before: appendTo("intent-kit/intent/vision.md", "The rest.\n")}, func(r *entryRun) {
			if r.code != 0 || !strings.HasPrefix(r.out, r.sub("entry: committed {named} and the documents on main (")) {
				r.t.Errorf("%d %q %q", r.code, r.out, r.errs)
			}
			r.committed("Add {named}; Vision: the rest", "intent-kit/intent/log/{named}-named.md", "intent-kit/intent/vision.md")
		}},
		// a waiting entry whose front matter is wrong is refused
		{step{args: []string{"docs", "-m", "x", "--entry", "intent-kit/intent/log/I-B4DD-bad.md"},
			before: writeTo("intent-kit/intent/log/I-B4DD-bad.md", "---\nid: I-B4DD\n---\n\nNo author.\n")},
			refused("entry: FAILED: intent-kit/intent/log/I-B4DD-bad.md doesn't say author:")},
		{step{args: []string{"docs", "-m", "x", "--entry", "intent-kit/intent/log/I-B4DE-bad.md"},
			before: writeTo("intent-kit/intent/log/I-B4DE-bad.md", "---\nid: I-0000\nauthor: x\n---\n")},
			refused("entry: FAILED: intent-kit/intent/log/I-B4DE-bad.md: its front matter's id: doesn't match its file name")},
		{step{args: []string{"docs", "--entry", "intent-kit/plan/requirements.md"}},
			refused("entry: FAILED: intent-kit/plan/requirements.md isn't an intent entry (intent-kit/intent/log/I-XXXX-slug.md) or a decision")},
	}

	for _, separate := range []bool{false, true} {
		t.Run(layoutName(separate), func(t *testing.T) {
			root, env := fixture(t, separate)
			home := t.TempDir() // where check looks for the user's settings and transcripts
			env = withEnv(env, "HOME="+home, "USERPROFILE="+home)
			repo := kitRepo(root, separate)
			start := gitOut(t, repo, "rev-parse", "HEAD")
			codeStart := gitOut(t, root, "rev-parse", "HEAD")
			r := &entryRun{t: t, root: root, repo: repo, separate: separate, ids: map[string]string{}}
			for i, s := range steps {
				if s.before != nil {
					s.before(root)
				}
				r.headBefore = gitOut(t, repo, "rev-parse", "HEAD")
				r.statusBefore = gitOut(t, repo, "status", "--porcelain", "-uall")
				r.code, r.out, r.errs = goEntry(root, env, s.args...)
				t.Run(strings.ReplaceAll(strings.Join(s.args[:min(2, len(s.args))], "_"), "/", "_"), func(t *testing.T) {
					r.t = t
					s.check(r)
					if t.Failed() {
						t.Logf("step %d %v: exit %d\n%s|%s", i, s.args, r.code, r.out, r.errs)
					}
				})
				// no step prints a secret it found
				for _, secret := range []string{tok, pw, urlPW} {
					if strings.Contains(r.out+r.errs, secret) {
						t.Errorf("step %d %v printed a secret in full", i, s.args)
					}
				}
			}
			r.t = t

			// the history: one commit per step that committed, in order, each with the Session line
			subjects := strings.Split(gitOut(t, repo, "log", "--reverse", "--format=%s", start+"..HEAD"), "\n")
			if strings.Join(subjects, "\n") != strings.Join(r.commitsInOrder, "\n") {
				t.Errorf("the history is %q, want %q", subjects, r.commitsInOrder)
			}
			if n := strings.Count(gitOut(t, repo, "log", "--format=%B", start+"..HEAD"), "\nSession: test-session"); n != len(r.commitsInOrder) {
				t.Errorf("%d commits have the Session line, want %d", n, len(r.commitsInOrder))
			}
			// what the history holds of the secrets: the two kept, the redacted ones never
			hist := gitOut(t, repo, "log", "-p", start+"..HEAD")
			if strings.Contains(hist, tok) || strings.Contains(hist, urlPW) {
				t.Errorf("a redacted or refused secret reached the history")
			}
			if strings.Count(hist, "+My token = "+pw) != 2 || strings.Count(hist, "+password: "+pw) != 1 {
				t.Errorf("the secrets kept on request aren't in the history as written")
			}
			// what is left: the stray hand-written entries, and nothing else
			want := "?? " + r.rel("intent-kit/intent/log/I-B4DD-bad.md") + "\n?? " + r.rel("intent-kit/intent/log/I-B4DE-bad.md")
			if st := gitOut(t, repo, "status", "--porcelain", "-uall"); st != want {
				t.Errorf("the checkout is %q, want %q", st, want)
			}
			// in the separate layout every commit is in the kit's repository; the code's is untouched
			if separate {
				if head := gitOut(t, root, "rev-parse", "HEAD"); head != codeStart {
					t.Errorf("the code repository got a commit")
				}
				if st := gitOut(t, root, "status", "--porcelain", "-uall"); st != "" {
					t.Errorf("the code repository's checkout changed: %q", st)
				}
			}
			// every drawn identifier is distinct and names the file it is in
			seen := map[string]bool{}
			for name, id := range r.ids {
				if seen[id] {
					t.Errorf("%s drawn twice", id)
				}
				seen[id] = true
				if name == "R" {
					if strings.Contains(hist, id) {
						t.Errorf("the requirement's identifier %s was written somewhere", id)
					}
					continue
				}
				files, _ := filepath.Glob(filepath.Join(root, "intent-kit", "*", id+"-*"))
				more, _ := filepath.Glob(filepath.Join(root, "intent-kit", "*", "*", id+"-*"))
				if len(files)+len(more) != 1 {
					t.Errorf("%s (%s) is in %d files", id, name, len(files)+len(more))
				}
			}

			// the stray hand-written entries are a person's business, not the tools'
			os.Remove(filepath.Join(root, "intent-kit/intent/log/I-B4DD-bad.md"))
			os.Remove(filepath.Join(root, "intent-kit/intent/log/I-B4DE-bad.md"))
			var out, errb strings.Builder
			code := KitRun(root, env, []string{"check"}, &out, &errb)
			check := out.String() + errb.String()
			if strings.Contains(check, "differs from the commit") || strings.Contains(check, "used more than once") {
				t.Errorf("imgr kit check finds a problem with the entries: %s", check)
			}
			for _, line := range strings.Split(check, "\n") {
				if strings.Contains(line, "PROBLEM") && (strings.Contains(line, "intent/log") || strings.Contains(line, "plan/") ||
					strings.Contains(line, "research/") || strings.Contains(line, "concepts/") || strings.Contains(line, "experiments/") ||
					strings.Contains(line, "author") || strings.Contains(line, "secret")) {
					t.Errorf("imgr kit check finds a problem with what the steps wrote: %s", line)
				}
			}
			// the fixture's own gaps are reported, so check did run its checks
			if code != 1 || !strings.Contains(check, "kit: PROBLEM: intent-kit/record/ is not set up as its own git repository") {
				t.Errorf("imgr kit check: %d %s", code, check)
			}
		})
	}
}

// The secret detectors' findings, at their places: tricky boundaries, Unicode, overlaps and
// private keys. The texts are built at run time, so no file holds a likely secret. Each
// finding is its kind, the text it covers and where it starts (in characters).
func TestSecretFindings(t *testing.T) {
	gh := "gh" + "p_" + strings.Repeat("a1B2c3D4e5", 4)
	key := func(body string) string {
		return "-----BEGIN " + "RSA PRIVATE KEY-----" + body + "-----END " + "RSA PRIVATE KEY-----"
	}
	type finding struct {
		kind, s string
		at      int
	}
	aws1, aws2 := "AKIA"+"ABCDEFGHIJKLMNOP", "AKIA"+"QRSTUVWXYZ234567"
	ant, sk, proj := "sk-"+"ant-"+strings.Repeat("x", 30), "sk-"+strings.Repeat("ab12", 9), "sk-"+"proj-"+strings.Repeat("Zx9", 12)
	jwt, google := "eyJ"+"abcdefgh12.eyJ"+"ijklmnop34.qrstuvwx56", "AIza"+strings.Repeat("Ab1_", 9)+"x"
	k1, k2 := key("\n"+strings.Repeat("MIIEow", 10)+"\n"), key(strings.Repeat("é", 25))
	kA, kB := key("\n"+strings.Repeat("A", 30)+"\n"), key("\n"+strings.Repeat("B", 30)+"\n")
	pk := "-----BEGIN " + "PRIVATE KEY-----" + strings.Repeat("x", 30) + gh + "-----END " + "PRIVATE KEY-----"
	cases := []struct {
		text string
		want []finding
	}{
		{"plain words", nil},
		{"x " + gh + " y", []finding{{"GitHub token", gh, 2}}},
		{"é" + gh, nil}, // no word boundary between é and g
		{"_" + gh, nil},
		{"-" + gh, []finding{{"GitHub token", gh, 1}}},
		{gh + "é", []finding{{"GitHub token", gh, 0}}},
		{aws1, []finding{{"AWS access key", aws1, 0}}},
		{aws1 + "é", nil},
		{aws1 + "-" + aws2, []finding{{"AWS access key", aws1, 0}, {"AWS access key", aws2, 21}}},
		{ant, []finding{{"Anthropic key", ant, 0}}},
		{sk, []finding{{"API key (sk-)", sk, 0}}},
		{proj, []finding{{"API key (sk-)", proj, 0}}},
		{"https://user:" + "s3cr3tPassw0rd@host", []finding{{"password in a URL", "s3cr3tPassw0rd", 13}}},
		{"postgres://u:" + "aaaaaaaa@h", nil}, // not varied enough to be a password
		{"api_key: \"" + "Q1w2E3r4T5y6U7" + "\"", []finding{{"assigned secret", "Q1w2E3r4T5y6U7", 10}}},
		{"PASSWORD=" + "Q1w2E3r4T5y6U7xx", []finding{{"assigned secret", "Q1w2E3r4T5y6U7xx", 9}}},
		{"token = " + "Q1w2E3r4T5y6U7", []finding{{"assigned secret", "Q1w2E3r4T5y6U7", 8}}},
		{"password = " + "example_example_1", nil}, // a placeholder
		{"\\\"secret\\\": \\\"" + "Zz9Yy8Xx7Ww6Vv5" + "\\\"", []finding{{"assigned secret", "Zz9Yy8Xx7Ww6Vv5", 14}}},
		{jwt, []finding{{"JWT", jwt, 0}}},
		{google, []finding{{"Google API key", google[:39], 0}}}, // the key is 35 characters after AIza
		{k1, []finding{{"private key", k1, 0}}},
		{key("\nshort\n"), nil},
		{k2, []finding{{"private key", k2, 0}}},
		{kA + " and " + kB, []finding{{"private key", kA, 0}, {"private key", kB, 97}}},
		{pk, []finding{{"private key", pk, 0}}}, // the token inside the key isn't found again
		{"ü " + gh + " then " + "https://me:" + "Pa55w0rdXyz@host and token=" + "Q1w2E3r4T5y6U7",
			[]finding{{"GitHub token", gh, 2}, {"password in a URL", "Pa55w0rdXyz", 63}, {"assigned secret", "Q1w2E3r4T5y6U7", 90}}},
	}
	for i, c := range cases {
		hits := findSecrets(c.text)
		if len(hits) != len(c.want) {
			t.Errorf("text %d: %d findings, want %d", i, len(hits), len(c.want))
			continue
		}
		for j, h := range hits {
			w := c.want[j]
			at := utf8.RuneCountInString(c.text[:h.start])
			if h.kind != w.kind || h.s != w.s || at != w.at || c.text[h.start:h.start+len(h.s)] != h.s {
				t.Errorf("text %d, finding %d: %s of %d chars at %d, want %s of %d chars at %d",
					i, j, h.kind, utf8.RuneCountInString(h.s), at, w.kind, utf8.RuneCountInString(w.s), w.at)
			}
		}
	}
	// a finding is known by the SHA-256 of its text, in hex: the redactions and ignored
	// findings already in a record name them so
	if got := sha("abc"); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("sha(\"abc\") = %s", got)
	}
}
