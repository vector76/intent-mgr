package hub

import (
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strings"
)

// Committing each work item when it is done (R-766K), or a group of done items together
// when the owner has turned that off for the project (R-8HK1).
//
// Per item: when the worker reports done after its review turn, the hub doesn't end the
// item yet. It sends one more turn in the same session, the commit turn: now is the time
// to commit, and only now. The worker judges which changes are its item's (its
// reservations first, then its own context, committing only its part of a shared file)
// and commits them with its paths only, the message naming the item and the Session
// trailer its session. When that turn's run ends with a done report, the hub finds the
// commit, checks it holds nothing another work item has reserved, and ends the item,
// which releases its reservations. A check that fails holds the item for the owner, its
// reservations kept.
//
// By hand: with commit per item off, a done item ends as done but not committed. Whether
// the setting is on or off, the owner can start a commit task at any time from the UI (or
// imgr commit-done), to commit the waiting items and any changes nobody committed
// (I-1R68). The task is a work item of its own, run by a worker without a review turn: it
// is given each item's files and sessions and the uncommitted files, leaves out what work
// items still going hold or changed, works out from the record's transcripts who made the
// changes nobody reserved, and makes one commit whose message lists every item and every
// session that contributed. The hub checks the message names the items and their sessions
// before it marks the items committed.
//
// A project that isn't a git work tree has nothing to commit: its items end as before.

// git runs git in the project folder and returns its output.
func git(root string, args ...string) (string, error) {
	// core.quotePath off: paths outside ASCII come back as they are, to compare with reservations.
	cmd := exec.Command("git", append([]string{"-C", root, "-c", "core.quotePath=false"}, args...)...)
	cmd.Env = childEnv()
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return string(out), fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(ee.Stderr)))
		}
		return string(out), fmt.Errorf("git %s: %v", args[0], err)
	}
	return string(out), nil
}

func isGitRepo(root string) bool {
	out, err := git(root, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

// gitHead is the commit HEAD points to, or "" in a repository with no commit yet.
func gitHead(root string) string {
	out, err := git(root, "rev-parse", "--verify", "-q", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

type gitCommit struct {
	Hash, Message string
	Sessions      []string // its Session trailers
	Files         []string // the paths it changes, relative to the repository's top folder
}

func (c gitCommit) short() string {
	if len(c.Hash) > 10 {
		return c.Hash[:10]
	}
	return c.Hash
}

// commitsSince lists the commits on HEAD made after base (all of them when base is ""),
// oldest first.
func commitsSince(root, base string) ([]gitCommit, error) {
	rng := "HEAD"
	if base != "" {
		rng = base + "..HEAD"
	}
	if gitHead(root) == "" {
		return nil, nil
	}
	out, err := git(root, "log", "--reverse", "--format=%H%x1f%B%x1e", rng)
	if err != nil {
		return nil, err
	}
	var cs []gitCommit
	for _, rec := range strings.Split(out, "\x1e") {
		hash, msg, ok := strings.Cut(strings.TrimLeft(rec, "\r\n"), "\x1f")
		if !ok || strings.TrimSpace(hash) == "" {
			continue
		}
		c := gitCommit{Hash: strings.TrimSpace(hash), Message: strings.TrimSpace(msg)}
		for _, line := range strings.Split(c.Message, "\n") {
			if k, v, ok := strings.Cut(strings.TrimSpace(line), ":"); ok && strings.EqualFold(k, "Session") {
				c.Sessions = append(c.Sessions, strings.TrimSpace(v))
			}
		}
		files, err := git(root, "diff-tree", "--no-commit-id", "--name-only", "-r", "--root", c.Hash)
		if err != nil {
			return nil, err
		}
		for _, f := range strings.Split(files, "\n") {
			if f = strings.TrimSpace(f); f != "" {
				c.Files = append(c.Files, f)
			}
		}
		cs = append(cs, c)
	}
	return cs, nil
}

// repoPrefix is the project folder's path inside its repository ("" at its top folder):
// a commit lists paths from the top folder, reservations from the project folder.
func repoPrefix(root string) string {
	out, err := git(root, "rev-parse", "--show-prefix")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// kitEntryRe is the subject entry.py gives an entry it adds ("Add I-K7QM: slug").
var kitEntryRe = regexp.MustCompile(`^Add [A-Z]-[0-9A-Z]{4}: `)

// isKitEntry says whether c is an entry the kit's entry.py committed, as the hub does for
// a worker when it records the owner's answer, reply or overturn: it carries the worker's
// session (kitTool) but isn't the worker's own commit.
func isKitEntry(c gitCommit) bool {
	first, _, _ := strings.Cut(c.Message, "\n")
	return kitEntryRe.MatchString(first)
}

func hasSession(c gitCommit, sid string) bool {
	for _, s := range c.Sessions {
		if strings.EqualFold(s, sid) {
			return true
		}
	}
	return false
}

// With a separate intent-kit (separateKit) the code repository's commits carry nothing of
// the record (R-P0TK): no work item, intent, requirement or decision identifiers, and no
// Session line. So the hub can't find a worker's commit by its trailer or by the item's ID
// in its message; it finds it by the hash the worker gives in its report, among the commits
// made since the turn began, and holds a commit whose message cites the record.

// kitRefRe finds an identifier of the record or of a work item in a commit message: the
// kit's random ones (W-MTDY, I-K7QM, ...) and the older numbered ones (I-0001, R-001).
var kitRefRe = regexp.MustCompile(`\b[WIRDLENC]-[0-9A-Z]{4}\b|\b[IRDLE]-[0-9]{3,4}\b`)

// hashRe finds what may be a commit hash in a worker's report.
var hashRe = regexp.MustCompile(`\b[0-9a-fA-F]{7,40}\b`)

// plainProblems says what in commit c's message a code repository beside a separate kit
// may not carry: identifiers of the record or of work items, and Session lines.
func plainProblems(c gitCommit) []string {
	var out []string
	if ids := kitRefRe.FindAllString(c.Message, -1); len(ids) > 0 {
		seen := map[string]bool{}
		var uniq []string
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				uniq = append(uniq, id)
			}
		}
		out = append(out, "identifiers "+strings.Join(uniq, ", "))
	}
	if len(c.Sessions) > 0 {
		out = append(out, "a Session line")
	}
	return out
}

// plainHold is the hold reason for commits whose messages cite the record, or "".
func plainHold(cs []gitCommit) string {
	var problems []string
	for _, c := range cs {
		if pr := plainProblems(c); len(pr) > 0 {
			problems = append(problems, fmt.Sprintf("commit %s's message has %s", c.short(), strings.Join(pr, " and ")))
		}
	}
	if len(problems) == 0 {
		return ""
	}
	return strings.Join(problems, "; ") + ". This project's intent-kit is a repository of its own, so commits in the code repository " +
		"describe the change in plain words, with no work item, intent, requirement or decision identifiers and no Session line (R-P0TK)."
}

// reportedCommits are the commits of cs whose hash the report gives (in full or shortened).
func reportedCommits(cs []gitCommit, report string) []gitCommit {
	var out []gitCommit
	toks := hashRe.FindAllString(report, -1)
	for _, c := range cs {
		for _, t := range toks {
			if strings.HasPrefix(strings.ToLower(c.Hash), strings.ToLower(t)) {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

// noHashHold is the hold reason when the report gives no hash of the commits made since base.
func noHashHold(cs []gitCommit, since, after string) string {
	var hs []string
	for _, c := range cs {
		hs = append(hs, c.short())
	}
	return fmt.Sprintf("the report gives no hash of a commit made since %s (%s were made). %s", since, strings.Join(hs, ", "), after)
}

// itemSessions are the sessions of every worker the item has had, the current one last.
// Callers hold h.mu.
func (h *Hub) itemSessions(it *Item) []string {
	var out []string
	for _, w := range h.st.Workers {
		if w.Item == it.ID && w.SessionID != "" {
			out = append(out, w.SessionID)
		}
	}
	return out
}

// commitPerItem says whether the project commits each item when it is done (R-8HK1).
func commitPerItem(p *Project) bool { return !p.CommitByHand }

// noteWork keeps what the hub knows of an item's work before it ends and its reservations
// and estimate are dropped: its files and its workers' sessions. Callers hold h.mu.
func (h *Hub) noteWork(it *Item) {
	seen := map[string]bool{}
	add := func(key, path string) {
		if !seen[key] {
			seen[key] = true
			it.Files = append(it.Files, path)
		}
	}
	for _, f := range it.Files {
		seen[strings.ToLower(f)] = true
	}
	for _, r := range h.st.Reservations {
		if r.Item == it.ID {
			add(r.Key, r.Path)
		}
	}
	for _, e := range it.Expected {
		add(e.Key, e.Path)
	}
	sort.Strings(it.Files)
	have := map[string]bool{}
	for _, s := range it.Sessions {
		have[s] = true
	}
	for _, w := range h.st.Workers {
		if w.Item == it.ID && w.Runs > 0 && w.SessionID != "" && !have[w.SessionID] {
			have[w.SessionID] = true
			it.Sessions = append(it.Sessions, w.SessionID)
		}
	}
}

// othersReserved maps each file other work items hold to who holds it. Callers hold h.mu.
func (h *Hub) othersReserved(it *Item) map[string]*Reservation {
	out := map[string]*Reservation{}
	for _, r := range h.st.Reservations {
		if o := h.st.item(r.Item); r.Item != it.ID && (o == nil || o.Project == it.Project) {
			out[r.Key] = r
		}
	}
	return out
}

// clashes lists the files of commit c that other work items hold.
func (h *Hub) clashes(root string, c gitCommit, others map[string]*Reservation) []string {
	prefix := strings.ToLower(repoPrefix(root))
	var out []string
	for _, f := range c.Files {
		key := strings.ToLower(f)
		if prefix != "" {
			if !strings.HasPrefix(key, prefix) {
				continue
			}
			key = strings.TrimPrefix(key, prefix)
		}
		if r := others[key]; r != nil {
			out = append(out, fmt.Sprintf("%s (held by %s for %s)", f, r.Holder, r.Item))
		}
	}
	return out
}

// --- per item ----------------------------------------------------------------------------

// commitTurnDue says whether an item done after its review gets the commit turn: its
// project commits per item and is a git work tree, and the turn wasn't sent yet.
// Callers hold h.mu.
func (h *Hub) commitTurnDue(it *Item) bool {
	p := h.st.project(it.Project)
	return it.CommitRun == "" && !it.isCommitTask() && commitPerItem(p) && isGitRepo(p.Path)
}

// sendCommit queues the commit turn for an item whose worker reported done after its
// review, in run r. Callers hold h.mu; launch sends it and records the run that did.
func (h *Hub) sendCommit(r *Run, it *Item, w *Worker) {
	p := h.st.project(it.Project)
	r.Outcome, r.Detail = "done, commit next", oneLine(it.Report, 200)
	it.ReviewStatus, it.ReviewReport = it.ReportStatus, it.Report
	it.CommitBase = gitHead(p.Path)
	// A worker commits only when told (check 2 of W-9VZZ): one that did earlier is on record.
	// The kit entries the hub made for it carry its session too; they aren't its commits.
	if out, err := git(p.Path, "log", "--format=%h%x1f%s", "--fixed-strings", "--grep=Session: "+w.SessionID); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			if hash, subj, ok := strings.Cut(line, "\x1f"); ok && !isKitEntry(gitCommit{Message: subj}) {
				h.st.log(it.ID, fmt.Sprintf("%s committed before the hub asked (%s)", w.Name, hash))
				break
			}
		}
	}
	it.CommitDue = true
	it.Pending = wrapHub(h.commitTurn(it, w))
	it.Status = StReady
	w.State = WParked
	h.st.log(it.ID, fmt.Sprintf("%s done; the commit turn goes to %s next", r.ID, w.Name))
}

// commitTurn is the message that tells the worker to commit its item's changes now.
func (h *Hub) commitTurn(it *Item, w *Worker) string {
	var b strings.Builder
	fmt.Fprintf(&b, "From the hub: work item %s is done and reviewed. Now commit its changes, in this turn. "+
		"This is the only time you commit: the hub tells you when.\n\n", it.ID)
	b.WriteString("**Which changes are the item's** is your judgement; don't ask the owner about any of it.\n\n")
	mine := h.reservedOf(it)
	if len(mine) > 0 {
		b.WriteString("- Start from the files you reserved: ")
		for i, r := range mine {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(r.Path)
		}
		b.WriteString(".\n")
	} else {
		b.WriteString("- You reserved no files; judge from what you did in this session.\n")
	}
	b.WriteString("- For a change outside them, judge from what you did in this session: commit it only if you made it for this item.\n")
	b.WriteString("- Where a file also holds changes that aren't yours (another worker's, or the owner's), commit only your part: " +
		"stage just your hunks (write a patch of them and apply it with `git apply --cached PATCH`), and leave the rest uncommitted in the folder.\n")
	var held []string
	for _, r := range h.othersReserved(it) {
		held = append(held, fmt.Sprintf("%s (%s, %s)", r.Path, r.Holder, r.Item))
	}
	sort.Strings(held)
	if len(held) > 0 {
		fmt.Fprintf(&b, "- These files are held by other work items now, so nothing in them is yours to commit: %s.\n", strings.Join(held, ", "))
	}
	b.WriteString("\n**How:**\n\n")
	b.WriteString("- Other workers share this checkout. Never use `git commit -a`, `git add -A`, `git add .` or `git stash`; stage only your own paths (`git add -- PATH...`) or hunks.\n")
	b.WriteString("- Check `git diff --cached --name-only` before you stage anything. If something you didn't stage is already staged, leave it staged: " +
		"commit whole files of yours with `git commit --only -- PATH...` instead, leave out a file that also holds other changes, and say which in your report.\n")
	if separateKit(h.st.project(it.Project).Path) {
		b.WriteString("- Make one commit, in the code repository (this folder's own; `intent-kit/` is a separate repository the hub commits to itself, so commit nothing there). " +
			"Its message describes the change in plain words, as for any other contributor to this code: " +
			"no work item, intent, requirement or decision identifiers (W-, I-, R-, D- and the like) and no `Session:` line or other trailer.\n")
		b.WriteString("- Don't push, amend or switch branches. If nothing of the item's is left to commit, make no commit and say so.\n\n")
		b.WriteString("Then report with `imgr report --status done`, giving the commit's hash (the hub finds the commit by it) and anything you left out and why. " +
			"The hub checks the commit's message is plain and that it holds nothing another work item has reserved, then ends the item and releases its files.")
		return b.String()
	}
	fmt.Fprintf(&b, "- Make one commit. Its first line names the work item: `%s: %s`. End the message with the trailer `Session: %s` "+
		"(for example `git commit -m \"...\" --trailer \"Session: %s\"`).\n", it.ID, oneLine(it.Title, 80), w.SessionID, w.SessionID)
	b.WriteString("- Don't push, amend or switch branches. If nothing of the item's is left to commit, make no commit and say so.\n\n")
	b.WriteString("Then report with `imgr report --status done`, giving the commit's hash and anything you left out and why. " +
		"The hub checks the commit holds nothing another work item has reserved, then ends the item and releases its files.")
	return b.String()
}

// settleCommit settles the run that carried the commit turn (or a later one, after a hold)
// once the worker reported done. Callers hold h.mu.
func (h *Hub) settleCommit(r *Run, it *Item, w *Worker, hold func(outcome, why string)) {
	p := h.st.project(it.Project)
	all, err := commitsSince(p.Path, it.CommitBase)
	if err != nil {
		hold("commit not checked", "the hub couldn't read the commits made for it: "+err.Error()+". Its files stay reserved; reply once git works again.")
		return
	}
	sep := separateKit(p.Path)
	// The item's commits are those with one of its workers' sessions in their trailer: a
	// commit that only mentions the item's ID may be another item's.
	sessions := h.itemSessions(it)
	// A kit entry the hub made for the worker isn't one of them.
	var mine []gitCommit
	if sep {
		// Beside a separate kit: the ones whose hash the worker's report gives.
		if mine = reportedCommits(all, it.Report); len(mine) == 0 && len(all) > 0 {
			hold("commit check failed", noHashHold(all, "the commit turn began, by this or other work",
				"Its files stay reserved. Reply to say how to go on (the worker can report its commit's hash), or stop the item."))
			return
		}
		all = nil
	}
	for _, c := range all {
		if isKitEntry(c) {
			continue
		}
		for _, sid := range sessions {
			if hasSession(c, sid) {
				mine = append(mine, c)
				break
			}
		}
	}
	// None of them may change a committed intent entry, or add one the hub didn't write
	// (R-5PVE); the kit entries the hub added for the worker are left out above.
	wrote, sums := h.hubWroteEntries(p.ID)
	if problems, err := entryProblemsIn(p.Path, mine, wrote, sums); err != nil {
		hold("commit not checked", "the hub couldn't read what the commits change in the intent log: "+err.Error()+". Its files stay reserved; reply once git works again.")
		return
	} else if len(problems) > 0 {
		hold("commit check failed", entryHold(problems))
		return
	}
	if len(mine) == 0 {
		for _, c := range all { // none beside a separate kit
			if first, _, _ := strings.Cut(c.Message, "\n"); strings.HasPrefix(first, it.ID) {
				hold("commit check failed", fmt.Sprintf("commit %s names %s but has no Session trailer for this worker's session (%s). "+
					"Its files stay reserved. Reply to say how to go on (the worker can fix the commit), or stop the item.", c.short(), it.ID, w.SessionID))
				return
			}
		}
		var paths []string
		for _, res := range h.reservedOf(it) {
			paths = append(paths, res.Path)
		}
		dirty := ""
		if len(paths) > 0 {
			out, _ := git(p.Path, append([]string{"status", "--porcelain", "--"}, paths...)...)
			dirty = strings.TrimSpace(out)
		}
		if dirty != "" {
			hold("not committed", "the worker reported done but made no commit for "+it.ID+", and its files still have uncommitted changes: "+
				oneLine(dirty, 200)+". Reply to tell it to commit them, or stop the item.")
			return
		}
		it.CommitNote = "nothing to commit: the worker made no commit, and its files have no changes left"
		h.finishCommit(r, it, "done, nothing to commit")
		return
	}
	// Of those, the item's own are the ones whose message names it. Others with the session
	// are stray, not the item's: a kit commit the hub made for the worker (an answer
	// recorded as intent), or one the session's trailer reached by mistake. They don't hold
	// the item.
	if why := plainHold(mine); sep && why != "" {
		hold("commit check failed", why+" Its files stay reserved. Reply to say how to go on (the worker can reword the commit), or stop the item.")
		return
	}
	var named, stray []gitCommit
	for _, c := range mine {
		if sep || strings.Contains(c.Message, it.ID) {
			named = append(named, c)
		} else {
			stray = append(stray, c)
		}
	}
	if len(named) == 0 {
		var hs []string
		for _, c := range mine {
			hs = append(hs, c.short())
		}
		hold("commit check failed", fmt.Sprintf("no commit names %s: the commit(s) with this worker's session (%s) don't (%s). "+
			"Its files stay reserved. Reply to say how to go on (the worker can fix the commit), or stop the item.",
			it.ID, w.SessionID, strings.Join(hs, ", ")))
		return
	}
	if len(stray) > 0 {
		var hs []string
		for _, c := range stray {
			hs = append(hs, c.short())
		}
		h.st.log(it.ID, fmt.Sprintf("commit(s) %s carry the worker's session but don't name %s; not taken as the item's", strings.Join(hs, ", "), it.ID))
	}
	mine = named
	others := h.othersReserved(it)
	var problems []string
	for _, c := range mine {
		if cl := h.clashes(p.Path, c, others); len(cl) > 0 {
			problems = append(problems, fmt.Sprintf("commit %s holds files other work items have reserved: %s", c.short(), strings.Join(cl, ", ")))
		}
	}
	if len(problems) > 0 {
		hold("commit check failed", strings.Join(problems, "; ")+". Its files stay reserved. Reply to say how to go on (the worker can fix the commit), or stop the item.")
		return
	}
	var hashes []string
	for _, c := range mine {
		hashes = append(hashes, c.Hash)
	}
	it.Commit = strings.Join(hashes, " ")
	if len(mine) > 1 {
		it.CommitNote = fmt.Sprintf("the worker made %d commits, not one", len(mine))
		h.st.log(it.ID, it.CommitNote)
	}
	h.finishCommit(r, it, "done, committed "+mine[0].short())
}

// finishCommit ends an item whose commit is checked; its reservations are released now.
// The report after the review stays the item's report; the commit turn's is kept beside it.
func (h *Hub) finishCommit(r *Run, it *Item, outcome string) {
	r.Outcome, r.Detail = outcome, oneLine(it.Report, 200)
	it.CommitReport = it.Report
	if it.ReviewReport != "" {
		it.ReportStatus, it.Report = it.ReviewStatus, it.ReviewReport
	}
	h.noteWork(it)
	h.endItem(it, StDone)
	if it.Commit != "" {
		h.st.log(it.ID, r.ID+" done; committed "+shortHashes(it.Commit)+"; its files are released")
		h.noteCodeLater(it) // with a separate kit, the kit notes the commit (R-9JK7)
	} else {
		h.st.log(it.ID, r.ID+" done; "+it.CommitNote)
	}
}

func shortHashes(s string) string {
	var out []string
	for _, h := range strings.Fields(s) {
		if len(h) > 10 {
			h = h[:10]
		}
		out = append(out, h)
	}
	return strings.Join(out, ", ")
}

// endDone ends an item done with no commit turn: a project that commits by hand marks it
// as waiting to be committed. Callers hold h.mu.
func (h *Hub) endDone(r *Run, it *Item) {
	r.Outcome, r.Detail = "done", oneLine(it.Report, 200)
	h.noteWork(it)
	p := h.st.project(it.Project)
	if !it.isCommitTask() && !commitPerItem(p) && isGitRepo(p.Path) {
		it.Uncommitted = true
	}
	h.endItem(it, StDone)
	if it.Uncommitted {
		h.st.log(it.ID, r.ID+" done; not committed (commit per item is off for "+p.Name+")")
	} else {
		h.st.log(it.ID, r.ID+" done")
	}
}

// --- by hand -----------------------------------------------------------------------------

// SetCommitPerItem turns committing per item on or off for one project (R-8HK1).
func (h *Hub) SetCommitPerItem(project, v string) (string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.st.project(project)
	if p == nil {
		return "", notFound("project", project)
	}
	switch v {
	case "":
	case "on", "off":
		if p.CommitByHand != (v == "off") {
			p.CommitByHand = v == "off"
			h.st.log("", fmt.Sprintf("the owner turned commit per item %s for project %s", v, p.Name))
			h.changed()
		}
	default:
		return "", refuse(400, "commit per item is on or off, not %q", v)
	}
	if commitPerItem(p) {
		return fmt.Sprintf("Project %s: commit per item is on. Each work item is committed when it is done.", p.Name), nil
	}
	n := len(h.uncommitted(p.ID))
	return fmt.Sprintf("Project %s: commit per item is off. Done items wait as not committed (%d now); "+
		"commit them together with: imgr commit-done %s", p.Name, n, p.Name), nil
}

// uncommitted are a project's done items waiting to be committed by hand, not already
// taken by a commit task that is still going. Callers hold h.mu.
func (h *Hub) uncommitted(project string) []*Item {
	taken := map[string]bool{}
	for _, t := range h.st.Items {
		if t.isCommitTask() && !t.Ended() {
			for _, id := range t.CommitFor {
				taken[id] = true
			}
		}
	}
	var out []*Item
	for _, it := range h.st.Items {
		if it.Project == project && it.Status == StDone && it.Uncommitted && !taken[it.ID] {
			out = append(out, it)
		}
	}
	return out
}

// commitTaskOf is the commit task still going for a project, if any. Callers hold h.mu.
func (h *Hub) commitTaskOf(project string) *Item {
	for _, t := range h.st.Items {
		if t.Project == project && t.isCommitTask() && !t.Ended() {
			return t
		}
	}
	return nil
}

// dirtyFiles lists the project folder's uncommitted files (changed, staged, deleted, or new
// and not ignored), relative to the project folder, sorted.
func dirtyFiles(root string) ([]string, error) {
	out, err := git(root, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--", ".")
	if err != nil {
		return nil, err
	}
	prefix := strings.ToLower(repoPrefix(root))
	seen := map[string]bool{}
	var files []string
	recs := strings.Split(out, "\x00")
	for i := 0; i < len(recs); i++ {
		rec := recs[i]
		if len(rec) < 4 {
			continue
		}
		paths := []string{rec[3:]}
		// A rename or copy (in either column) is followed by the path it came from, which
		// is changed too.
		if strings.ContainsAny(rec[:2], "RC") && i+1 < len(recs) {
			i++
			paths = append(paths, recs[i])
		}
		for _, f := range paths {
			if f = dirtyPath(f, prefix); f != "" {
				if key := strings.ToLower(f); !seen[key] {
					seen[key] = true
					files = append(files, f)
				}
			}
		}
	}
	sort.Strings(files)
	return files, nil
}

// dirtyPath is a path from git status, relative to the repository's top folder, made
// relative to the project folder ("" when it is outside it).
func dirtyPath(f, prefix string) string {
	if prefix == "" {
		return f
	}
	if !strings.HasPrefix(strings.ToLower(f), prefix) {
		return ""
	}
	return f[len(prefix):]
}

// CommitDone starts a commit task for a project (R-8HK1): its done items that aren't
// committed, and every other uncommitted change in its folder except what work items still
// going hold. It works whether commit per item is on or off (I-1R68).
func (h *Hub) CommitDone(project string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.st.project(project)
	if p == nil {
		return "", notFound("project", project)
	}
	if why := h.handCommitBlocked(); why != "" { // only while no runs are working (I-Y0ZD, handcommit.go)
		return "", refuse(409, "%s. No commit task was started", why)
	}
	if t := h.commitTaskOf(p.ID); t != nil {
		return "", refuse(409, "commit task %s for %s is still %s; wait for it to end", t.ID, p.Name, statusLabel(t.Status))
	}
	if !isGitRepo(p.Path) {
		return "", refuse(409, "project %s isn't a git work tree: there is nothing to commit", p.Name)
	}
	dirty, err := dirtyFiles(p.Path)
	if err != nil {
		return "", refuse(500, "the hub couldn't read what is uncommitted in %s: %v", p.Name, err)
	}
	held := h.othersReserved(&Item{Project: p.ID})
	var files, left []string
	for _, f := range dirty {
		if held[strings.ToLower(f)] != nil {
			left = append(left, f)
		} else {
			files = append(files, f)
		}
	}
	items := h.uncommitted(p.ID)
	if len(items) == 0 && len(files) == 0 {
		if len(left) > 0 {
			return "", refuse(409, "nothing to commit in %s: its only uncommitted files are held by work items still going (%s). No commit task was started",
				p.Name, strings.Join(left, ", "))
		}
		return "", refuse(409, "nothing to commit in %s: its folder has no uncommitted changes. No commit task was started", p.Name)
	}
	var ids []string
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	title := "Commit " + strings.Join(ids, ", ")
	goal := fmt.Sprintf("Commit the uncommitted changes in %s in one commit, leaving out what work items still going hold or changed; "+
		"its message lists every work item and every session that contributed.", p.Name)
	switch {
	case len(ids) == 0:
		title = "Commit the uncommitted changes in " + p.Name
	case len(files) > 0:
		title += " and other uncommitted changes"
	}
	if len(ids) > 0 {
		goal = fmt.Sprintf("Commit the changes of the done work items %s, and the other uncommitted changes in %s, in one commit, "+
			"leaving out what work items still going hold or changed; its message lists every work item and every session that contributed.",
			strings.Join(ids, ", "), p.Name)
	}
	t := &Item{ID: randomID("W", func(id string) bool { return h.st.item(id) != nil }), Project: p.ID,
		Title: title, CommitFor: ids, CommitTask: true, CommitFiles: files, ProposedBy: "owner, as a commit task",
		Goal: goal,
		Checks: "One new commit holds the uncommitted changes and nothing work items still going hold; its message lists every work item " +
			"and every session that contributed.",
		Status: StReady, CreatedAt: now(), ApprovedAt: now()}
	h.st.Items = append(h.st.Items, t)
	h.st.log(t.ID, "commit task started by the owner for done items "+orNone(strings.Join(ids, ", "))+"; uncommitted files "+orNone(strings.Join(files, ", ")))
	for _, id := range ids {
		h.st.log(id, "commit task "+t.ID+" started for it")
	}
	h.changed()
	h.poke()
	msg := fmt.Sprintf("Commit task %s started in %s", t.ID, p.Name)
	if len(ids) > 0 {
		msg += " for " + strings.Join(ids, ", ")
	}
	if len(files) > 0 {
		msg += fmt.Sprintf(", %d uncommitted file(s)", len(files))
	}
	if len(left) > 0 {
		msg += "; left out, held by work items still going: " + strings.Join(left, ", ")
	}
	return msg + "; a worker starts when a slot is free.", nil
}

// commitTaskPacket is a commit task's first turn. Callers hold h.mu.
func (h *Hub) commitTaskPacket(p *Project, t *Item, w *Worker) string {
	var b strings.Builder
	b.WriteString("<" + packetTag + ">\n")
	fmt.Fprintf(&b, "You are worker %s, started by the Intent Manager hub for a commit task in the current directory (%s). Do the task below, then stop.\n\n", w.Name, p.Path)
	fmt.Fprintf(&b, "## Commit task %s: commit what is uncommitted\n\n", t.ID)
	b.WriteString("The owner has asked for the uncommitted changes in this folder to be committed together, in one commit: " +
		"the done work items below that aren't committed yet, and every other change nobody committed (one an item's own commit missed, or the owner's), " +
		"leaving out only what work items still going hold or changed.\n\n")
	var sessions []string
	if len(t.CommitFor) > 0 {
		b.WriteString("### Done work items waiting to be committed\n\n")
		for _, id := range t.CommitFor {
			it := h.st.item(id)
			if it == nil {
				fmt.Fprintf(&b, "- %s (no longer in the hub)\n", id)
				continue
			}
			fmt.Fprintf(&b, "- **%s**: %s\n", it.ID, it.Title)
			fmt.Fprintf(&b, "  - worker session(s): %s\n", orNone(strings.Join(it.Sessions, ", ")))
			fmt.Fprintf(&b, "  - its files, from the hub's record: %s\n", orNone(strings.Join(it.Files, ", ")))
			if it.Report != "" {
				fmt.Fprintf(&b, "  - its report: %s\n", oneLine(it.Report, 300))
			}
			sessions = append(sessions, it.Sessions...)
		}
		b.WriteString("\n")
	} else {
		b.WriteString("No done work items are waiting to be committed: the changes to commit are ones nobody committed.\n\n")
	}
	if len(t.CommitFiles) > 0 {
		fmt.Fprintf(&b, "### Uncommitted files when the task started\n\n%s\n\n", strings.Join(t.CommitFiles, ", "))
	}
	// Ended items the hub records touching those files: a lead to who made a change an
	// item's own commit missed.
	files := map[string]bool{}
	for _, f := range t.CommitFiles {
		files[strings.ToLower(f)] = true
	}
	var leads []string
	for _, it := range h.st.Items {
		if it.Project != p.ID || !it.Ended() || it.isCommitTask() || containsID(t.CommitFor, it.ID) {
			continue
		}
		var touched []string
		for _, f := range it.Files {
			if files[strings.ToLower(f)] {
				touched = append(touched, f)
			}
		}
		if len(touched) > 0 {
			leads = append(leads, fmt.Sprintf("- %s (%s): %s; session(s) %s", it.ID, oneLine(it.Title, 80),
				strings.Join(touched, ", "), orNone(strings.Join(it.Sessions, ", "))))
		}
	}
	if len(leads) > 0 {
		b.WriteString("### Ended work items the hub records touching those files\n\n" + strings.Join(leads, "\n") + "\n\n")
	}
	var held []string
	for _, r := range h.othersReserved(t) {
		held = append(held, fmt.Sprintf("%s (%s, %s)", r.Path, r.Holder, r.Item))
	}
	sort.Strings(held)
	var going []string
	for _, it := range h.st.Items {
		if it.Project == p.ID && !it.Ended() && it.ID != t.ID {
			if ss := h.itemSessions(it); len(ss) > 0 {
				going = append(going, fmt.Sprintf("%s (%s): session(s) %s", it.ID, statusLabel(it.Status), strings.Join(ss, ", ")))
			}
		}
	}
	b.WriteString("## What to do\n\n")
	b.WriteString("1. See what is uncommitted: `git status` and `git diff`.\n")
	b.WriteString("2. Commit every uncommitted change except what belongs to work items still going. For each change, work out which session made it: " +
		"start from the items' files above, and for changes nobody reserved look in the project's record of sessions " +
		"(`intent-kit/record/sessions/`, the transcripts). Don't ask the owner; judge it yourself.\n")
	if len(held) > 0 {
		fmt.Fprintf(&b, "3. These files are held by work items still going, so nothing in them goes in the commit: %s.", strings.Join(held, ", "))
	} else {
		b.WriteString("3. No work item still going holds files now.")
	}
	if len(going) > 0 {
		fmt.Fprintf(&b, " Where another file also holds a change made by a work item still going, leave that part out "+
			"(stage just the other hunks: write a patch of them and apply it with `git apply --cached PATCH`). Work items still going: %s.", strings.Join(going, "; "))
	}
	b.WriteString("\n")
	b.WriteString("4. Other workers share this checkout. Never use `git commit -a`, `git add -A`, `git add .` or `git stash`; stage only the paths or hunks you commit. " +
		"Check `git diff --cached --name-only` first: if something is already staged that you aren't committing, leave it staged and commit with `git commit --only -- PATH...`.\n")
	sep := separateKit(p.Path)
	if sep {
		b.WriteString("5. Make one commit, in the code repository (this folder's own; `intent-kit/` is a separate repository, so commit nothing there). " +
			"Its message describes the changes in plain words, as for any other contributor to this code: no work item, intent, requirement or decision identifiers " +
			"(W-, I-, R-, D- and the like), no session identifiers and no `Session:` line or other trailer. The hub keeps which items and sessions it holds.\n")
	} else {
		fmt.Fprintf(&b, "5. Make one commit. Its message lists every work item whose changes it holds (by ID and title; every waiting item above goes in) "+
			"and every session that contributed to the changes in it: the items' worker sessions (%s) and every other session the transcripts show made part of them, "+
			"each with what it did. End it with the trailer `Session: %s` (your own session: `git commit -F FILE --trailer \"Session: %s\"`).\n",
			orNone(strings.Join(sessions, ", ")), w.SessionID, w.SessionID)
	}
	b.WriteString("6. Don't push, amend or switch branches. Don't change any file's content: this task only commits.\n")
	if sep {
		b.WriteString("7. Report with `imgr report --status done`, giving the commit's hash (the hub finds the commit by it) and what you left out and why. " +
			"If there turns out to be nothing to commit, make no commit and say so. If it can't be done, report `blocked` or `failed` saying why. " +
			"The hub checks the commit's message is plain and that it holds nothing work items still going have reserved, then marks the items committed.\n\n")
	} else {
		b.WriteString("7. Report with `imgr report --status done`, giving the commit's hash and what you left out and why. " +
			"If there turns out to be nothing to commit, make no commit and say so. If it can't be done, report `blocked` or `failed` saying why. " +
			"The hub checks the commit's message names every waiting item and its sessions, and that it holds nothing work items still going have reserved, then marks the items committed.\n\n")
	}
	b.WriteString("Run each hub command as its own shell call: not chained, not piped. Write long text to a file outside the project's tracked files.\n")
	b.WriteString("\n## Hub tools\n\nThe hub's command-line client is `imgr`; it is on the PATH. Report with `imgr report --status done|blocked|failed [--file PATH] [SUMMARY]`.\n")
	b.WriteString("</" + packetTag + ">")
	return b.String()
}

// settleCommitTask settles a commit task whose worker reported done. Callers hold h.mu.
func (h *Hub) settleCommitTask(r *Run, t *Item, w *Worker, hold func(outcome, why string)) {
	p := h.st.project(t.Project)
	all, err := commitsSince(p.Path, t.CommitBase)
	if err != nil {
		hold("commit not checked", "the hub couldn't read the commits made: "+err.Error())
		return
	}
	var c *gitCommit
	var its []gitCommit
	sep := separateKit(p.Path)
	if sep {
		// Beside a separate kit the commit carries no Session line: it is the one the report gives.
		reported := reportedCommits(all, t.Report)
		if len(reported) == 0 && len(all) > 0 {
			hold("commit check failed", noHashHold(all, "the task began",
				"The items stay not committed. Reply to say how to go on (the task can report its commit's hash), or stop the task."))
			return
		}
		all = reported
	}
	for i := range all {
		// A kit entry the hub made for the task (the owner's reply to it, held) isn't its commit.
		if (sep || hasSession(all[i], w.SessionID)) && !isKitEntry(all[i]) {
			if c == nil {
				c = &all[i]
			}
			its = append(its, all[i])
		}
	}
	n := len(its)
	wrote, sums := h.hubWroteEntries(p.ID)
	if problems, err := entryProblemsIn(p.Path, its, wrote, sums); err != nil {
		hold("commit not checked", "the hub couldn't read what the commits change in the intent log: "+err.Error())
		return
	} else if len(problems) > 0 {
		hold("commit check failed", entryHold(problems))
		return
	}
	if c == nil && len(t.CommitFor) == 0 {
		// Nothing waited to be committed, and the worker found nothing it should commit.
		t.CommitNote = "nothing committed: the task made no commit"
		r.Outcome, r.Detail = "done, nothing to commit", oneLine(t.Report, 200)
		h.noteWork(t)
		h.endItem(t, StDone)
		h.st.log(t.ID, r.ID+" done; "+t.CommitNote)
		return
	}
	if c == nil && sep {
		hold("not committed", "the commit task reported done but made no commit. "+
			"Reply to tell it how to go on, or stop it and start another.")
		return
	}
	if c == nil {
		hold("not committed", "the commit task reported done but no commit with its Session trailer ("+w.SessionID+") was made. "+
			"Reply to tell it how to go on, or stop it and start another.")
		return
	}
	var missing []string
	for _, id := range t.CommitFor {
		if sep {
			break // the message names no items or sessions: the hub keeps them (R-P0TK)
		}
		if !strings.Contains(c.Message, id) {
			missing = append(missing, id)
		}
		if it := h.st.item(id); it != nil {
			for _, s := range it.Sessions {
				if !strings.Contains(c.Message, s) {
					missing = append(missing, "session "+s+" ("+id+")")
				}
			}
		}
	}
	var problems []string
	if len(missing) > 0 {
		problems = append(problems, fmt.Sprintf("commit %s's message doesn't list %s", c.short(), strings.Join(missing, ", ")))
	}
	if why := plainHold(its); sep && why != "" {
		problems = append(problems, strings.TrimSuffix(why, "."))
	}
	if cl := h.clashes(p.Path, *c, h.othersReserved(t)); len(cl) > 0 {
		problems = append(problems, fmt.Sprintf("commit %s holds files other work items have reserved: %s", c.short(), strings.Join(cl, ", ")))
	}
	t.Commit = c.Hash
	if len(problems) > 0 {
		hold("commit check failed", strings.Join(problems, "; ")+". The items stay not committed. Reply to say how to go on, or stop the task.")
		return
	}
	if n > 1 {
		t.CommitNote = fmt.Sprintf("the task made %d commits; the first is taken as the items'", n)
	}
	for _, id := range t.CommitFor {
		if it := h.st.item(id); it != nil {
			it.Commit, it.Uncommitted = c.Hash, false
			it.CommitNote = "committed together with others by commit task " + t.ID
			h.st.log(id, "committed "+c.short()+" by commit task "+t.ID)
			h.noteCodeLater(it) // with a separate kit, the kit notes the commit (R-9JK7)
		}
	}
	r.Outcome, r.Detail = "done, committed "+c.short(), oneLine(t.Report, 200)
	h.noteWork(t)
	h.endItem(t, StDone)
	h.st.log(t.ID, r.ID+" done; committed "+c.short()+" for "+orNone(strings.Join(t.CommitFor, ", ")))
}

// commitText is what `imgr show` says about an item's commit. Callers hold h.mu.
func (h *Hub) commitText(it *Item) string {
	var b strings.Builder
	switch {
	case it.Commit != "":
		fmt.Fprintf(&b, "Commit: %s\n", it.Commit)
	case it.Uncommitted:
		p := h.st.project(it.Project)
		if t := h.commitTaskOf(it.Project); t != nil && containsID(t.CommitFor, it.ID) {
			fmt.Fprintf(&b, "Not committed yet: commit task %s is committing it.\n", t.ID)
		} else {
			fmt.Fprintf(&b, "Done but not committed (commit per item is off for %s): imgr commit-done %s\n", p.Name, p.Name)
		}
	case it.CommitDue:
		b.WriteString("The commit turn goes to the worker now; it doesn't wait for a free worker slot.\n")
	case it.CommitRun != "" && !it.Ended():
		fmt.Fprintf(&b, "Commit turn sent in %s.\n", it.CommitRun)
	}
	if it.CommitNote != "" {
		fmt.Fprintf(&b, "Commit note: %s\n", it.CommitNote)
	}
	if it.CodeNote != "" {
		fmt.Fprintf(&b, "Code note in the kit (branch %s): %s\n", orNone(it.CodeBranch), it.CodeNote)
	}
	if it.isCommitTask() {
		fmt.Fprintf(&b, "Commit task for: %s\n", orNone(strings.Join(it.CommitFor, ", ")))
		if len(it.CommitFiles) > 0 {
			fmt.Fprintf(&b, "Uncommitted files when it started: %s\n", strings.Join(it.CommitFiles, ", "))
		}
	}
	return b.String()
}

// inCommitTurn: the commit turn is queued or going, so the item's Report is that turn's and
// the report after the review is kept in ReviewReport.
func (it *Item) inCommitTurn() bool {
	return !it.Ended() && (it.CommitDue || it.CommitRun != "") && it.ReviewReport != ""
}

// ShownReport and ShownStatus are the report to show as the item's own (after the review,
// when there was one); CommitTurnReport is the commit turn's report, if any.
func (it *Item) ShownReport() string {
	if it.inCommitTurn() {
		return it.ReviewReport
	}
	return it.Report
}

func (it *Item) ShownStatus() string {
	if it.inCommitTurn() {
		return it.ReviewStatus
	}
	return it.ReportStatus
}

func (it *Item) CommitTurnReport() string {
	if it.inCommitTurn() {
		return it.Report
	}
	return it.CommitReport
}
