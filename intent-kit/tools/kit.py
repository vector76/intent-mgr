#!/usr/bin/env python3
"""Keep this project's intent-kit setup honest.

  python intent-kit/tools/kit.py render    regenerate METHOD-RULES.md from intent-kit/config.json, and make
                                sure CLAUDE.md imports it
  python intent-kit/tools/kit.py check     verify the setup; exit 1 if anything is wrong
  python intent-kit/tools/kit.py cite <session-id> --msg N [N ...] --keys visibility,layers
                                record which of the owner's messages set those choices
  python intent-kit/tools/kit.py record [--remote URL]
                                set record/ up as its own git repo (on a fresh clone too), and
                                connect it to a private remote: an empty one gets the record
                                pushed to it, one that already holds the record is checked out
  python intent-kit/tools/kit.py whoami [--set NAME]
                                show (or set) the name this clone records sessions and intent under
  python intent-kit/tools/kit.py retention [--set DAYS]
                                show how long Claude Code keeps session transcripts on this machine,
                                or set it, in the user's own settings and only with their OK
  python intent-kit/tools/kit.py attribute NAME [--apply]
                                name NAME as the author of every intent entry on main that names
                                none; only when NAME says those words are all theirs
  python intent-kit/tools/kit.py uninstall [--apply]
                                take the kit out of this clone: CLAUDE.md's import line, the
                                capture hooks, core.hooksPath and the clone's name. The kit
                                folder (the project's intent, plan and record) is left as it is

METHOD-RULES.md is generated (intent-kit/METHOD-RULES.md): to change how the project is run, change intent-kit/config.json
(citing what asked for it under "sources"), re-render, and publish both with
`intent-kit/tools/entry.py docs`. CLAUDE.md stays the project's own; it holds one
`@intent-kit/METHOD-RULES.md` line, which Claude Code reads as an import.

The owner's onboarding answers are cited from the config (`cite`), not captured as
intent entries: setting the project up isn't intent about the project. Changes the
owner asks for later are captured as intent like anything else, and cited by entry id.

Managed by intent-kit.
"""
import argparse
import json
import os
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from kitlib import (CONFIG_NAME, DEFAULTS, KIT_NAME, MAIN, MIN_PYTHON, NAME_KEY, PROJECT, RECORD, REPO,  # noqa: E402
                    SEPARATE, TARGET, TOOLS_DIR, TOOLS_REL, checkout_of, current_branch, duplicate_ids,
                    duplicate_problem, git, kp,
                    transcript_dirs,
                    kinds, load_config, main_file_text, main_tree_files, my_name, python_version,
                    record_problem, removed_tool_mentions, REMOVED_TOOLS, set_my_name, suggested_name,
                    shown, with_trailer, yaml_str)

RULES_NAME = kp("METHOD-RULES.md")  # repo-relative
HOOK = kp("githooks/prepare-commit-msg")
HOOKS_PATH = kp("githooks")
GIT = f"git -C {KIT_NAME}" if SEPARATE else "git"  # git run from the project folder, in the kit's repository
IMPORT = "@" + shown(RULES_NAME)  # CLAUDE.md is in the project folder
# A separate kit's project rules: the code repository's CLAUDE.md isn't the kit's to edit (R-K2X9).
PROJECT_RULES = shown(kp("PROJECT-RULES.md"))
BEGIN = "<!-- intent-kit:begin -->"  # an older kit inlined the rules in CLAUDE.md between these
END = "<!-- intent-kit:end -->"
MANAGED = ["kitlib.py", "capture_session.py", "extract_human_messages.py", "entry.py",
           "sync.py", "land.py", "kit.py", "record_secrets.py"]
CLAUDE_POINTER = (
    "## How this project keeps its record\n\n"
    f"This project follows the intent-kit method. Everything the kit adds is in `{KIT_NAME}/`: "
    f"`{KIT_NAME}/METHOD.md` explains the method, and the working rules below are generated into "
    f"`{shown(RULES_NAME)}` from `{shown(CONFIG_NAME)}`. Project-specific rules belong in this file, not that one."
    "\n\n" + IMPORT + "\n")


def render_rules(cfg: dict) -> str:
    t = TOOLS_REL
    py = cfg.get("python") or "python"
    layers = cfg.get("layers", [])
    stances = cfg.get("stances", [])
    k = kinds(cfg)
    rows = [
        ("Intent (people's own words, verbatim, each naming its author)", "`§/intent/log/`", "I-K7QM",
         "append-only; a committed entry is never edited"),
        ("Vision (current view)", "`§/intent/vision.md`", "—", "rewritten to stay current"),
        ("Requirements", "`§/plan/requirements.md`", "R-K7QM", "current view only"),
        ("Decisions", "`§/plan/decisions/`", "D-K7QM", "a decision can be replaced by a new one"),
        ("Lessons (postmortems)", "`§/plan/lessons/`", "L-K7QM", "append-only"),
    ]
    if "research" in layers:
        rows.append(("Research (what's known outside this project)", "`§/research/`", "N-K7QM",
                     "a note can be corrected; cite sources"))
    if "concepts" in layers:
        rows.append(("Concepts (candidate designs, hypotheses)", "`§/concepts/`", "C-K7QM",
                     "revised in place; set aside, not deleted"))
    if "experiments" in layers:
        rows.append(("Experiments (builds, tests, calculations, models)", "`§/experiments/`", "E-K7QM",
                     "the record of a question and its answer"))
    if SEPARATE:
        # The code repository can't point to the record, so the record points to the code (R-9JK7).
        rows.append(("Code (each finished work item's commit in the code repository, and its branch)", "`§/code/`",
                     "work item (W-K7QM)", "one note per item, written by Intent Manager"))
    rows.append(("Raw sessions, candid notes", "`§/record/` (separate private git repo)", "session id",
                 "append-only"))
    table = "| Layer | Where | IDs | Mutability |\n|---|---|---|---|\n" + "\n".join(
        f"| {a} | {b} | {c} | {d} |" for a, b, c, d in rows)

    sources = "I-" + "".join(f"/{p}-" for p in (["E"] if "experiments" in layers else [])
                             + (["N"] if "research" in layers else []))
    cite = (f"Cite IDs wherever something is derived: requirements cite {sources} entries, "
            f"decisions cite {sources}/R-")
    cite += ", and experiments cite the question they answer." if "experiments" in layers else "."
    if SEPARATE:
        cite += (" They are cited inside the kit only: the code repository's code, comments, tests, docs and "
                 "commit messages cite none (see *The code repository carries no record* below).")

    rules = [
        "**Intent is people's own words, verbatim and append-only.** Never paraphrase, summarize or "
        f"rewrite them, and never edit an entry already in `§/intent/log/`. Capture new intent with `{py} {t}/extract_human_messages.py <session-id> "
        "--slug <name> --msg <n> [...]` (see `§/intent/README.md`); it commits the entry "
        + ("in the kit's own repository, on the branch it is on. " if SEPARATE else "on the branch you're in. ") +
        "Intent about how the project is run and recorded is intent too, and goes in the same log. "
        "**When someone states, refines or changes intent, capture it as soon as it's clear**, "
        "normally in the turn where it's said or settled, then "
        "update `§/intent/vision.md` (and `§/plan/requirements.md` if affected). Don't wait for the end "
        "of the session: there isn't one you'll see. When the discussion is done the person just stops "
        "replying, and whatever isn't captured by then is left behind. (A forked session also inherits "
        "what isn't captured yet, and could capture it a second time.) "
        "When a message answers your questions and can't be understood without them (\"1: yes, 2: no\"), "
        "add `--question \"<the question, quoted exactly>\"` for each question it depends on; the tool checks "
        "they're your words from that session and marks them as not intent. That's a judgment call, not a rule: "
        "if the words make sense on their own, add no question, and never add more than the words need. "
        "Answers given in the question dialog are listed as `[dialog]` and bring their questions with "
        "them; they're intent like any other answer. "
        "If the words hold something that looks like a secret, the tool commits nothing: tell the owner what "
        "kind (never the value) and ask whether to `--redact-secrets` or `--keep-secrets`. "
        "Verbatim means their literal words, not every character: a light edit that leaves the meaning "
        "alone is allowed when there's a reason for it. That covers redacting a private path or personal "
        "detail (a short marker in square brackets in its place) and cleaning up dictation slips, filler "
        "words and typos. Pass the edited words with `--edited-file <file> --edit-note \"<what was edited>\"`; "
        "the entry says it was edited, and the tool refuses a rewrite. If you can't tell whether an edit "
        "changes the meaning, don't make it. "
        "`--list` marks a message `[program?]` when a program probably sent it (a script's or another "
        "session's prompt, a session's opening brief): an entry holds only a person's own words, so capture "
        "one only if the person wrote it, with `--written-by-person`. It marks `[inherited]` a message copied "
        "from the session this one was forked from; capturing it cites that session. "
        "**Each time you capture, run `--list` again: every message not marked `*` that states, "
        "refines or changes intent needs an entry.** Count; don't trust the filter.",
        "**Current-view documents carry no history.** `§/intent/vision.md` and `§/plan/requirements.md` say "
        "only what is true now: no \"superseded\" or \"previously\" sections, no changelogs, no "
        "strike-throughs. Git is the history. Keep a short reason only where a point would otherwise "
        "look wrong (\"because E-0004 showed ...\").",
        "**Every entry says according to whom.** An intent entry's `author:` is the person who typed "
        "the words. A session is one person's (it can't be shared or handed over), and the extractor "
        "takes the author from it. Never record words as anyone else's. When someone relays another "
        "person's wishes (\"Alice wants X\"), capture it with `--on-behalf-of Alice`: it stays the "
        "speaker's entry, and it counts as the speaker's view of what that person wants, not as their "
        "intent, until they say it themselves. Agreeing is a new entry by the person who agrees. A "
        "decision says who agreed to it (`agreed_by:`), and a lesson who found the problem (`found_by:`). "
        "This isn't proof of identity; it's so people know whom to talk to.",
        "**Surface contradictions; don't resolve them silently.** If intent entries conflict, or a "
        "request conflicts with the vision, list it under *Open questions and tensions* in "
        "`§/intent/vision.md` and ask. Don't pick a side on your own. The vision and requirements are "
        "written as the consensus and name no one. Where people's intent differs, the open question "
        "names who holds each view, so they can talk it through; never decide between people.",
    ]
    if "wide-search" in stances:
        rules.append(
            "**Don't narrow the search early.** An example in the intent is an example. Don't turn one "
            "into a requirement or a decision without the owner saying so, and when presenting options, "
            "show the spread rather than converging on a favorite.")
    if "research" in layers:
        rules.append(
            "**Keep what's known apart from what's wanted.** Facts about the world go in `§/research/` with "
            "sources a reader can check. Mark anything unverified as such. Never invent citations. Intent "
            "is the owner's; research is the world's; don't blend them.")
    if "forward-plausibility" in stances:
        rules.append(
            "**Judge plausibility looking forward, not by consensus.** When a path was tried and "
            "abandoned, record *what blocked it* and whether that still holds with current tools. Name the "
            "enabling milestones that would open the path. \"Nobody has done it\" and \"it failed before\" "
            "are facts to note, not verdicts.")
    if "experiments" in layers:
        rules.append(
            "**Experiments close the loop.** Each experiment states its question (tied to a tension or "
            "requirement), what was done, the result, and what it changed. If it changed the intent, the "
            "owner confirms that and it becomes a new intent entry.")
    rule_home = (f"`{PROJECT_RULES}`, the kit's own file of project rules ({shown(RULES_NAME)} is generated "
                 "and would lose it, and the code repository's `CLAUDE.md` gets nothing of the kit's)" if SEPARATE else
                 f"CLAUDE.md ({shown(RULES_NAME)} is generated and would lose it)")
    rules.append(
        "**Read `§/plan/lessons/` before related work.** When a mistake is found, write an L- entry: what "
        "happened, which session and commit, root cause, how to avoid it. If the fix is a rule, add it to "
        f"{rule_home}.")
    if cfg.get("visibility") == "publishable":
        rules.append(
            "**Publishable.** " + ("The kit's repository" if SEPARATE else "This repository") + " is meant to be shareable. Keep personal details, account "
            "information, credentials and absolute paths under a home directory out of it. Anything too "
            "candid goes in the private record (`§/record/notes/`), with a neutral one-line pointer here.")
    else:
        rules.append(
            "**Confidential.** This repository is never published: no public remote, no sharing. When "
            "searching the web or using outside services, ask generic questions about the subject, and "
            "never describe the project's concept, design or goals in a query or request.")
    if SEPARATE:
        rules.append(
            "**The record is private and separate.** `§/record/` is its own git repository, ignored by the "
            "kit's. It holds raw transcripts (system prompts, file contents, personal details). Never copy its "
            "raw content into the kit's repository or the code repository, never add it to either, and never "
            "push it anywhere the owner hasn't set up. It may have its own private remote.")
        rules.append(
            f"**The code repository carries no record.** `{KIT_NAME}/` is its own repository inside the "
            "project folder, and the project's repository (the code) ignores it through "
            "`.git/info/exclude`. Read the kit for what is wanted, but put no references to intent, "
            "requirements, decisions, lessons or work items (no I-, R-, D-, L- or W- identifiers) into the "
            "code repository's code, comments, tests or docs. Its commits describe the change in plain "
            "words, with no identifiers and no `Session:` line, and it gets no commit hook. Change none of "
            "its tracked files to make room for the kit, and add nothing about the kit to it: no edit to its "
            "`CLAUDE.md`, no `CLAUDE.local.md`.")
    else:
        rules.append(
            "**The record is private and separate.** `§/record/` is its own git repository, ignored by this "
            "one. It holds raw transcripts (system prompts, file contents, personal details). Never copy its "
            "raw content into this repo, never add it to this repo, and never push it anywhere the owner "
            "hasn't set up. It may have its own private remote.")
    numbered = "\n".join(f"{i}. {r}" for i, r in enumerate(rules, 1))

    entry_kinds = [n for n in k if n != "intent"]
    names = {"decision": "decisions", "lesson": "lessons", "research": "research notes",
             "concept": "concepts", "experiment": "experiments"}
    kind_list = ", ".join(names[n] for n in entry_kinds)
    land = ("rebases it onto main and fast-forwards main, never a merge commit"
            if cfg.get("landing", "linear") == "linear" else "merges it into main with a merge commit")
    push = " Then it pushes main to every remote." if cfg.get("push_on_land", True) else ""
    if SEPARATE:
        first = (
            "**The kit's repository keeps its own history.** The code repository's branches carry only "
            "code: nothing of the record travels or lands with them. `extract_human_messages.py` "
            "commits an intent entry in the kit's repository, on the branch it is on, and "
            f"`{py} {t}/entry.py <kind> --slug <name> --file <draft.md>` does the same "
            f"for {kind_list} (kinds: {', '.join(entry_kinds)}). Write the draft outside tracked files (a "
            "temp or scratch folder) with `{ID}` where the identifier goes. After editing "
            f"`§/intent/vision.md`, anything under `§/plan/`, `{PROJECT_RULES}`, `{shown(CONFIG_NAME)}` or "
            f"`{shown(RULES_NAME)}`, commit them with `{py} {t}/entry.py docs -m \"<what changed>\"`. It commits "
            "in the kit's repository, never in the code repository.")
    else:
        first = (
        "**A change is its intent, its spec and its code, landed together.** Everything the record "
        "keeps travels with your branch. `extract_human_messages.py` commits an intent entry on the "
        f"branch you're in, and `{py} {t}/entry.py <kind> --slug <name> --file <draft.md>` does the same "
        f"for {kind_list} (kinds: {', '.join(entry_kinds)}). Write the draft outside tracked files (a "
        "temp or scratch folder) with `{ID}` where the identifier goes. After editing "
        f"`§/intent/vision.md`, anything under `§/plan/`, `CLAUDE.md`, `{shown(CONFIG_NAME)}` or `{shown(RULES_NAME)}`, "
        f"commit them with `{py} {t}/entry.py docs -m \"<what changed>\"`. All of it reaches main when "
        "the branch lands. A branch that never lands takes its intent with it; the words stay in the record.")
    branches = [
        first,
        "**Identifiers are random, not sequential:** a prefix and four characters (I-K7QM). Never make one "
        f"up: the tools draw them, and `{py} {t}/entry.py id R` gives one for a requirement written by hand. "
        "Each is checked against every branch that can be seen. If landing, syncing or `kit.py check` "
        "reports an identifier used twice, stop and tell the owner: a person decides which entry keeps it, "
        "gives the other a new one and fixes its citations. Never renumber anything automatically. Older "
        "entries keep their numbers.",
        "**Landing" + (" the kit's branches" if SEPARATE else "") + f":** `{py} {t}/land.py [branch]` {land}.{push} Land when the owner asks. It checks the "
        "combined result for identifiers used twice before it changes anything.",
        f"At the start of a session in a worktree or on a branch other than main, run `{py} {t}/sync.py` "
        "to bring it up to date. On a conflict it changes nothing; tell the owner. Two branches that both "
        "changed the vision or plan may conflict there. That's where their intent is reconciled: show the "
        "owner rather than picking a side.",
        "Before relying on a worktree's isolation, check `git worktree list`. In a checkout another agent "
        "may also be using, commit only your own paths (`git commit -- <paths>`), never `git commit -a` "
        "or `git add -A`.",
    ]
    branch_text = "\n".join(f"- {b}" for b in branches)

    trailer = ("The kit's commits get" if SEPARATE else "Commits here get") + (
        " a `Session: <id>` trailer from `§/githooks/prepare-commit-msg` (enabled by "
        f"`{GIT} config core.hooksPath {HOOKS_PATH}`), linking each commit to the session that made it; "
        "don't remove it. ")
    if SEPARATE:
        trailer += "The code repository's commits get none: set no commit hook there. "
    hook_file = ".claude/settings.local.json" if SEPARATE else ".claude/settings.json"
    capture = (
        f"Hooks in `{hook_file}` run `{t}/capture_session.py`. It copies each session's "
        "transcript into `§/record/sessions/` (worktree sessions included) and commits the record repo at "
        f"session start, every {cfg.get('record_commit_every', 10)} turns and at session end. Sweep by "
        f"hand with `{py} {t}/capture_session.py --all --commit`. " + trailer +
        "If the session start says this clone doesn't know who is working in it, ask the person what to "
        f"call them before other work, suggest the name it offers, and run `{py} {t}/kit.py whoami --set "
        "\"<name>\"` with the name they give. "
        f"`{py} {t}/kit.py check` verifies the whole setup. If the session start says the session is NOT "
        f"being recorded, tell the owner. On a fresh clone the fix is usually `{GIT} config core.hooksPath "
        f"{HOOKS_PATH}` and `{py} {t}/kit.py record --remote <the record's private url>`."
        "\n\n**How long Claude Code keeps sessions.** Claude Code deletes its own copy of a session's "
        f"transcript after `{RETENTION_KEY}` days, 30 unless the user's settings say otherwise, and a deleted "
        "session can't be resumed. Its cleanup covers every project on the machine, so the value belongs in the "
        "user's own settings and nowhere else: **never set it in this project's `.claude/settings.json` or "
        "`.claude/settings.local.json`**, not even to a high number. "
        f"If `{py} {t}/kit.py check` notes that it's unset or short, tell the owner why it matters and, with "
        f"their OK, run `{py} {t}/kit.py retention --set {RETENTION_LONG}`."
        "\n\n**Secrets in the record.** Transcripts keep whatever passed through a session, keys and "
        "passwords included. The hooks scan new text for likely secrets. If the session start says the "
        "record holds some, tell the owner, show them the masked list "
        f"(`{py} {t}/record_secrets.py`), and suggest revoking any real one. Scrubbing rewrites the "
        f"record's history (`{py} {t}/record_secrets.py scrub <id>`), so do it only when the owner asks. "
        "Never print, repeat or search for a secret's full text: it would land in this session's "
        "transcript too.")
    if cfg.get("agents", "claude-only") == "claude-only":
        capture += ("\n\nUse Claude as the agent here: other agents leave no Claude transcript, so their "
                    "sessions would be missing from the record.")
    else:
        capture += ("\n\nOther agents may be used, but only Claude sessions are captured automatically. "
                    "For another agent's session, save what you can of it under `§/record/notes/`, and "
                    f"capture the owner's intent from it verbatim with `{t}/entry.py intent`.")
    capture += ("\n\nWhen extracting intent from a forked or resumed session, the handed-over context at "
                "the start shows up as messages but is already captured (marked `*`) or isn't the owner's "
                "words: skip it.")

    parts = [
        "# How this project keeps its record",
        "",
        f"<!-- Generated from {shown(CONFIG_NAME)} by {t}/kit.py render"
        + ("" if SEPARATE else ", and imported by CLAUDE.md") + ". Change the "
        "config and re-render; edits made here are overwritten. -->",
        "",
        "Intent is recorded verbatim, projected into a current vision and plan, and corrected by what "
        "the work teaches; every output traces back to the session that made it and the intent in force "
        "at the time. `§/METHOD.md` explains why. Read `§/intent/vision.md` before any work.",
        "",
        "## Layers and IDs",
        "",
        table,
        "",
        cite,
        "",
        "## Rules",
        "",
        numbered,
        "",
        "## Branches and worktrees",
        "",
        "Work may happen in git worktrees (Claude Code's, Backplane's or your own) or on branches. The "
        "record stays consistent like this:",
        "",
        branch_text,
        "",
        "## Session capture",
        "",
        capture,
    ]
    if cfg.get("backplane"):
        parts += [
            "",
            "## Backplane",
            "",
            "- Threads run in worktrees under `.backplane/worktrees/`; their sessions are captured like any "
            "other, into the one `§/record/`.",
            "- Don't name a remote `origin`: Backplane branches new threads from origin's default branch, "
            "skipping local main.",
            "- Subthreads, and threads an agent launches, may run in the main checkout instead of a worktree. "
            "Check `git worktree list` before relying on isolation.",
            "- Thread reports (`[Backplane] ...`) are not the owner's words; the extractor skips them. "
            "Messages other threads send carry no marker: read before capturing.",
            "- Backplane doesn't see local landings: settle the thread there afterwards.",
        ]
    parts += ["", "## Identifiers", "",
              "Every entry's identifier is its prefix and four random characters, drawn by the tools above. "
              "Requirements (R-) are written by hand in `§/plan/requirements.md`, a current-view document; "
              f"take each new one's identifier from `{py} {t}/entry.py id R`. Identifiers are stable: an entry "
              "or requirement keeps its own for good. Entries from before random identifiers keep their "
              "numbers (I-0001, R-001).",
              "", "## Where the project's setup came from", "",
              f"The choices in `{shown(CONFIG_NAME)}` cite what set them under `\"sources\"`. The owner's answers "
              "at onboarding are cited by session and message (the words are in the record), not captured "
              "as intent: setting the project up isn't intent about the project. A change the owner asks "
              "for later is captured as intent like anything else, then cited by its I- id: "
              f"`{py} {t}/kit.py cite <session-id> --msg <n> --keys <setting>` or edit the config by hand."]
    return ("\n".join(parts) + "\n").replace("§/", KIT_NAME + "/")


def with_import(text: str) -> str:
    """CLAUDE.md text that imports the rules, replacing an older inlined section if present."""
    if BEGIN in text and END in text:
        pre, rest = text.split(BEGIN, 1)
        post = rest.split(END, 1)[1]
        rest = post.lstrip("\n")
        return pre.rstrip() + "\n\n" + CLAUDE_POINTER + ("\n" + rest if rest.strip() else "")
    if any(line.strip() == IMPORT for line in text.splitlines()):
        return text
    return text.rstrip() + "\n\n" + CLAUDE_POINTER


HOOK_EVENTS = ("SessionStart", "Stop", "SessionEnd")
SESSION_END_TIMEOUT = 30  # seconds; Claude Code gives SessionEnd hooks 1.5 s unless told otherwise


def hook_command(cfg: dict) -> str:
    py = cfg.get("python") or "python"
    if " " in py and Path(py).is_file():
        py = f'"{py}"'
    return f'{py} "$CLAUDE_PROJECT_DIR/{TOOLS_REL}/capture_session.py"'


def capture_hooks(settings: dict):
    """Every capture_session.py hook entry in a settings.json object, by event."""
    for event in HOOK_EVENTS:
        for grp in settings.get("hooks", {}).get(event, []):
            for h in grp.get("hooks", []):
                if "capture_session.py" in h.get("command", ""):
                    yield event, h


# The settings files the capture hooks may be in. With a separate kit, also the project's
# untracked .claude/settings.local.json, so the hooks needn't change a file the project's
# repository tracks.
HOOK_SETTINGS = (".claude/settings.json", *([".claude/settings.local.json"] if SEPARATE else []))


def project_dir(root: Path) -> Path:
    """The project folder (CLAUDE.md, .claude/) for the kit checkout root: the same folder
    unless the kit is its own repository inside the project folder."""
    return PROJECT if SEPARATE and Path(root).resolve() == REPO else Path(root)


def render(root: Path = REPO) -> bool:
    cfg = load_config(root)
    changed = False
    rules = root / RULES_NAME
    new_rules = render_rules(cfg)
    if not rules.is_file() or rules.read_text(encoding="utf-8") != new_rules:
        rules.write_text(new_rules, encoding="utf-8", newline="\n")
        print(f"kit: {shown(RULES_NAME)} rendered")
        changed = True
    if not SEPARATE:  # a separate kit adds nothing to the project's CLAUDE.md (R-K2X9)
        path = project_dir(root) / "CLAUDE.md"
        old = path.read_text(encoding="utf-8") if path.is_file() else f"# {cfg.get('project') or 'Project'}\n"
        new = with_import(old)
        if new != old:
            path.write_text(new, encoding="utf-8", newline="\n")
            print(f"kit: CLAUDE.md now imports {shown(RULES_NAME)}")
            changed = True
    for rel in HOOK_SETTINGS:
        sp = project_dir(root) / rel
        try:
            settings = json.loads(sp.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue
        want, fixed = hook_command(cfg), 0
        for event, h in capture_hooks(settings):
            if h.get("command") != want:
                h["command"], fixed = want, fixed + 1
            if event == "SessionEnd" and h.get("timeout", 0) < SESSION_END_TIMEOUT:
                h["timeout"], fixed = SESSION_END_TIMEOUT, fixed + 1
        if fixed:
            sp.write_text(json.dumps(settings, indent=2) + "\n", encoding="utf-8", newline="\n")
            print(f"kit: {rel} hooks now run {want}, with {SESSION_END_TIMEOUT}s to commit at "
                  "session end")
    print(f"kit: commit with {TOOLS_REL}/entry.py docs" if changed else "kit: rules already current")
    return changed


def cite(session: str, msgs: list[int], keys: list[str], root: Path = REPO):
    """Record, under "sources", the owner's messages that set these config keys."""
    from extract_human_messages import human_messages, resolve
    found = human_messages(resolve(session))
    if any(n < 1 or n > len(found) for n in msgs):
        sys.exit(f"kit: --msg numbers run from 1 to {len(found)}; see extract_human_messages.py --list")
    unknown = [k for k in keys if k not in DEFAULTS or k in ("sources", "kit_version")]
    if unknown:
        sys.exit(f"kit: not config settings: {', '.join(unknown)}")
    path = root / CONFIG_NAME
    data = json.loads(path.read_text(encoding="utf-8"))
    sources = data.setdefault("sources", {})
    refs = [{"session": found[n - 1][1], "message": found[n - 1][0]} for n in msgs]
    for k in keys:
        have = sources.setdefault(k, [])
        have += [r for r in refs if r not in have]
    path.write_text(json.dumps(data, indent=2) + "\n", encoding="utf-8", newline="\n")
    print(f"kit: cited {len(refs)} message(s) for {', '.join(keys)} in {shown(CONFIG_NAME)} "
          f"(commit with {TOOLS_REL}/entry.py docs)")


RECORD_README = """# Record (private)

The raw session transcripts of {project}, copied here by the project's
`capture_session.py` hooks, and candid notes (`notes/`). This is its own git repository,
deliberately kept out of the project repository: transcripts hold system prompts, file
contents, tool output and personal details.

Never publish it. It may have a private remote of its own, for backup or so that
several people can push and pull the record. Session files are named by their unique
session id, so merging records from several machines doesn't conflict.
"""


RECORD_ATTRIBUTES = """# Lists that every machine appends to. Merging two records keeps the lines from both
# sides instead of stopping on a conflict (the tools ignore repeated lines).
transcript-dirs.txt merge=union
redactions.txt merge=union
secrets-ignored.txt merge=union
"""


def record_attributes_missing() -> bool:
    try:
        have = (RECORD / ".gitattributes").read_text(encoding="utf-8")
    except OSError:
        return True
    return "transcript-dirs.txt merge=union" not in have


def setup_record(remote: str | None = None) -> int:
    """Make record/ its own git repo if it isn't, and connect it to a private remote."""
    p = record_problem(need_repo=False)
    if p:
        sys.exit(f"kit: FAILED: {p}; record/ was left as it is")
    quiet = {**os.environ, "GIT_TERMINAL_PROMPT": "0"}  # fail rather than wait for a password
    RECORD.mkdir(parents=True, exist_ok=True)
    if not (RECORD / ".git").exists():
        git("init", "-q", "-b", "main", cwd=RECORD, check=True)
        print("kit: record/ is now its own git repository")
    remote_branch = None
    if remote:
        have = git("remote", "get-url", "origin", cwd=RECORD)
        if have.returncode == 0 and have.stdout.strip() != remote:
            sys.exit(f"kit: FAILED: record/ already has a remote 'origin' ({have.stdout.strip()}); "
                     "change it with git -C record remote set-url origin <url>")
        if have.returncode != 0:
            git("remote", "add", "origin", remote, cwd=RECORD, check=True)
        f = git("fetch", "-q", "origin", cwd=RECORD, env=quiet)
        if f.returncode != 0:
            sys.exit(f"kit: FAILED: can't fetch the record's remote {remote}:\n{f.stderr.strip()}")
        heads = git("for-each-ref", "--format=%(refname:lstrip=3)", "refs/remotes/origin", cwd=RECORD).stdout.split()
        heads = [h for h in heads if h != "HEAD"]
        remote_branch = "main" if "main" in heads else (heads[0] if heads else None)
    has_commits = git("rev-parse", "-q", "--verify", "HEAD", cwd=RECORD).returncode == 0
    if remote_branch and not has_commits:
        r = git("checkout", "-q", "-B", remote_branch, "--track", f"origin/{remote_branch}", cwd=RECORD)
        if r.returncode != 0:
            sys.exit(f"kit: FAILED: can't check out the record from {remote}:\n{r.stderr.strip()}\n"
                     "Files already in record/ are in the way; move them aside and run this again.")
        print(f"kit: record/ checked out from {remote}")
        has_commits = True
    elif remote_branch and git("merge-base", "HEAD", f"origin/{remote_branch}", cwd=RECORD).returncode != 0:
        print(f"kit: record/ and {remote} both hold a record, with unrelated histories. Nothing was merged; "
              f"to combine them: git -C record pull --allow-unrelated-histories origin {remote_branch}")
    (RECORD / "sessions").mkdir(exist_ok=True)
    (RECORD / "notes").mkdir(exist_ok=True)
    if record_attributes_missing():
        attrs = RECORD / ".gitattributes"
        old = attrs.read_text(encoding="utf-8") if attrs.is_file() else ""
        attrs.write_text((old.rstrip() + "\n\n" if old.strip() else "") + RECORD_ATTRIBUTES,
                         encoding="utf-8", newline="\n")
    readme = RECORD / "README.md"
    if not readme.exists():
        project = load_config().get("project") or MAIN.name
        readme.write_text(RECORD_README.format(project=project), encoding="utf-8", newline="\n")
    git("add", "-A", cwd=RECORD)
    if git("diff", "--cached", "--quiet", cwd=RECORD).returncode != 0:
        git("commit", "-q", "-m", "Set up the record" if has_commits else "Start the private record",
            cwd=RECORD, check=True)
    if remote and not remote_branch:  # an empty remote: give it the record and track it
        branch = git("symbolic-ref", "--short", "HEAD", cwd=RECORD).stdout.strip() or "main"
        r = git("push", "-q", "-u", "origin", branch, cwd=RECORD, env=quiet)
        if r.returncode != 0:
            print(f"kit: PROBLEM: couldn't push the record to {remote}:\n{r.stderr.strip()}")
            return 1
        print(f"kit: record/ pushed to {remote} and tracks it")
    elif remote:
        print("kit: record/ tracks its remote; push and pull it like any repo (git -C record push)")
    return 0


def whoami(name: str | None) -> int:
    if name is not None:
        if not name.strip() or "\n" in name:
            sys.exit("kit: a name is one line of text")
        set_my_name(name)
        print(f"kit: sessions and intent in this clone are now recorded as {name.strip()}'s "
              "(kept in its git config; not committed)")
        return 0
    have = my_name()
    if have:
        print(f"kit: this clone records sessions and intent as {have}'s")
        return 0
    guess = suggested_name()
    print("kit: this clone doesn't know who works in it. Ask them what to call them"
          + (f" (suggest {guess!r})" if guess else "") + f', then: python {TOOLS_REL}/kit.py whoami --set "<name>"')
    return 1


LOG = kp("intent/log")


RETENTION_KEY = "cleanupPeriodDays"  # Claude Code's setting: days it keeps transcripts before deleting them
RETENTION_DEFAULT = 30               # Claude Code's own default
RETENTION_LONG = 9999                # what the kit suggests
RETENTION_SHORT = 3650               # under ten years is reported as short
PROJECT_SETTINGS = (".claude/settings.json", ".claude/settings.local.json")


def user_settings_path() -> Path:
    return Path.home() / ".claude" / "settings.json"


def retention_in(path: Path):
    """The retention period a settings file sets: a number, None if it sets none, or the
    string "unreadable" if the file isn't valid JSON."""
    if not path.is_file():
        return None
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return "unreadable"
    v = data.get(RETENTION_KEY) if isinstance(data, dict) else None
    return v if isinstance(v, (int, float)) and not isinstance(v, bool) else None


def retention_in_project(root: Path = REPO) -> list[str]:
    """Project settings files that set the retention period. None should: Claude Code's
    cleanup covers every project on the machine, with the value of whichever session runs
    it, and project settings override the user's. So a value here doesn't protect this
    project, and it teaches that the value is a per-project matter; a low one in any project
    deletes the old sessions of all of them."""
    return [rel for rel in PROJECT_SETTINGS if retention_in(project_dir(root) / rel) not in (None, "unreadable")]


RETENTION_WHY = ("Sessions are meant to be kept for a long time, to learn from later, and a session Claude Code "
                 "has deleted can't be resumed. The record keeps its own copy of each captured session either way.")


def retention_note() -> str | None:
    """What to tell the owner about how long Claude Code keeps sessions here, if anything."""
    days = retention_in(user_settings_path())
    how = f'python {TOOLS_REL}/kit.py retention --set {RETENTION_LONG}'
    if days == "unreadable":
        return f"{user_settings_path()} isn't valid JSON, so how long Claude Code keeps sessions can't be read"
    if days is None:
        return (f"Claude Code deletes session transcripts after {RETENTION_DEFAULT} days unless told otherwise, and "
                f"the user's settings don't say. {RETENTION_WHY} Tell the owner, and with their OK: {how}")
    if days < RETENTION_SHORT:
        return (f"Claude Code deletes session transcripts after {days:g} days here ({RETENTION_KEY} in the user's "
                f"settings). {RETENTION_WHY} Tell the owner, and with their OK: {how}")
    return None


def retention(days: int | None) -> int:
    path = user_settings_path()
    now = retention_in(path)
    if days is None:
        if now == "unreadable":
            print(f"kit: {path} isn't valid JSON")
            return 1
        print(f"kit: Claude Code keeps session transcripts on this machine for "
              + (f"{now:g} days ({RETENTION_KEY} in {path})" if now is not None else
                 f"{RETENTION_DEFAULT} days, its default: {path} doesn't set {RETENTION_KEY}"))
        for rel in retention_in_project():
            print(f"kit: {rel} sets {RETENTION_KEY} too. Take it out: the cleanup covers every project on the "
                  "machine, so the value belongs in the user's settings only")
        if now is None or now < RETENTION_SHORT:
            print(f"kit: {RETENTION_WHY} With the owner's OK: python {TOOLS_REL}/kit.py retention --set {RETENTION_LONG}")
        return 0
    if days < 1:
        print("kit: FAILED: Claude Code accepts 1 day or more")
        return 1
    if now == "unreadable":
        print(f"kit: FAILED: {path} isn't valid JSON, so it wasn't changed. Fix it, or set {RETENTION_KEY} by hand")
        return 1
    data = json.loads(path.read_text(encoding="utf-8")) if path.is_file() else {}
    if not isinstance(data, dict):
        print(f"kit: FAILED: {path} doesn't hold a settings object, so it wasn't changed")
        return 1
    data[RETENTION_KEY] = days
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8", newline="\n")
    print(f"kit: Claude Code now keeps session transcripts on this machine for {days} days ({RETENTION_KEY} in "
          f"{path}; it was {'unset' if now is None else f'{now:g}'}). This is the user's own setting and applies "
          "to every project here")
    return 0


def unattributed_entries() -> list[str]:
    """Intent entries on main whose front matter names no author."""
    out = []
    for rel in main_tree_files(LOG):
        if not rel.endswith(".md"):
            continue
        m = re.match(r"---\n(.*?)\n---\n", main_file_text(rel), re.S)
        if m and not re.search(r"(?m)^author:\s*\S", m.group(1)):
            out.append(rel)
    return out


def attribute(name: str, apply: bool) -> int:
    """Add `author: NAME` to the front matter of every intent entry on main that names no author.
    It changes no one's words, but it does touch the append-only log, so it's for one case: the
    entries predate authorship and NAME says they're all theirs."""
    name = name.strip()
    if not name or "\n" in name:
        sys.exit("kit: a name is one line of text")
    todo = unattributed_entries()
    if not todo:
        print("kit: every intent entry on main names its author")
        return 0
    wt = checkout_of(TARGET)
    print(f"kit: {len(todo)} intent entr{'y' if len(todo) == 1 else 'ies'} on {TARGET} name no author:")
    for rel in todo:
        print(f"  {rel}")
    if not apply:
        print(f"kit: run again with --apply to name {name} as the author of all of them. Do that only if "
              f"{name} says those words are all theirs.")
        return 0
    if not wt:
        sys.exit(f"kit: FAILED: check {TARGET} out somewhere first; nothing was changed")
    dirty = git("status", "--porcelain", "--", *todo, cwd=wt).stdout.strip()
    if dirty:
        sys.exit(f"kit: FAILED: {wt} has uncommitted changes to these entries; nothing was changed")
    line = f"author: {yaml_str(name)}"
    for rel in todo:
        path = wt / rel
        text = path.read_text(encoding="utf-8")
        head, rest = text.split("\n---\n", 1)
        lines = head.split("\n")
        at = next((i for i, ln in enumerate(lines) if ln.startswith("captured_from:")),
                  next((i for i, ln in enumerate(lines) if ln.startswith("id:")), 0))
        lines.insert(at + 1, line)
        path.write_text("\n".join(lines) + "\n---\n" + rest, encoding="utf-8", newline="\n")
    git("add", "--", *todo, cwd=wt, check=True)
    msg = with_trailer(f"Attribute {len(todo)} earlier intent entries to {name}\n\n"
                       "Only the author: line was added; the words are unchanged.")
    git("commit", "-q", "-F", "-", "--", *todo, cwd=wt, input=msg, check=True)
    print(f"kit: named {name} as the author of {len(todo)} entr{'y' if len(todo) == 1 else 'ies'}, "
          f"committed on {TARGET}")
    return 0


def transcript_problem(latest: int = 5) -> str | None:
    """None unless Claude Code's transcripts seem to have changed format: the latest few hold
    no typed message the extractor can read, with its time and session. The format isn't
    documented, and a change would make intent go missing silently."""
    import extract_human_messages as ex
    files = []
    for d in transcript_dirs():
        for p in d.glob("*.jsonl"):
            try:
                if p.stat().st_size:
                    files.append((p.stat().st_mtime, p))
            except OSError:
                pass
    files = [p for _, p in sorted(files, reverse=True)[:latest]]
    if not files:
        return None
    for p in files:
        msgs = ex.human_messages(p)
        if msgs and all(ts and sid for ts, sid, _ in msgs):
            return None
    return (f"none of this project's latest Claude Code transcripts ({len(files)} checked) yields a typed "
            "message with its time and session, so intent can't be extracted. Claude Code may have changed its transcript "
            f"format (it isn't documented): compare one with {TOOLS_REL}/extract_human_messages.py, and look "
            "for a kit upgrade")


def changed_entries(root: Path = REPO) -> list[str]:
    """The committed intent entries whose content (at HEAD) differs from the content of the
    commit that first added them, each with that commit. An entry is never edited, so one
    listed was changed by accident or on purpose; a person looks at which."""
    if git("rev-parse", "--verify", "-q", "HEAD", cwd=root).returncode != 0:
        return []
    r = git("log", "--diff-filter=A", "--no-renames", "--relative", "--format=%x00%H", "--name-only",
            "--", LOG, cwd=root)
    if r.returncode != 0:
        return []
    SEP, TAB = chr(0), chr(9)  # %x00 starts each commit; ls-tree puts a tab before the name
    first = {}  # entry -> the commit that first added it (git log lists the newest first)
    for chunk in r.stdout.split(SEP)[1:]:
        lines = chunk.strip().splitlines()
        for name in lines[1:]:
            if name.strip().endswith(".md"):
                first[name.strip()] = lines[0].strip()
    now = {}
    for line in git("ls-tree", "-r", "HEAD", "--", LOG, cwd=root).stdout.splitlines():
        meta, _, name = line.partition(TAB)
        if name.endswith(".md") and len(meta.split()) == 3:
            now[name] = meta.split()[2]
    names = sorted(n for n in now if n in first)
    if not names:
        return []
    blobs = git("rev-parse", *[f"{first[n]}:./{n}" for n in names], cwd=root).stdout.split()
    if len(blobs) != len(names):
        return []
    return [f"{n} (first added in {first[n][:10]})" for n, b in zip(names, blobs) if b != now[n]]


def check(root: Path = REPO) -> list[str]:
    problems, notes = [], []
    cfg_path = root / CONFIG_NAME
    if not cfg_path.is_file():
        return [f"no {shown(CONFIG_NAME)}: this project isn't set up (run the kit's bootstrap.py)"]
    try:
        cfg = json.loads(cfg_path.read_text(encoding="utf-8"))
    except json.JSONDecodeError as e:
        return [f"{shown(CONFIG_NAME)} is not valid JSON: {e}"]
    cfg = load_config(root)
    t = TOOLS_REL

    p = record_problem()
    if p:
        problems.append(p)
    elif record_attributes_missing():
        problems.append(f"{shown(kp('record'))}/ has no .gitattributes telling git to merge transcript-dirs.txt by "
                        "keeping both sides, so pulling another machine's record can conflict "
                        f"(python {t}/kit.py record adds it)")
    p = transcript_problem()
    if p:
        problems.append(p)
    py = cfg.get("python") or "python"
    v = python_version(py)
    if v is None:
        problems.append(f"{py!r}, the Python command in {shown(CONFIG_NAME)}, doesn't run here, so the hooks "
                        "record nothing. Set \"python\" to one that does (python3, python, py -3 or a "
                        f"full path) and run python {t}/kit.py render")
    elif v < MIN_PYTHON:
        problems.append(f"{py!r} is Python {v[0]}.{v[1]}; the tools need {MIN_PYTHON[0]}.{MIN_PYTHON[1]} or later")
    if git("config", "core.hooksPath", cwd=root).stdout.strip() != HOOKS_PATH:
        problems.append(f"core.hooksPath is not {HOOKS_PATH}, so commits get no Session: trailer "
                        f"({GIT} config core.hooksPath {HOOKS_PATH})")
    if not (root / HOOK).is_file():
        problems.append(f"{shown(HOOK)} is missing")
    mode = git("ls-files", "-s", "--", HOOK, cwd=root).stdout.split()
    if mode and mode[0] != "100755":
        problems.append(f"{shown(HOOK)} is tracked as not executable, so git on macOS and Linux "
                        "skips it and commits there get no Session: trailer "
                        f"({GIT} update-index --chmod=+x {HOOK}, then commit)")
    for name in MANAGED:
        if not (root / TOOLS_DIR / name).is_file():
            problems.append(f"{t}/{name} is missing")
    found = []
    for rel in HOOK_SETTINGS:
        try:
            settings = json.loads((project_dir(root) / rel).read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue
        found += capture_hooks({"hooks": settings.get("hooks", {})})
    where = " or ".join(HOOK_SETTINGS)
    for event in HOOK_EVENTS:
        if not any(e == event for e, _ in found):
            problems.append(f"{where} has no {event} hook running capture_session.py")
    if any(h.get("command") != hook_command(cfg) for _, h in found):
        problems.append(f"{where} hooks don't run {hook_command(cfg)} (python {t}/kit.py render)")
    if any(e == "SessionEnd" and h.get("timeout", 0) < SESSION_END_TIMEOUT for e, h in found):
        problems.append(f"the SessionEnd hook has Claude Code's default 1.5 s, too little to commit the record "
                        f"(python {t}/kit.py render sets {SESSION_END_TIMEOUT} s)")
    claude = project_dir(root) / "CLAUDE.md"
    text = claude.read_text(encoding="utf-8") if claude.is_file() else ""
    if not SEPARATE and with_import(text) != text:  # a separate kit adds nothing to it (R-K2X9)
        problems.append(f"CLAUDE.md doesn't import {shown(RULES_NAME)} (python {t}/kit.py render)")
    rules = root / RULES_NAME
    if not rules.is_file():
        problems.append(f"{shown(RULES_NAME)} is missing (python {t}/kit.py render)")
    elif rules.read_text(encoding="utf-8") != render_rules(cfg):
        problems.append(f"{shown(RULES_NAME)} is stale or was edited by hand (python {t}/kit.py render)")
    if not (root / kp("METHOD.md")).is_file():
        problems.append(f"{shown(kp('METHOD.md'))} is missing (the kit's bootstrap.py upgrade restores it)")
    for rel, tools in removed_tool_mentions(root).items():
        problems.append(f"{rel} still names " + ", ".join(f"{n} (replaced by {REMOVED_TOOLS[n]})" for n in tools)
                        + ", which the kit no longer has: agents following it will fail. Update it; the kit's "
                        "starter file of the same name shows the current wording")
    for rel in retention_in_project(root):
        problems.append(f"{rel} sets {RETENTION_KEY}. Claude Code's cleanup covers every project on the machine, "
                        "with the value of whichever session runs it, so this doesn't protect the project and a "
                        "low value in any project deletes the old sessions of all of them. Take it out, and set it "
                        f"in the user's settings only (python {t}/kit.py retention)")
    vision = root / kp("intent/vision.md")
    if not vision.is_file():
        problems.append(f"{shown(kp('intent/vision.md'))} is missing")
    elif "Open questions and tensions" not in vision.read_text(encoding="utf-8"):
        problems.append(f"{shown(kp('intent/vision.md'))} has no 'Open questions and tensions' section")

    # identifiers: none used twice, in this checkout or on main
    has_main = git("rev-parse", "--verify", "-q", TARGET, cwd=MAIN).returncode == 0
    places = [("this checkout", None)] + ([(TARGET, TARGET)] if has_main and current_branch(root) != TARGET else [])
    for place, ref in places:
        for eid, where in duplicate_ids(ref, cwd=root).items():
            problems.append(duplicate_problem(eid, where, place))
    for e in changed_entries(root):
        problems.append(f"intent entry {e} differs from the commit that first added it. An entry is never "
                        "edited: show the owner, who decides whether to put the words back (git log -p -- PATH "
                        "shows what changed); corrections go in a new entry")
    if not has_main:
        notes.append(f"no {TARGET} branch yet: make a first commit")
    if not any((root / LOG).glob("*.md")):
        notes.append("no intent entries yet: capture the owner's first words about the project")
    if not my_name():
        notes.append(f"this clone doesn't know who works in it, so sessions and intent can't be attributed "
                     f"(python {t}/kit.py whoami)")
    if git("rev-parse", "--verify", "-q", TARGET, cwd=MAIN).returncode == 0:
        n_anon = len(unattributed_entries())
        if n_anon:
            notes.append(f"{n_anon} intent entr{'y names' if n_anon == 1 else 'ies name'} no author. If one person "
                         f"said them all and agrees, python {t}/kit.py attribute \"<name>\" names them")
    p = retention_note()
    if p:
        notes.append(p)
    if not cfg.get("sources"):
        notes.append(f"{shown(CONFIG_NAME)} has no \"sources\": cite the owner's messages that set its choices "
                     f"(python {t}/kit.py cite ...)")
    if (RECORD / ".git").is_dir():
        import record_secrets
        n_open = len(record_secrets.open_findings())
        if n_open:
            notes.append(f"the record holds {n_open} possible secret(s) not yet dealt with "
                         f"(python {t}/record_secrets.py; tell the owner)")
    for n in notes:
        print(f"kit: note: {n}")
    return problems


def without_kit_hooks(settings: dict) -> dict:
    """settings with every capture_session.py hook taken out, and anything left empty dropped."""
    hooks = settings.get("hooks", {})
    for event in list(hooks):
        groups = []
        for grp in hooks[event]:
            kept = [h for h in grp.get("hooks", []) if "capture_session.py" not in h.get("command", "")]
            if kept or not grp.get("hooks"):  # a group that was empty already isn't the kit's
                groups.append({**grp, "hooks": kept} if kept else grp)
        if groups:
            hooks[event] = groups
        else:
            del hooks[event]
    if "hooks" in settings and not hooks:
        del settings["hooks"]
    return settings


def uninstall(apply: bool, root: Path = REPO) -> int:
    """Take the kit out of this clone, leaving its folder. Changes files, never commits."""
    steps = []
    claude = project_dir(root) / "CLAUDE.md"
    text = claude.read_text(encoding="utf-8") if claude.is_file() else ""
    if CLAUDE_POINTER in text:
        new = text.replace(CLAUDE_POINTER, "")
    else:
        new = "".join(ln for ln in text.splitlines(keepends=True) if ln.strip() != IMPORT)
    new = new.rstrip() + "\n" if new.strip() else ""
    if new != text:
        steps.append((f"CLAUDE.md: remove the import of {shown(RULES_NAME)}"
                      + ("" if CLAUDE_POINTER in text else " (the text around it was edited; check what's left)"),
                      lambda: claude.write_text(new, encoding="utf-8", newline="\n")))
    for rel in HOOK_SETTINGS:
        sp = project_dir(root) / rel
        try:
            settings = json.loads(sp.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue
        if not list(capture_hooks(settings)):
            continue
        rest = without_kit_hooks(settings)
        steps.append((f"{rel}: remove the capture hooks" + ("" if rest else " (nothing else is in it, so delete it)"),
                      lambda sp=sp, rest=rest: sp.write_text(json.dumps(rest, indent=2) + "\n", encoding="utf-8",
                                                             newline="\n") if rest else sp.unlink()))
    if git("config", "core.hooksPath", cwd=root).stdout.strip() == HOOKS_PATH:
        steps.append((f"git config: unset core.hooksPath ({HOOKS_PATH})",
                      lambda: git("config", "--unset", "core.hooksPath", cwd=root, check=True)))
    if my_name():
        steps.append((f"git config: unset {NAME_KEY} ({my_name()})",
                      lambda: git("config", "--unset", NAME_KEY, cwd=root, check=True)))
    if not steps:
        print("kit: nothing to take out; the kit isn't wired into this clone")
    for what, do in steps:
        if apply:
            do()
        print(f"kit: {'done' if apply else 'would'}: {what}")
    rec = shown(kp("record"))
    if (RECORD / ".git").is_dir():
        remote = git("remote", cwd=RECORD).stdout.strip()
        ahead = git("rev-list", "--count", "HEAD", "--not", "--remotes", cwd=RECORD).stdout.strip() or "?"
        record_state = ("it has no remote, so it exists only here" if not remote else
                        f"{ahead} of its commits aren't on its remote" if ahead not in ("0", "?") else
                        "its remote has every commit")
    else:
        record_state = "it isn't a repository here"
    remove = (f"delete {KIT_NAME}/, its own repository, by hand" if SEPARATE else
              f"git rm -r {KIT_NAME} (then commit)")
    print(f"kit: left as it is: {KIT_NAME}/, which holds the project's intent, plan and tools, and {rec}/, the "
          f"private record ({record_state}). To remove them too: {remove}, and delete "
          f"{rec}/ by hand once nothing in it is needed. Other clones and worktrees keep their own git config "
          "until this is run there.")
    if apply and steps:
        print("kit: nothing was committed; review the changes and commit them")
    elif steps:
        print("kit: dry run; run again with --apply")
    return 0


def main():
    cmd = sys.argv[1] if len(sys.argv) > 1 else "check"
    if cmd == "render":
        render()
    elif cmd == "cite":
        ap = argparse.ArgumentParser(prog="kit.py cite")
        ap.add_argument("session")
        ap.add_argument("--msg", type=int, nargs="+", required=True, help="message numbers from --list")
        ap.add_argument("--keys", required=True, help="comma-separated config settings")
        a = ap.parse_args(sys.argv[2:])
        cite(a.session, a.msg, [k.strip() for k in a.keys.split(",") if k.strip()])
    elif cmd == "record":
        ap = argparse.ArgumentParser(prog="kit.py record")
        ap.add_argument("--remote", help="URL of a private git repository for the record")
        sys.exit(setup_record(ap.parse_args(sys.argv[2:]).remote))
    elif cmd == "whoami":
        ap = argparse.ArgumentParser(prog="kit.py whoami")
        ap.add_argument("--set", dest="name", metavar="NAME", help="what to call the person working in this clone")
        sys.exit(whoami(ap.parse_args(sys.argv[2:]).name))
    elif cmd == "retention":
        ap = argparse.ArgumentParser(prog="kit.py retention")
        ap.add_argument("--set", dest="days", type=int, metavar="DAYS",
                        help=f"days Claude Code keeps session transcripts, in the user's settings ({RETENTION_LONG} "
                             "is the kit's suggestion); only with the owner's OK")
        sys.exit(retention(ap.parse_args(sys.argv[2:]).days))
    elif cmd == "attribute":
        ap = argparse.ArgumentParser(prog="kit.py attribute")
        ap.add_argument("name")
        ap.add_argument("--apply", action="store_true")
        a = ap.parse_args(sys.argv[2:])
        sys.exit(attribute(a.name, a.apply))
    elif cmd == "uninstall":
        ap = argparse.ArgumentParser(prog="kit.py uninstall")
        ap.add_argument("--apply", action="store_true")
        sys.exit(uninstall(ap.parse_args(sys.argv[2:]).apply))
    elif cmd == "check":
        problems = check()
        for p in problems:
            print(f"kit: PROBLEM: {p}")
        if problems:
            sys.exit(1)
        print("kit: check passed")
    else:
        sys.exit(__doc__)


if __name__ == "__main__":
    main()
