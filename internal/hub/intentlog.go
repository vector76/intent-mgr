package hub

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Committed intent entries stay as they were committed (R-5PVE, I-F3WJ). The hub holds to
// this where it commits or inspects commits, rather than leaving it to the agents'
// instructions. It is there to catch accidents (an agent "tidying" the owner's words), not
// an agent set on getting round it: a shell can always reach git. Uncommitted edits in the
// working tree aren't the hub's business until someone tries to commit them.
//
//   - The steward's commits (commit-docs, and the hub's own commit of what it captured when
//     its turn ends): refused when the log in the working tree has an existing entry
//     changed, deleted or renamed, or a file in it that imgr capture didn't write.
//   - Workers' commits (settleCommit, settleCommitTask): a commit of theirs that changes,
//     deletes or renames an existing entry, or adds one the hub didn't write, holds the item
//     for the owner. The entries the hub writes are the owner's words it records for a
//     worker, which it commits at once in kit commits of its own, and the steward's captures,
//     which may still be uncommitted when a worker commits (hubWroteEntries).
//   - The kit's check (imgr kit check) flags a committed entry that differs from the commit
//     that first added it.

// intentLogDir is the intent log, relative to the project folder.
const intentLogDir = "intent-kit/intent/log"

// fileSum is the SHA-256 of a file's content, or "" if it can't be read.
func fileSum(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// intentLogProblems lists what in the working tree's intent log no commit of the steward's
// may carry: an existing entry changed, deleted or renamed (staged or not), or a file added
// there that isn't one imgr capture wrote (waiting, repo-relative paths as Steward.Waiting
// holds them), or one capture wrote whose content has changed since (sums, by path). An
// entry waiting with no sum (written before the hub kept sums) is taken as capture wrote it.
// A project that isn't a git work tree has nothing to check.
func intentLogProblems(root string, waiting []string, sums map[string]string) ([]string, error) {
	repo, logDir := root, intentLogDir
	if separateKit(root) {
		// The log is in the kit's own repository, which the code repository ignores (R-VBWY):
		// asked there, status names its paths from the kit folder.
		repo, logDir = filepath.Join(root, "intent-kit"), strings.TrimPrefix(intentLogDir, "intent-kit/")
	}
	if !isGitRepo(repo) {
		return nil, nil
	}
	out, err := git(repo, "status", "--porcelain", "-z", "-uall", "--", logDir)
	if err != nil {
		return nil, err
	}
	prefix := repoPrefix(repo)
	rel := func(p string) string { return strings.TrimPrefix(p, prefix) } // status names paths from the top folder
	if repo != root {
		rel = func(p string) string { return "intent-kit/" + p } // as the project folder, and Steward.Waiting, name them
	}
	fromCapture := map[string]bool{}
	for _, w := range waiting {
		fromCapture[filepath.ToSlash(w)] = true
	}
	var problems []string
	recs := strings.Split(out, "\x00")
	for i := 0; i < len(recs); i++ {
		rec := recs[i]
		if len(rec) < 4 {
			continue
		}
		x, y, path := rec[0], rec[1], rel(rec[3:])
		switch {
		case x == 'R' || x == 'C':
			old := ""
			if i+1 < len(recs) {
				i++
				old = rel(recs[i])
			}
			if x == 'R' {
				problems = append(problems, fmt.Sprintf("%s is renamed to %s", old, path))
			} else if !fromCapture[path] {
				problems = append(problems, fmt.Sprintf("%s is added (copied from %s), not by imgr capture", path, old))
			}
		case x == '?' || x == 'A':
			if !fromCapture[path] {
				problems = append(problems, path+" is added by hand, not by imgr capture")
			} else if want := sums[path]; want != "" && fileSum(filepath.Join(root, filepath.FromSlash(path))) != want {
				problems = append(problems, path+" is changed since imgr capture wrote it")
			}
		case x == 'D' || y == 'D':
			problems = append(problems, path+" is deleted")
		default: // M or T, in the index or the working tree
			problems = append(problems, path+" is changed")
		}
	}
	sort.Strings(problems)
	return problems, nil
}

// intentLogRefusal says why a commit for the steward is refused for the log.
func intentLogRefusal(problems []string) string {
	return "the intent log (" + intentLogDir + ") has changes no commit may carry: " +
		strings.Join(problems, "; ") + ". A committed intent entry is never edited, deleted or renamed, and only imgr capture adds one (R-5PVE). " +
		"Put back what changed (git checkout -- PATH, from the last commit) and take out files capture didn't write, or ask the owner if they aren't yours; then commit again."
}

// hubWroteEntries are the intent entries the hub wrote that may reach the log through a
// worker's commit: the project's steward's captures not yet committed (repo-relative paths,
// as Steward.Waiting holds them), with the sum of each as capture wrote it where the hub has
// one. The owner's answers, replies and overturns for a worker are not entries until the
// steward captures them, so they are among these like any capture; entries committed at once
// through the kit in commits of their own (isKitEntry) are left out of the check. Callers hold h.mu.
func (h *Hub) hubWroteEntries(project string) (map[string]bool, map[string]string) {
	wrote, sums := map[string]bool{}, map[string]string{}
	if s := h.st.steward(project); s != nil {
		for _, w := range s.Waiting {
			wrote[filepath.ToSlash(w)] = true
		}
		for k, v := range s.WaitingSums {
			sums[filepath.ToSlash(k)] = v
		}
	}
	return wrote, sums
}

// logChange is one change a commit makes in the intent log: its status letter (A, C, D, M,
// R, T), the path (the new one for a rename or copy) and the old one, and the blobs before
// and after ("" where there is none). Paths are from the repository's top folder.
type logChange struct {
	status           byte
	path, old        string
	oldBlob, newBlob string
}

// intentLogDiff lists the changes commit c makes in the intent log.
func intentLogDiff(root string, c gitCommit) ([]logChange, error) {
	out, err := git(root, "diff-tree", "--no-commit-id", "-r", "-M", "--root", "--raw", "--no-abbrev", "-z", c.Hash,
		"--", ":(top)"+repoPrefix(root)+intentLogDir)
	if err != nil {
		return nil, err
	}
	blob := func(b string) string {
		if strings.Trim(b, "0") == "" {
			return ""
		}
		return b
	}
	var chs []logChange
	f := strings.Split(out, "\x00")
	for i := 0; i < len(f); i++ {
		meta := strings.Fields(strings.TrimPrefix(strings.TrimSpace(f[i]), ":")) // old mode, new mode, old blob, new blob, status
		if len(meta) < 5 || i+1 >= len(f) {
			continue
		}
		ch := logChange{status: meta[4][0], oldBlob: blob(meta[2]), newBlob: blob(meta[3])}
		i++
		ch.path = f[i]
		if (ch.status == 'R' || ch.status == 'C') && i+1 < len(f) {
			i++
			ch.old, ch.path = ch.path, f[i]
		}
		chs = append(chs, ch)
	}
	return chs, nil
}

// entryProblemsIn lists, for the hold reason, what a worker's commits do in the intent log
// that no commit may (R-5PVE): change, delete or rename an existing entry, or add one the hub
// didn't write (wrote and sums as hubWroteEntries gives them). It goes by what the commits do
// together, oldest first: an entry a later commit puts back as it was, or an entry added and
// taken out again, isn't a problem, so a worker can undo what was held in a new commit. Each
// problem names the last of the commits that touched the entry.
func entryProblemsIn(root string, cs []gitCommit, wrote map[string]bool, sums map[string]string) ([]string, error) {
	type entry struct {
		orig, cur string // blob before the commits ("" if absent), and after the last one so far
		renamed   string // where a rename took it
		from      string // what a rename brought here from
		last      int    // the last commit that touched it
	}
	entries := map[string]*entry{}
	var order []string
	touch := func(path, before string, ci int) *entry {
		e := entries[path]
		if e == nil {
			e = &entry{orig: before}
			entries[path] = e
			order = append(order, path)
		}
		e.last = ci
		return e
	}
	for ci, c := range cs {
		chs, err := intentLogDiff(root, c)
		if err != nil {
			return nil, err
		}
		for _, ch := range chs {
			switch ch.status {
			case 'R':
				e := touch(ch.old, ch.oldBlob, ci)
				e.cur, e.renamed = "", ch.path
				n := touch(ch.path, "", ci)
				n.cur, n.from = ch.newBlob, ch.old
			case 'C', 'A':
				touch(ch.path, "", ci).cur = ch.newBlob
			case 'D':
				e := touch(ch.path, ch.oldBlob, ci)
				e.cur, e.renamed = "", ""
			default: // M or T
				touch(ch.path, ch.oldBlob, ci).cur = ch.newBlob
			}
		}
	}
	prefix := repoPrefix(root)
	byCommit := make([][]string, len(cs))
	var added []string
	for _, path := range order {
		e := entries[path]
		switch {
		case e.orig == e.cur:
			// unchanged by the commits together
		case e.orig != "" && e.cur == "" && e.renamed != "":
			byCommit[e.last] = append(byCommit[e.last], fmt.Sprintf("%s (renamed to %s)", path, e.renamed))
		case e.orig != "" && e.cur == "":
			byCommit[e.last] = append(byCommit[e.last], path+" (deleted)")
		case e.orig != "":
			byCommit[e.last] = append(byCommit[e.last], path+" (changed)")
		case e.from != "" && entries[e.from].orig != "" && entries[e.from].renamed == path:
			// an existing entry renamed here: the rename is its problem, listed under it
		default: // added
			rel := strings.TrimPrefix(path, prefix)
			if !wrote[rel] {
				added = append(added, fmt.Sprintf("commit %s adds intent entry %s, which the hub didn't write", cs[e.last].short(), path))
				continue
			}
			if want := sums[rel]; want != "" {
				data, err := git(root, "cat-file", "blob", e.cur)
				if err != nil {
					return nil, err
				}
				if s := sha256.Sum256([]byte(data)); hex.EncodeToString(s[:]) != want {
					added = append(added, fmt.Sprintf("commit %s adds intent entry %s changed from what imgr capture wrote", cs[e.last].short(), path))
				}
			}
		}
	}
	var problems []string
	for ci, ch := range byCommit {
		if len(ch) > 0 {
			problems = append(problems, fmt.Sprintf("commit %s changes intent entry %s", cs[ci].short(), strings.Join(ch, ", ")))
		}
	}
	return append(problems, added...), nil
}

// entryHold is the hold reason for a worker commit that changed intent entries, or added one
// the hub didn't write.
func entryHold(problems []string) string {
	return strings.Join(problems, "; ") + ". A committed intent entry is never edited, deleted or renamed, and only the hub adds one: " +
		"when it records the owner's words through the kit, or when the steward captures them (R-5PVE). " +
		"Its files stay reserved. Reply to say how to go on (the worker can put an entry back as it was, or take out one it added, in a new commit), or stop the item."
}
