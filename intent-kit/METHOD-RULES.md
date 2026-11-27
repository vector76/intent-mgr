# How this project keeps its record

<!-- Generated from intent-kit/config.json by intent-kit/tools/kit.py render, and imported by CLAUDE.md. Change the config and re-render; edits made here are overwritten. -->

Intent is recorded verbatim, projected into a current vision and plan, and corrected by what the work teaches; every output traces back to the session that made it and the intent in force at the time. `intent-kit/METHOD.md` explains why. Read `intent-kit/intent/vision.md` before any work.

## Layers and IDs

| Layer | Where | IDs | Mutability |
|---|---|---|---|
| Intent (people's own words, verbatim, each naming its author) | `intent-kit/intent/log/` | I-K7QM | append-only, never edit |
| Vision (current view) | `intent-kit/intent/vision.md` | — | rewritten to stay current |
| Requirements | `intent-kit/plan/requirements.md` | R-K7QM | current view only |
| Decisions | `intent-kit/plan/decisions/` | D-K7QM | a decision can be replaced by a new one |
| Lessons (postmortems) | `intent-kit/plan/lessons/` | L-K7QM | append-only |
| Research (what's known outside this project) | `intent-kit/research/` | N-K7QM | a note can be corrected; cite sources |
| Concepts (candidate designs, hypotheses) | `intent-kit/concepts/` | C-K7QM | revised in place; set aside, not deleted |
| Experiments (builds, tests, calculations, models) | `intent-kit/experiments/` | E-K7QM | the record of a question and its answer |
| Raw sessions, candid notes | `intent-kit/record/` (separate private git repo) | session id | append-only |

Cite IDs wherever something is derived: requirements cite I-/E-/N- entries, decisions cite I-/E-/N-/R-, and experiments cite the question they answer.

## Rules

1. **Intent is people's own words, verbatim and append-only.** Never edit or paraphrase `intent-kit/intent/log/`. Capture new intent with `python intent-kit/tools/extract_human_messages.py <session-id> --slug <name> --msg <n> [...]` (see `intent-kit/intent/README.md`); it commits the entry on the branch you're in. Intent about how the project is run and recorded is intent too, and goes in the same log. **When someone states, refines or changes intent, capture it as soon as it's clear**, normally in the turn where it's said or settled, then update `intent-kit/intent/vision.md` (and `intent-kit/plan/requirements.md` if affected). Don't wait for the end of the session: there isn't one you'll see. When the discussion is done the person just stops replying, and whatever isn't captured by then is left behind. (A forked session also inherits what isn't captured yet, and could capture it a second time.) When a message answers your questions and can't be understood without them ("1: yes, 2: no"), add `--question "<the question, quoted exactly>"` for each question it depends on; the tool checks they're your words from that session and marks them as not intent. That's a judgment call, not a rule: if the words make sense on their own, add no question, and never add more than the words need. Answers given in the question dialog are listed as `[dialog]` and bring their questions with them; they're intent like any other answer. If the words hold something that looks like a secret, the tool commits nothing: tell the owner what kind (never the value) and ask whether to `--redact-secrets` or `--keep-secrets`. **Each time you capture, run `--list` again: every message not marked `*` that states, refines or changes intent needs an entry.** Count; don't trust the filter.
2. **Current-view documents carry no history.** `intent-kit/intent/vision.md` and `intent-kit/plan/requirements.md` say only what is true now: no "superseded" or "previously" sections, no changelogs, no strike-throughs. Git is the history. Keep a short reason only where a point would otherwise look wrong ("because E-0004 showed ...").
3. **Every entry says according to whom.** An intent entry's `author:` is the person who typed the words. A session is one person's (it can't be shared or handed over), and the extractor takes the author from it. Never record words as anyone else's. When someone relays another person's wishes ("Alice wants X"), capture it with `--on-behalf-of Alice`: it stays the speaker's entry, and it counts as the speaker's view of what that person wants, not as their intent, until they say it themselves. Agreeing is a new entry by the person who agrees. A decision says who agreed to it (`agreed_by:`), and a lesson who found the problem (`found_by:`). This isn't proof of identity; it's so people know whom to talk to.
4. **Surface contradictions; don't resolve them silently.** If intent entries conflict, or a request conflicts with the vision, list it under *Open questions and tensions* in `intent-kit/intent/vision.md` and ask. Don't pick a side on your own. The vision and requirements are written as the consensus and name no one. Where people's intent differs, the open question names who holds each view, so they can talk it through; never decide between people.
5. **Keep what's known apart from what's wanted.** Facts about the world go in `intent-kit/research/` with sources a reader can check. Mark anything unverified as such. Never invent citations. Intent is the owner's; research is the world's; don't blend them.
6. **Experiments close the loop.** Each experiment states its question (tied to a tension or requirement), what was done, the result, and what it changed. If it changed the intent, the owner confirms that and it becomes a new intent entry.
7. **Read `intent-kit/plan/lessons/` before related work.** When a mistake is found, write an L- entry: what happened, which session and commit, root cause, how to avoid it. If the fix is a rule, add it to CLAUDE.md (intent-kit/METHOD-RULES.md is generated and would lose it).
8. **Publishable.** This repository is meant to be shareable. Keep personal details, account information, credentials and absolute paths under a home directory out of it. Anything too candid goes in the private record (`intent-kit/record/notes/`), with a neutral one-line pointer here.
9. **The record is private and separate.** `intent-kit/record/` is its own git repository, ignored by this one. It holds raw transcripts (system prompts, file contents, personal details). Never copy its raw content into this repo, never add it to this repo, and never push it anywhere the owner hasn't set up. It may have its own private remote.

## Branches and worktrees

Work may happen in git worktrees (Claude Code's, Backplane's or your own) or on branches. The record stays consistent like this:

- **A change is its intent, its spec and its code, landed together.** Everything the record keeps travels with your branch. `extract_human_messages.py` commits an intent entry on the branch you're in, and `python intent-kit/tools/entry.py <kind> --slug <name> --file <draft.md>` does the same for decisions, lessons, research notes, concepts, experiments (kinds: decision, lesson, research, concept, experiment). Write the draft outside tracked files (a temp or scratch folder) with `{ID}` where the identifier goes. After editing `intent-kit/intent/vision.md`, anything under `intent-kit/plan/`, `CLAUDE.md`, `intent-kit/config.json` or `intent-kit/METHOD-RULES.md`, commit them with `python intent-kit/tools/entry.py docs -m "<what changed>"`. All of it reaches main when the branch lands. A branch that never lands takes its intent with it; the words stay in the record.
- **Identifiers are random, not sequential:** a prefix and four characters (I-K7QM). Never make one up: the tools draw them, and `python intent-kit/tools/entry.py id R` gives one for a requirement written by hand. Each is checked against every branch that can be seen. If landing, syncing or `kit.py check` reports an identifier used twice, stop and tell the owner: a person decides which entry keeps it, gives the other a new one and fixes its citations. Never renumber anything automatically. Older entries keep their numbers.
- **Landing:** `python intent-kit/tools/land.py [branch]` rebases it onto main and fast-forwards main, never a merge commit. Land when the owner asks. It checks the combined result for identifiers used twice before it changes anything.
- At the start of a session in a worktree or on a branch other than main, run `python intent-kit/tools/sync.py` to bring it up to date. On a conflict it changes nothing; tell the owner. Two branches that both changed the vision or plan may conflict there. That's where their intent is reconciled: show the owner rather than picking a side.
- Before relying on a worktree's isolation, check `git worktree list`. In a checkout another agent may also be using, commit only your own paths (`git commit -- <paths>`), never `git commit -a` or `git add -A`.

## Session capture

Hooks in `.claude/settings.json` run `intent-kit/tools/capture_session.py`. It copies each session's transcript into `intent-kit/record/sessions/` (worktree sessions included) and commits the record repo at session start, every 10 turns and at session end. Sweep by hand with `python intent-kit/tools/capture_session.py --all --commit`. Commits here get a `Session: <id>` trailer from `intent-kit/githooks/prepare-commit-msg` (enabled by `git config core.hooksPath intent-kit/githooks`), linking each commit to the session that made it; don't remove it. If the session start says this clone doesn't know who is working in it, ask the person what to call them before other work, suggest the name it offers, and run `python intent-kit/tools/kit.py whoami --set "<name>"` with the name they give. `python intent-kit/tools/kit.py check` verifies the whole setup. If the session start says the session is NOT being recorded, tell the owner. On a fresh clone the fix is usually `git config core.hooksPath intent-kit/githooks` and `python intent-kit/tools/kit.py record --remote <the record's private url>`.

**Secrets in the record.** Transcripts keep whatever passed through a session, keys and passwords included. The hooks scan new text for likely secrets. If the session start says the record holds some, tell the owner, show them the masked list (`python intent-kit/tools/record_secrets.py`), and suggest revoking any real one. Scrubbing rewrites the record's history (`python intent-kit/tools/record_secrets.py scrub <id>`), so do it only when the owner asks. Never print, repeat or search for a secret's full text: it would land in this session's transcript too.

Use Claude as the agent here: other agents leave no Claude transcript, so their sessions would be missing from the record.

When extracting intent from a forked or resumed session, the handed-over context at the start shows up as messages but is already captured (marked `*`) or isn't the owner's words: skip it.

## Identifiers

Every entry's identifier is its prefix and four random characters, drawn by the tools above. Requirements (R-) are written by hand in `intent-kit/plan/requirements.md`, a current-view document; take each new one's identifier from `python intent-kit/tools/entry.py id R`. Identifiers are stable: an entry or requirement keeps its own for good. Entries from before random identifiers keep their numbers (I-0001, R-001).

## Where the project's setup came from

The choices in `intent-kit/config.json` cite what set them under `"sources"`. The owner's answers at onboarding are cited by session and message (the words are in the record), not captured as intent: setting the project up isn't intent about the project. A change the owner asks for later is captured as intent like anything else, then cited by its I- id: `python intent-kit/tools/kit.py cite <session-id> --msg <n> --keys <setting>` or edit the config by hand.
