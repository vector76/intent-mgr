package kit

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Secrets in the private record, as the kit's record_secrets.py finds and handles them
// (R-PJP0, D-F3Z4): new record text scanned for likely secrets, the findings listed masked
// (never in full), marked as not secret, or scrubbed from the record's files and history.
// The scan's state is the Python tool's file, in its format, so both can share a record.

// SecretsHelp is imgr record-secrets' help.
const SecretsHelp = `imgr record-secrets: find secrets that have reached the private record, and scrub
them when the owner asks. It works locally: no hub is needed.

  imgr record-secrets                  list what's been found and not dealt with
  imgr record-secrets scan [--full]    look again: new transcript text, or all of it
  imgr record-secrets ignore ID [ID ...]
                                       not a secret (or one the owner accepts): stop reminding
  imgr record-secrets scrub ID [ID ...] [--sources]
                                       redact them from the record's files and rewrite the
                                       record's history so no commit holds them; --sources
                                       also redacts Claude Code's own transcript copies (all
                                       but this session's)

A finding is shown by its ID, kind, a masked preview and the files it's in, never in full.
Scrubbing rewrites the record's history, so do it only when the owner asks; it can't undo a
leak, so a real secret should be revoked or changed as well. It does what the kit's
record_secrets.py does, with the same record and messages.
`

// SecretsMain is imgr record-secrets, run from the current folder.
func SecretsMain(args []string) int {
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return SecretsRun(dir, os.Environ(), args, os.Stdout, os.Stderr)
}

// SecretsWrites says whether imgr record-secrets with these arguments decides about a
// finding (ignore, scrub): the owner's call. Listing and scanning only read the record (a
// scan keeps its progress in the record's .git folder, as the hooks' scan does).
func SecretsWrites(args []string) bool {
	if len(args) == 0 {
		return false
	}
	for _, a := range args {
		if a == "-h" || a == "--help" {
			return false
		}
	}
	return args[0] == "ignore" || args[0] == "scrub"
}

// SecretsRun is imgr record-secrets (record_secrets.py's command line) for the kit found
// from dir. It returns the exit code.
func SecretsRun(dir string, env []string, args []string, stdout, stderr io.Writer) int {
	cmd := "list"
	if len(args) > 0 {
		cmd = args[0]
	}
	if cmd == "help" || hasArg(args, "-h") || hasArg(args, "--help") {
		fmt.Fprint(stdout, SecretsHelp)
		return 0
	}
	k, _, err := openKit(dir, env)
	if err != nil {
		fmt.Fprintln(stderr, "imgr record-secrets: "+err.Error())
		return 1
	}
	if !isDir(filepath.Join(k.recordDir(), ".git")) {
		fmt.Fprintf(stderr, "record_secrets: %s isn't set up (python %s/kit.py record)\n", k.recordDir(), k.toolsRel())
		return 1
	}
	var ids []string
	for _, a := range args[min(1, len(args)):] {
		if a != "--sources" {
			ids = append(ids, a)
		}
	}
	switch {
	case cmd == "list":
		err = k.showSecrets(stdout)
	case cmd == "scan":
		k.scanSecrets(hasArg(args, "--full"))
		err = k.showSecrets(stdout)
	case cmd == "ignore" && len(args) > 1:
		var hs []string
		if hs, err = k.resolveFindings(args[1:], k.loadSecretState()); err == nil {
			addHashes(k.ignoredPath(), hs)
			if err = k.commitRecordFile("Mark possible secret(s) as not secret", "secrets-ignored.txt"); err == nil {
				err = k.showSecrets(stdout)
			}
		}
	case cmd == "scrub" && len(ids) > 0:
		err = k.scrubSecrets(ids, hasArg(args, "--sources"), stdout)
	default:
		fmt.Fprint(stderr, SecretsHelp)
		return 1
	}
	if err != nil {
		var f *failure
		if errors.As(err, &f) && f.whole {
			fmt.Fprintln(stderr, f.msg)
		} else {
			fmt.Fprintln(stderr, "record_secrets: FAILED: "+err.Error())
		}
		return 1
	}
	return 0
}

// secretState is the scan's state (record/.git/intent-kit-secrets.json): how far each file
// has been scanned, and what was found, by the secret's SHA-256, in the order found.
type secretState struct {
	raw, scanned, found *pyObj
}

func (k *Kit) secretStatePath() string {
	return filepath.Join(k.recordDir(), ".git", "intent-kit-secrets.json")
}

func (k *Kit) loadSecretState() *secretState {
	st := &secretState{}
	if data, err := os.ReadFile(k.secretStatePath()); err == nil {
		if v, err := pyLoads(data); err == nil {
			if o, ok := v.(*pyObj); ok {
				st.raw = o
			}
		}
	}
	if st.raw == nil {
		st.raw = newObj()
		st.raw.set("scanned", newObj())
		st.raw.set("found", newObj())
	}
	for _, key := range []string{"scanned", "found"} {
		o, ok := cfgVal(st.raw, key).(*pyObj)
		if !ok {
			o = newObj()
			st.raw.set(key, o)
		}
		if key == "scanned" {
			st.scanned = o
		} else {
			st.found = o
		}
	}
	return st
}

// save writes the state as json.dumps(state, indent=1) and write_text do.
func (k *Kit) saveSecretState(st *secretState) {
	pyWriteText(k.secretStatePath(), pyDumpsIndent(st.raw, true, 1), true)
}

func pyIntValue(v any) int64 {
	switch x := v.(type) {
	case pyInt:
		n, _ := strconv.ParseInt(string(x), 10, 64)
		return n
	case int:
		return int64(x)
	case float64:
		return int64(x)
	}
	return 0
}

// recordFiles are the files a scan reads: the sessions' and the notes', as rglob meets them.
func (k *Kit) recordFiles() []string {
	var out []string
	for _, base := range []string{k.sessionsDir(), filepath.Join(k.recordDir(), "notes")} {
		if isDir(base) {
			out = append(out, rglobFiles(base)...)
		}
	}
	return out
}

func (k *Kit) recordRel(p string) string {
	rel, _ := filepath.Rel(k.recordDir(), p)
	return filepath.ToSlash(rel)
}

// decodeReplace is bytes.decode("utf-8", errors="replace"): each maximal part of an invalid
// sequence becomes one U+FFFD, as Python replaces it (a lead byte and the continuation bytes
// that could still follow it, cut short, count as one; any other bad byte counts alone).
func decodeReplace(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	for len(b) > 0 {
		r, w := utf8.DecodeRune(b)
		if r != utf8.RuneError || w > 1 {
			sb.WriteRune(r)
			b = b[w:]
			continue
		}
		sb.WriteRune(utf8.RuneError)
		b = b[invalidPrefix(b):]
	}
	return sb.String()
}

// invalidPrefix is how many bytes at the start of b, which don't begin a valid character,
// one U+FFFD replaces: a lead byte with the continuation bytes valid after it, or one byte.
func invalidPrefix(b []byte) int {
	lo, hi, need := byte(0x80), byte(0xBF), 0
	switch c := b[0]; {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c == 0xE0:
		lo, need = 0xA0, 2
	case c == 0xED:
		hi, need = 0x9F, 2
	case c >= 0xE1 && c <= 0xEF:
		need = 2
	case c == 0xF0:
		lo, need = 0x90, 3
	case c == 0xF4:
		hi, need = 0x8F, 3
	case c >= 0xF1 && c <= 0xF3:
		need = 3
	default:
		return 1
	}
	n := 1
	for n <= need && n < len(b) && b[n] >= lo && b[n] <= hi {
		n++
		lo, hi = 0x80, 0xBF
	}
	return n
}

func (k *Kit) doneHashes() map[string]bool {
	done := hashesIn(k.redactedPath())
	for h := range hashesIn(k.ignoredPath()) {
		done[h] = true
	}
	return done
}

// scanSecrets scans new text in the record's files (all of it, with full) and returns the
// hashes of open findings that are new.
func (k *Kit) scanSecrets(full bool) []string {
	if !isDir(filepath.Join(k.recordDir(), ".git")) {
		return nil
	}
	st := k.loadSecretState()
	if full {
		st.scanned = newObj()
		st.raw.set("scanned", st.scanned)
	}
	done := k.doneHashes()
	var fresh []string
	for _, p := range k.recordFiles() {
		rel := k.recordRel(p)
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		size := info.Size()
		seenV, _ := st.scanned.get(rel)
		seen := pyIntValue(seenV)
		if size == seen {
			continue
		}
		start := int64(0)
		if size > seen {
			start = max(0, seen-16384) // overlap, in case a secret spans the old end
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if start > int64(len(data)) {
			start = int64(len(data))
		}
		for _, h := range findSecrets(decodeReplace(data[start:])) {
			hash := sha(h.s)
			ev, ok := st.found.get(hash)
			entry, _ := ev.(*pyObj)
			if !ok || entry == nil {
				entry = newObj()
				entry.set("kind", h.kind)
				entry.set("preview", maskSecret(h.kind, h.s))
				entry.set("where", []any{})
				st.found.set(hash, entry)
			}
			where, _ := cfgVal(entry, "where").([]any)
			if !hasAny(where, rel) {
				where = append(where, rel)
				entry.set("where", where)
				if !done[hash] && len(where) == 1 {
					fresh = append(fresh, hash)
				}
			}
		}
		st.scanned.set(rel, int(size))
	}
	k.saveSecretState(st)
	return fresh
}

func hasAny(list []any, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// openFindings are the findings not yet redacted or ignored, in the order found.
func (k *Kit) openFindings(st *secretState) []string {
	done := k.doneHashes()
	var out []string
	for _, h := range st.found.keys {
		if !done[h] {
			out = append(out, h)
		}
	}
	return out
}

// secretsReminder is what a session start tells the agent while findings are open, or "".
func (k *Kit) secretsReminder() string {
	n := len(k.openFindings(k.loadSecretState()))
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("intent-kit: the private record holds %d possible secret(s) that haven't been dealt with. "+
		"Tell the owner. `python %s/record_secrets.py` lists them, masked. Scrub or ignore them only "+
		"when the owner asks, and suggest revoking any real one.", n, k.toolsRel())
}

func findingWhere(f *pyObj) []string {
	var out []string
	where, _ := cfgVal(f, "where").([]any)
	for _, w := range where {
		out = append(out, pyStr(w))
	}
	return out
}

// padRight is Python's f"{s:<n}": padded to n characters.
func padRight(s string, n int) string {
	if c := utf8.RuneCountInString(s); c < n {
		return s + strings.Repeat(" ", n-c)
	}
	return s
}

// showSecrets lists the open findings, masked.
func (k *Kit) showSecrets(out io.Writer) error {
	st := k.loadSecretState()
	open := k.openFindings(st)
	if len(open) == 0 {
		fmt.Fprintln(out, "record_secrets: nothing open")
		return nil
	}
	first := func(h string) string {
		f, _ := cfgVal(st.found, h).(*pyObj)
		if w := findingWhere(f); len(w) > 0 {
			return w[0]
		}
		return ""
	}
	sort.SliceStable(open, func(i, j int) bool { return first(open[i]) < first(open[j]) })
	fmt.Fprintf(out, "%d possible secret(s) in the record (masked):\n", len(open))
	for _, h := range open {
		f, _ := cfgVal(st.found, h).(*pyObj)
		w := findingWhere(f)
		where := strings.Join(w[:min(3, len(w))], ", ")
		if len(w) > 3 {
			where += fmt.Sprintf(" and %d more", len(w)-3)
		}
		fmt.Fprintf(out, "  %s  %s %s %s\n", h[:min(12, len(h))], padRight(pyStr(cfgVal(f, "kind")), 18), padRight(pyStr(cfgVal(f, "preview")), 24), where)
	}
	fmt.Fprintln(out, "Ask the owner: scrub ID ... (rewrites the record's history) or ignore ID ... (not a secret).")
	return nil
}

// resolveFindings are the findings these IDs (prefixes of their hashes) name, one each.
func (k *Kit) resolveFindings(ids []string, st *secretState) ([]string, error) {
	var out []string
	for _, id := range ids {
		var match []string
		for _, h := range st.found.keys {
			if strings.HasPrefix(h, strings.ToLower(id)) {
				match = append(match, h)
			}
		}
		if len(match) != 1 {
			return nil, &failure{msg: fmt.Sprintf("record_secrets: %s matches %d findings; use the ID from the list", pyRepr(id), len(match)), whole: true}
		}
		out = append(out, match[0])
	}
	return out, nil
}

// addHashes adds hashes to a list file, sorted, one per line.
func addHashes(path string, add []string) {
	have := hashesIn(path)
	for _, h := range add {
		have[h] = true
	}
	var all []string
	for h := range have {
		all = append(all, h)
	}
	sort.Strings(all)
	var b strings.Builder
	for _, h := range all {
		b.WriteString(h + "\n")
	}
	pyWriteText(path, b.String(), false)
}

// commitRecordFile commits these files of the record, if they changed.
func (k *Kit) commitRecordFile(message string, paths ...string) error {
	rec := k.recordDir()
	k.git(rec, nil, append([]string{"add", "--"}, paths...)...)
	if !k.git(rec, nil, append([]string{"diff", "--cached", "--quiet", "--"}, paths...)...).ok() {
		args := append([]string{"commit", "-q", "-m", message, "--"}, paths...)
		if r := k.git(rec, nil, args...); !r.ok() {
			return gitFailed("kit", r, args...)
		}
	}
	return nil
}

// --- scrubbing ---------------------------------------------------------------------------

// gitb runs git in the record with bytes in and out, as record_secrets.py's gitb does.
func (k *Kit) gitb(input []byte, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", k.recordDir()}, args...)...)
	cmd.Env = k.env
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := pyStrip(decodeReplace(errb.Bytes()))
		return nil, &failure{msg: fmt.Sprintf("record_secrets: FAILED: git %s: %s", strings.Join(args, " "), msg), whole: true}
	}
	return out.Bytes(), nil
}

// literal is a secret as it appears in the record's files, and its redaction tag.
type literal struct{ secret, tag []byte }

func replaceAll(data []byte, lits []literal) []byte {
	out := data
	for _, l := range lits {
		out = bytes.ReplaceAll(out, l.secret, l.tag)
	}
	return out
}

// rewriteHistory rewrites every branch and tag of the record so no blob holds any of the
// literals. It returns how many commits changed.
func (k *Kit) rewriteHistory(lits []literal) (int, error) {
	blobs, trees, commits := map[string]string{}, map[string]string{}, map[string]string{}
	blob := func(h string) (string, error) {
		if v, ok := blobs[h]; ok {
			return v, nil
		}
		data, err := k.gitb(nil, "cat-file", "blob", h)
		if err != nil {
			return "", err
		}
		repl := replaceAll(data, lits)
		v := h
		if !bytes.Equal(repl, data) {
			o, err := k.gitb(repl, "hash-object", "-w", "--stdin")
			if err != nil {
				return "", err
			}
			v = strings.TrimSpace(string(o))
		}
		blobs[h] = v
		return v, nil
	}
	var tree func(h string) (string, error)
	tree = func(h string) (string, error) {
		if v, ok := trees[h]; ok {
			return v, nil
		}
		ls, err := k.gitb(nil, "ls-tree", "-z", h)
		if err != nil {
			return "", err
		}
		var out [][]byte
		changed := false
		for _, e := range bytes.Split(ls, []byte{0}) {
			if len(e) == 0 {
				continue
			}
			meta, name, _ := bytes.Cut(e, []byte("\t"))
			parts := bytes.Split(meta, []byte(" "))
			if len(parts) != 3 {
				return "", fmt.Errorf("unexpected ls-tree entry %q", e)
			}
			mode, typ, old := parts[0], string(parts[1]), string(parts[2])
			nw := old
			switch typ {
			case "tree":
				if nw, err = tree(old); err != nil {
					return "", err
				}
			case "blob":
				if nw, err = blob(old); err != nil {
					return "", err
				}
			}
			changed = changed || nw != old
			line := append(append(append(append(append([]byte(nil), mode...), ' '), typ...), ' '), nw...)
			out = append(out, append(append(line, '\t'), name...))
		}
		v := h
		if changed {
			o, err := k.gitb(append(bytes.Join(out, []byte{0}), 0), "mktree", "-z")
			if err != nil {
				return "", err
			}
			v = strings.TrimSpace(string(o))
		}
		trees[h] = v
		return v, nil
	}
	list, err := k.gitb(nil, "rev-list", "--reverse", "--topo-order", "--branches", "--tags")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range strings.Fields(string(list)) {
		raw, err := k.gitb(nil, "cat-file", "commit", c)
		if err != nil {
			return 0, err
		}
		head, msg, _ := bytes.Cut(raw, []byte("\n\n"))
		lines := bytes.Split(head, []byte("\n"))
		oldTree := string(bytes.Fields(lines[0])[1])
		var parents []string
		for _, ln := range lines {
			if bytes.HasPrefix(ln, []byte("parent ")) {
				parents = append(parents, string(bytes.Fields(ln)[1]))
			}
		}
		newTree, err := tree(oldTree)
		if err != nil {
			return 0, err
		}
		newParents, same := make([]string, len(parents)), newTree == oldTree
		for i, p := range parents {
			newParents[i] = p
			if v, ok := commits[p]; ok {
				newParents[i] = v
			}
			same = same && newParents[i] == p
		}
		if same {
			commits[c] = c
			continue
		}
		var keep [][]byte
		skip := false
		for _, ln := range lines[1:] {
			if bytes.HasPrefix(ln, []byte("parent ")) {
				continue
			}
			if bytes.HasPrefix(ln, []byte("gpgsig")) || bytes.HasPrefix(ln, []byte("mergetag")) { // signatures no longer match
				skip = true
				continue
			}
			if skip && bytes.HasPrefix(ln, []byte(" ")) {
				continue
			}
			skip = false
			keep = append(keep, ln)
		}
		body := [][]byte{[]byte("tree " + newTree)}
		for _, p := range newParents {
			body = append(body, []byte("parent "+p))
		}
		body = append(body, keep...)
		obj := append(append(bytes.Join(body, []byte("\n")), "\n\n"...), msg...)
		o, err := k.gitb(obj, "hash-object", "-t", "commit", "-w", "--stdin")
		if err != nil {
			return 0, err
		}
		commits[c] = strings.TrimSpace(string(o))
		n++
	}
	refs, err := k.gitb(nil, "for-each-ref", "--format=%(refname) %(objectname)", "refs/heads", "refs/tags")
	if err != nil {
		return 0, err
	}
	for _, line := range strings.Split(universal(refs), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		if v, ok := commits[f[1]]; ok && v != f[1] {
			if _, err := k.gitb(nil, "update-ref", f[0], v, f[1]); err != nil {
				return 0, err
			}
		}
	}
	return n, nil
}

// scrubSecrets redacts these findings from the record's files and rewrites its history so
// no commit holds them; with sources, Claude Code's own transcript copies too (all but this
// session's).
func (k *Kit) scrubSecrets(ids []string, sources bool, out io.Writer) error {
	rec := k.recordDir()
	st := k.loadSecretState()
	targets, err := k.resolveFindings(ids, st)
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for _, h := range targets {
		want[h] = true
	}
	// everything in the record committed first, so the working files can be reset to the rewritten history
	k.git(rec, nil, "add", "-A")
	if !k.git(rec, nil, "diff", "--cached", "--quiet").ok() {
		args := []string{"commit", "-q", "-m", "Record before scrubbing"}
		if r := k.git(rec, nil, args...); !r.ok() {
			return gitFailed("kit", r, args...)
		}
	}
	var lits []literal // the secrets as they appear in files: found again, kept in memory only
	seen := map[string]int{}
	for _, p := range k.recordFiles() {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, h := range findSecrets(decodeReplace(data)) {
			hash := sha(h.s)
			if !want[hash] {
				continue
			}
			if i, ok := seen[h.s]; ok {
				lits[i].tag = []byte(redactTag(hash))
				continue
			}
			seen[h.s] = len(lits)
			lits = append(lits, literal{[]byte(h.s), []byte(redactTag(hash))})
		}
	}
	var missing []string
	for _, h := range targets {
		found := false
		for _, l := range lits {
			if string(l.tag) == redactTag(h) {
				found = true
			}
		}
		if !found {
			missing = append(missing, h[:12])
		}
	}
	if len(missing) > 0 {
		fmt.Fprintf(out, "record_secrets: not in the record's current files, so not scrubbed from its history: %s\n", strings.Join(missing, ", "))
	}
	changed := 0
	if len(lits) > 0 {
		if changed, err = k.rewriteHistory(lits); err != nil {
			return err
		}
	}
	if changed > 0 {
		args := []string{"reset", "-q", "--hard"}
		if r := k.git(rec, nil, args...); !r.ok() {
			return gitFailed("kit", r, args...)
		}
	}
	addHashes(k.redactedPath(), targets)
	if err := k.commitRecordFile(fmt.Sprintf("Redact %d secret(s)", len(targets)), "redactions.txt"); err != nil {
		return err
	}
	k.git(rec, nil, "reflog", "expire", "--expire=now", "--all")
	k.git(rec, nil, "gc", "-q", "--prune=now")
	for _, p := range k.recordFiles() {
		if info, err := os.Stat(p); err == nil {
			st.scanned.set(k.recordRel(p), int(info.Size()))
		}
	}
	k.saveSecretState(st)
	fmt.Fprintf(out, "record_secrets: scrubbed %d secret(s); %d commit(s) of the record rewritten\n", len(targets), changed)
	if pyStrip(k.git(rec, nil, "remote").stdout) != "" {
		fmt.Fprintln(out, "record_secrets: record/ has a remote, which still holds the old history. To replace it there, "+
			"push with git -C record push --force-with-lease, and re-clone any other copies. Until then "+
			"this clone keeps the old objects too (its remote-tracking refs point to them).")
	}
	if sources {
		current := envGet(k.env, "CLAUDE_CODE_SESSION_ID")
		fixed, skipped := 0, 0
		fix := func(p string) {
			data, err := os.ReadFile(p)
			if err != nil {
				return
			}
			if repl := replaceAll(data, lits); !bytes.Equal(repl, data) {
				if os.WriteFile(p, repl, 0o666) == nil {
					fixed++
				}
			}
		}
		mine := func(p string) bool { return current != "" && strings.Contains(filepath.ToSlash(p), current) }
		for _, d := range k.transcriptDirs() {
			all := rglobFiles(d)
			var top, rest []string
			for _, e := range listDir(d) {
				if strings.HasSuffix(e.Name(), ".jsonl") && isFile(filepath.Join(d, e.Name())) {
					top = append(top, filepath.Join(d, e.Name()))
				}
			}
			for _, f := range all {
				if filepath.Ext(f) != ".jsonl" {
					rest = append(rest, f)
				}
			}
			for _, p := range append(top, rest...) {
				if mine(p) {
					if filepath.Ext(p) == ".jsonl" && filepath.Dir(p) == d {
						skipped++
					}
					continue
				}
				fix(p)
			}
			for _, p := range all {
				if filepath.Ext(p) == ".jsonl" && filepath.Dir(p) != d && !mine(p) {
					fix(p)
				}
			}
		}
		fmt.Fprintf(out, "record_secrets: redacted %d of Claude Code's own transcript file(s)\n", fixed)
		if skipped > 0 {
			fmt.Fprintln(out, "record_secrets: this session's own transcript is still being written, so it wasn't touched. "+
				"The record's copy of it is redacted as it's copied. Run scrub --sources again from a later "+
				"session to clean Claude Code's copy.")
		}
	}
	fmt.Fprintln(out, "record_secrets: scrubbing doesn't undo exposure. If a secret was real, revoke or change it.")
	return nil
}
