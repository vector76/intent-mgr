package kit

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Capturing intent from a plain session, as the kit's extract_human_messages.py does: the
// same list, with the same marks, and the same entry and commit on the same input, refusals
// included (R-PJP0, D-F3Z4). It works locally, with no hub.

// ExtractHelp is imgr extract's help.
const ExtractHelp = `imgr extract: capture a person's own words from a Claude Code session as an intent
entry, verbatim. It works locally: no hub is needed.

  List the session's messages:
    imgr extract <session-id or .jsonl> --list
  Write an intent entry from one or more of them:
    imgr extract <session-id> --slug short-name --msg 4 [5 ...] [--supersedes I-0001]
        [--tags cost,assembly] [--on-behalf-of NAME] [--question "<the agent's question, quoted exactly>" ...]

In the list, * marks a message already in an intent entry on main or on this branch, and c one
the kit's config.json cites as a setup answer. [dialog] marks an answer given in Claude Code's
question dialog (an entry made from one always carries its questions), [program?] a message a
program probably sent rather than a person typed, and [inherited] one copied in from the
session this one was forked from (capturing it cites that session).

Options:
  --list               list the messages (also what happens without --slug)
  --slug NAME          the entry's short name; writes the entry
  --msg N [N ...]      message numbers from --list
  --supersedes IDS     comma-separated intent ids this entry supersedes
  --tags TAGS          comma-separated tags
  --on-behalf-of NAME  the speaker is relaying NAME's wishes; the entry stays the speaker's
  --author NAME        only when the session's author isn't known
  --question TEXT      an agent question the words can't be understood without, quoted exactly
                       from earlier in the same session (repeatable; checked)
  --question-file PATH the same, read from a file
  --written-by-person  a message --list marks [program?] was written by the person after all
  --edited-file PATH   the chosen messages' words with light edits (a redaction, a dictation
                       cleanup), never a paraphrase; several separated by a line of --- with a
                       blank line on each side. Needs --edit-note. A rewrite is refused
  --edit-note TEXT     what was edited and why, in a few words; recorded as edits:
  --no-commit          write and check the entry but don't commit it: imgr entry docs commits it
                       with the documents
  --redact-secrets     the owner says: replace what looks like a secret with [REDACTED:<hash>]
  --keep-secrets       the owner says: what looks like a secret isn't one, or may be committed

It does what the kit's extract_human_messages.py does, with the same list, entry, commit and
messages. Words that hold a likely secret commit nothing: the kind is named, never the value.
A bare session id is looked up in Claude's transcript folders for this project, then in the
private record. Exit code 0 means done, 1 that it refused (the reason is printed), 2 a wrong
command line.
`

type extractArgs struct {
	transcript                      string
	list, writtenByPerson, noCommit bool
	slug, supersedes, tags          string
	behalf, author                  string
	editedFile, editNote            string
	msgs                            []int
	questions, questionFiles        []string
	secrets                         Secrets
	help                            bool
}

var extractOpts = []string{"list", "slug", "msg", "supersedes", "tags", "on-behalf-of", "author", "question", "question-file",
	"written-by-person", "edited-file", "edit-note", "no-commit", "redact-secrets", "keep-secrets", "help"}

var extractFlags = map[string]bool{"list": true, "written-by-person": true, "no-commit": true, "redact-secrets": true, "keep-secrets": true, "help": true}

var negNumRe = regexp.MustCompile(`^-\d+$|^-\d*\.\d+$`)

// optionLike says whether argparse reads an argument as an option rather than a value.
func optionLike(s string) bool {
	if !strings.HasPrefix(s, "-") || s == "-" {
		return false
	}
	if negNumRe.MatchString(s) {
		return false
	}
	if strings.HasPrefix(s, "--") {
		n, _, _ := strings.Cut(s[2:], "=")
		if contains(extractOpts, n) {
			return true
		}
	}
	return !strings.Contains(s, " ")
}

// parseExtractArgs reads extract_human_messages.py's command line as argparse does.
func parseExtractArgs(args []string) (extractArgs, error) {
	a := extractArgs{secrets: SecretsStop}
	secretsSet := ""
	var positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if !optionLike(arg) {
			positional = append(positional, arg)
			continue
		}
		name, val, hasVal := "", "", false
		switch {
		case arg == "-h":
			name = "help"
		case strings.HasPrefix(arg, "--") && len(arg) > 2:
			n, v, ok := strings.Cut(arg[2:], "=")
			var hits []string
			for _, o := range extractOpts {
				if o == n {
					hits = []string{o}
					break
				}
				if strings.HasPrefix(o, n) {
					hits = append(hits, o)
				}
			}
			if len(hits) == 0 {
				return a, usageErr{"unrecognized arguments: " + arg}
			}
			if len(hits) > 1 {
				return a, usageErr{fmt.Sprintf("ambiguous option: --%s could match %s", n, "--"+strings.Join(hits, ", --"))}
			}
			name, val, hasVal = hits[0], v, ok
		default:
			return a, usageErr{"unrecognized arguments: " + arg}
		}
		if extractFlags[name] {
			if hasVal {
				return a, usageErr{"argument --" + name + ": ignored explicit argument '" + val + "'"}
			}
		} else if name == "msg" {
			var vals []string
			if hasVal {
				vals = append(vals, val)
			}
			for i+1 < len(args) && !optionLike(args[i+1]) && args[i+1] != "--" {
				i++
				vals = append(vals, args[i])
			}
			if len(vals) == 0 {
				return a, usageErr{"argument --msg: expected at least one argument"}
			}
			a.msgs = nil
			for _, v := range vals {
				n, err := strconv.Atoi(strings.TrimSpace(v))
				if err != nil {
					return a, usageErr{fmt.Sprintf("argument --msg: invalid int value: '%s'", v)}
				}
				a.msgs = append(a.msgs, n)
			}
			continue
		} else if !hasVal {
			if i+1 >= len(args) || optionLike(args[i+1]) {
				return a, usageErr{"argument --" + name + ": expected one argument"}
			}
			i++
			val = args[i]
		}
		switch name {
		case "help":
			a.help = true
		case "list":
			a.list = true
		case "written-by-person":
			a.writtenByPerson = true
		case "no-commit":
			a.noCommit = true
		case "slug":
			a.slug = val
		case "supersedes":
			a.supersedes = val
		case "tags":
			a.tags = val
		case "on-behalf-of":
			a.behalf = val
		case "author":
			a.author = val
		case "question":
			a.questions = append(a.questions, val)
		case "question-file":
			a.questionFiles = append(a.questionFiles, val)
		case "edited-file":
			a.editedFile = val
		case "edit-note":
			a.editNote = val
		case "redact-secrets", "keep-secrets":
			if secretsSet != "" && secretsSet != name {
				return a, usageErr{"argument --" + name + ": not allowed with argument --" + secretsSet}
			}
			secretsSet = name
			a.secrets = SecretsRedact
			if name == "keep-secrets" {
				a.secrets = SecretsKeep
			}
		}
	}
	if a.help {
		return a, errHelp
	}
	if len(positional) == 0 {
		return a, usageErr{"the following arguments are required: transcript"}
	}
	if len(positional) > 1 {
		return a, usageErr{"unrecognized arguments: " + strings.Join(positional[1:], " ")}
	}
	a.transcript = positional[0]
	return a, nil
}

// ExtractWrites says whether imgr extract with these arguments would write an entry (not
// just list), so a run the hub started can be refused it.
func ExtractWrites(args []string) bool {
	a, err := parseExtractArgs(args)
	return err == nil && !a.list && a.slug != ""
}

// ExtractMain is imgr extract, run from the current folder with the process's environment.
func ExtractMain(args []string) int {
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "imgr extract: "+err.Error())
		return 1
	}
	return Extract(dir, os.Environ(), args, os.Stdout, os.Stderr)
}

// Extract is imgr extract (extract_human_messages.py's command line) for the kit found from
// dir, with env as the environment. It returns the exit code.
func Extract(dir string, env []string, args []string, stdout, stderr io.Writer) int {
	err := extract(dir, env, args, stdout)
	var f *failure
	var u usageErr
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errHelp):
		fmt.Fprint(stdout, ExtractHelp)
		return 0
	case errors.As(err, &u):
		fmt.Fprintln(stderr, "imgr extract: error: "+u.msg)
		fmt.Fprintln(stderr, "Run 'imgr extract --help' for the command line.")
		return 2
	case errors.As(err, &f) && f.whole:
		fmt.Fprintln(stderr, f.msg)
	case errors.As(err, &f):
		fmt.Fprintf(stderr, "%s: FAILED: %s\n", tool, f.msg)
	default:
		fmt.Fprintln(stderr, err.Error())
	}
	return 1
}

// exit is a refusal printed as it is, as sys.exit(msg) prints it.
func exit(format string, a ...any) error {
	return &failure{msg: fmt.Sprintf(format, a...), whole: true}
}

func extract(dir string, env []string, args []string, out io.Writer) error {
	a, err := parseExtractArgs(args)
	if err != nil {
		return err
	}
	home, err := Find(dir)
	if err != nil {
		return exit("imgr extract: %s", err.Error())
	}
	k, err := Open(home, env)
	if err != nil {
		return err
	}
	path, err := k.resolveTranscript(dir, a.transcript)
	if err != nil {
		return exit("%s", err.Error())
	}
	t, err := readTranscript(path)
	if err != nil {
		return exit("%s", err.Error())
	}
	msgs := k.humanMessages(t)
	sid := ""
	if len(msgs) > 0 {
		sid = msgs[0].sid
	} else {
		parts := strings.Split(stem(path), "_")
		sid = parts[len(parts)-1]
	}
	known := k.sessionAuthor(sid)
	if known == "" && k.isLocalTranscript(path) {
		known = k.myName()
	}
	sent, came := t.programWritten(), k.inherited(dir, t, msgs)
	if a.list || a.slug == "" {
		k.listMessages(out, t, msgs, known, sent, came)
		return nil
	}
	return k.captureMessages(out, dir, a, t, msgs, known, sent, came)
}

func runes(s string, n int) string {
	i := 0
	for j := range s {
		if i == n {
			return s[:j]
		}
		i++
	}
	return s
}

func (k *Kit) listMessages(out io.Writer, t *transcript, msgs []msg, known string, sent map[msgKey]bool, came map[msgKey]string) {
	done, doneAt := k.capturedMessages()
	cited, asked := k.citedMessages(), t.dialogs()
	nDone, nCited := 0, 0
	for i, m := range msgs {
		mark := " "
		parent, inh := came[m.key()]
		switch {
		case done[pyNorm(m.text)] || doneAt[[2]string{m.sid, m.ts}] || (inh && doneAt[[2]string{parent, m.ts}]):
			mark = "*"
			nDone++
		case cited[[2]string{m.sid, m.ts}]:
			mark = "c"
			nCited++
		}
		shown := ""
		if _, ok := asked[m.key()]; ok {
			shown += "[dialog] "
		}
		if inh {
			shown += "[inherited] "
		}
		if sent[m.key()] {
			shown += "[program?] "
		}
		shown += m.text
		fmt.Fprintf(out, "%3d%s %s  %s\n", i+1, mark, runes(m.ts, 19), strings.ReplaceAll(runes(shown, 90), "\n", " "))
	}
	who := known
	if who == "" {
		who = "unknown (see --author)"
	}
	fmt.Fprintf(out, "\nSession author: %s\n", who)
	line := fmt.Sprintf("\n%d of %d message(s) are in an intent entry on main or this branch (*)", nDone, len(msgs))
	if nCited > 0 {
		line += fmt.Sprintf(", %d are cited by %s as setup answers (c)", nCited, k.configName())
	}
	fmt.Fprintln(out, line+". Not every message is intent; check each unmarked one.")
	for _, m := range msgs {
		if sent[m.key()] {
			fmt.Fprintln(out, "[program?] marks a message a program probably sent (a script's or another session's prompt), "+
				"not one the person typed. Capture one only if the person wrote it, with --written-by-person.")
			break
		}
	}
	if len(came) > 0 {
		fmt.Fprintln(out, "[inherited] marks a message copied from the session this one was forked from; capturing it "+
			"cites that session.")
	}
}

const (
	entrySeparator = "\n\n---\n\n"
	verbatimMark   = "<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->"
	editedMark     = "<!-- Human input, lightly edited without changing its meaning (see edits: above); the words as " +
		"typed are in the session's transcript. Do not edit. Corrections or changes of mind go in a NEW " +
		"entry. -->"
	contextMark = "<!-- Not intent: "
	contextNote = contextMark + "the agent's question(s) these words answer, quoted from the same session so " +
		"the words above can be understood. -->"
)

func (k *Kit) captureMessages(out io.Writer, dir string, a extractArgs, t *transcript, msgs []msg, known string,
	sent map[msgKey]bool, came map[msgKey]string) error {
	if len(a.msgs) == 0 {
		return exit("--slug needs --msg")
	}
	for _, n := range a.msgs {
		if n < 1 || n > len(msgs) {
			return exit("--msg numbers run from 1 to %d; see --list", len(msgs))
		}
	}
	chosen := make([]msg, len(a.msgs))
	var byProgram []string
	for i, n := range a.msgs {
		chosen[i] = msgs[n-1]
		if sent[chosen[i].key()] {
			byProgram = append(byProgram, strconv.Itoa(n))
		}
	}
	if len(byProgram) > 0 && !a.writtenByPerson {
		return exit("message %s was probably sent by a program (a script's or another "+
			"session's prompt), not typed by the person, and an entry holds only a person's own words. "+
			"If the person did write it, run again with --written-by-person", strings.Join(byProgram, ", "))
	}
	froms := map[string]bool{}
	saidIn := ""
	for _, m := range chosen {
		from := m.sid
		if p, ok := came[m.key()]; ok {
			from = p
		}
		froms[from], saidIn = true, from
	}
	if len(froms) > 1 {
		return exit("these messages come from more than one session (some were copied in from the session this " +
			"one was forked from; --list marks them [inherited]). Capture each session's in its own entry")
	}
	author := pyStrip(a.author)
	if author != "" && known != "" && author != known {
		return exit("this session is %s's; its words can't be recorded as %s's. If %s is "+
			"passing on %s's wishes, use --on-behalf-of %s", known, author, known, author, pyReprFull(author))
	}
	if author == "" {
		author = known
	}
	if author == "" {
		if k.isLocalTranscript(t.path) {
			return exit("whose session is this? Nothing records it: this clone hasn't been told who works in it. Ask them "+
				"what to call them, then run python %s/kit.py whoami --set \"<name>\"", k.toolsRel())
		}
		return exit("whose session is this? Nothing records it. Ask the person whose session it was, then pass --author \"<name>\"")
	}
	behalf := pyStrip(a.behalf)
	if behalf == author {
		behalf = ""
	}
	var questions []string
	for _, q := range a.questions {
		questions = append(questions, pyStrip(q))
	}
	for _, f := range a.questionFiles {
		text, err := readText(dir, f)
		if err != nil {
			return err
		}
		questions = append(questions, pyStrip(text))
	}
	if len(questions) > 0 {
		said, last := t.agentMessages(), ""
		for _, m := range chosen {
			if m.ts > last {
				last = m.ts
			}
		}
		var bad []string
		for _, q := range questions {
			if !quotedQuestion(q, said, last) {
				bad = append(bad, pyReprFull(runes(q, 60)))
			}
		}
		if len(bad) > 0 {
			return exit("not the agent's words from earlier in this session (quote the question exactly): %s", strings.Join(bad, "; "))
		}
	}
	asked := t.dialogs()
	var fromDialogs []string
	for _, m := range chosen {
		if q, ok := asked[m.key()]; ok {
			fromDialogs = append(fromDialogs, q)
		}
	}
	questions = append(fromDialogs, questions...)

	words := make([]string, len(chosen))
	for i, m := range chosen {
		words[i] = pyStrip(m.text)
	}
	note := strings.Join(strings.FieldsFunc(a.editNote, pyIsSpace), " ")
	if note != "" && a.editedFile == "" {
		return exit("--edit-note goes with --edited-file")
	}
	if a.editedFile != "" {
		if note == "" {
			return exit("--edited-file needs --edit-note: what was edited and why, in a few words")
		}
		text, err := readText(dir, a.editedFile)
		if err != nil {
			return err
		}
		var edited []string
		for _, m := range strings.Split(pyStrip(text), entrySeparator) {
			if m = pyStrip(m); m != "" {
				edited = append(edited, m)
			}
		}
		if len(edited) != len(words) {
			return exit("%s holds %d message(s) and --msg names %d: separate "+
				"them with a line of --- with a blank line on each side, in the same order", a.editedFile, len(edited), len(words))
		}
		same := true
		for i := range words {
			same = same && words[i] == edited[i]
		}
		if same {
			return exit("%s is the same as what was typed; leave --edited-file out", a.editedFile)
		}
		var heavy []string
		for i := range words {
			if !lightEdit(words[i], edited[i]) {
				heavy = append(heavy, strconv.Itoa(a.msgs[i]))
			}
		}
		if len(heavy) > 0 {
			return exit("message %s: %s reads as a rewrite, not a light edit. An entry "+
				"holds the person's own words: redact or clean up, but don't paraphrase or summarize", strings.Join(heavy, ", "), a.editedFile)
		}
		words = edited
	}

	lst := func(s string) string {
		var parts []string
		for _, x := range strings.Split(s, ",") {
			if x = pyStrip(x); x != "" {
				parts = append(parts, x)
			}
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	var stamps []string
	for _, m := range chosen {
		stamps = append(stamps, m.ts)
	}
	render := func(eid string) string {
		front := []string{"---", "id: " + eid, "date: " + runes(chosen[0].ts, 10), "captured_from: session " + saidIn, "author: " + yamlStr(author)}
		if behalf != "" {
			front = append(front, "on_behalf_of: "+yamlStr(behalf))
		}
		front = append(front, "message_timestamps: ["+strings.Join(stamps, ", ")+"]", "supersedes: "+lst(a.supersedes), "tags: "+lst(a.tags))
		mark := verbatimMark
		if note != "" {
			front = append(front, "edits: "+yamlStr(note))
			mark = editedMark
		}
		front = append(front, "---", "", mark, "")
		body := strings.Join(words, entrySeparator)
		if len(questions) > 0 {
			quotes := make([]string, len(questions))
			for i, q := range questions {
				var ls []string
				for _, ln := range pySplitLines(q) {
					ls = append(ls, pyRStrip("> "+ln))
				}
				quotes[i] = strings.Join(ls, "\n")
			}
			body += "\n\n" + contextNote + "\n\n" + strings.Join(quotes, "\n\n")
		}
		return strings.Join(front, "\n") + body + "\n"
	}
	_, err := k.AddEntry(out, "intent", a.slug, render, "Capture {ID}: "+a.slug, a.secrets, !a.noCommit)
	return err
}

// readText reads a file named on the command line as Python's read_text does (universal newlines).
func readText(dir, name string) (string, error) {
	p := name
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			return "", exit("can't read %s: %v", name, pe.Err)
		}
		return "", err
	}
	if !utf8.Valid(data) {
		return "", exit("%s isn't UTF-8", name)
	}
	return universal(data), nil
}

// pySplitLines is Python's str.splitlines.
func pySplitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '\n', '\r', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			out = append(out, s[start:i])
			i += size
			if r == '\r' && i < len(s) && s[i] == '\n' {
				i++
			}
			start = i
			continue
		}
		i += size
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// pyReprFull is Python's repr of a string.
func pyReprFull(s string) string {
	q := byte('\'')
	if strings.ContainsRune(s, '\'') && !strings.ContainsRune(s, '"') {
		q = '"'
	}
	var b strings.Builder
	b.WriteByte(q)
	for _, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == rune(q):
			b.WriteByte('\\')
			b.WriteByte(q)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r < 0x7f:
			b.WriteRune(r)
		case r <= 0xff && !unicode.IsPrint(r):
			fmt.Fprintf(&b, `\x%02x`, r)
		case !unicode.IsPrint(r) && r != ' ':
			if r <= 0xffff {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				fmt.Fprintf(&b, `\U%08x`, r)
			}
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte(q)
	return b.String()
}

// quotedQuestion says whether q is the agent's own words (whitespace aside) from before `before`.
func quotedQuestion(q string, said []said, before string) bool {
	n := pyNorm(q)
	if n == "" {
		return false
	}
	for _, s := range said {
		if s.ts < before && strings.Contains(pyNorm(s.text), n) {
			return true
		}
	}
	return false
}

var markerRe = regexp.MustCompile(`\[[^\[\]]+\]`)

func pyNonWord(r rune) bool { return !pyWord(r) }

// editWords are the words of s for comparing: lowercase, punctuation at the edges dropped,
// a redaction marker kept as "[]".
func editWords(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(s, pyIsSpace) {
		if markerRe.MatchString(w) {
			out = append(out, "[]")
			continue
		}
		w = strings.TrimFunc(strings.ToLower(w), pyNonWord)
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

const lightEditSmall = 3 // no more than this many words differ: a short message, lightly edited

// lightEdit says whether edited reads as original with light edits: most words the same
// and in the same order (at least three quarters), a redaction marker counted as the word it
// replaced, or no more than three words changed.
func lightEdit(original, edited string) bool {
	a, b := editWords(original), editWords(edited)
	if len(b) == 0 {
		return false
	}
	kept, changed := 0, 0
	for _, op := range opcodes(a, b) {
		if op.tag == 'e' {
			kept += op.a2 - op.a1
			continue
		}
		markers := 0
		for _, w := range b[op.b1:op.b2] {
			if w == "[]" {
				markers++
			}
		}
		marked := min(markers, op.a2-op.a1)
		kept += marked
		changed += (op.a2 - op.a1) + (op.b2 - op.b1) - 2*marked
	}
	return changed <= lightEditSmall || 8*kept >= 3*(len(a)+len(b))
}

// --- difflib.SequenceMatcher(None, a, b, autojunk=False).get_opcodes() ------------------

type opcode struct {
	tag            byte // 'r'eplace, 'd'elete, 'i'nsert, 'e'qual
	a1, a2, b1, b2 int
}

type block struct{ i, j, k int }

func longestMatch(a, b []string, b2j map[string][]int, alo, ahi, blo, bhi int) block {
	besti, bestj, bestsize := alo, blo, 0
	j2len := map[int]int{}
	for i := alo; i < ahi; i++ {
		newj2len := map[int]int{}
		for _, j := range b2j[a[i]] {
			if j < blo {
				continue
			}
			if j >= bhi {
				break
			}
			k := j2len[j-1] + 1
			newj2len[j] = k
			if k > bestsize {
				besti, bestj, bestsize = i-k+1, j-k+1, k
			}
		}
		j2len = newj2len
	}
	for besti > alo && bestj > blo && a[besti-1] == b[bestj-1] {
		besti, bestj, bestsize = besti-1, bestj-1, bestsize+1
	}
	for besti+bestsize < ahi && bestj+bestsize < bhi && a[besti+bestsize] == b[bestj+bestsize] {
		bestsize++
	}
	return block{besti, bestj, bestsize}
}

func opcodes(a, b []string) []opcode {
	b2j := map[string][]int{}
	for i, w := range b {
		b2j[w] = append(b2j[w], i)
	}
	type span struct{ alo, ahi, blo, bhi int }
	queue := []span{{0, len(a), 0, len(b)}}
	var blocks []block
	for len(queue) > 0 {
		s := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		x := longestMatch(a, b, b2j, s.alo, s.ahi, s.blo, s.bhi)
		if x.k > 0 {
			blocks = append(blocks, x)
			if s.alo < x.i && s.blo < x.j {
				queue = append(queue, span{s.alo, x.i, s.blo, x.j})
			}
			if x.i+x.k < s.ahi && x.j+x.k < s.bhi {
				queue = append(queue, span{x.i + x.k, s.ahi, x.j + x.k, s.bhi})
			}
		}
	}
	sort.Slice(blocks, func(p, q int) bool {
		if blocks[p].i != blocks[q].i {
			return blocks[p].i < blocks[q].i
		}
		if blocks[p].j != blocks[q].j {
			return blocks[p].j < blocks[q].j
		}
		return blocks[p].k < blocks[q].k
	})
	var merged []block
	i1, j1, k1 := 0, 0, 0
	for _, x := range blocks {
		if i1+k1 == x.i && j1+k1 == x.j {
			k1 += x.k
		} else {
			if k1 > 0 {
				merged = append(merged, block{i1, j1, k1})
			}
			i1, j1, k1 = x.i, x.j, x.k
		}
	}
	if k1 > 0 {
		merged = append(merged, block{i1, j1, k1})
	}
	merged = append(merged, block{len(a), len(b), 0})
	var out []opcode
	i, j := 0, 0
	for _, x := range merged {
		var tag byte
		switch {
		case i < x.i && j < x.j:
			tag = 'r'
		case i < x.i:
			tag = 'd'
		case j < x.j:
			tag = 'i'
		}
		if tag != 0 {
			out = append(out, opcode{tag, i, x.i, j, x.j})
		}
		i, j = x.i+x.k, x.j+x.k
		if x.k > 0 {
			out = append(out, opcode{'e', x.i, i, x.j, j})
		}
	}
	return out
}

// --- what's already captured -----------------------------------------------------------

var (
	leadingComment = regexp.MustCompile(`^(?s)[` + pyS + `]*<!--.*?-->[` + pyS + `]*`)
	capturedFromRe = regexp.MustCompile(`(?m)^captured_from:[` + pyS + `]*session[` + pyS + `]+([^` + pyS + `]+)[` + pyS + `]*$`)
	stampsRe       = regexp.MustCompile(`(?m)^message_timestamps:[` + pyS + `]*\[(.*)\][` + pyS + `]*$`)
)

// entryMessages are the verbatim messages in one intent entry.
func entryMessages(text string) []string {
	body := text
	if strings.HasPrefix(body, "---") {
		if _, rest, ok := strings.Cut(body, "\n---\n"); ok {
			body = rest
		}
	}
	if loc := leadingComment.FindStringIndex(body); loc != nil {
		body = body[loc[1]:]
	}
	body, _, _ = strings.Cut(body, contextMark)
	var out []string
	for _, m := range strings.Split(pyStrip(body), entrySeparator) {
		if pyStrip(m) != "" {
			out = append(out, m)
		}
	}
	return out
}

// entrySources are the (session, timestamp) of each message an intent entry says it was
// captured from.
func entrySources(text string) [][2]string {
	if !strings.HasPrefix(text, "---") {
		return nil
	}
	head, _, _ := strings.Cut(text, "\n---\n")
	sid := capturedFromRe.FindStringSubmatch(head)
	stamps := stampsRe.FindStringSubmatch(head)
	if sid == nil || stamps == nil {
		return nil
	}
	var out [][2]string
	for _, t := range strings.Split(stamps[1], ",") {
		if pyStrip(t) != "" {
			out = append(out, [2]string{sid[1], strings.Trim(pyStrip(t), `'"`)})
		}
	}
	return out
}

// mainFiles are the texts of files on the main branch, by repo-relative path, read in one
// git run (as kitlib's main_file_text reads each: "" for one it can't read).
func (k *Kit) mainFiles(paths []string) map[string]string {
	out := map[string]string{}
	if len(paths) == 0 {
		return out
	}
	var in bytes.Buffer
	for _, p := range paths {
		in.WriteString(k.Cfg.MainBranch + ":" + p + "\n")
	}
	cmd := exec.Command("git", "-C", k.Main, "cat-file", "--batch")
	cmd.Env = k.env
	cmd.Stdin = &in
	raw, err := cmd.Output()
	if err != nil {
		return out
	}
	r := bufio.NewReader(bytes.NewReader(raw))
	for _, p := range paths {
		head, err := r.ReadString('\n')
		if err != nil {
			break
		}
		f := strings.Fields(head)
		if len(f) != 3 {
			continue // "<name> missing"
		}
		n, err := strconv.Atoi(f[2])
		if err != nil {
			break
		}
		data := make([]byte, n+1)
		if _, err := io.ReadFull(r, data); err != nil {
			break
		}
		if f[1] == "blob" {
			out[p] = universal(data[:n])
		}
	}
	return out
}

// capturedMessages is what's already in an intent entry on main or on this branch: the
// messages' whitespace-normalized words, and the (session, timestamp) each entry says it was
// captured from.
func (k *Kit) capturedMessages() (map[string]bool, map[[2]string]bool) {
	spec, _ := k.kind("intent")
	texts := map[string]string{}
	if r := k.git(k.Main, nil, "ls-tree", "-r", "--name-only", k.Cfg.MainBranch, "--", spec.folder); r.ok() {
		var paths []string
		for _, p := range strings.Fields(r.stdout) {
			if strings.HasSuffix(p, ".md") {
				paths = append(paths, p)
			}
		}
		got := k.mainFiles(paths)
		for _, p := range paths {
			texts[pathBase(p)] = got[p]
		}
	}
	if here := k.abs(spec.folder); isDir(here) {
		matches, _ := filepath.Glob(filepath.Join(here, "*.md"))
		for _, m := range matches {
			if data, err := os.ReadFile(m); err == nil && isFile(m) {
				texts[filepath.Base(m)] = universal(data)
			}
		}
	}
	words, sources := map[string]bool{}, map[[2]string]bool{}
	for _, text := range texts {
		for _, m := range entryMessages(text) {
			words[pyNorm(m)] = true
		}
		for _, s := range entrySources(text) {
			sources[s] = true
		}
	}
	return words, sources
}

// citedMessages are the (session, timestamp) of messages the config cites as sources.
func (k *Kit) citedMessages() map[[2]string]bool {
	out := map[[2]string]bool{}
	var text string
	if here := k.abs(k.configName()); isFile(here) {
		data, err := os.ReadFile(here)
		if err != nil {
			return out
		}
		text = universal(data)
	} else {
		text = k.mainFiles([]string{k.configName()})[k.configName()]
	}
	if text == "" {
		text = "{}"
	}
	var cfg map[string]any
	if json.Unmarshal([]byte(text), &cfg) != nil {
		return out
	}
	sources, _ := cfg["sources"].(map[string]any)
	for _, refs := range sources {
		list, _ := refs.([]any)
		for _, r := range list {
			if m, ok := r.(map[string]any); ok {
				s, _ := m["session"].(string)
				msg, _ := m["message"].(string)
				out[[2]string{s, msg}] = true
			}
		}
	}
	return out
}
