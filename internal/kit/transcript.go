package kit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Reading a Claude Code session's transcript (JSONL) as the kit's extract_human_messages.py
// reads it: which messages the person typed, which a program probably sent, which were
// copied in from the session this one was forked from, the answers given in the question
// dialog, and the agent's own words (R-PJP0, D-F3Z4).

// record is one line of a transcript, as JSON.
type record map[string]any

// transcript is a transcript's records, in order, read once.
type transcript struct {
	path    string
	records []record
}

func readTranscript(path string) (*transcript, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	t := &transcript{path: path}
	// Python reads the file in text mode: universal newlines, a record per line
	for _, line := range strings.Split(universal(data), "\n") {
		var d map[string]any
		if json.Unmarshal([]byte(line), &d) != nil || d == nil {
			continue
		}
		t.records = append(t.records, record(d))
	}
	return t, nil
}

// truthy is Python's truth of a JSON value.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

func (d record) str(key string) string {
	s, _ := d[key].(string)
	return s
}

func (d record) obj(key string) map[string]any {
	m, _ := d[key].(map[string]any)
	return m
}

// msg is a message the person typed: when, in which session, and the words.
type msg struct{ ts, sid, text string }

type msgKey struct{ ts, sid string }

func (m msg) key() msgKey { return msgKey{m.ts, m.sid} }

var (
	// Claude Code wraps its own text in tags named in lowercase with a hyphen or underscore
	ccTagRe       = regexp.MustCompile(`^<[a-z][a-z0-9]*(?:[-_][a-z0-9]+)+[` + pyS + `/>]`)
	interruptedRe = regexp.MustCompile(`^\[Request interrupted by user[^\]]*\]$`)
	pySpaceRun    = regexp.MustCompile(`[` + pyS + `]+`)
)

const (
	nonUser  = "[MESSAGE FROM NON-USER SOURCE - NOT USER INPUT]"
	noAnswer = "[User did not answer this question"
)

var skipFlags = []string{"isMeta", "isSidechain", "isCompactSummary", "isVisibleInTranscriptOnly"}

func (d record) skipped() bool {
	for _, f := range skipFlags {
		if truthy(d[f]) {
			return true
		}
	}
	return false
}

// originKind is the record's origin kind, and whether it is one of "" and "human" (a
// person's record) and whether it is falsy, as Python reads a value that may not be a string.
func (d record) originKind() (kind string, personal, empty bool) {
	o := d.obj("origin")
	if o == nil {
		return "", true, true
	}
	v, ok := o["kind"]
	if !ok {
		return "", true, true
	}
	s, isStr := v.(string)
	if !isStr {
		return "", false, !truthy(v)
	}
	return s, s == "" || s == "human", s == ""
}

func (k *Kit) notHuman() []string {
	var out []string
	if l, ok := k.Cfg.Raw["not_human_prefixes"].([]any); ok {
		for _, x := range l {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

func (k *Kit) humanText(v any) bool {
	s, ok := v.(string)
	if !ok || pyStrip(s) == "" {
		return false
	}
	text := pyStrip(s)
	if ccTagRe.MatchString(text) || interruptedRe.MatchString(text) {
		return false
	}
	for _, p := range k.notHuman() {
		if strings.HasPrefix(text, p) {
			return false
		}
	}
	return true
}

// textBlocks are the text blocks of a content list, as strings (others are left out).
func textBlocks(content []any) []string {
	var out []string
	for _, b := range content {
		if m, ok := b.(map[string]any); ok && m["type"] == "text" {
			s, _ := m["text"].(string)
			out = append(out, s)
		}
	}
	return out
}

func (d record) content() any {
	m := d.obj("message")
	if m == nil {
		return nil
	}
	return m["content"]
}

// recordText is the text of a user record: its string, or its text blocks.
func (d record) recordText() string {
	switch c := d.content().(type) {
	case []any:
		return strings.Join(textBlocks(c), "\n")
	case string:
		return c
	}
	return ""
}

// whenTS is a timestamp as Python's datetime.fromisoformat reads it.
func whenTS(ts string) (time.Time, bool) {
	s := strings.ReplaceAll(ts, "Z", "+00:00")
	for _, layout := range []string{"2006-01-02T15:04:05.999999999-07:00", "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999", "2006-01-02T15:04-07:00", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

const pairSlack = 2 * time.Second

func apart(a, b string) time.Duration {
	x, ok1 := whenTS(a)
	y, ok2 := whenTS(b)
	if !ok1 || !ok2 {
		return 0
	}
	d := x.Sub(y)
	if d < 0 {
		d = -d
	}
	return d
}

func notAfter(a, b string) bool {
	x, ok1 := whenTS(a)
	y, ok2 := whenTS(b)
	if ok1 && ok2 {
		return !x.After(y.Add(pairSlack))
	}
	return a <= b
}

// dialogAnswer is, for a record of answers given in the question dialog, the person's words
// and the questions they answer; ok is false for any other record.
func dialogAnswer(d record) (words, asked string, ok bool) {
	r := d.obj("toolUseResult")
	if r == nil {
		return "", "", false
	}
	answers, ok1 := r["answers"].(map[string]any)
	questions, ok2 := r["questions"].([]any)
	if !ok1 || !ok2 {
		return "", "", false
	}
	notes, _ := r["annotations"].(map[string]any)
	type option struct{ label, desc string }
	type got struct {
		text, ans, note string
		picked          []option
	}
	var gots []got
	for _, qv := range questions {
		q, _ := qv.(map[string]any)
		text, _ := q["question"].(string)
		if text == "" {
			continue
		}
		ans, isStr := answers[text].(string)
		if !isStr || pyStrip(ans) == "" || strings.HasPrefix(strings.TrimLeftFunc(ans, pyIsSpace), noAnswer) {
			continue
		}
		note := ""
		if n, ok := notes[text].(map[string]any); ok {
			note, _ = n["notes"].(string)
		}
		var options []option
		if ol, ok := q["options"].([]any); ok {
			for _, ov := range ol {
				o, ok := ov.(map[string]any)
				if !ok {
					continue
				}
				label, _ := o["label"].(string)
				if label == "" {
					continue
				}
				desc, _ := o["description"].(string)
				options = append(options, option{label, desc})
			}
		}
		var picked []option
		exact := false
		for _, o := range options {
			if o.label == pyStrip(ans) {
				exact = true
			}
		}
		switch {
		case exact:
			for _, o := range options {
				if o.label == pyStrip(ans) {
					picked = append(picked, o)
				}
			}
		case truthy(q["multiSelect"]):
			for _, o := range options {
				if strings.Contains(ans, o.label) {
					picked = append(picked, o)
				}
			}
		}
		gots = append(gots, got{text, pyStrip(ans), pyStrip(note), picked})
	}
	if len(gots) == 0 {
		return "", "", false
	}
	var ws, qs []string
	for i, g := range gots {
		n := ""
		if len(gots) > 1 {
			n = strconv.Itoa(i+1) + ". "
		}
		pad := strings.Repeat(" ", len(n))
		w := n + g.ans
		if g.note != "" {
			w += "\n" + pad + "Note: " + g.note
		}
		ws = append(ws, w)
		qs = append(qs, n+g.text)
		for _, p := range g.picked {
			line := pad + `Picked "` + p.label + `"`
			if p.desc != "" {
				line += ": " + p.desc
			}
			qs = append(qs, line)
		}
		if len(g.picked) == 0 {
			qs = append(qs, pad+"(answered in their own words)")
		}
	}
	return strings.Join(ws, "\n"), strings.Join(qs, "\n"), true
}

// dialogs are the questions each question-dialog answer in the transcript answers.
func (t *transcript) dialogs() map[msgKey]string {
	out := map[msgKey]string{}
	for _, d := range t.records {
		if _, ok := d["toolUseResult"]; !ok || d.str("type") != "user" || d.skipped() {
			continue
		}
		if _, asked, ok := dialogAnswer(d); ok {
			out[msgKey{d.str("timestamp"), d.str("sessionId")}] = asked
		}
	}
	return out
}

// humanMessages are the messages the person actually typed, in transcript order: ordinary
// turns and dialog answers, and messages queued while the agent worked that never became
// a turn of their own.
func (k *Kit) humanMessages(t *transcript) []msg {
	type hiddenText struct{ ts, text string }
	var typed, queued []msg
	var hidden []hiddenText
	for _, d := range t.records {
		kind := d.str("type")
		if kind == "queue-operation" {
			if d.str("operation") == "enqueue" && k.humanText(d["content"]) {
				queued = append(queued, msg{d.str("timestamp"), d.str("sessionId"), d["content"].(string)})
			}
			continue
		}
		if kind != "user" {
			continue
		}
		if _, personal, _ := d.originKind(); d.skipped() || !personal {
			text := pyStrip(d.recordText())
			if strings.HasPrefix(text, nonUser) {
				text = pyStrip(text[len(nonUser):])
			}
			if text != "" {
				hidden = append(hidden, hiddenText{d.str("timestamp"), text})
			}
			continue
		}
		if words, _, ok := dialogAnswer(d); ok {
			typed = append(typed, msg{d.str("timestamp"), d.str("sessionId"), words})
			continue
		}
		content := d.content()
		if list, ok := content.([]any); ok {
			var parts []string
			for _, p := range textBlocks(list) {
				if k.humanText(p) {
					parts = append(parts, p)
				}
			}
			content = strings.Join(parts, "\n")
		}
		if !k.humanText(content) {
			continue
		}
		typed = append(typed, msg{d.str("timestamp"), d.str("sessionId"), content.(string)})
	}
	// a queued copy belongs to the record of the same words written at or just after it,
	// the nearest one in time; a copy left over was absorbed mid-turn
	all := make([]hiddenText, 0, len(typed)+len(hidden))
	for _, m := range typed {
		all = append(all, hiddenText{m.ts, pyStrip(m.text)})
	}
	all = append(all, hidden...)
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].ts != all[j].ts {
			return all[i].ts < all[j].ts
		}
		return all[i].text < all[j].text
	})
	left := append([]msg(nil), queued...)
	for _, h := range all {
		best := -1
		for i, q := range left {
			if pyStrip(q.text) == h.text && notAfter(q.ts, h.ts) && (best < 0 || apart(q.ts, h.ts) < apart(left[best].ts, h.ts)) {
				best = i
			}
		}
		if best >= 0 {
			// list.remove takes the first equal one
			for i, q := range left {
				if q == left[best] {
					left = append(left[:i], left[i+1:]...)
					break
				}
			}
		}
	}
	msgs := append(typed, left...)
	sort.SliceStable(msgs, func(i, j int) bool { return msgs[i].ts < msgs[j].ts })
	return msgs
}

// programWritten are the listed messages a program probably sent: a turn written to a
// headless session's input with no origin, or, in a session whose typed messages are
// labelled as a person's, a turn with no label.
func (t *transcript) programWritten() map[msgKey]bool {
	type row struct {
		k   msgKey
		sdk bool
	}
	var rows []row
	labelled := false
	for _, d := range t.records {
		if d.str("type") != "user" || d.skipped() {
			continue
		}
		if _, _, ok := dialogAnswer(d); ok {
			continue
		}
		kind, _, empty := d.originKind()
		if kind == "human" {
			labelled = true
		} else if _, isStr := d.content().(string); empty && isStr {
			sdk := d["promptSource"] == "sdk" || d["turnOrigin"] == "sdk"
			rows = append(rows, row{msgKey{d.str("timestamp"), d.str("sessionId")}, sdk})
		}
	}
	out := map[msgKey]bool{}
	for _, r := range rows {
		if r.sdk || labelled {
			out[r.k] = true
		}
	}
	return out
}

// stem is a file name without its last extension, as Python's Path.stem.
func stem(p string) string {
	b := filepath.Base(p)
	if i := strings.LastIndex(b, "."); i > 0 {
		return b[:i]
	}
	return b
}

// parents are the sessions this transcript says it was copied from (a fork, a compaction),
// not one that launched it, and not itself.
func (t *transcript) parents() []string {
	out := []string{stem(t.path)}
	for _, d := range t.records {
		if d.str("type") != "derived-from" {
			continue
		}
		ss, _ := d["sessions"].([]any)
		for _, sv := range ss {
			s, ok := sv.(map[string]any)
			if !ok {
				continue
			}
			id, _ := s["id"].(string)
			if id == "" || s["via"] == "launch" || contains(out, id) {
				continue
			}
			out = append(out, id)
		}
	}
	return out[1:]
}

func pyNorm(s string) string { return pyStrip(pySpaceRun.ReplaceAllString(s, " ")) }

// inherited maps each message copied from a parent session to that parent's id: the
// parent's transcript, where it can be found, has the same words at the same time.
func (k *Kit) inherited(dir string, t *transcript, msgs []msg) map[msgKey]string {
	out := map[msgKey]string{}
	for _, pid := range t.parents() {
		p, err := k.resolveTranscript(dir, pid)
		if err != nil {
			continue
		}
		pt, err := readTranscript(p)
		if err != nil {
			continue
		}
		theirs := map[[2]string]bool{}
		for _, m := range k.humanMessages(pt) {
			theirs[[2]string{m.ts, pyNorm(m.text)}] = true
		}
		for _, m := range msgs {
			if _, done := out[m.key()]; !done && theirs[[2]string{m.ts, pyNorm(m.text)}] {
				out[m.key()] = pid
			}
		}
	}
	return out
}

type said struct{ ts, text string }

// agentMessages are the agent's own text in the main conversation (not subagents').
func (t *transcript) agentMessages() []said {
	var out []said
	for _, d := range t.records {
		if d.str("type") != "assistant" || truthy(d["isSidechain"]) {
			continue
		}
		var text string
		switch c := d.content().(type) {
		case string:
			text = c
		case []any:
			text = strings.Join(textBlocks(c), "\n")
		default:
			continue
		}
		if pyStrip(text) != "" {
			out = append(out, said{d.str("timestamp"), text})
		}
	}
	return out
}

// --- where transcripts are --------------------------------------------------------------

func (k *Kit) homeDir() string {
	keys := []string{"HOME"}
	if runtime.GOOS == "windows" {
		keys = []string{"USERPROFILE"}
	}
	for _, key := range keys {
		if v := envGet(k.env, key); v != "" {
			return v
		}
	}
	h, _ := os.UserHomeDir()
	return h
}

func (k *Kit) projectsRoot() string { return filepath.Join(k.homeDir(), ".claude", "projects") }

var mangleRe = regexp.MustCompile(`[^A-Za-z0-9]`)

// mangle is Claude Code's name for a working folder's transcript directory.
func mangle(p string) string { return mangleRe.ReplaceAllString(p, "-") }

func (k *Kit) recordDir() string   { return filepath.Join(k.Main, filepath.FromSlash(k.kp("record"))) }
func (k *Kit) sessionsDir() string { return filepath.Join(k.recordDir(), "sessions") }

func (k *Kit) knownDirNames() []string {
	data, err := os.ReadFile(filepath.Join(k.recordDir(), "transcript-dirs.txt"))
	if err != nil {
		return nil
	}
	var out []string
	for _, ln := range strings.Split(universal(data), "\n") {
		if ln = pyStrip(ln); ln != "" {
			out = append(out, ln)
		}
	}
	return out
}

// transcriptDirs are every folder holding this project's transcripts: the main checkout's,
// every current worktree's, worktrees inside the repository that are gone, and any folder
// the hooks have seen.
func (k *Kit) transcriptDirs() []string {
	root := k.projectsRoot()
	if !isDir(root) {
		return nil
	}
	mains := []string{mangle(k.Main)}
	names := map[string]bool{}
	for _, wt := range k.worktrees() {
		names[mangle(wt.path)] = true
	}
	for _, n := range k.knownDirNames() {
		names[n] = true
	}
	if k.Separate {
		mains = append(mains, mangle(k.Project))
		if r := k.git(k.Project, nil, "rev-parse", "--show-toplevel"); r.ok() && pyStrip(r.stdout) != "" && samePath(pyStrip(r.stdout), k.Project) {
			if r := k.git(k.Project, nil, "worktree", "list", "--porcelain"); r.ok() {
				for _, ln := range strings.Split(r.stdout, "\n") {
					if strings.HasPrefix(ln, "worktree ") {
						names[mangle(resolve(strings.TrimPrefix(ln, "worktree ")))] = true
					}
				}
			}
		}
	}
	for _, m := range mains {
		names[m] = true
	}
	dirs := map[string]bool{}
	for n := range names {
		dirs[filepath.Join(root, n)] = true
	}
	for _, m := range mains {
		matches, _ := filepath.Glob(filepath.Join(root, m+"--*"))
		for _, d := range matches {
			dirs[d] = true
		}
	}
	var out []string
	for d := range dirs {
		if isDir(d) {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return pathLess(out[i], out[j]) })
	return out
}

// pathLess orders paths as Python orders them: without regard to case on Windows.
func pathLess(a, b string) bool {
	if runtime.GOOS == "windows" {
		a, b = strings.ToLower(a), strings.ToLower(b)
	}
	return a < b
}

func (k *Kit) findTranscript(sid string) string {
	for _, d := range k.transcriptDirs() {
		if p := filepath.Join(d, sid+".jsonl"); isFile(p) {
			return p
		}
	}
	return ""
}

type notFound struct{ what string }

func (e notFound) Error() string { return "transcript not found: " + e.what }

// resolveTranscript is the transcript for a path or a session id: the file, else the live
// transcript in Claude's folders for this project, else the record's copy.
func (k *Kit) resolveTranscript(dir, pathOrID string) (string, error) {
	p := pathOrID
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	if isFile(p) {
		return p, nil
	}
	if live := k.findTranscript(pathOrID); live != "" {
		return live, nil
	}
	if !strings.ContainsAny(pathOrID, "*?[") {
		if matches, _ := filepath.Glob(filepath.Join(k.sessionsDir(), "*"+pathOrID+"*.jsonl")); len(matches) > 0 {
			sort.Slice(matches, func(i, j int) bool { return pathLess(matches[i], matches[j]) })
			return matches[0], nil
		}
	}
	return "", notFound{pathOrID}
}

// sessionAuthor is whose session this was, as the record noted it when it was copied.
func (k *Kit) sessionAuthor(sid string) string {
	if strings.ContainsAny(sid, "*?[") {
		return ""
	}
	matches, _ := filepath.Glob(filepath.Join(k.sessionsDir(), "*"+sid+".author"))
	sort.Slice(matches, func(i, j int) bool { return pathLess(matches[i], matches[j]) })
	for _, m := range matches {
		data, err := os.ReadFile(m)
		if err != nil {
			continue
		}
		return pyStrip(universal(data))
	}
	return ""
}

// isLocalTranscript says whether a transcript is in this machine's Claude folders (so the
// person set up here wrote it), not one known only from the record.
func (k *Kit) isLocalTranscript(path string) bool {
	p, root := resolve(path), resolve(k.projectsRoot())
	rel, err := filepath.Rel(root, p) // without regard to case on Windows, as Python's relative_to
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
