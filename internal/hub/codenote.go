package hub

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Code notes (R-9JK7). With a separate intent-kit the code repository can't point to the
// record (R-P0TK: no identifiers, no Session lines), so the record points to the code: when a
// work item's code is committed in the code repository, the hub writes a note in the kit,
// `intent-kit/code/<item>.md`, giving the item, the requirements it cites, its code commit's
// full hash and the branch it was made on, and commits that note in the kit's repository.
// Audits find an item's code through these notes (imgr code). A project whose kit its own
// repository tracks links as before, through Session trailers and IDs in the commit messages,
// and gets no notes.
//
// The note is written after the item ends, outside the hub's lock (the kit's lock is taken
// first elsewhere, so it can't be taken under the hub's). Until it is committed the item's
// CodeNote is "pending", so a note the hub stopped before writing is written when it starts
// again.

// codeDir is the folder of code notes, as read from the project folder.
const codeDir = "intent-kit/code"

const codeNotePending = "pending"

// codeReadme is the folder's README, written with its first note.
const codeReadme = `# Code

Where each finished work item's code is. This kit is a repository of its own beside the code,
and the code repository carries no references to the record, so the record points to the code:
when a work item's code is committed in the code repository, Intent Manager writes a note here,
one file per item (` + "`W-K7QM.md`" + `), giving the item, the requirements it cites, and the full hash
and branch of its commit in the code repository, and commits it in this repository.

Audits find an item's code through these notes: ` + "`imgr code W-K7QM`" + ` shows the noted commit's
changes from the code repository, and ` + "`imgr code`" + ` lists the notes. The notes are written by the
hub; don't edit them by hand.
`

// codeNoteJob is what a note needs, copied from the item under the hub's lock.
type codeNoteJob struct {
	root, item, title, branch, session, date string
	cites, commits                           []string
}

// codeBranch is the branch HEAD is on in the code repository, for the note: the commit the hub
// took is on HEAD. A detached HEAD is noted as such.
func codeBranch(root string) string {
	if out, err := git(root, "symbolic-ref", "--short", "-q", "HEAD"); err == nil && strings.TrimSpace(out) != "" {
		return strings.TrimSpace(out)
	}
	return "(detached HEAD)"
}

// noteCodeLater queues the code note of an item whose code was just committed, when its
// project's kit is separate; nothing happens otherwise. Callers hold h.mu.
func (h *Hub) noteCodeLater(it *Item) {
	p := h.st.project(it.Project)
	if p == nil || it.Commit == "" || !separateKit(p.Path) {
		return
	}
	it.CodeBranch, it.CodeNote = codeBranch(p.Path), codeNotePending
	h.st.log(it.ID, "its code commit and branch go into a note in the kit's repository next")
	h.startCodeNote(it)
}

// startCodeNote writes an item's pending note in the background. Callers hold h.mu.
func (h *Hub) startCodeNote(it *Item) {
	p := h.st.project(it.Project)
	if p == nil {
		return
	}
	j := codeNoteJob{root: p.Path, item: it.ID, title: it.Title, branch: it.CodeBranch, date: today(),
		cites: append([]string(nil), it.Cites...), commits: strings.Fields(it.Commit)}
	if ss := it.Sessions; len(ss) > 0 {
		j.session = ss[len(ss)-1]
	}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		hash, err := h.writeCodeNote(j)
		h.mu.Lock()
		defer h.mu.Unlock()
		cur := h.st.item(j.item)
		if cur == nil {
			return
		}
		if err != nil {
			cur.CodeNote = "not noted: " + err.Error()
			h.st.log(cur.ID, "its code note could not be written in the kit's repository: "+err.Error())
		} else {
			cur.CodeNote = "noted in " + codeDir + "/" + j.item + ".md, kit commit " + shortHashes(hash)
			h.st.log(cur.ID, "its code commit and branch are noted in the kit's repository (kit commit "+shortHashes(hash)+")")
		}
		h.changed()
	}()
}

// resumeCodeNotes writes the notes the hub stopped before writing. Called once when it starts.
func (h *Hub) resumeCodeNotes() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, it := range h.st.Items {
		if it.CodeNote == codeNotePending {
			h.startCodeNote(it)
		}
	}
}

func today() string { return time.Now().UTC().Format("2006-01-02") }

// writeCodeNote writes the note and commits it in the kit's repository, returning the kit
// commit's hash. A note already there (the item noted before) keeps its commits and gets the
// new ones added.
func (h *Hub) writeCodeNote(j codeNoteJob) (string, error) {
	kitMu.Lock()
	defer kitMu.Unlock()
	kit := filepath.Join(j.root, "intent-kit")
	if err := os.MkdirAll(filepath.Join(kit, "code"), 0o755); err != nil {
		return "", err
	}
	rel := "code/" + j.item + ".md"
	path := filepath.Join(kit, filepath.FromSlash(rel))
	var have []codeCommit
	if data, err := os.ReadFile(path); err == nil {
		have = parseCodeNote(string(data)).Commits
	}
	for _, c := range j.commits {
		known := false
		for _, o := range have {
			if strings.EqualFold(o.Hash, c) {
				known = true
			}
		}
		if !known {
			have = append(have, codeCommit{Hash: c, Branch: j.branch, Date: j.date})
		}
	}
	if err := os.WriteFile(path, []byte(renderCodeNote(j, have)), 0o644); err != nil {
		return "", err
	}
	// The README goes in every time (unchanged, it adds nothing): one written by an attempt
	// whose commit failed is committed by the next.
	paths := []string{rel, "code/README.md"}
	readme := filepath.Join(kit, "code", "README.md")
	if _, err := os.Stat(readme); err != nil {
		if err := os.WriteFile(readme, []byte(codeReadme), 0o644); err != nil {
			return "", err
		}
	}
	short := make([]string, len(j.commits))
	for i, c := range j.commits {
		short[i] = shortHashes(c)
	}
	msg := fmt.Sprintf("Note %s's code commit %s (branch %s)", j.item, strings.Join(short, ", "), j.branch)
	if _, err := kitGit(kit, j.session, append([]string{"add", "--"}, paths...)...); err != nil {
		return "", err
	}
	if out, err := kitGit(kit, j.session, append([]string{"commit", "-q", "--only", "-m", msg, "--"}, paths...)...); err != nil {
		if strings.Contains(out, "nothing to commit") || strings.Contains(out, "no changes added") {
			return gitHead(kit), nil // the same note was committed already
		}
		// Leave nothing staged: a later commit in the kit (imgr entry docs) mustn't carry it.
		kitGit(kit, j.session, append([]string{"reset", "-q", "--"}, paths...)...)
		return "", err
	}
	return gitHead(kit), nil
}

// kitGit runs git in the kit's repository for an agent's session, so the kit's commit hook
// names that session in the commit's Session trailer, as for the kit's own tools (kitEnv).
func kitGit(kit, session string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var out []byte
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", kit, "-c", "core.quotePath=false"}, args...)...)
		cmd.Env = kitEnv(session)
		// A session working in the kit may hold git's index lock for a moment.
		if out, err = cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "index.lock") {
			break
		}
		time.Sleep(time.Second)
	}
	if err != nil {
		return string(out), fmt.Errorf("git %s in the kit: %s", args[0], lastLines(strings.TrimSpace(string(out))+" "+err.Error(), 3))
	}
	return string(out), nil
}

// codeCommit is one commit a note gives.
type codeCommit struct{ Hash, Branch, Date string }

// codeNote is a note as read back.
type codeNote struct {
	Item, Title string
	Commits     []codeCommit
}

// renderCodeNote is the note's text: front matter a program reads, and a line a person does.
func renderCodeNote(j codeNoteJob, commits []codeCommit) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "item: %s\n", j.item)
	fmt.Fprintf(&b, "title: %q\n", oneLine(j.title, 200))
	fmt.Fprintf(&b, "requirements: [%s]\n", strings.Join(j.cites, ", "))
	b.WriteString("commits:\n")
	for _, c := range commits {
		fmt.Fprintf(&b, "  - hash: %s\n    branch: %s\n    date: %s\n", c.Hash, c.Branch, c.Date)
	}
	b.WriteString("---\n")
	fmt.Fprintf(&b, "# %s: %s\n\n", j.item, oneLine(j.title, 200))
	b.WriteString("Its code is in the code repository, in ")
	for i, c := range commits {
		if i > 0 {
			b.WriteString(", and ")
		}
		fmt.Fprintf(&b, "commit `%s` on branch `%s`", c.Hash, c.Branch)
	}
	b.WriteString(". Written by Intent Manager when the commit was made; `imgr code " + j.item + "` shows its changes.\n")
	return b.String()
}

var (
	noteItemRe   = regexp.MustCompile(`(?m)^item:\s*(\S+)\s*$`)
	noteTitleRe  = regexp.MustCompile(`(?m)^title:\s*(.*?)\s*$`)
	noteHashRe   = regexp.MustCompile(`(?m)^\s*-\s*hash:\s*([0-9a-fA-F]{7,40})\s*$`)
	noteBranchRe = regexp.MustCompile(`^\s*branch:\s*(.*?)\s*$`)
	noteDateRe   = regexp.MustCompile(`^\s*date:\s*(.*?)\s*$`)
)

// parseCodeNote reads a note's front matter back.
func parseCodeNote(text string) codeNote {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var n codeNote
	front := text
	if strings.HasPrefix(text, "---\n") {
		if end := strings.Index(text[4:], "\n---"); end >= 0 {
			front = text[4 : 4+end+1]
		}
	}
	if m := noteItemRe.FindStringSubmatch(front); m != nil {
		n.Item = m[1]
	}
	if m := noteTitleRe.FindStringSubmatch(front); m != nil {
		n.Title = m[1]
		if u, err := strconv.Unquote(m[1]); err == nil {
			n.Title = u
		}
	}
	lines := strings.Split(front, "\n")
	for i, l := range lines {
		m := noteHashRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		c := codeCommit{Hash: m[1]}
		for _, k := range lines[i+1:] {
			if noteHashRe.MatchString(k) || !strings.HasPrefix(k, " ") {
				break
			}
			if bm := noteBranchRe.FindStringSubmatch(k); bm != nil {
				c.Branch = bm[1]
			}
			if dm := noteDateRe.FindStringSubmatch(k); dm != nil {
				c.Date = dm[1]
			}
		}
		n.Commits = append(n.Commits, c)
	}
	return n
}

// --- imgr code: an item's code, found through its note ----------------------------------

var workIDRe = regexp.MustCompile(`^W-[0-9A-Z]{4}$`)

// CodeText shows a work item's code as its note gives it: each noted commit's changes, read
// from the code repository, for an auditor (who can't run git), the steward or the owner.
// With no item it lists the project's notes. project is the caller's ("" for the owner, who
// names the item; its project is found from the hub's items, or from the notes).
func (h *Hub) CodeText(project, id string) (string, error) {
	id = strings.ToUpper(strings.TrimSpace(id))
	h.mu.Lock()
	var roots []*Project
	if project != "" {
		if p := h.st.project(project); p != nil {
			roots = append(roots, p)
		}
	} else if it := h.st.item(id); id != "" && it != nil {
		if p := h.st.project(it.Project); p != nil {
			roots = append(roots, p)
		}
	} else {
		roots = append(roots, h.st.Projects...)
	}
	var ps []Project
	for _, p := range roots {
		ps = append(ps, *p)
	}
	h.mu.Unlock()
	if len(ps) == 0 {
		return "", refuse(404, "no project to look in")
	}
	if id == "" {
		if project == "" && len(ps) > 1 {
			return "", refuse(400, "name a work item: imgr code W-XXXX")
		}
		return codeList(&ps[0])
	}
	if !workIDRe.MatchString(id) {
		return "", refuse(400, "%q isn't a work item identifier (W-XXXX)", id)
	}
	for i := range ps {
		p := &ps[i]
		if !separateKit(p.Path) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(p.Path, filepath.FromSlash(codeDir), id+".md"))
		if err != nil {
			continue
		}
		return codeShow(p, id, parseCodeNote(string(data))), nil
	}
	if len(ps) == 1 && !separateKit(ps[0].Path) {
		return "", refuse(409, "project %s's intent-kit is tracked by its own repository, so there are no code notes: "+
			"an item's code is the commit whose message names it and carries its worker's Session line", ps[0].Name)
	}
	return "", refuse(404, "no code note for %s in %s: its code isn't committed yet, or it was never noted", id, codeDir)
}

// codeList lists a project's code notes.
func codeList(p *Project) (string, error) {
	if !separateKit(p.Path) {
		return "", refuse(409, "project %s's intent-kit is tracked by its own repository, so there are no code notes: "+
			"an item's code is the commit whose message names it and carries its worker's Session line", p.Name)
	}
	files, _ := filepath.Glob(filepath.Join(p.Path, filepath.FromSlash(codeDir), "W-*.md"))
	sort.Strings(files)
	if len(files) == 0 {
		return fmt.Sprintf("Project %s has no code notes in %s yet.", p.Name, codeDir), nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Code notes of project %s (%s), one per work item. Show one with imgr code W-XXXX.\n\n", p.Name, codeDir)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		n := parseCodeNote(string(data))
		var cs []string
		for _, c := range n.Commits {
			cs = append(cs, fmt.Sprintf("%s on %s", shortHashes(c.Hash), c.Branch))
		}
		fmt.Fprintf(&b, "- %s: %s (%s)\n", n.Item, n.Title, orNone(strings.Join(cs, "; ")))
	}
	return b.String(), nil
}

// codeShow is one note and the changes of each commit it gives, from the code repository.
func codeShow(p *Project, id string, n codeNote) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Work item %s: %s\nIts code, as noted in %s/%s.md:\n", id, n.Title, codeDir, id)
	if len(n.Commits) == 0 {
		b.WriteString("\nThe note gives no commit.\n")
		return b.String()
	}
	budget := maxAuditDiff
	for _, c := range n.Commits {
		fmt.Fprintf(&b, "\n## Commit %s, on branch %s (%s)\n\n", c.Hash, c.Branch, orNone(c.Date))
		if _, err := git(p.Path, "cat-file", "-e", c.Hash+"^{commit}"); err != nil {
			b.WriteString("This commit isn't in the code repository here (perhaps on a branch this checkout doesn't have).\n")
			continue
		}
		if c.Branch != "" && !strings.HasPrefix(c.Branch, "(") {
			if _, err := git(p.Path, "merge-base", "--is-ancestor", c.Hash, c.Branch); err != nil {
				fmt.Fprintf(&b, "Note: branch %s here doesn't contain it (the branch moved, was rebased or isn't here).\n\n", c.Branch)
			}
		}
		stat, _ := git(p.Path, "show", "--no-color", "--stat", "--format=%an, %ad%n%n%B", "--date=short", c.Hash)
		b.WriteString("```\n" + strings.TrimRight(stat, "\n") + "\n```\n\n")
		diff, err := git(p.Path, "show", "--no-color", "--format=", c.Hash)
		switch {
		case err != nil:
			b.WriteString("The hub couldn't read its diff: " + err.Error() + "\n")
		case len(diff) > budget:
			fmt.Fprintf(&b, "Its diff is %d characters, too long to give here; read the files it names above.\n", len(diff))
		default:
			budget -= len(diff)
			b.WriteString("```diff\n" + strings.TrimRight(diff, "\n") + "\n```\n")
		}
	}
	return b.String()
}
