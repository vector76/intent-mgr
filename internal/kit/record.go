package kit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Session recording, as the kit's capture_session.py does it (R-PJP0, D-F3Z4): each
// session's transcript copied into the private record (worktree sessions included), a note
// of whose session it is, and the record's own repository committed. Also kit.py's whoami
// and record (the record's repository and its private remote). The record's layout and
// what is printed are the Python tools' on the same input.

// CaptureHelp is imgr capture-session's help.
const CaptureHelp = `imgr capture-session: copy Claude Code session transcripts into the private record.
It works locally: no hub is needed.

  imgr capture-session < HOOK-JSON     run by Claude Code's hooks: SessionStart, Stop, SessionEnd
  imgr capture-session --all [--commit]
                                       sweep up every session of this project, worktree
                                       sessions included, and commit the record

SessionStart remembers the session (for the commit trailer) and commits what earlier
sessions left; Stop copies the transcript and commits the record every Nth turn
("record_commit_every" in the kit's config); SessionEnd copies and commits. Each copied
session gets a note of whose it is (<date>_<id>.author): the person this clone is set up
for (imgr kit whoami). If record/ isn't safely ignored, nothing is copied.
It does what the kit's capture_session.py did, with the same record.
`

// CaptureMain is imgr capture-session, run from the current folder.
func CaptureMain(args []string) int {
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return CaptureRun(dir, os.Environ(), args, os.Stdin, os.Stdout, os.Stderr)
}

// CaptureRun is imgr capture-session (capture_session.py) for the kit found from dir, with
// env as the environment and stdin holding the hook's JSON. It returns the exit code: as
// the Python tool, it never fails a hook over record-keeping (only --all can exit 1).
func CaptureRun(dir string, env []string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			fmt.Fprint(stdout, CaptureHelp)
			return 0
		}
	}
	k, _, err := openKit(dir, env)
	if errors.Is(err, ErrNewerKit) {
		// R-NWN9: nothing recorded; at session start the agent is told, to tell the person
		data, _ := io.ReadAll(stdin)
		var hook struct {
			Event string `json:"hook_event_name"`
		}
		if json.Unmarshal(data, &hook) == nil && hook.Event == "SessionStart" {
			fmt.Fprintf(stdout, "intent-kit WARNING: this session is NOT being recorded: %v. Tell the owner.\n", err)
		} else {
			fmt.Fprintf(stderr, "capture_session: %v\n", err)
		}
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "capture_session: %v\n", err)
		return 0
	}
	code, err := k.capture(dir, args, stdin, stdout, stderr)
	if err != nil {
		var f *failure
		if errors.As(err, &f) && f.whole {
			fmt.Fprintln(stderr, f.msg)
			return 1
		}
		fmt.Fprintf(stderr, "capture_session: %v\n", err) // never block the session over record-keeping
		return 0
	}
	return code
}

func hasArg(args []string, a string) bool {
	for _, x := range args {
		if x == a {
			return true
		}
	}
	return false
}

func (k *Kit) stateDir() string { return filepath.Join(k.Repo, filepath.FromSlash(k.kp(".state"))) }

func (k *Kit) capture(dir string, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	problem := k.recordProblem(true)
	if hasArg(args, "--all") {
		if problem != "" {
			return 1, &failure{msg: fmt.Sprintf("capture_session: FAILED: %s; nothing copied. Run imgr kit check.", problem), whole: true}
		}
		n := k.syncAll()
		fmt.Fprintf(stdout, "capture_session: synced %d session(s) into %s\n", n, k.sessionsDir())
		if hasArg(args, "--commit") {
			k.commitRecord(stderr, fmt.Sprintf("sync %d session(s)", n), nil)
		}
		return 0, nil
	}

	data, err := io.ReadAll(stdin)
	if err != nil {
		return 0, err
	}
	v, err := pyLoads(data)
	if err != nil {
		return 0, nil // not a hook's JSON: nothing to do
	}
	hook, ok := v.(*pyObj)
	if !ok {
		return 0, fmt.Errorf("'%s' object has no attribute 'get'", pyTypeName(v))
	}
	str := func(key string) string {
		x, _ := hook.get(key)
		s, _ := x.(string)
		return s
	}
	event, sid := str("hook_event_name"), str("session_id")
	transcript := str("transcript_path")
	if transcript == "" {
		transcript = "."
	}
	if !filepath.IsAbs(transcript) {
		transcript = filepath.Join(dir, transcript)
	}
	if !isFile(transcript) {
		if t := k.findTranscript(sid); t != "" {
			transcript = t
		}
	}

	if event == "SessionStart" && sid != "" {
		os.MkdirAll(k.stateDir(), 0o777)
		if err := pyWriteText(filepath.Join(k.stateDir(), "current-session"), sid+"\n", true); err != nil {
			return 0, err
		}
		if problem != "" {
			// a SessionStart hook's stdout is added to the agent's context: say it there
			fmt.Fprintf(stdout, "intent-kit WARNING: this session is NOT being recorded: %s. Tell the owner and run `imgr kit check`.\n",
				problem)
			return 0, nil
		}
		if isFile(transcript) {
			k.rememberTranscriptDir(transcript)
		}
		if k.myName() == "" {
			guess := k.suggestedName()
			ask := ""
			if guess != "" {
				ask = fmt.Sprintf(", suggesting \"%s\"", guess)
			}
			fmt.Fprintf(stdout, "intent-kit: this clone doesn't know who is working in it, so this session and the intent "+
				"captured from it can't be attributed. Before other work, ask the person \"What shall I call "+
				"you?\"%s, then run `imgr kit whoami --set \"<name>\"`. Use the name they give, "+
				"not a guess.\n", ask)
		}
		// SessionEnd doesn't always fire (apps get closed), so commit whatever earlier
		// sessions left behind each time a new one starts
		k.syncAll()
		k.commitRecord(stderr, "sync at start of session "+sid, nil)
		k.scanSecrets(false)
		if note := k.secretsReminder(); note != "" {
			fmt.Fprintln(stdout, note) // into the agent's context, to pass on to the owner
		}
		return 0, nil
	}
	if problem != "" {
		fmt.Fprintf(stderr, "capture_session: not recording: %s\n", problem)
		return 0, nil
	}
	dest, err := k.copySession(transcript)
	if err != nil {
		return 0, err
	}
	var mine []string // this session's files only
	if dest != "" {
		mine = []string{dest, withoutSuffix(dest), authorFile(dest)}
	}
	switch {
	case event == "SessionEnd":
		// SessionEnd hooks get little time, so no scan here: the last Stop scanned already
		k.commitRecord(stderr, "session "+sid, mine)
	case event == "Stop" && sid != "":
		turn := k.countTurn(sid)
		every, err := k.commitEvery()
		if err != nil {
			return 0, err
		}
		if turn%every == 0 {
			k.commitRecord(stderr, fmt.Sprintf("session %s: turn %d", sid, turn), mine)
		}
		if n := len(k.scanSecrets(false)); n > 0 { // a Stop hook's systemMessage is shown to the owner
			msg := fmt.Sprintf("intent-kit: %d possible secret(s) just reached the private record. "+
				"`imgr record-secrets` lists them, masked; ask the agent to scrub or ignore them.", n)
			fmt.Fprintf(stdout, "{\"systemMessage\": %s}\n", pyJSONStr(msg, true))
		}
	}
	return 0, nil
}

// pyTypeName is the Python type of a value read from JSON.
func pyTypeName(v any) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case pyInt, int:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	case []any:
		return "list"
	}
	return "dict"
}

// commitEvery is max(1, int(CFG.get("record_commit_every") or 10)).
func (k *Kit) commitEvery() (int, error) {
	v, ok := k.Cfg.Raw["record_commit_every"]
	n := 10
	if ok && truthy(v) {
		switch x := v.(type) {
		case float64:
			n = int(x)
		case bool:
			n = 1
		case string:
			s := strings.ReplaceAll(pyStrip(x), "_", "")
			i, err := strconv.Atoi(s)
			if err != nil {
				return 0, fmt.Errorf("invalid literal for int() with base 10: %s", pyRepr(x))
			}
			n = i
		default:
			return 0, fmt.Errorf("int() argument must be a string, a bytes-like object or a real number, not '%s'", pyTypeName(v))
		}
	}
	if n < 1 {
		n = 1
	}
	return n, nil
}

// pyWriteText writes text as Python's write_text does: with translate, "\n" becomes the
// platform's line end (write_text without newline=), else it is written as it is.
func pyWriteText(path, text string, translate bool) error {
	if translate && runtime.GOOS == "windows" {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	return os.WriteFile(path, []byte(text), 0o666)
}

// withoutSuffix is Python's path.with_suffix(""): the path without its last extension.
func withoutSuffix(p string) string {
	b := filepath.Base(p)
	if i := strings.LastIndex(b, "."); i > 0 {
		return p[:len(p)-(len(b)-i)]
	}
	return p
}

// authorFile is the record's note of whose session a copied transcript is: <date>_<id>.author.
func authorFile(copy string) string { return withoutSuffix(copy) + ".author" }

var sessionDateRe = regexp.MustCompile(`"timestamp":[` + pyS + `]*"(\d{4}-\d{2}-\d{2})`)

// sessionDate is the date of a transcript's first timestamp, or "undated".
func sessionDate(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "undated"
	}
	for _, line := range strings.Split(universal(data), "\n") {
		if m := sessionDateRe.FindStringSubmatch(line); m != nil {
			return m[1]
		}
	}
	return "undated"
}

// nameLess orders the entries of a folder as Windows lists them (NTFS: names compared in
// upper case), and by name elsewhere, as Python's glob and scandir meet them.
func nameLess(a, b string) bool {
	if runtime.GOOS == "windows" {
		ua, ub := strings.ToUpper(a), strings.ToUpper(b)
		if ua != ub {
			return ua < ub
		}
	}
	return a < b
}

// listDir is a folder's entries in the order Python's scandir meets them.
func listDir(dir string) []os.DirEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	sort.SliceStable(entries, func(i, j int) bool { return nameLess(entries[i].Name(), entries[j].Name()) })
	return entries
}

// rglobFiles are the files under dir, in the order Python 3.13's Path.rglob("*") yields
// them: breadth first, each folder's entries as scandir lists them.
func rglobFiles(dir string) []string {
	var out []string
	queue := []string{dir}
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		for _, e := range listDir(d) {
			p := filepath.Join(d, e.Name())
			if isDir(p) {
				queue = append(queue, p)
			} else if isFile(p) {
				out = append(out, p)
			}
		}
	}
	return out
}

func mtimeNS(p string) (int64, int64, bool) {
	st, err := os.Stat(p)
	if err != nil {
		return 0, 0, false
	}
	return st.ModTime().UnixNano(), st.Size(), true
}

// copyRecordFile copies src to dest, redacting any secret the owner has had scrubbed, and
// keeps src's modification time either way (so an unchanged transcript isn't copied again).
func copyRecordFile(src, dest string, targets map[string]bool) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	st, err := os.Stat(src)
	if err != nil {
		return err
	}
	if len(targets) > 0 && isUTF8(data) {
		text, _ := redactSecrets(string(data), targets)
		data = []byte(text)
	}
	if err := os.WriteFile(dest, data, st.Mode().Perm()|0o200); err != nil {
		return err
	}
	return os.Chtimes(dest, time.Time{}, st.ModTime())
}

func isUTF8(b []byte) bool { return utf8.Valid(b) }

func (k *Kit) redactedPath() string { return filepath.Join(k.recordDir(), "redactions.txt") }
func (k *Kit) ignoredPath() string  { return filepath.Join(k.recordDir(), "secrets-ignored.txt") }

// noteAuthor writes whose session this is, once: transcripts copied from this machine's
// Claude folders are the sessions of the person this clone is set up for.
func (k *Kit) noteAuthor(dest string) {
	note := authorFile(dest)
	if name := k.myName(); name != "" && !exists(note) {
		pyWriteText(note, name+"\n", false)
	}
}

// copySession copies one transcript, and its folder of subagent transcripts and tool
// results, into the record. It returns the copy's path, or "" if there is no transcript.
func (k *Kit) copySession(transcript string) (string, error) {
	if !isFile(transcript) {
		return "", nil
	}
	sid := stem(transcript)
	sessions := k.sessionsDir()
	if err := os.MkdirAll(sessions, 0o777); err != nil {
		return "", err
	}
	existing, _ := filepath.Glob(filepath.Join(sessions, "*_"+sid+".jsonl"))
	sort.SliceStable(existing, func(i, j int) bool { return nameLess(filepath.Base(existing[i]), filepath.Base(existing[j])) })
	dest := filepath.Join(sessions, sessionDate(transcript)+"_"+sid+".jsonl")
	if len(existing) > 0 {
		dest = existing[0]
	}
	k.noteAuthor(dest)
	targets := hashesIn(k.redactedPath())
	sm, ss, _ := mtimeNS(transcript)
	if dm, ds, ok := mtimeNS(dest); ok && dm == sm && (len(targets) > 0 || ds == ss) {
		return dest, nil // unchanged since last copy (the copy keeps the source's times)
	}
	if err := copyRecordFile(transcript, dest, targets); err != nil {
		return "", err
	}
	side := withoutSuffix(transcript) // <id>/ folder: subagent transcripts, tool results
	if isDir(side) {
		for _, f := range rglobFiles(side) {
			rel, _ := filepath.Rel(side, f)
			out := filepath.Join(withoutSuffix(dest), rel)
			if isFile(out) {
				om, _, _ := mtimeNS(out)
				fm, _, _ := mtimeNS(f)
				if om == fm {
					continue
				}
			}
			if err := os.MkdirAll(filepath.Dir(out), 0o777); err != nil {
				return "", err
			}
			if err := copyRecordFile(f, out, targets); err != nil {
				return "", err
			}
		}
	}
	return dest, nil
}

// commitRecord commits the record: everything (paths nil), or only these paths (one
// session's files), so sessions sharing a checkout commit independently. Another commit in
// progress holds git's index lock for a moment; it waits and retries rather than drop this one.
func (k *Kit) commitRecord(stderr io.Writer, message string, paths []string) bool {
	rec := k.recordDir()
	if !exists(filepath.Join(rec, ".git")) {
		return false
	}
	spec := []string{"."}
	if paths != nil {
		spec = nil
		for _, p := range paths {
			if exists(p) {
				rel, _ := filepath.Rel(rec, p)
				spec = append(spec, filepath.ToSlash(rel))
			}
		}
	}
	if len(spec) == 0 {
		return false
	}
	for i := 0; i < 20; i++ {
		r := k.git(rec, nil, append([]string{"add", "-A", "--"}, spec...)...)
		if r.ok() {
			if k.git(rec, nil, append([]string{"diff", "--cached", "--quiet", "--"}, spec...)...).ok() {
				return false
			}
			args := []string{"commit", "-q", "-m", message}
			if paths != nil {
				args = append(append(args, "--"), spec...)
			}
			if r = k.git(rec, nil, args...); r.ok() {
				return true
			}
		}
		if !strings.Contains(r.stderr, "index.lock") {
			fmt.Fprintf(stderr, "capture_session: record commit failed: %s\n", pyStrip(r.stderr))
			return false
		}
		time.Sleep(time.Duration(200+rand.IntN(300)) * time.Millisecond)
	}
	fmt.Fprintln(stderr, "capture_session: the record stayed busy; the next commit will include this")
	return false
}

// countTurn adds one to this session's turn count and returns it.
func (k *Kit) countTurn(sid string) int {
	dir := filepath.Join(k.stateDir(), "record-turns")
	os.MkdirAll(dir, 0o777)
	f := filepath.Join(dir, sid)
	n := 1
	if data, err := os.ReadFile(f); err == nil {
		if i, err := strconv.Atoi(pyStrip(universal(data))); err == nil {
			n = i + 1
		}
	}
	pyWriteText(f, fmt.Sprintf("%d\n", n), true)
	return n
}

// rememberTranscriptDir notes the folder a session's transcript is in, so a sweep finds it
// again even after its worktree is gone or its path was too long to guess.
func (k *Kit) rememberTranscriptDir(transcript string) {
	name := filepath.Base(filepath.Dir(transcript))
	if name == "" || name == "." || !isDir(k.recordDir()) {
		return
	}
	for _, n := range k.knownDirNames() {
		if n == name {
			return
		}
	}
	f, err := os.OpenFile(filepath.Join(k.recordDir(), "transcript-dirs.txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		return
	}
	defer f.Close()
	f.WriteString(name + "\n")
}

// syncAll copies every transcript of this project into the record and returns how many.
func (k *Kit) syncAll() int {
	n := 0
	for _, d := range k.transcriptDirs() {
		var files []string
		for _, e := range listDir(d) {
			if strings.HasSuffix(e.Name(), ".jsonl") {
				files = append(files, filepath.Join(d, e.Name()))
			}
		}
		sort.Slice(files, func(i, j int) bool { return pathLess(files[i], files[j]) })
		for _, t := range files {
			if dest, err := k.copySession(t); err == nil && dest != "" {
				n++
			}
		}
	}
	return n
}

// --- who is working here -----------------------------------------------------------------

// suggestedName is a default for "what shall I call you?": Claude Code's name for its
// signed-in account, else git's user.name. Never an email address.
func (k *Kit) suggestedName() string {
	if data, err := os.ReadFile(filepath.Join(k.homeDir(), ".claude.json")); err == nil {
		if v, err := pyLoads(data); err == nil {
			if o, ok := v.(*pyObj); ok {
				acct, _ := o.get("oauthAccount")
				if !pyTruthy(acct) {
					acct = newObj()
				}
				if a, ok := acct.(*pyObj); ok {
					for _, key := range []string{"displayName", "fullName"} {
						x, _ := a.get(key)
						s := ""
						if pyTruthy(x) {
							s = pyStrip(pyStr(x))
						}
						if s != "" && !strings.Contains(s, "@") {
							return s
						}
					}
				}
			}
		}
	}
	v := pyStrip(k.git(k.Main, nil, "config", "--get", "user.name").stdout)
	if strings.Contains(v, "@") {
		return ""
	}
	return v
}

// Whoami is kit.py whoami: show the name this clone records sessions and intent under, or
// set it (set true, with name). It returns the exit code.
func (k *Kit) Whoami(name string, set bool, out io.Writer) (int, error) {
	if set {
		if pyStrip(name) == "" || strings.Contains(name, "\n") {
			return 1, &failure{msg: "kit: a name is one line of text", whole: true}
		}
		args := []string{"config", "--local", "intent-kit.name", pyStrip(name)}
		if r := k.git(k.Main, nil, args...); !r.ok() {
			return 1, gitFailed("kit", r, args...)
		}
		fmt.Fprintf(out, "kit: sessions and intent in this clone are now recorded as %s's (kept in its git config; not committed)\n", pyStrip(name))
		return 0, nil
	}
	if have := k.myName(); have != "" {
		fmt.Fprintf(out, "kit: this clone records sessions and intent as %s's\n", have)
		return 0, nil
	}
	guess, suggest := k.suggestedName(), ""
	if guess != "" {
		suggest = " (suggest " + pyRepr(guess) + ")"
	}
	fmt.Fprintf(out, "kit: this clone doesn't know who works in it. Ask them what to call them%s, then: imgr kit whoami --set \"<name>\"\n",
		suggest)
	return 1, nil
}

// --- the record's repository -------------------------------------------------------------

const recordReadme = "# Record (private)\n\n" +
	"The raw session transcripts of {project}, copied here by the project's\n" +
	"`imgr capture-session` hooks, and candid notes (`notes/`). This is its own git repository,\n" +
	"deliberately kept out of the project repository: transcripts hold system prompts, file\n" +
	"contents, tool output and personal details.\n\n" +
	"Never publish it. It may have a private remote of its own, for backup or so that\n" +
	"several people can push and pull the record. Session files are named by their unique\n" +
	"session id, so merging records from several machines doesn't conflict.\n"

const recordAttributes = "# Lists that every machine appends to. Merging two records keeps the lines from both\n" +
	"# sides instead of stopping on a conflict (the tools ignore repeated lines).\n" +
	"transcript-dirs.txt merge=union\n" +
	"redactions.txt merge=union\n" +
	"secrets-ignored.txt merge=union\n"

// SetupRecord is kit.py record: make record/ its own git repository if it isn't, and
// connect it to a private remote (remote "" for none): an empty one gets the record pushed
// to it, one that already holds the record is checked out. It returns the exit code.
func (k *Kit) SetupRecord(remote string, out io.Writer) (int, error) {
	if p := k.recordProblem(false); p != "" {
		return 1, &failure{msg: fmt.Sprintf("kit: FAILED: %s; record/ was left as it is", p), whole: true}
	}
	rec := k.recordDir()
	base := k.env
	if base == nil {
		base = os.Environ() // git's own environment when none was given, as k.git runs it
	}
	quiet := append(append([]string(nil), base...), "GIT_TERMINAL_PROMPT=0") // fail rather than wait for a password
	gq := func(args ...string) gitResult { return (&Kit{env: quiet}).git(rec, nil, args...) }
	g := func(args ...string) gitResult { return k.git(rec, nil, args...) }
	gc := func(args ...string) error {
		if r := g(args...); !r.ok() {
			return gitFailed("kit", r, args...)
		}
		return nil
	}
	if err := os.MkdirAll(rec, 0o777); err != nil {
		return 1, err
	}
	if !exists(filepath.Join(rec, ".git")) {
		if err := gc("init", "-q", "-b", "main"); err != nil {
			return 1, err
		}
		fmt.Fprintln(out, "kit: record/ is now its own git repository")
	}
	remoteBranch := ""
	if remote != "" {
		have := g("remote", "get-url", "origin")
		if have.ok() && pyStrip(have.stdout) != remote {
			return 1, &failure{msg: fmt.Sprintf("kit: FAILED: record/ already has a remote 'origin' (%s); "+
				"change it with git -C record remote set-url origin <url>", pyStrip(have.stdout)), whole: true}
		}
		if !have.ok() {
			if err := gc("remote", "add", "origin", remote); err != nil {
				return 1, err
			}
		}
		if f := gq("fetch", "-q", "origin"); !f.ok() {
			return 1, &failure{msg: fmt.Sprintf("kit: FAILED: can't fetch the record's remote %s:\n%s", remote, pyStrip(f.stderr)), whole: true}
		}
		var heads []string
		for _, h := range strings.Fields(g("for-each-ref", "--format=%(refname:lstrip=3)", "refs/remotes/origin").stdout) {
			if h != "HEAD" {
				heads = append(heads, h)
			}
		}
		if hasArg(heads, "main") {
			remoteBranch = "main"
		} else if len(heads) > 0 {
			remoteBranch = heads[0]
		}
	}
	hasCommits := g("rev-parse", "-q", "--verify", "HEAD").ok()
	if remoteBranch != "" && !hasCommits {
		if r := g("checkout", "-q", "-B", remoteBranch, "--track", "origin/"+remoteBranch); !r.ok() {
			return 1, &failure{msg: fmt.Sprintf("kit: FAILED: can't check out the record from %s:\n%s\n"+
				"Files already in record/ are in the way; move them aside and run this again.", remote, pyStrip(r.stderr)), whole: true}
		}
		fmt.Fprintf(out, "kit: record/ checked out from %s\n", remote)
		hasCommits = true
	} else if remoteBranch != "" && !g("merge-base", "HEAD", "origin/"+remoteBranch).ok() {
		fmt.Fprintf(out, "kit: record/ and %s both hold a record, with unrelated histories. Nothing was merged; "+
			"to combine them: git -C record pull --allow-unrelated-histories origin %s\n", remote, remoteBranch)
	}
	os.Mkdir(filepath.Join(rec, "sessions"), 0o777)
	os.Mkdir(filepath.Join(rec, "notes"), 0o777)
	if k.recordAttributesMissing() {
		attrs := filepath.Join(rec, ".gitattributes")
		old := ""
		if data, err := os.ReadFile(attrs); err == nil {
			old = universal(data)
		}
		text := recordAttributes
		if pyStrip(old) != "" {
			text = pyRStrip(old) + "\n\n" + recordAttributes
		}
		if err := pyWriteText(attrs, text, false); err != nil {
			return 1, err
		}
	}
	readme := filepath.Join(rec, "README.md")
	if !exists(readme) {
		project := filepath.Base(k.Main)
		if v, ok := k.Cfg.Raw["project"]; ok && truthy(v) {
			project = jsonStr(v)
		}
		if err := pyWriteText(readme, strings.Replace(recordReadme, "{project}", project, 1), false); err != nil {
			return 1, err
		}
	}
	g("add", "-A")
	if !g("diff", "--cached", "--quiet").ok() {
		msg := "Start the private record"
		if hasCommits {
			msg = "Set up the record"
		}
		if err := gc("commit", "-q", "-m", msg); err != nil {
			return 1, err
		}
	}
	if remote != "" && remoteBranch == "" { // an empty remote: give it the record and track it
		branch := pyStrip(g("symbolic-ref", "--short", "HEAD").stdout)
		if branch == "" {
			branch = "main"
		}
		if r := gq("push", "-q", "-u", "origin", branch); !r.ok() {
			fmt.Fprintf(out, "kit: PROBLEM: couldn't push the record to %s:\n%s\n", remote, pyStrip(r.stderr))
			return 1, nil
		}
		fmt.Fprintf(out, "kit: record/ pushed to %s and tracks it\n", remote)
	} else if remote != "" {
		fmt.Fprintln(out, "kit: record/ tracks its remote; push and pull it like any repo (git -C record push)")
	}
	return 0, nil
}

// jsonStr is Python's str() of a value encoding/json read (the config).
func jsonStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return pyFloat(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}
