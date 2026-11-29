package kit

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"
)

// Entries and commits of the documents, as entry.py makes them: the same files, commits and
// messages. tool names the tool in what it prints ("entry", as entry.py does).

const tool = "entry"

// Secrets is what to do with likely secrets: "stop", "redact" or "keep".
type Secrets string

const (
	SecretsStop   Secrets = "stop"
	SecretsRedact Secrets = "redact"
	SecretsKeep   Secrets = "keep"
)

const secretAdvice = "The project repository is shared more widely than the private record (it may have a remote), " +
	"so nothing was committed. Tell the owner what was found (never the value) and ask. "

func (k *Kit) onABranch() (string, error) {
	branch := k.currentBranch(k.Repo)
	if branch == "" {
		return "", failf("this checkout isn't on a branch (detached HEAD); check one out first")
	}
	if !k.g("rev-parse", "--verify", "-q", "HEAD").ok() {
		return "", failf("%s has no commits yet; make a first commit", branch)
	}
	return branch, nil
}

func (k *Kit) whereItLands(branch string) string {
	if branch == k.Cfg.MainBranch {
		return ""
	}
	return fmt.Sprintf("; it reaches %s when %s lands", k.Cfg.MainBranch, branch)
}

// guardSecrets is the text to commit: as it is, with likely secrets redacted, or a refusal.
func (k *Kit) guardSecrets(out io.Writer, text string, how Secrets, what string) (string, error) {
	found := k.secretsIn(text)
	if len(found) == 0 || how == SecretsKeep {
		return text, nil
	}
	if how == SecretsRedact {
		targets := map[string]bool{}
		for _, f := range found {
			targets[sha(f.s)] = true
		}
		text, n := redactSecrets(text, targets)
		fmt.Fprintf(out, "%s: redacted %d possible secret(s) in %s\n", tool, n, what)
		return text, nil
	}
	return "", failf("%s would hold %d possible secret(s): %s. %sIf they are secrets, run again with --redact-secrets, "+
		"and have them revoked or changed anyway: they're in the session's transcript too. If they aren't, run again with "+
		"--keep-secrets.", what, len(found), foundList(found), secretAdvice)
}

func (k *Kit) entryPath(s kindSpec, eid, slug string) string {
	if s.isDir {
		return fmt.Sprintf("%s/%s-%s/README.md", s.folder, eid, slug)
	}
	return fmt.Sprintf("%s/%s-%s.md", s.folder, eid, slug)
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// AddEntry writes a new entry of this kind from render(id) and commits it on this branch,
// or with commit false leaves it uncommitted for Docs to commit with the documents. It
// returns the entry's repo-relative path.
func (k *Kit) AddEntry(out io.Writer, kind, slug string, render func(string) string, subject string, secrets Secrets, commit bool) (string, error) {
	spec, ok := k.kind(kind)
	if !ok {
		return "", failf("unknown kind %s (layers not enabled in %s?)", pyRepr(kind), k.configName())
	}
	if !slugRe.MatchString(slug) {
		return "", failf("a slug is lowercase letters, digits and hyphens")
	}
	branch, err := k.onABranch()
	if err != nil {
		return "", err
	}
	eid, err := k.NewID(spec.prefix)
	if err != nil {
		return "", err
	}
	rel := k.entryPath(spec, eid, slug)
	text, err := k.guardSecrets(out, render(eid), secrets, k.shown(rel))
	if err != nil {
		return "", err
	}
	dest := k.abs(rel)
	if exists(dest) {
		return "", failf("%s already exists", k.shown(rel))
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o777); err != nil {
		return "", err
	}
	if err := os.WriteFile(dest, []byte(text), 0o666); err != nil {
		return "", err
	}
	if !commit {
		fmt.Fprintf(out, "%s: wrote %s (%s), not committed: `entry.py docs` commits it with the documents\n", tool, k.shown(rel), eid)
		return rel, nil
	}
	if subject == "" {
		subject = "Add " + eid + ": " + slug
	}
	msg := k.withTrailer(strings.ReplaceAll(subject, "{ID}", eid))
	r := k.gRetry(nil, "add", "--", rel)
	if r.ok() {
		r = k.gRetry(&msg, "commit", "-q", "-F", "-", "--", rel) // only this file, whatever else is staged
	}
	if !r.ok() {
		k.g("reset", "-q", "--", rel)
		os.Remove(dest)
		return "", failf("commit on %s:\n%s", branch, firstNonEmpty(pyStrip(r.stderr), pyStrip(r.stdout)))
	}
	sha := pyStrip(k.g("rev-parse", "--short=9", "HEAD").stdout)
	fmt.Fprintf(out, "%s: committed %s on %s (%s)%s\n", tool, k.shown(rel), branch, sha, k.whereItLands(branch))
	return rel, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (k *Kit) docPathspecs() []string {
	var out []string
	for _, d := range k.docs() {
		if exists(k.abs(d)) || pyStrip(k.g("ls-files", "--", d).stdout) != "" {
			out = append(out, d)
		}
	}
	return out
}

// waitingKinds are the kinds whose entries can wait for Docs, and what each says, according to whom.
var waitingKinds = []string{"intent", "decision"}
var waitingWho = map[string]string{"intent": "author", "decision": "agreed_by"}

func (k *Kit) waitingKind(rel string) string {
	for _, name := range waitingKinds {
		if s, ok := k.kind(name); ok && strings.HasPrefix(rel, s.folder+"/") {
			return name
		}
	}
	return ""
}

// entryID is the identifier an intent entry's or a decision's file name gives it, or "".
func (k *Kit) entryID(rel string) string {
	name := k.waitingKind(rel)
	if name == "" {
		name = "intent"
	}
	s, _ := k.kind(name)
	re := regexp.MustCompile(`^(` + regexp.QuoteMeta(s.prefix) + `-[0-9A-Z]{4})-[a-z0-9][a-z0-9-]*\.md$`)
	if m := re.FindStringSubmatch(pathBase(rel)); m != nil {
		return m[1]
	}
	return ""
}

func pathBase(p string) string {
	p = strings.TrimRight(p, "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// porcelainPath is a path from git status --porcelain as entry.py reads it.
func porcelainPath(ln string) string {
	if len(ln) <= 3 {
		return ""
	}
	return strings.Trim(pyStrip(ln[3:]), `"`)
}

// pathPosix is pathlib's Path(p).as_posix() for a relative path: separators as slashes,
// "." parts and repeated slashes dropped.
func pathPosix(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	var parts []string
	for _, x := range strings.Split(p, "/") {
		if x != "" && x != "." {
			parts = append(parts, x)
		}
	}
	if len(parts) == 0 {
		return "."
	}
	return strings.Join(parts, "/")
}

func frontMatter(text string) string {
	if !strings.HasPrefix(text, "---\n") {
		return ""
	}
	end := strings.Index(text[4:], "\n---\n")
	if end < 0 {
		return ""
	}
	return text[4 : 4+end]
}

// waitingEntries are the new intent entries and decisions not yet committed, repo-relative,
// intent entries first: the ones named (any already committed are skipped), or else every
// one in the log and the decisions folder (named nil).
func (k *Kit) waitingEntries(named []string, all bool) ([]string, error) {
	var folders []string
	for _, name := range waitingKinds {
		if s, ok := k.kind(name); ok {
			folders = append(folders, s.folder)
		}
	}
	folder := folders[0]
	if all {
		named = nil
		for _, ln := range strings.Split(k.g(append([]string{"status", "--porcelain", "-uall", "--"}, folders...)...).stdout, "\n") {
			if len(ln) >= 2 && (ln[:2] == "??" || ln[:2] == "A ") {
				n := porcelainPath(ln)
				// any other file in the decisions folder is a document, as it always was
				if k.waitingKind(n) == "intent" || k.entryID(n) != "" {
					named = append(named, n)
				}
			}
		}
	}
	var out []string
	for _, n := range named {
		p := n
		if filepath.IsAbs(p) {
			rel, err := filepath.Rel(k.Repo, resolve(p))
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return nil, failf("%s isn't in this checkout", n)
			}
			p = rel
		}
		rel := k.repoRel(pathPosix(p))
		kind := k.waitingKind(rel)
		if kind == "" || k.entryID(rel) == "" {
			return nil, failf("%s isn't an intent entry (%s/I-XXXX-slug.md) or a decision", n, k.shown(folder))
		}
		if k.g("cat-file", "-e", "HEAD:"+rel).ok() {
			continue // committed already
		}
		if !isFile(k.abs(rel)) {
			return nil, failf("%s doesn't exist", k.shown(rel))
		}
		data, err := os.ReadFile(k.abs(rel))
		if err != nil {
			return nil, err
		}
		fm := frontMatter(universal(data))
		if !regexp.MustCompile(`(?m)^id:[` + pyS + `]*` + regexp.QuoteMeta(k.entryID(rel)) + `[` + pyS + `]*$`).MatchString(fm) {
			return nil, failf("%s: its front matter's id: doesn't match its file name", k.shown(rel))
		}
		if !regexp.MustCompile(`(?m)^` + waitingWho[kind] + `:[` + pyS + `]*[^` + pyS + `]`).MatchString(fm) {
			return nil, failf("%s doesn't say %s:", k.shown(rel), waitingWho[kind])
		}
		if !contains(out, rel) {
			out = append(out, rel)
		}
	}
	rank := func(r string) int {
		for i, name := range waitingKinds {
			if k.waitingKind(r) == name {
				return i
			}
		}
		return len(waitingKinds)
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// DocsOptions say what Docs commits: the documents and the waiting entries (Entries nil
// for every one waiting, or those named), the entries alone, or (NoEntries) the documents alone.
type DocsOptions struct {
	Subject     string
	Secrets     Secrets
	Entries     []string
	AllEntries  bool // every waiting entry, not only those named in Entries
	EntriesOnly bool
}

// Docs commits the current-view documents, with the new entries still waiting to be
// committed in the same commit.
func (k *Kit) Docs(out io.Writer, o DocsOptions) error {
	var specs []string
	if !o.EntriesOnly {
		specs = k.docPathspecs()
	}
	waiting, err := k.waitingEntries(o.Entries, o.AllEntries)
	if err != nil {
		return err
	}
	var status []string
	if len(specs) > 0 {
		status = strings.Split(k.g(append([]string{"status", "--porcelain", "-uall", "--"}, specs...)...).stdout, "\n")
	}
	var changedLines []string
	for _, ln := range status {
		if ln != "" && !contains(waiting, porcelainPath(ln)) { // a decision is under plan/
			changedLines = append(changedLines, ln)
		}
	}
	changed := len(changedLines) > 0
	if !changed && len(waiting) == 0 {
		if o.EntriesOnly {
			fmt.Fprintf(out, "%s: no intent entries waiting\n", tool)
		} else {
			fmt.Fprintf(out, "%s: no document changes\n", tool)
		}
		return nil
	}
	subject := o.Subject
	if changed && subject == "" {
		return failf("say what changed with -m")
	}
	if !changed {
		specs, subject = nil, "" // only entries: -m says what changed in documents that didn't
	}
	ids := make([]string, len(waiting))
	for i, e := range waiting {
		ids[i] = k.entryID(e)
	}
	switch {
	case len(waiting) > 0 && subject != "":
		subject = "Add " + strings.Join(ids, ", ") + "; " + subject
	case len(waiting) == 1:
		stem := strings.TrimSuffix(pathBase(waiting[0]), ".md")
		subject = "Add " + ids[0] + ": " + stem[len(ids[0])+1:]
	case len(waiting) > 0:
		subject = "Add " + strings.Join(ids, ", ")
	}
	branch, err := k.onABranch()
	if err != nil {
		return err
	}
	paths := append(append([]string(nil), specs...), waiting...)
	var adds [][]string
	if len(specs) > 0 {
		adds = append(adds, append([]string{"add", "-A", "--"}, specs...))
	}
	if len(waiting) > 0 {
		adds = append(adds, append([]string{"add", "--"}, waiting...))
	}
	for _, args := range adds {
		if r := k.gRetry(nil, args...); !r.ok() {
			k.g(append([]string{"reset", "-q", "--"}, paths...)...)
			return failf("%s", pyStrip(r.stderr))
		}
	}
	added := func(where []string) string {
		var b []string
		for _, ln := range strings.Split(k.g(append([]string{"diff", "--cached", "-U0", "--"}, where...)...).stdout, "\n") {
			if strings.HasPrefix(ln, "+") && !strings.HasPrefix(ln, "+++") {
				b = append(b, ln[1:])
			}
		}
		return strings.Join(b, "\n")
	}
	var inDocs, inEntries []secretHit
	if o.Secrets != SecretsKeep && len(specs) > 0 {
		inDocs = k.secretsIn(added(specs))
	}
	if o.Secrets != SecretsKeep && len(waiting) > 0 {
		inEntries = k.secretsIn(added(waiting))
	}
	if len(inDocs) > 0 || len(inEntries) > 0 {
		k.g(append([]string{"reset", "-q", "--"}, paths...)...)
		if len(inDocs) > 0 {
			return failf("the documents would gain %d possible secret(s): %s. %sIf they are secrets, edit them out (and have them "+
				"revoked or changed). If they aren't, run again with --keep-secrets.", len(inDocs), foundList(inDocs), secretAdvice)
		}
		return failf("the waiting intent entries hold %d possible secret(s): %s. %sAn intent entry is never edited. If the owner "+
			"said to keep them when it was captured, or they aren't secrets, run again with --keep-secrets; if they are secrets, "+
			"remove the uncommitted entry and capture it again with --redact-secrets (and have them revoked or changed).",
			len(inEntries), foundList(inEntries), secretAdvice)
	}
	msg := k.withTrailer(subject)
	if r := k.gRetry(&msg, append([]string{"commit", "-q", "-F", "-", "--"}, paths...)...); !r.ok() { // only these, whatever else is staged
		if len(waiting) > 0 {
			k.g(append([]string{"reset", "-q", "--"}, waiting...)...)
		}
		return failf("commit on %s:\n%s", branch, firstNonEmpty(pyStrip(r.stderr), pyStrip(r.stdout)))
	}
	sha := pyStrip(k.g("rev-parse", "--short=9", "HEAD").stdout)
	var what []string
	if len(ids) > 0 {
		what = append(what, strings.Join(ids, ", "))
	}
	if len(specs) > 0 {
		what = append(what, "the documents")
	}
	fmt.Fprintf(out, "%s: committed %s on %s (%s)%s\n", tool, strings.Join(what, " and "), branch, sha, k.whereItLands(branch))
	return nil
}

var attribution = map[string][2]string{"decision": {"agreed_by", "who agreed to it"}, "lesson": {"found_by", "who found the problem"}}

var (
	idLineRe   = regexp.MustCompile(`(?m)^(id:.*)$`)
	authorRe   = regexp.MustCompile(`(?m)^author:[` + pyS + `]*[^` + pyS + `]`)
	replacesRe = regexp.MustCompile(`(?m)^replaces:(.*)$`)
	yamlBareRe = regexp.MustCompile(`^[A-Za-z0-9][\p{L}\p{N}_ .'()-]*$`)
)

// yamlStr is a front-matter value: bare when safe, else quoted (as Python's json.dumps quotes).
func yamlStr(s string) string {
	if yamlBareRe.MatchString(s) && !strings.HasSuffix(s, " ") {
		return s
	}
	return pyJSON(s)
}

// pyJSON is Python's json.dumps of a string: ASCII only, with \uXXXX escapes.
func pyJSON(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			switch {
			case r < 0x20 || (r > 0x7f && r < 0x10000):
				fmt.Fprintf(&b, `\u%04x`, r)
			case r >= 0x10000:
				r1, r2 := utf16.EncodeRune(r)
				fmt.Fprintf(&b, `\u%04x\u%04x`, r1, r2)
			default:
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// pyRepr is Python's repr of a simple string, for messages.
func pyRepr(s string) string {
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		return `"` + s + `"`
	}
	data, _ := json.Marshal(s)
	inner := string(data[1 : len(data)-1])
	inner = strings.ReplaceAll(inner, `\"`, `"`)
	return "'" + strings.ReplaceAll(inner, "'", `\'`) + "'"
}

// withAttribution is the draft, checked (or, for intent, completed) so it says according to whom.
func (k *Kit) withAttribution(kind, draft string) (string, error) {
	fm := frontMatter(draft)
	if kind == "intent" {
		if authorRe.MatchString(fm) {
			return draft, nil
		}
		name := k.myName()
		if name == "" {
			return "", failf("an intent entry names its author, and this clone hasn't been told who works in it: ask "+
				"them what to call them, run %s/kit.py whoami --set \"<name>\", or add author: to the draft", k.toolsRel())
		}
		if fm == "" {
			return "", failf("an intent entry needs front matter (--- ... ---) with its author:")
		}
		if loc := idLineRe.FindStringIndex(draft); loc != nil {
			draft = draft[:loc[1]] + "\nauthor: " + yamlStr(name) + draft[loc[1]:]
		}
		return draft, nil
	}
	if a, ok := attribution[kind]; ok {
		if !regexp.MustCompile(`(?m)^` + a[0] + `:[` + pyS + `]*[^` + pyS + `]`).MatchString(fm) {
			return "", failf("a %s says %s: add `%s: [<name>, ...]` to the draft's front matter", kind, a[1], a[0])
		}
	}
	if kind == "decision" {
		s, _ := k.kind("decision")
		for _, m := range replacesRe.FindAllStringSubmatch(fm, -1) {
			for _, old := range wordIDs(m[1], s.prefix) {
				matches, _ := filepath.Glob(filepath.Join(k.Repo, filepath.FromSlash(s.folder), old+"-*.md"))
				if len(matches) == 0 {
					return "", failf("the draft replaces %s, and there is no such decision in %s/", old, k.shown(s.folder))
				}
			}
		}
	}
	return draft, nil
}

// wordIDs finds \b{prefix}-[0-9A-Z]{3,4}\b in s.
func wordIDs(s, prefix string) []string {
	var out []string
	p := prefix + "-"
	for i := 0; i < len(s); {
		j := strings.Index(s[i:], p)
		if j < 0 {
			break
		}
		at := i + j
		if !boundaryAt(s, at) {
			i = at + 1
			continue
		}
		n := 0
		for at+len(p)+n < len(s) && idChar(s[at+len(p)+n]) {
			n++
		}
		matched := false
		for _, l := range []int{4, 3} {
			if l <= n && boundaryAt(s, at+len(p)+l) {
				out = append(out, s[at:at+len(p)+l])
				i, matched = at+len(p)+l, true
				break
			}
		}
		if !matched {
			i = at + 1
		}
	}
	return out
}
