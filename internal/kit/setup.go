package kit

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// kit.py's retention, cite, attribute and uninstall, ported (R-PJP0, D-F3Z4): the same
// changes to the same files, and the same messages.

// Retention is kit.py retention: how long Claude Code keeps session transcripts on this
// machine, read from or set in the user's own settings only, never a project's. days < 0
// means show it. It returns the exit code.
func (k *Kit) Retention(days int, set bool, out io.Writer) (int, error) {
	path := k.userSettingsPath()
	now, isSet, unreadable := retentionIn(path)
	if !set {
		if unreadable {
			fmt.Fprintf(out, "kit: %s isn't valid JSON\n", path)
			return 1, nil
		}
		if isSet {
			fmt.Fprintf(out, "kit: Claude Code keeps session transcripts on this machine for %s days (%s in %s)\n", pyG(now), retentionKey, path)
		} else {
			fmt.Fprintf(out, "kit: Claude Code keeps session transcripts on this machine for %d days, its default: %s doesn't set %s\n",
				retentionDefault, path, retentionKey)
		}
		for _, rel := range k.retentionInProject() {
			fmt.Fprintf(out, "kit: %s sets %s too. Take it out: the cleanup covers every project on the "+
				"machine, so the value belongs in the user's settings only\n", rel, retentionKey)
		}
		if !isSet || now < retentionShort {
			fmt.Fprintf(out, "kit: %s With the owner's OK: imgr kit retention --set %d\n", retentionWhy, retentionLong)
		}
		return 0, nil
	}
	if days < 1 {
		fmt.Fprintln(out, "kit: FAILED: Claude Code accepts 1 day or more")
		return 1, nil
	}
	if unreadable {
		fmt.Fprintf(out, "kit: FAILED: %s isn't valid JSON, so it wasn't changed. Fix it, or set %s by hand\n", path, retentionKey)
		return 1, nil
	}
	var data any = newObj()
	if isFile(path) {
		raw, err := os.ReadFile(path)
		if err != nil {
			return 1, err
		}
		if data, err = pyLoads(raw); err != nil {
			return 1, err
		}
	}
	o, ok := data.(*pyObj)
	if !ok {
		fmt.Fprintf(out, "kit: FAILED: %s doesn't hold a settings object, so it wasn't changed\n", path)
		return 1, nil
	}
	o.set(retentionKey, pyInt(fmt.Sprint(days)))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 1, err
	}
	if err := writeText(path, pyDumps(o, false)+"\n"); err != nil {
		return 1, err
	}
	was := "unset"
	if isSet {
		was = pyG(now)
	}
	fmt.Fprintf(out, "kit: Claude Code now keeps session transcripts on this machine for %d days (%s in "+
		"%s; it was %s). This is the user's own setting and applies to every project here\n", days, retentionKey, path, was)
	return 0, nil
}

// citeKeys are the config settings a citation may name: kitlib's DEFAULTS but sources and kit_version.
func citeKey(key string) bool {
	_, ok := configDefaults().get(key)
	return ok && key != "sources" && key != "kit_version"
}

// Cite is kit.py cite: record under "sources" the owner's messages (numbered as
// imgr extract --list numbers them) that set these config settings.
func (k *Kit) Cite(dir, session string, msgs []int, keys []string, out io.Writer) error {
	path, err := k.resolveTranscript(dir, session)
	if err != nil {
		return &failure{msg: err.Error(), whole: true}
	}
	t, err := readTranscript(path)
	if err != nil {
		return err
	}
	found := k.humanMessages(t)
	for _, n := range msgs {
		if n < 1 || n > len(found) {
			return &failure{msg: fmt.Sprintf("kit: --msg numbers run from 1 to %d; see imgr extract --list", len(found)), whole: true}
		}
	}
	var refs []any
	for _, n := range msgs {
		r := newObj()
		r.set("session", found[n-1].sid)
		r.set("message", found[n-1].ts)
		refs = append(refs, r)
	}
	return k.citeRefs(refs, keys, out)
}

// HubMessage is one of the owner's messages in Intent Manager's hub, as a citation names it:
// its hub ID (M-5) and when it was sent.
type HubMessage struct{ ID, At string }

// CiteHub records under "sources" the owner's messages in the hub's chat with the project's
// steward that set these config settings, by their hub IDs: the steward hears the owner as hub
// messages, not as messages of a Claude Code session (D-43CR). Each is cited as
// {"hub_message": "M-5", "at": "<when it was sent>"}. An intent entry (I-K7QM) is cited by its
// identifier alone, as a choice changed later is.
func (k *Kit) CiteHub(msgs []HubMessage, entries []string, keys []string, out io.Writer) error {
	var refs []any
	for _, m := range msgs {
		r := newObj()
		r.set("hub_message", m.ID)
		r.set("at", m.At)
		refs = append(refs, r)
	}
	for _, e := range entries {
		refs = append(refs, e)
	}
	return k.citeRefs(refs, keys, out)
}

// citeRefs adds the citations to each setting's list under "sources", once each.
func (k *Kit) citeRefs(refs []any, keys []string, out io.Writer) error {
	var unknown []string
	for _, key := range keys {
		if !citeKey(key) {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		return &failure{msg: "kit: not config settings: " + strings.Join(unknown, ", "), whole: true}
	}
	cfgPath := k.abs(k.configName())
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	v, err := pyLoads(raw)
	if err != nil {
		return &failure{msg: fmt.Sprintf("kit: %s is not valid JSON: %v", k.shown(k.configName()), err), whole: true}
	}
	data, ok := v.(*pyObj)
	if !ok {
		return &failure{msg: "kit: " + k.shown(k.configName()) + " doesn't hold an object", whole: true}
	}
	sources, ok := cfgVal(data, "sources").(*pyObj)
	if _, has := data.get("sources"); !has {
		sources, ok = newObj(), true
		data.set("sources", sources)
	}
	if !ok {
		return &failure{msg: "kit: " + k.shown(k.configName()) + "'s \"sources\" isn't an object", whole: true}
	}
	for _, key := range keys {
		have, ok := cfgVal(sources, key).([]any)
		if _, has := sources.get(key); !has {
			have, ok = []any{}, true
		}
		if !ok {
			return &failure{msg: fmt.Sprintf("kit: \"sources\" for %s isn't a list", key), whole: true}
		}
		var add []any
		for _, r := range refs {
			in := false
			for _, h := range have {
				in = in || pyEqual(h, r)
			}
			if !in {
				add = append(add, r)
			}
		}
		sources.set(key, append(have, add...))
	}
	if err := writeText(cfgPath, pyDumps(data, true)+"\n"); err != nil {
		return err
	}
	fmt.Fprintf(out, "kit: cited %d message(s) for %s in %s (commit with imgr entry docs)\n",
		len(refs), strings.Join(keys, ", "), k.shown(k.configName()))
	return nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// checkoutOf is the checkout that has branch checked out, or "".
func (k *Kit) checkoutOf(branch string) string {
	for _, wt := range k.worktrees() {
		if wt.branch == branch {
			return wt.path
		}
	}
	return ""
}

// kitFail is kitlib's git(..., check=True) failing: "kit: FAILED: git ...".
func gitFailed(tool string, r gitResult, args ...string) error {
	msg := pyStrip(r.stderr)
	if msg == "" {
		msg = pyStrip(r.stdout)
	}
	return &failure{msg: fmt.Sprintf("%s: FAILED: git %s:\n%s", tool, strings.Join(args, " "), msg), whole: true}
}

// Attribute is kit.py attribute: name NAME as the author of every intent entry on main that
// names none. Only the author: line is added; it is for entries that predate authorship,
// when NAME says they are all theirs.
func (k *Kit) Attribute(name string, apply bool, out io.Writer) error {
	name = pyStrip(name)
	if name == "" || strings.Contains(name, "\n") {
		return &failure{msg: "kit: a name is one line of text", whole: true}
	}
	todo := k.unattributedEntries()
	if len(todo) == 0 {
		fmt.Fprintln(out, "kit: every intent entry on main names its author")
		return nil
	}
	target := k.Cfg.MainBranch
	wt := k.checkoutOf(target)
	fmt.Fprintf(out, "kit: %d intent entr%s on %s name no author:\n", len(todo), plural(len(todo), "y", "ies"), target)
	for _, rel := range todo {
		fmt.Fprintf(out, "  %s\n", rel)
	}
	if !apply {
		fmt.Fprintf(out, "kit: run again with --apply to name %s as the author of all of them. Do that only if "+
			"%s says those words are all theirs.\n", name, name)
		return nil
	}
	if wt == "" {
		return &failure{msg: fmt.Sprintf("kit: FAILED: check %s out somewhere first; nothing was changed", target), whole: true}
	}
	if pyStrip(k.git(wt, nil, append([]string{"status", "--porcelain", "--"}, todo...)...).stdout) != "" {
		return &failure{msg: fmt.Sprintf("kit: FAILED: %s has uncommitted changes to these entries; nothing was changed", wt), whole: true}
	}
	line := "author: " + yamlStr(name)
	for _, rel := range todo {
		path := filepath.Join(wt, filepath.FromSlash(rel))
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		head, rest, ok := strings.Cut(universal(data), "\n---\n")
		if !ok {
			return fmt.Errorf("%s: no end to its front matter", rel)
		}
		ls := strings.Split(head, "\n")
		at := -1
		for i, ln := range ls {
			if strings.HasPrefix(ln, "captured_from:") {
				at = i
				break
			}
		}
		if at < 0 {
			at = 0
			for i, ln := range ls {
				if strings.HasPrefix(ln, "id:") {
					at = i
					break
				}
			}
		}
		ls = append(ls[:at+1], append([]string{line}, ls[at+1:]...)...)
		if err := writeText(path, strings.Join(ls, "\n")+"\n---\n"+rest); err != nil {
			return err
		}
	}
	addArgs := append([]string{"add", "--"}, todo...)
	if r := k.git(wt, nil, addArgs...); !r.ok() {
		return gitFailed("kit", r, addArgs...)
	}
	msg := k.withTrailer(fmt.Sprintf("Attribute %d earlier intent entries to %s\n\n"+
		"Only the author: line was added; the words are unchanged.", len(todo), name))
	commitArgs := append([]string{"commit", "-q", "-F", "-", "--"}, todo...)
	if r := k.git(wt, &msg, commitArgs...); !r.ok() {
		return gitFailed("kit", r, commitArgs...)
	}
	fmt.Fprintf(out, "kit: named %s as the author of %d entr%s, committed on %s\n", name, len(todo), plural(len(todo), "y", "ies"), target)
	return nil
}

// withoutKitHooks is settings with every capture_session.py hook taken out, and anything left
// empty dropped.
func withoutKitHooks(settings *pyObj) *pyObj {
	hooks, ok := cfgVal(settings, "hooks").(*pyObj)
	if !ok {
		return settings
	}
	for _, event := range append([]string(nil), hooks.keys...) {
		groups, ok := hooks.m[event].([]any)
		if !ok {
			continue
		}
		var kept []any
		for _, g := range groups {
			grp, ok := g.(*pyObj)
			if !ok {
				kept = append(kept, g)
				continue
			}
			hs, _ := cfgVal(grp, "hooks").([]any)
			var mine []any
			for _, x := range hs {
				h, _ := x.(*pyObj)
				c := ""
				if h != nil {
					c, _ = cfgVal(h, "command").(string)
				}
				if !isCaptureCommand(c) {
					mine = append(mine, x)
				}
			}
			// a group that was empty already isn't the kit's
			if len(mine) > 0 {
				ng := grp.copy()
				ng.set("hooks", mine)
				kept = append(kept, ng)
			} else if !pyTruthy(cfgVal(grp, "hooks")) {
				kept = append(kept, grp)
			}
		}
		if len(kept) > 0 {
			hooks.set(event, kept)
		} else {
			hooks.del(event)
		}
	}
	if len(hooks.keys) == 0 {
		settings.del("hooks")
	}
	return settings
}

// Uninstall is kit.py uninstall: take the kit out of this clone (CLAUDE.md's import line, the
// capture hooks, core.hooksPath and the clone's name), leaving the kit folder and the record.
// It changes files and never commits; without apply it only says what it would do.
func (k *Kit) Uninstall(apply bool, out io.Writer) error {
	type step struct {
		what string
		do   func() error
	}
	var steps []step
	claude := filepath.Join(k.Project, "CLAUDE.md")
	text := ""
	if data, err := os.ReadFile(claude); err == nil {
		text = universal(data)
	}
	pointer := k.claudePointer()
	var nt string
	if strings.Contains(text, pointer) {
		nt = strings.ReplaceAll(text, pointer, "")
	} else {
		var b strings.Builder
		for _, ln := range pySplitLinesKeep(text) {
			if pyStrip(ln) != k.importLine() {
				b.WriteString(ln)
			}
		}
		nt = b.String()
	}
	if pyStrip(nt) != "" {
		nt = pyRStrip(nt) + "\n"
	} else {
		nt = ""
	}
	if nt != text {
		what := "CLAUDE.md: remove the import of " + k.shown(k.rulesName())
		if !strings.Contains(text, pointer) {
			what += " (the text around it was edited; check what's left)"
		}
		steps = append(steps, step{what, func() error { return writeText(claude, nt) }})
	}
	for _, rel := range k.hookSettings() {
		sp := filepath.Join(k.Project, filepath.FromSlash(rel))
		settings, ok := readSettings(sp)
		if !ok || settings == nil || len(captureHooks(settings)) == 0 {
			continue
		}
		rest := withoutKitHooks(settings)
		what := rel + ": remove the capture hooks"
		if len(rest.keys) == 0 {
			what += " (nothing else is in it, so delete it)"
		}
		steps = append(steps, step{what, func() error {
			if len(rest.keys) == 0 {
				return os.Remove(sp)
			}
			return writeText(sp, pyDumps(rest, true)+"\n")
		}})
	}
	hooks := k.hooksPath()
	if pyStrip(k.git(k.Repo, nil, "config", "core.hooksPath").stdout) == hooks {
		steps = append(steps, step{"git config: unset core.hooksPath (" + hooks + ")", func() error {
			if r := k.git(k.Repo, nil, "config", "--unset", "core.hooksPath"); !r.ok() {
				return gitFailed("kit", r, "config", "--unset", "core.hooksPath")
			}
			return nil
		}})
	}
	if me := k.myName(); me != "" {
		steps = append(steps, step{"git config: unset intent-kit.name (" + me + ")", func() error {
			if r := k.git(k.Repo, nil, "config", "--unset", "intent-kit.name"); !r.ok() {
				return gitFailed("kit", r, "config", "--unset", "intent-kit.name")
			}
			return nil
		}})
	}
	if len(steps) == 0 {
		fmt.Fprintln(out, "kit: nothing to take out; the kit isn't wired into this clone")
	}
	for _, s := range steps {
		if apply {
			if err := s.do(); err != nil {
				return err
			}
		}
		how := "would"
		if apply {
			how = "done"
		}
		fmt.Fprintf(out, "kit: %s: %s\n", how, s.what)
	}
	rec := k.shown(k.kp("record"))
	var state string
	if isDir(filepath.Join(k.recordDir(), ".git")) {
		remote := pyStrip(k.git(k.recordDir(), nil, "remote").stdout)
		ahead := pyStrip(k.git(k.recordDir(), nil, "rev-list", "--count", "HEAD", "--not", "--remotes").stdout)
		if ahead == "" {
			ahead = "?"
		}
		switch {
		case remote == "":
			state = "it has no remote, so it exists only here"
		case ahead != "0" && ahead != "?":
			state = ahead + " of its commits aren't on its remote"
		default:
			state = "its remote has every commit"
		}
	} else {
		state = "it isn't a repository here"
	}
	remove := "git rm -r " + k.KitName + " (then commit)"
	if k.Separate {
		remove = "delete " + k.KitName + "/, its own repository, by hand"
	}
	fmt.Fprintf(out, "kit: left as it is: %s/, which holds the project's intent, plan and tools, and %s/, the "+
		"private record (%s). To remove them too: %s, and delete "+
		"%s/ by hand once nothing in it is needed. Other clones and worktrees keep their own git config "+
		"until this is run there.\n", k.KitName, rec, state, remove, rec)
	if apply && len(steps) > 0 {
		fmt.Fprintln(out, "kit: nothing was committed; review the changes and commit them")
	} else if len(steps) > 0 {
		fmt.Fprintln(out, "kit: dry run; run again with --apply")
	}
	return nil
}

// pySplitLinesKeep is Python's str.splitlines(keepends=True).
func pySplitLinesKeep(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		switch r {
		case '\n', '\r', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			if r == '\r' && i < len(s) && s[i] == '\n' {
				i++
			}
			out = append(out, s[start:i])
			start = i
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}
