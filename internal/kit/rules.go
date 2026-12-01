package kit

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// METHOD-RULES.md, rendered from the config as kit.py render rendered it, naming imgr, in
// either layout; CLAUDE.md's import of it; and the capture hooks' command (R-PJP0, D-F3Z4).

const (
	retentionKey      = "cleanupPeriodDays" // Claude Code's setting: days it keeps transcripts
	retentionDefault  = 30                  // Claude Code's own default
	retentionLong     = 9999                // what the kit suggests
	retentionShort    = 3650                // under ten years is reported as short
	sessionEndTimeout = 30                  // seconds; Claude Code gives SessionEnd hooks 1.5 s otherwise
	beginMarker       = "<!-- intent-kit:begin -->"
	endMarker         = "<!-- intent-kit:end -->"
)

var hookEvents = []string{"SessionStart", "Stop", "SessionEnd"}

// configDefaults is kitlib's DEFAULTS, in its order.
func configDefaults() *pyObj {
	o := newObj()
	o.set("kit_version", "0.0.0")
	o.set("project", "")
	o.set("summary", "")
	o.set("main_branch", "main")
	o.set("python", "python")
	o.set("visibility", "confidential")
	o.set("layers", []any{})
	o.set("stances", []any{})
	o.set("landing", "linear")
	o.set("push_on_land", true)
	o.set("agents", "claude-only")
	o.set("backplane", false)
	o.set("record_commit_every", pyInt("10"))
	o.set("not_human_prefixes", []any{})
	o.set("sources", newObj())
	return o
}

// pyConfig is kitlib's load_config: the config at root (or, with no root, this checkout's,
// else the main checkout's) over the defaults.
func (k *Kit) pyConfig(roots ...string) (*pyObj, error) {
	if len(roots) == 0 {
		roots = []string{k.Repo, k.Main}
	}
	cfg := configDefaults()
	for _, base := range roots {
		p := filepath.Join(base, filepath.FromSlash(k.configName()))
		if !isFile(p) {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		v, err := pyLoads(data)
		if err != nil {
			return nil, err
		}
		if o, ok := v.(*pyObj); ok {
			for _, key := range o.keys {
				cfg.set(key, o.m[key])
			}
		}
		break
	}
	return cfg, nil
}

func cfgVal(cfg *pyObj, key string) any {
	v, _ := cfg.get(key)
	return v
}

// cfgOr is cfg.get(key) or fallback.
func cfgOr(cfg *pyObj, key, fallback string) string {
	if v := cfgVal(cfg, key); pyTruthy(v) {
		return pyStr(v)
	}
	return fallback
}

// pyIn is Python's `s in v` for a config value: a list's items, or a string's substrings.
func pyIn(s string, v any) bool {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			if e2, ok := e.(string); ok && e2 == s {
				return true
			}
		}
	case string:
		return strings.Contains(x, s)
	case *pyObj:
		_, ok := x.m[s]
		return ok
	}
	return false
}

// cfgKinds are kitlib's kinds(cfg): the entry kinds, the base ones first.
func cfgKinds(cfg *pyObj) []string {
	out := []string{"intent", "decision", "lesson"}
	if l, ok := cfgVal(cfg, "layers").([]any); ok {
		for _, x := range l {
			if s, ok := x.(string); ok {
				if spec, ok := layerKinds[s]; ok && !contains(out, spec.name) {
					out = append(out, spec.name)
				}
			}
		}
	}
	return out
}

func (k *Kit) rulesName() string  { return k.kp("METHOD-RULES.md") }
func (k *Kit) hookRel() string    { return k.kp("githooks/prepare-commit-msg") }
func (k *Kit) hooksPath() string  { return k.kp("githooks") }
func (k *Kit) importLine() string { return "@" + k.shown(k.rulesName()) }

// gitShown is git as run from the project folder in the kit's repository.
func (k *Kit) gitShown() string {
	if k.Separate {
		return "git -C " + k.KitName
	}
	return "git"
}

func (k *Kit) claudePointer() string {
	return "## How this project keeps its record\n\n" +
		"This project follows the intent-kit method. Everything the kit adds is in `" + k.KitName + "/`: " +
		"`" + k.KitName + "/METHOD.md` explains the method, and the working rules below are generated into " +
		"`" + k.shown(k.rulesName()) + "` from `" + k.shown(k.configName()) + "`. Project-specific rules belong in this file, not that one." +
		"\n\n" + k.importLine() + "\n"
}

// withoutImgr is the rules' first section: the record is kept through imgr, and where imgr
// isn't installed the agent attempts nothing on the record, may still read it, and tells the
// person that imgr is the preferred way to work (R-BY45, I-AXBX).
const withoutImgr = "The record is kept with `imgr`, Intent Manager's command: the hooks that record " +
	"sessions run it, and every command these rules give for the record is an `imgr` command. `imgr` is " +
	"the preferred way to work here, not a requirement. Before running any of them, check once that " +
	"`imgr` is installed (`command -v imgr` in bash, `Get-Command imgr` in PowerShell). If it isn't, this " +
	"session isn't being recorded and the record isn't being kept: run none of the commands these rules " +
	"give, and add, edit or commit nothing under `§/` (no intent captured, no entries, no changes to the " +
	"vision or plan, no landing or syncing through the kit). Tell the person, once, that `imgr` is the " +
	"preferred way to work here and that the record isn't being kept without it. Reading is still allowed " +
	"and useful: `§/intent/vision.md` and `§/plan/requirements.md` say what is wanted, and " +
	"`§/plan/decisions/` and `§/plan/lessons/` why, though without `imgr` they may lag behind the work. " +
	"The same holds when `imgr` says this project's kit files were written by a newer `imgr`: nothing on " +
	"the record until it is updated."

// RenderRules is METHOD-RULES.md for this config, naming imgr's commands (R-BY45).
func (k *Kit) RenderRules(cfg *pyObj) string {
	layers := cfgVal(cfg, "layers")
	stances := cfgVal(cfg, "stances")
	sep := k.Separate
	projectRules := k.shown(k.kp("PROJECT-RULES.md"))
	rulesShown := k.shown(k.rulesName())
	configShown := k.shown(k.configName())

	rows := [][4]string{
		{"Intent (people's own words, verbatim, each naming its author)", "`§/intent/log/`", "I-K7QM",
			"append-only; a committed entry is never edited"},
		{"Vision (current view)", "`§/intent/vision.md`", "—", "rewritten to stay current"},
		{"Requirements", "`§/plan/requirements.md`", "R-K7QM", "current view only"},
		{"Decisions", "`§/plan/decisions/`", "D-K7QM", "a decision can be replaced by a new one"},
		{"Lessons (postmortems)", "`§/plan/lessons/`", "L-K7QM", "append-only"},
	}
	if pyIn("research", layers) {
		rows = append(rows, [4]string{"Research (what's known outside this project)", "`§/research/`", "N-K7QM",
			"a note can be corrected; cite sources"})
	}
	if pyIn("concepts", layers) {
		rows = append(rows, [4]string{"Concepts (candidate designs, hypotheses)", "`§/concepts/`", "C-K7QM",
			"revised in place; set aside, not deleted"})
	}
	if pyIn("experiments", layers) {
		rows = append(rows, [4]string{"Experiments (builds, tests, calculations, models)", "`§/experiments/`", "E-K7QM",
			"the record of a question and its answer"})
	}
	if sep {
		rows = append(rows, [4]string{"Code (each finished work item's commit in the code repository, and its branch)", "`§/code/`",
			"work item (W-K7QM)", "one note per item, written by Intent Manager"})
	}
	rows = append(rows, [4]string{"Raw sessions, candid notes", "`§/record/` (separate private git repo)", "session id",
		"append-only"})
	var rowText []string
	for _, r := range rows {
		rowText = append(rowText, fmt.Sprintf("| %s | %s | %s | %s |", r[0], r[1], r[2], r[3]))
	}
	table := "| Layer | Where | IDs | Mutability |\n|---|---|---|---|\n" + strings.Join(rowText, "\n")

	sources := "I-"
	if pyIn("experiments", layers) {
		sources += "/E-"
	}
	if pyIn("research", layers) {
		sources += "/N-"
	}
	cite := "Cite IDs wherever something is derived: requirements cite " + sources + " entries, " +
		"decisions cite " + sources + "/R-"
	if pyIn("experiments", layers) {
		cite += ", and experiments cite the question they answer."
	} else {
		cite += "."
	}
	if sep {
		cite += " They are cited inside the kit only: the code repository's code, comments, tests, docs and " +
			"commit messages cite none (see *The code repository carries no record* below)."
	}

	where := "on the branch you're in. "
	if sep {
		where = "in the kit's own repository, on the branch it is on. "
	}
	rules := []string{
		"**Intent is people's own words, verbatim and append-only.** Never paraphrase, summarize or " +
			"rewrite them, and never edit an entry already in `§/intent/log/`. Capture new intent with `imgr extract <session-id> " +
			"--slug <name> --msg <n> [...]` (see `§/intent/README.md`); it commits the entry " +
			where +
			"Intent is the what and the why of the product: what it should do, why, what problem it solves and why that matters. " +
			"How the product should work, its architecture and implementation included, can be intent too; only what has no bearing on the product is excluded. " +
			"The owner directing the process (\"do this task now\", \"go ahead\", agreeing that a worker should make a commit) generally isn't intent. " +
			"Judge a message by what it says and its context, not by where it was typed (chat, answer box, reply). " +
			"Standing project rules that only concern how development is managed (where the record lives, say) are recorded as decisions, not as intent; " +
			"a rule that also applies to the product (American English, which covers the kit itself) can be intent. " +
			"**When someone states, refines or changes intent, capture it as soon as it's clear**, " +
			"normally in the turn where it's said or settled, then " +
			"update `§/intent/vision.md` (and `§/plan/requirements.md` if affected). Don't wait for the end " +
			"of the session: there isn't one you'll see. When the discussion is done the person just stops " +
			"replying, and whatever isn't captured by then is left behind. (A forked session also inherits " +
			"what isn't captured yet, and could capture it a second time.) " +
			"When a message answers your questions and can't be understood without them (\"1: yes, 2: no\"), " +
			"add `--question \"<the question, quoted exactly>\"` for each question it depends on; the tool checks " +
			"they're your words from that session and marks them as not intent. That's a judgment call, not a rule: " +
			"if the words make sense on their own, add no question, and never add more than the words need. " +
			"Answers given in the question dialog are listed as `[dialog]` and bring their questions with " +
			"them; they're judged like any other message, and captured only if they state intent. " +
			"If the words hold something that looks like a secret, the tool commits nothing: tell the owner what " +
			"kind (never the value) and ask whether to `--redact-secrets` or `--keep-secrets`. " +
			"Verbatim means their literal words, not every character: a light edit that leaves the meaning " +
			"alone is allowed when there's a reason for it. That covers redacting a private path or personal " +
			"detail (a short marker in square brackets in its place) and cleaning up dictation slips, filler " +
			"words and typos. Pass the edited words with `--edited-file <file> --edit-note \"<what was edited>\"`; " +
			"the entry says it was edited, and the tool refuses a rewrite. If you can't tell whether an edit " +
			"changes the meaning, don't make it. " +
			"`--list` marks a message `[program?]` when a program probably sent it (a script's or another " +
			"session's prompt, a session's opening brief): an entry holds only a person's own words, so capture " +
			"one only if the person wrote it, with `--written-by-person`. It marks `[inherited]` a message copied " +
			"from the session this one was forked from; capturing it cites that session. " +
			"**Each time you capture, run `--list` again: every message not marked `*` that states, " +
			"refines or changes intent needs an entry.** Count; don't trust the filter.",
		"**Current-view documents carry no history.** `§/intent/vision.md` and `§/plan/requirements.md` say " +
			"only what is true now: no \"superseded\" or \"previously\" sections, no changelogs, no " +
			"strike-throughs. Git is the history. Keep a short reason only where a point would otherwise " +
			"look wrong (\"because E-0004 showed ...\").",
		"**Every entry says according to whom.** An intent entry's `author:` is the person who typed " +
			"the words. A session is one person's (it can't be shared or handed over), and the extractor " +
			"takes the author from it. Never record words as anyone else's. When someone relays another " +
			"person's wishes (\"Alice wants X\"), capture it with `--on-behalf-of Alice`: it stays the " +
			"speaker's entry, and it counts as the speaker's view of what that person wants, not as their " +
			"intent, until they say it themselves. Agreeing is a new entry by the person who agrees. A " +
			"decision says who agreed to it (`agreed_by:`), and a lesson who found the problem (`found_by:`). " +
			"This isn't proof of identity; it's so people know whom to talk to.",
		"**Surface contradictions; don't resolve them silently.** If intent entries conflict, or a " +
			"request conflicts with the vision, list it under *Open questions and tensions* in " +
			"`§/intent/vision.md` and ask. Don't pick a side on your own. The vision and requirements are " +
			"written as the consensus and name no one. Where people's intent differs, the open question " +
			"names who holds each view, so they can talk it through; never decide between people.",
	}
	if pyIn("wide-search", stances) {
		rules = append(rules,
			"**Don't narrow the search early.** An example in the intent is an example. Don't turn one "+
				"into a requirement or a decision without the owner saying so, and when presenting options, "+
				"show the spread rather than converging on a favorite.")
	}
	if pyIn("research", layers) {
		rules = append(rules,
			"**Keep what's known apart from what's wanted.** Facts about the world go in `§/research/` with "+
				"sources a reader can check. Mark anything unverified as such. Never invent citations. Intent "+
				"is the owner's; research is the world's; don't blend them.")
	}
	if pyIn("forward-plausibility", stances) {
		rules = append(rules,
			"**Judge plausibility looking forward, not by consensus.** When a path was tried and "+
				"abandoned, record *what blocked it* and whether that still holds with current tools. Name the "+
				"enabling milestones that would open the path. \"Nobody has done it\" and \"it failed before\" "+
				"are facts to note, not verdicts.")
	}
	if pyIn("experiments", layers) {
		rules = append(rules,
			"**Experiments close the loop.** Each experiment states its question (tied to a tension or "+
				"requirement), what was done, the result, and what it changed. If it changed the intent, the "+
				"owner confirms that and it becomes a new intent entry.")
	}
	ruleHome := "CLAUDE.md (" + rulesShown + " is generated and would lose it)"
	if sep {
		ruleHome = "`" + projectRules + "`, the kit's own file of project rules (" + rulesShown + " is generated " +
			"and would lose it, and the code repository's `CLAUDE.md` gets nothing of the kit's)"
	}
	rules = append(rules,
		"**Read `§/plan/lessons/` before related work.** When a mistake is found, write an L- entry: what "+
			"happened, which session and commit, root cause, how to avoid it. If the fix is a rule, add it to "+
			ruleHome+".")
	if pyEqual(cfgVal(cfg, "visibility"), "publishable") {
		repo := "This repository"
		if sep {
			repo = "The kit's repository"
		}
		rules = append(rules,
			"**Publishable.** "+repo+" is meant to be shareable. Keep personal details, account "+
				"information, credentials and absolute paths under a home directory out of it. Anything too "+
				"candid goes in the private record (`§/record/notes/`), with a neutral one-line pointer here.")
	} else {
		rules = append(rules,
			"**Confidential.** This repository is never published: no public remote, no sharing. When "+
				"searching the web or using outside services, ask generic questions about the subject, and "+
				"never describe the project's concept, design or goals in a query or request.")
	}
	if sep {
		rules = append(rules,
			"**The record is private and separate.** `§/record/` is its own git repository, ignored by the "+
				"kit's. It holds raw transcripts (system prompts, file contents, personal details). Never copy its "+
				"raw content into the kit's repository or the code repository, never add it to either, and never "+
				"push it anywhere the owner hasn't set up. It may have its own private remote.",
			"**The code repository carries no record.** `"+k.KitName+"/` is its own repository inside the "+
				"project folder, and the project's repository (the code) ignores it through "+
				"`.git/info/exclude`. Read the kit for what is wanted, but put no references to intent, "+
				"requirements, decisions, lessons or work items (no I-, R-, D-, L- or W- identifiers) into the "+
				"code repository's code, comments, tests or docs. Its commits describe the change in plain "+
				"words, with no identifiers and no `Session:` line, and it gets no commit hook. Change none of "+
				"its tracked files to make room for the kit, and add nothing about the kit to it: no edit to its "+
				"`CLAUDE.md`, no `CLAUDE.local.md`.")
	} else {
		rules = append(rules,
			"**The record is private and separate.** `§/record/` is its own git repository, ignored by this "+
				"one. It holds raw transcripts (system prompts, file contents, personal details). Never copy its "+
				"raw content into this repo, never add it to this repo, and never push it anywhere the owner "+
				"hasn't set up. It may have its own private remote.")
	}
	var numbered []string
	for i, r := range rules {
		numbered = append(numbered, fmt.Sprintf("%d. %s", i+1, r))
	}

	names := map[string]string{"decision": "decisions", "lesson": "lessons", "research": "research notes",
		"concept": "concepts", "experiment": "experiments"}
	var entryKinds, kindNames []string
	for _, n := range cfgKinds(cfg) {
		if n != "intent" {
			entryKinds = append(entryKinds, n)
			kindNames = append(kindNames, names[n])
		}
	}
	kindList := strings.Join(kindNames, ", ")
	kindsShown := strings.Join(entryKinds, ", ")
	land := "merges it into main with a merge commit"
	if v, ok := cfg.get("landing"); !ok || pyEqual(v, "linear") {
		land = "rebases it onto main and fast-forwards main, never a merge commit"
	}
	push := ""
	if v, ok := cfg.get("push_on_land"); !ok || pyTruthy(v) {
		push = " Then it pushes main to every remote."
	}
	var first string
	if sep {
		first = "**The kit's repository keeps its own history.** The code repository's branches carry only " +
			"code: nothing of the record travels or lands with them. `imgr extract` " +
			"commits an intent entry in the kit's repository, on the branch it is on, and " +
			"`imgr entry <kind> --slug <name> --file <draft.md>` does the same " +
			"for " + kindList + " (kinds: " + kindsShown + "). Write the draft outside tracked files (a " +
			"temp or scratch folder) with `{ID}` where the identifier goes. After editing " +
			"`§/intent/vision.md`, anything under `§/plan/`, `" + projectRules + "`, `" + configShown + "` or " +
			"`" + rulesShown + "`, commit them with `imgr entry docs -m \"<what changed>\"`. It commits " +
			"in the kit's repository, never in the code repository."
	} else {
		first = "**A change is its intent, its spec and its code, landed together.** Everything the record " +
			"keeps travels with your branch. `imgr extract` commits an intent entry on the " +
			"branch you're in, and `imgr entry <kind> --slug <name> --file <draft.md>` does the same " +
			"for " + kindList + " (kinds: " + kindsShown + "). Write the draft outside tracked files (a " +
			"temp or scratch folder) with `{ID}` where the identifier goes. After editing " +
			"`§/intent/vision.md`, anything under `§/plan/`, `CLAUDE.md`, `" + configShown + "` or `" + rulesShown + "`, " +
			"commit them with `imgr entry docs -m \"<what changed>\"`. All of it reaches main when " +
			"the branch lands. A branch that never lands takes its intent with it; the words stay in the record."
	}
	landWhose := ""
	if sep {
		landWhose = " the kit's branches"
	}
	branches := []string{
		first,
		"**Identifiers are random, not sequential:** a prefix and four characters (I-K7QM). Never make one " +
			"up: the tools draw them, and `imgr entry id R` gives one for a requirement written by hand. " +
			"Each is checked against every branch that can be seen. If landing, syncing or `imgr kit check` " +
			"reports an identifier used twice, stop and tell the owner: a person decides which entry keeps it, " +
			"gives the other a new one and fixes its citations. Never renumber anything automatically. Older " +
			"entries keep their numbers.",
		"**Landing" + landWhose + ":** `imgr land [branch]` " + land + "." + push + " Land when the owner asks. It checks the " +
			"combined result for identifiers used twice before it changes anything.",
		"At the start of a session in a worktree or on a branch other than main, run `imgr sync` " +
			"to bring it up to date. On a conflict it changes nothing; tell the owner. Two branches that both " +
			"changed the vision or plan may conflict there. That's where their intent is reconciled: show the " +
			"owner rather than picking a side.",
		"Before relying on a worktree's isolation, check `git worktree list`. In a checkout another agent " +
			"may also be using, commit only your own paths (`git commit -- <paths>`), never `git commit -a` " +
			"or `git add -A`.",
	}
	var branchLines []string
	for _, b := range branches {
		branchLines = append(branchLines, "- "+b)
	}

	trailer := "Commits here get"
	if sep {
		trailer = "The kit's commits get"
	}
	trailer += " a `Session: <id>` trailer from `§/githooks/prepare-commit-msg` (enabled by " +
		"`" + k.gitShown() + " config core.hooksPath " + k.hooksPath() + "`), linking each commit to the session that made it; " +
		"don't remove it. "
	if sep {
		trailer += "The code repository's commits get none: set no commit hook there. "
	}
	hookFile := ".claude/settings.json"
	if sep {
		hookFile = ".claude/settings.local.json"
	}
	every := "10"
	if v, ok := cfg.get("record_commit_every"); ok {
		every = pyStr(v)
	}
	capture := "Hooks in `" + hookFile + "` run `imgr capture-session`. It copies each session's " +
		"transcript into `§/record/sessions/` (worktree sessions included) and commits the record repo at " +
		"session start, every " + every + " turns and at session end. Sweep by " +
		"hand with `imgr capture-session --all --commit`. " + trailer +
		"If the session start says this clone doesn't know who is working in it, ask the person what to " +
		"call them before other work, suggest the name it offers, and run `imgr kit whoami --set " +
		"\"<name>\"` with the name they give. " +
		"`imgr kit check` verifies the whole setup. If the session start says the session is NOT " +
		"being recorded, tell the owner. On a fresh clone the fix is usually `" + k.gitShown() + " config core.hooksPath " +
		k.hooksPath() + "` and `imgr kit record --remote <the record's private url>`." +
		"\n\n**How long Claude Code keeps sessions.** Claude Code deletes its own copy of a session's " +
		"transcript after `" + retentionKey + "` days, 30 unless the user's settings say otherwise, and a deleted " +
		"session can't be resumed. Its cleanup covers every project on the machine, so the value belongs in the " +
		"user's own settings and nowhere else: **never set it in this project's `.claude/settings.json` or " +
		"`.claude/settings.local.json`**, not even to a high number. " +
		"If `imgr kit check` notes that it's unset or short, tell the owner why it matters and, with " +
		fmt.Sprintf("their OK, run `imgr kit retention --set %d`.", retentionLong) +
		"\n\n**Secrets in the record.** Transcripts keep whatever passed through a session, keys and " +
		"passwords included. The hooks scan new text for likely secrets. If the session start says the " +
		"record holds some, tell the owner, show them the masked list " +
		"(`imgr record-secrets`), and suggest revoking any real one. Scrubbing rewrites the " +
		"record's history (`imgr record-secrets scrub <id>`), so do it only when the owner asks. " +
		"Never print, repeat or search for a secret's full text: it would land in this session's " +
		"transcript too."
	if v, ok := cfg.get("agents"); !ok || pyEqual(v, "claude-only") {
		capture += "\n\nUse Claude as the agent here: other agents leave no Claude transcript, so their " +
			"sessions would be missing from the record."
	} else {
		capture += "\n\nOther agents may be used, but only Claude sessions are captured automatically. " +
			"For another agent's session, save what you can of it under `§/record/notes/`, and " +
			"capture the owner's intent from it verbatim with `imgr entry intent`."
	}
	capture += "\n\nWhen extracting intent from a forked or resumed session, the handed-over context at " +
		"the start shows up as messages but is already captured (marked `*`) or isn't the owner's " +
		"words: skip it."

	imported := ", and imported by CLAUDE.md"
	if sep {
		imported = ""
	}
	parts := []string{
		"# How this project keeps its record",
		"",
		"<!-- Generated from " + configShown + " by imgr kit render" + imported + ". Change the " +
			"config and re-render; edits made here are overwritten. -->",
		"",
		"Intent is recorded verbatim, projected into a current vision and plan, and corrected by what " +
			"the work teaches; every output traces back to the session that made it and the intent in force " +
			"at the time. `§/METHOD.md` explains why. Read `§/intent/vision.md` before any work.",
		"",
		"## First, check for `imgr`",
		"",
		withoutImgr,
		"",
		"## Layers and IDs",
		"",
		table,
		"",
		cite,
		"",
		"## Rules",
		"",
		strings.Join(numbered, "\n"),
		"",
		"## Branches and worktrees",
		"",
		"Work may happen in git worktrees (Claude Code's, Backplane's or your own) or on branches. The " +
			"record stays consistent like this:",
		"",
		strings.Join(branchLines, "\n"),
		"",
		"## Session capture",
		"",
		capture,
	}
	if pyTruthy(cfgVal(cfg, "backplane")) {
		parts = append(parts,
			"",
			"## Backplane",
			"",
			"- Threads run in worktrees under `.backplane/worktrees/`; their sessions are captured like any "+
				"other, into the one `§/record/`.",
			"- Don't name a remote `origin`: Backplane branches new threads from origin's default branch, "+
				"skipping local main.",
			"- Subthreads, and threads an agent launches, may run in the main checkout instead of a worktree. "+
				"Check `git worktree list` before relying on isolation.",
			"- Thread reports (`[Backplane] ...`) are not the owner's words; the extractor skips them. "+
				"Messages other threads send carry no marker: read before capturing.",
			"- Backplane doesn't see local landings: settle the thread there afterwards.",
		)
	}
	parts = append(parts, "", "## Identifiers", "",
		"Every entry's identifier is its prefix and four random characters, drawn by the tools above. "+
			"Requirements (R-) are written by hand in `§/plan/requirements.md`, a current-view document; "+
			"take each new one's identifier from `imgr entry id R`. Identifiers are stable: an entry "+
			"or requirement keeps its own for good. Entries from before random identifiers keep their "+
			"numbers (I-0001, R-001).",
		"", "## Where the project's setup came from", "",
		"The choices in `"+configShown+"` cite what set them under `\"sources\"`. The owner's answers "+
			"at onboarding are cited by session and message (the words are in the record), not captured "+
			"as intent: setting the project up isn't intent about the project. A change the owner asks "+
			"for later is judged like any other message: if it states intent about the product, it is captured and cited by its I- id; otherwise it is recorded as a decision and cited by its D- id: "+
			"`imgr kit cite <session-id> --msg <n> --keys <setting>` or edit the config by hand.")
	return strings.ReplaceAll(strings.Join(parts, "\n")+"\n", "§/", k.KitName+"/")
}

// withImport is CLAUDE.md's text importing the rules, replacing an older inlined section.
func (k *Kit) withImport(text string) string {
	if strings.Contains(text, beginMarker) && strings.Contains(text, endMarker) {
		pre, rest, _ := strings.Cut(text, beginMarker)
		_, post, _ := strings.Cut(rest, endMarker)
		rest = strings.TrimLeft(post, "\n")
		out := pyRStrip(pre) + "\n\n" + k.claudePointer()
		if pyStrip(rest) != "" {
			out += "\n" + rest
		}
		return out
	}
	for _, ln := range pySplitLines(text) {
		if pyStrip(ln) == k.importLine() {
			return text
		}
	}
	return pyRStrip(text) + "\n\n" + k.claudePointer()
}

// hookCommand is the command the capture hook for event runs: imgr capture-session, or
// nothing where imgr isn't installed (version.go).
func (k *Kit) hookCommand(event string) string { return hookCommandFor(event) }

// hookSettings are the settings files the capture hooks may be in, relative to the project folder.
func (k *Kit) hookSettings() []string {
	if k.Separate {
		return []string{".claude/settings.json", ".claude/settings.local.json"}
	}
	return []string{".claude/settings.json"}
}

type captureHook struct {
	event string
	h     *pyObj
}

// captureHooks are every capture_session.py hook in a settings object, by event.
func captureHooks(settings *pyObj) []captureHook {
	var out []captureHook
	hooks, _ := cfgVal(settings, "hooks").(*pyObj)
	for _, event := range hookEvents {
		groups, _ := cfgVal(hooks, event).([]any)
		for _, g := range groups {
			grp, _ := g.(*pyObj)
			hs, _ := cfgVal(grp, "hooks").([]any)
			for _, x := range hs {
				h, _ := x.(*pyObj)
				if h == nil {
					continue
				}
				if c, _ := cfgVal(h, "command").(string); isCaptureCommand(c) {
					out = append(out, captureHook{event, h})
				}
			}
		}
	}
	return out
}

// readSettings is a settings file as an object, or nil if it can't be read or isn't JSON.
func readSettings(path string) (*pyObj, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	v, err := pyLoads(data)
	if err != nil {
		return nil, false
	}
	o, _ := v.(*pyObj)
	return o, true
}

// hookTimeoutShort is h.get("timeout", 0) < SESSION_END_TIMEOUT.
func hookTimeoutShort(h *pyObj) bool {
	v, ok := h.get("timeout")
	if !ok {
		return true
	}
	f, isNum := pyNumber(v)
	if b, isBool := v.(bool); isBool {
		f, isNum = 0, true
		if b {
			f = 1
		}
	}
	return isNum && f < sessionEndTimeout
}

// claudeWant is CLAUDE.md's path, its text now (a heading alone if there is none) and the
// text importing the rules.
func (k *Kit) claudeWant(cfg *pyObj) (path, old, want string) {
	path = filepath.Join(k.Project, "CLAUDE.md")
	old = "# " + cfgOr(cfg, "project", "Project") + "\n"
	if data, err := os.ReadFile(path); err == nil {
		old = universal(data)
	}
	return path, old, k.withImport(old)
}

// settingsWant is a settings file's text with its capture hooks running imgr capture-session
// and the SessionEnd one given time to commit, and whether that changes any of them. A file
// that is missing or isn't JSON is left alone.
func (k *Kit) settingsWant(sp string) (string, bool) {
	settings, ok := readSettings(sp)
	if !ok {
		return "", false
	}
	fixed := 0
	for _, ch := range captureHooks(settings) {
		if cmd := k.hookCommand(ch.event); !pyEqual(ch.h.m["command"], cmd) {
			ch.h.set("command", cmd)
			fixed++
		}
		if ch.event == "SessionEnd" && hookTimeoutShort(ch.h) {
			ch.h.set("timeout", pyInt(fmt.Sprint(sessionEndTimeout)))
			fixed++
		}
	}
	if fixed == 0 {
		return "", false
	}
	return pyDumps(settings, true) + "\n", true
}

func writeText(path, text string) error {
	return os.WriteFile(path, []byte(text), 0o644)
}

// Render is imgr kit render: METHOD-RULES.md rendered, CLAUDE.md importing it, the capture
// hooks running imgr capture-session with time to commit at session end, the commit hook
// running imgr, and the config naming the version of the kit files (R-BY45, R-NWN9).
func (k *Kit) Render(dir string, out io.Writer) error {
	cfg, err := k.pyConfig(k.Repo)
	if err != nil {
		return failf("%s is not valid JSON: %v", k.shown(k.configName()), err)
	}
	changed := false
	rules := k.abs(k.rulesName())
	want := k.RenderRules(cfg)
	if have, err := os.ReadFile(rules); err != nil || universal(have) != want {
		if err := writeText(rules, want); err != nil {
			return err
		}
		fmt.Fprintf(out, "kit: %s rendered\n", k.shown(k.rulesName()))
		changed = true
	}
	if !k.Separate {
		path, old, n := k.claudeWant(cfg)
		if n != old {
			if err := writeText(path, n); err != nil {
				return err
			}
			fmt.Fprintf(out, "kit: CLAUDE.md now imports %s\n", k.shown(k.rulesName()))
			changed = true
		}
	}
	for _, rel := range k.hookSettings() {
		sp := filepath.Join(k.Project, filepath.FromSlash(rel))
		if text, fixed := k.settingsWant(sp); fixed {
			if err := writeText(sp, text); err != nil {
				return err
			}
			fmt.Fprintf(out, "kit: %s hooks now run imgr capture-session, with %ds to commit at session end\n", rel, sessionEndTimeout)
		}
	}
	if fixed, err := k.renderCommitHook(); err != nil {
		return err
	} else if fixed {
		fmt.Fprintf(out, "kit: %s now runs imgr kit commit-msg\n", k.shown(k.hookRel()))
		changed = true
	}
	if fixed, err := k.recordVersion(); err != nil {
		return err
	} else if fixed {
		fmt.Fprintf(out, "kit: %s now says its kit files are imgr's, version %d\n", k.shown(k.configName()), FilesVersion)
		changed = true
	}
	if changed {
		fmt.Fprintln(out, "kit: commit with imgr entry docs")
	} else {
		fmt.Fprintln(out, "kit: rules already current")
	}
	return nil
}
