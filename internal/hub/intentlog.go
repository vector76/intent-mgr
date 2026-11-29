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
//     deletes or renames an existing entry holds the item for the owner.
//   - The kit's check (kit.py check) flags a committed entry that differs from the commit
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
	if !isGitRepo(root) {
		return nil, nil
	}
	out, err := git(root, "status", "--porcelain", "-z", "-uall", "--", intentLogDir)
	if err != nil {
		return nil, err
	}
	prefix := repoPrefix(root)
	rel := func(p string) string { return strings.TrimPrefix(p, prefix) } // status names paths from the top folder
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

// intentEntryChanges lists the existing intent entries commit c changes, deletes or
// renames. Entries it only adds aren't listed.
func intentEntryChanges(root string, c gitCommit) ([]string, error) {
	out, err := git(root, "diff-tree", "--no-commit-id", "-r", "-M", "--root", "--name-status", "-z", c.Hash,
		"--", ":(top)"+repoPrefix(root)+intentLogDir)
	if err != nil {
		return nil, err
	}
	var changed []string
	f := strings.Split(out, "\x00")
	for i := 0; i < len(f); i++ {
		st := strings.TrimSpace(f[i])
		if st == "" || i+1 >= len(f) {
			continue
		}
		path := f[i+1]
		i++
		switch st[0] {
		case 'R':
			if i+1 < len(f) {
				i++
				changed = append(changed, fmt.Sprintf("%s (renamed to %s)", path, f[i]))
			}
		case 'C':
			i++ // a copy adds an entry; the one copied from is unchanged
		case 'D':
			changed = append(changed, path+" (deleted)")
		case 'A':
		default:
			changed = append(changed, path+" (changed)")
		}
	}
	return changed, nil
}

// entryChangesIn lists, for the hold reason, every existing intent entry the commits change.
func entryChangesIn(root string, cs []gitCommit) ([]string, error) {
	var problems []string
	for _, c := range cs {
		ch, err := intentEntryChanges(root, c)
		if err != nil {
			return nil, err
		}
		if len(ch) > 0 {
			problems = append(problems, fmt.Sprintf("commit %s changes intent entry %s", c.short(), strings.Join(ch, ", ")))
		}
	}
	return problems, nil
}

// entryHold is the hold reason for a worker commit that changed intent entries.
func entryHold(problems []string) string {
	return strings.Join(problems, "; ") + ". A committed intent entry is never edited, deleted or renamed (R-5PVE). " +
		"Its files stay reserved. Reply to say how to go on (the worker can put the entry back in a new commit), or stop the item."
}
