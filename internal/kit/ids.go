package kit

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
)

// Identifiers: a kind's prefix and four random characters (I-K7QM), from Crockford's base
// 32, never all digits; each new one checked against the kit folder on every visible branch
// and in every checkout, as kitlib.py does.

const idAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
const idLength = 4

// randomID draws the random part of an identifier. Tests replace it.
var randomID = func() string {
	b := make([]byte, idLength)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(idAlphabet))))
		if err != nil {
			panic(err)
		}
		b[i] = idAlphabet[n.Int64()]
	}
	return string(b)
}

// visibleRefs are every local branch and every branch fetched from a remote.
func (k *Kit) visibleRefs() []string {
	r := k.git(k.Main, nil, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes")
	var out []string
	for _, x := range strings.Fields(r.stdout) {
		if !strings.HasSuffix(x, "/HEAD") {
			out = append(out, x)
		}
	}
	return out
}

type worktree struct {
	path, branch string
}

// worktrees are every checkout of this repository.
func (k *Kit) worktrees() []worktree {
	var out []worktree
	for _, line := range strings.Split(k.git(k.Main, nil, "worktree", "list", "--porcelain").stdout, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			out = append(out, worktree{path: resolve(strings.TrimPrefix(line, "worktree "))})
		case strings.HasPrefix(line, "branch refs/heads/") && len(out) > 0:
			out[len(out)-1].branch = strings.TrimPrefix(line, "branch refs/heads/")
		}
	}
	return out
}

func asciiAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

func idChar(c byte) bool { return c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' }

// idTokens are kitlib's ID_TOKEN matches in s: (?<![A-Za-z0-9])([A-Z]-[0-9A-Z]{3,4})(?![A-Za-z0-9]).
func idTokens(s string) []string {
	var out []string
	for i := 0; i+2 < len(s); i++ {
		if s[i] < 'A' || s[i] > 'Z' || s[i+1] != '-' || (i > 0 && asciiAlnum(s[i-1])) {
			continue
		}
		n := 0
		for i+2+n < len(s) && idChar(s[i+2+n]) {
			n++
		}
		if n != 3 && n != 4 {
			continue
		}
		if end := i + 2 + n; end < len(s) && asciiAlnum(s[end]) {
			continue
		}
		out = append(out, s[i:i+2+n])
		i += 1 + n
	}
	return out
}

func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// idsInNames are the identifiers in the names of the kit folder's files on every visible
// branch and in every checkout (untracked files included, ignored ones not).
func (k *Kit) idsInNames() map[string]bool {
	names := map[string]bool{}
	for _, ref := range k.visibleRefs() {
		for _, n := range lines(k.git(k.Main, nil, "ls-tree", "-r", "--name-only", ref, "--", k.KitDir).stdout) {
			names[n] = true
		}
	}
	for _, wt := range k.worktrees() {
		for _, n := range lines(k.git(wt.path, nil, "ls-files", "--cached", "--others", "--exclude-standard", "--", k.KitDir).stdout) {
			names[n] = true
		}
	}
	ids := map[string]bool{}
	for n := range names {
		for _, id := range idTokens(n) {
			ids[id] = true
		}
	}
	return ids
}

// idInUse says whether eid names a file, or appears in one, in the kit folder on a visible
// branch or in any checkout (committed or not).
func (k *Kit) idInUse(eid string, names map[string]bool) bool {
	if names == nil {
		names = k.idsInNames()
	}
	if names[eid] {
		return true
	}
	if refs := k.visibleRefs(); len(refs) > 0 {
		args := append([]string{"grep", "-q", "-F", "-w", "-e", eid}, refs...)
		if k.git(k.Main, nil, append(args, "--", k.KitDir)...).ok() {
			return true
		}
	}
	for _, wt := range k.worktrees() {
		if k.git(wt.path, nil, "grep", "-q", "--untracked", "-F", "-w", "-e", eid, "--", k.KitDir).ok() {
			return true
		}
	}
	return false
}

// NewID is a new identifier for an entry of this prefix, not used anywhere that can be seen.
func (k *Kit) NewID(prefix string) (string, error) {
	names := k.idsInNames()
	for i := 0; i < 200; i++ {
		s := randomID()
		if strings.Trim(s, "0123456789") == "" {
			continue // always a letter in it, so it can't be mistaken for an older number
		}
		eid := prefix + "-" + s
		if !k.idInUse(eid, names) {
			return eid, nil
		}
	}
	return "", &failure{msg: fmt.Sprintf("kit: FAILED: couldn't find an unused %s- identifier", prefix), whole: true}
}

// defPrefix matches name against ({prefix}-[0-9A-Z]{3,4})(?=[-.]|$) at its start.
func defPrefix(name, prefix string) string {
	p := prefix + "-"
	if !strings.HasPrefix(name, p) {
		return ""
	}
	n := 0
	for len(p)+n < len(name) && idChar(name[len(p)+n]) {
		n++
	}
	if n < 3 {
		return ""
	}
	for _, l := range []int{4, 3} {
		if l > n {
			continue
		}
		end := len(p) + l
		if end == len(name) || name[end] == '-' || name[end] == '.' {
			return name[:end]
		}
	}
	return ""
}

// reqDefs finds `\*\*(R-[0-9A-Z]{3,4})\b` in text: where requirements are defined.
func reqDefs(text string) []string {
	var out []string
	for i := 0; i < len(text); {
		j := strings.Index(text[i:], "**R-")
		if j < 0 {
			break
		}
		at := i + j + 2 // the R
		n := 0
		for at+2+n < len(text) && idChar(text[at+2+n]) {
			n++
		}
		matched := false
		for _, l := range []int{4, 3} {
			if l <= n && boundaryAt(text, at+2+l) {
				out = append(out, text[at:at+2+l])
				i, matched = at+2+l, true
				break
			}
		}
		if !matched {
			i = i + j + 1
		}
	}
	return out
}

// idDefinitions are where each identifier is defined (an entry's file or folder, or a
// requirement), on a branch, or in the files of the checkout dir when ref is "".
func (k *Kit) idDefinitions(ref, dir string) ([]string, map[string][]string) {
	if dir == "" {
		dir = k.Repo
	}
	defs := map[string][]string{}
	var order []string
	add := func(id, where string) {
		if _, ok := defs[id]; !ok {
			order = append(order, id)
		}
		defs[id] = append(defs[id], where)
	}
	for _, s := range k.kinds() {
		var names []string
		if ref != "" {
			if r := k.git(dir, nil, "ls-tree", "--name-only", ref+":"+s.folder); r.ok() {
				names = strings.Fields(r.stdout)
			}
		} else if ents, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(s.folder))); err == nil {
			for _, e := range ents {
				names = append(names, e.Name())
			}
		}
		for _, n := range names {
			if id := defPrefix(n, s.prefix); id != "" {
				add(id, s.folder+"/"+n)
			}
		}
	}
	reqs := k.kp("plan/requirements.md")
	text := ""
	if ref != "" {
		if r := k.git(dir, nil, "show", ref+":"+reqs); r.ok() {
			text = r.stdout
		}
	} else if data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(reqs))); err == nil {
		text = universal(data)
	}
	for _, id := range reqDefs(text) {
		add(id, reqs)
	}
	return order, defs
}

// DuplicateIDs are the identifiers defined more than once, in the order kitlib finds them.
func (k *Kit) DuplicateIDs(ref, dir string) ([]string, map[string][]string) {
	order, defs := k.idDefinitions(ref, dir)
	var ids []string
	out := map[string][]string{}
	for _, id := range order {
		if len(defs[id]) > 1 {
			ids = append(ids, id)
			out[id] = defs[id]
		}
	}
	return ids, out
}

// DuplicateProblem is how the kit reports an identifier used twice.
func (k *Kit) DuplicateProblem(eid string, where []string, place string) string {
	return fmt.Sprintf("%s is used more than once in %s (%s). Tell the owner: a person decides "+
		"which keeps it, gives the other a new identifier (python %s/entry.py id %s) and "+
		"fixes the citations of the one that changed", eid, place, strings.Join(where, ", "), k.toolsRel(), eid[:1])
}

// DuplicateProblems are the identifiers used twice in this checkout and, from a branch other
// than main, on main: what kit.py check reports about them.
func (k *Kit) DuplicateProblems() []string {
	type place struct{ name, ref string }
	places := []place{{"this checkout", ""}}
	target := k.Cfg.MainBranch
	if k.git(k.Main, nil, "rev-parse", "--verify", "-q", target).ok() && k.currentBranch(k.Repo) != target {
		places = append(places, place{target, target})
	}
	var out []string
	for _, p := range places {
		ids, dups := k.DuplicateIDs(p.ref, k.Repo)
		for _, id := range ids {
			out = append(out, k.DuplicateProblem(id, dups[id], p.name))
		}
	}
	return out
}
