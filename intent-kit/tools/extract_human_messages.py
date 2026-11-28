#!/usr/bin/env python3
"""Pull the human-typed messages out of a Claude Code session transcript (JSONL).

Used to create intent-log entries *verbatim*: never retype or paraphrase the
human's words; extract them. Verbatim means their literal words, not every character:
see "Light edits" below.

  List messages (* = already in an intent entry on main or on this branch;
                 c = cited by intent-kit/config.json as an onboarding answer):
    python intent-kit/tools/extract_human_messages.py <session-id or .jsonl> --list

  Write an intent entry from one or more messages:
    python intent-kit/tools/extract_human_messages.py <session-id> \
        --slug short-name --msg 4 [5 ...] [--supersedes I-0001] [--tags cost,assembly]
        [--on-behalf-of NAME] [--question "<the agent's question, quoted exactly>" ...]

Every entry names its author: the person whose session it is. A session is one person's,
so the author comes from the record's note of the session (written by the hooks), or, for
a transcript on this machine, from the name set up in this clone (`kit.py whoami`). Only
when neither is known does --author NAME say whose it is. Words are never recorded as
someone else's: when the speaker relays another person's wishes ("Alice wants X"),
--on-behalf-of Alice records that claim, and the entry stays the speaker's.

When a message answers the agent's questions and can't be understood without them
("1: yes, 2: no"), --question (or --question-file, for long or awkward text) adds the
questions that are needed, as a block marked as the agent's words and not intent. Each
must be quoted exactly from the agent's text earlier in the same session; the tool checks.
It's a judgment call, not a rule: when the words make sense on their own, add no question,
and quote only the questions the words depend on.

Answers given in Claude Code's question dialog are listed too, marked [dialog]. Their
words are what the person picked or typed (and any note they added); an entry made from
one always includes the questions, since a picked option means nothing without them.

If the words hold something that looks like a secret, nothing is committed, because the
project repository is shared more widely than the record: ask the owner, then run again
with --redact-secrets ([REDACTED:<hash>] in its place) or --keep-secrets.

Light edits. An entry is never a paraphrase, a summary or a rewrite, but it may differ
from what was typed in small ways that leave the meaning alone: a redaction (a private
path, a personal detail, a secret the scan doesn't know) or a cleanup of dictation slips,
filler words and typos. Write the words with those edits to a file and pass it:
    python intent-kit/tools/extract_human_messages.py <session-id> --slug short-name --msg 4
        --edited-file <file> --edit-note "home-directory path replaced with [projects]"
Several messages go in the one file, in order, separated by a line of `---` with a blank
line on each side. The note goes in the entry's front matter as `edits:`, so a reader
knows the words aren't character for character; the words as typed stay in the session's
transcript in the record. The tool refuses a file that reads as a rewrite. That check is
coarse: whether a small edit keeps the meaning is your judgment, and when in doubt, don't
edit.

The entry gets a new random identifier (I-K7QM) and is committed on the branch you're in
(intent-kit/tools/entry.py), so it lands on main with the rest of that work, and is dropped
with it if the branch never lands. Then update intent/vision.md and run
`python intent-kit/tools/entry.py docs -m "..."`. With --no-commit the entry is written and
checked but not committed, and that `docs` run commits it with the documents, in one commit.

Who wrote a message. A transcript's "user" records aren't all the person's, and the tool
errs toward listing: a message it hides can't be captured, while one it lists can be
judged. It leaves out what Claude Code marks as its own (meta records, compaction
summaries, subagent prompts, records whose origin isn't a person, its "[Request
interrupted by user]" marker) and text that opens with one of Claude Code's own tags
(<system-reminder>, <task-notification>, <command-name>: a lowercase name with a hyphen or
underscore in it). Text that opens with any other "<", such as pasted HTML or XML, is the
person's. --list marks two kinds for a second look:
  [program?]   sent by a program, not typed (a script's or another session's prompt to a
               headless session, or a session's opening brief). If the person did write
               it, capture it with --written-by-person.
  [inherited]  copied into this session from the one it was forked from. It's marked `*`
               if it was captured there, and capturing it here cites that session.

A bare session id is looked up in Claude's transcript folders for this project
first (the live transcript, worktrees included), then in the private record.

Managed by intent-kit.
"""
import argparse
import difflib
import json
from datetime import datetime, timedelta
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from kitlib import (CFG, CONFIG_NAME, REPO, SESSIONS, find_transcript, is_local_transcript,  # noqa: E402
                    kinds, main_file_text, main_tree_files, my_name, session_author, yaml_str, TOOLS_REL)

LOG = kinds()["intent"][0]
# Text that arrives as a "user" record but isn't the human's. Claude Code wraps its own in
# tags named in lowercase with a hyphen or underscore (<system-reminder>, <command-name>,
# <task-notification>, <local-command-stdout>, <ide_selection>); HTML and XML a person
# pastes don't look like that, and a message isn't dropped just for starting with "<".
# Projects can add prefixes of their own (Backplane's thread reports, say).
CC_TAG = re.compile(r"<[a-z][a-z0-9]*(?:[-_][a-z0-9]+)+[\s/>]")
NOT_HUMAN = tuple(CFG.get("not_human_prefixes", []))
INTERRUPTED = re.compile(r"\[Request interrupted by user[^\]]*\]")  # Claude Code's marker after an interrupt
NON_USER = "[MESSAGE FROM NON-USER SOURCE - NOT USER INPUT]"         # its prefix on a synthetic turn
# Records that are typed "user" but were written by Claude Code, not typed by the human.
SKIP_FLAGS = ("isMeta", "isSidechain", "isCompactSummary", "isVisibleInTranscriptOnly")
PAIR_SLACK = timedelta(seconds=2)  # a turn's own record may be stamped a moment before its queued copy


def resolve(path_or_id: str) -> Path:
    p = Path(path_or_id)
    if p.is_file():
        return p
    live = find_transcript(path_or_id)  # live first: the record copy can lag a running session
    if live:
        return live
    for cand in SESSIONS.glob(f"*{path_or_id}*.jsonl"):
        return cand
    sys.exit(f"transcript not found: {path_or_id}")


def human_text(s) -> bool:
    if not isinstance(s, str) or not s.strip():
        return False
    text = s.strip()
    if CC_TAG.match(text) or INTERRUPTED.fullmatch(text):
        return False
    return not (NOT_HUMAN and text.startswith(NOT_HUMAN))


def origin_kind(d: dict) -> str:
    o = d.get("origin")
    return o.get("kind", "") if isinstance(o, dict) else ""


def record_text(d: dict) -> str:
    """The text of a user record: its string, or its text blocks."""
    content = (d.get("message") or {}).get("content")
    if isinstance(content, list):
        return "\n".join(b.get("text", "") for b in content if isinstance(b, dict) and b.get("type") == "text")
    return content if isinstance(content, str) else ""


def _when(ts: str):
    try:
        return datetime.fromisoformat(ts.replace("Z", "+00:00"))
    except ValueError:
        return None


def _apart(a: str, b: str) -> float:
    """Seconds between two timestamps (0 when either can't be read)."""
    x, y = _when(a), _when(b)
    return abs((x - y).total_seconds()) if x and y else 0.0


def _not_after(a: str, b: str) -> bool:
    """True if timestamp a is no later than b, give or take the slack."""
    x, y = _when(a), _when(b)
    return x <= y + PAIR_SLACK if x and y else a <= b


NO_ANSWER = "[User did not answer this question"  # they sent a message instead; it's listed itself


def dialog_answer(d: dict):
    """For a record of answers given in the question dialog: (the person's words, the
    questions they answer). The words are each answer as picked or typed, with any note
    the person added; the questions note which option was picked and what it said. None
    for any other record, or when no question was answered."""
    r = d.get("toolUseResult")
    if not isinstance(r, dict) or not isinstance(r.get("answers"), dict) or not isinstance(r.get("questions"), list):
        return None
    answers = r["answers"]
    notes = r.get("annotations") if isinstance(r.get("annotations"), dict) else {}
    got = []
    for q in r["questions"]:
        text = q.get("question", "") if isinstance(q, dict) else ""
        ans = answers.get(text)
        if not text or not isinstance(ans, str) or not ans.strip() or ans.lstrip().startswith(NO_ANSWER):
            continue
        note = notes.get(text)
        note = note.get("notes", "") if isinstance(note, dict) else ""
        options = [(o.get("label", ""), o.get("description", "")) for o in q.get("options", [])
                   if isinstance(o, dict) and o.get("label")]
        if any(label == ans.strip() for label, _ in options):
            picked = [(label, desc) for label, desc in options if label == ans.strip()]
        elif q.get("multiSelect"):
            picked = [(label, desc) for label, desc in options if label in ans]
        else:
            picked = []
        got.append((text, ans.strip(), (note or "").strip(), picked))
    if not got:
        return None
    words, asked = [], []
    for i, (text, ans, note, picked) in enumerate(got, 1):
        n = f"{i}. " if len(got) > 1 else ""
        words.append(n + ans + (f"\n{' ' * len(n)}Note: {note}" if note else ""))
        asked.append(n + text)
        asked += [f"{' ' * len(n)}Picked \"{label}\"" + (f": {desc}" if desc else "") for label, desc in picked]
        if not picked:
            asked.append(f"{' ' * len(n)}(answered in their own words)")
    return "\n".join(words), "\n".join(asked)


def dialogs(path: Path) -> dict[tuple[str, str], str]:
    """(timestamp, session) of each question-dialog answer in the transcript -> its questions."""
    out = {}
    with path.open(encoding="utf-8") as f:
        for line in f:
            if '"toolUseResult"' not in line:
                continue
            try:
                d = json.loads(line)
            except json.JSONDecodeError:
                continue
            if d.get("type") != "user" or any(d.get(flag) for flag in SKIP_FLAGS):
                continue
            got = dialog_answer(d)
            if got:
                out[(d.get("timestamp", ""), d.get("sessionId", ""))] = got[1]
    return out


def human_messages(path: Path):
    """Return [(timestamp, session_id, text)] for messages the human actually typed,
    in transcript order.

    Two kinds of record carry them:
      - type "user": an ordinary turn, where the human typed and waited, or the answers
        they gave in a question dialog (see dialog_answer).
      - type "queue-operation", operation "enqueue": a message sent while the agent was
        working. When it is absorbed mid-turn it NEVER appears as a "user" record, so
        reading only those silently loses that intent.
    A queued message that is delivered as its own turn appears in both, so the queued
    copy is dropped when an ordinary record holds the same text. Compaction summaries,
    meta records and subagent prompts are typed "user" too, and are skipped.
    """
    typed, queued, hidden = [], [], []  # hidden: user records that aren't the person's, as (timestamp, text)
    with path.open(encoding="utf-8") as f:
        for line in f:
            try:
                d = json.loads(line)
            except json.JSONDecodeError:
                continue
            kind = d.get("type")
            if kind == "queue-operation":
                # "remove" repeats the text of the same message; take it once, at enqueue
                if d.get("operation") == "enqueue" and human_text(d.get("content")):
                    queued.append((d.get("timestamp", ""), d.get("sessionId", ""), d["content"]))
                continue
            if kind != "user":
                continue
            if any(d.get(flag) for flag in SKIP_FLAGS) or origin_kind(d) not in ("", "human"):
                # not the person's (a synthetic turn, a task notification, a hand-back). Its queued
                # copy carries the bare text and no mark, so remember the text to drop that copy too.
                text = record_text(d).strip()
                if text.startswith(NON_USER):
                    text = text[len(NON_USER):].strip()
                if text:
                    hidden.append((d.get("timestamp", ""), text))
                continue
            got = dialog_answer(d)
            if got:
                typed.append((d.get("timestamp", ""), d.get("sessionId", ""), got[0]))
                continue
            content = (d.get("message") or {}).get("content")
            if isinstance(content, list):  # tool results / mixed blocks: keep the human's text only
                parts = [b.get("text", "") for b in content if isinstance(b, dict) and b.get("type") == "text"]
                content = "\n".join(p for p in parts if human_text(p))
            if not human_text(content):
                continue
            typed.append((d.get("timestamp", ""), d.get("sessionId", ""), content))

    # A queued copy belongs to the record of the same words written at or just after it; each
    # record accounts for one copy, the nearest one in time. A copy left over is a message
    # absorbed mid-turn, which has no record of its own. Matching by words alone, anywhere in
    # the transcript, lost the second "yes" of two.
    left = list(queued)
    for ts, text in sorted([(m[0], m[2].strip()) for m in typed] + hidden):
        mine = [q for q in left if q[2].strip() == text and _not_after(q[0], ts)]
        if mine:
            left.remove(min(mine, key=lambda q: _apart(q[0], ts)))
    msgs = typed + left
    msgs.sort(key=lambda m: m[0])
    return msgs


def program_written(path: Path) -> set[tuple[str, str]]:
    """(timestamp, session) of listed messages that a program probably sent, not a person:
    a turn written to a headless session's input with no origin, or, in a session whose typed
    messages are labelled as a person's, a turn with no label (the brief another session
    starts it with). The person's own `claude -p "..."` looks the same, so these are listed
    and marked, not hidden."""
    rows, labelled = [], False
    with path.open(encoding="utf-8") as f:
        for line in f:
            if '"user"' not in line:
                continue
            try:
                d = json.loads(line)
            except json.JSONDecodeError:
                continue
            if d.get("type") != "user" or any(d.get(flag) for flag in SKIP_FLAGS) or dialog_answer(d):
                continue
            kind = origin_kind(d)
            if kind == "human":
                labelled = True
            elif not kind and isinstance((d.get("message") or {}).get("content"), str):
                rows.append((d.get("timestamp", ""), d.get("sessionId", ""),
                             "sdk" in (d.get("promptSource"), d.get("turnOrigin"))))
    return {(ts, sid) for ts, sid, sdk in rows if sdk or labelled}


def parents(path: Path) -> list[str]:
    """Ids of the sessions this one's transcript says it was copied from (a fork, a compaction).
    A session another one launched inherits no messages, so that link isn't one of these. Nor is
    a session's link to itself: compacting a conversation in place records the session it came from,
    and that is the same session."""
    out = [path.stem]
    with path.open(encoding="utf-8") as f:
        for line in f:
            if '"derived-from"' not in line:
                continue
            try:
                d = json.loads(line)
            except json.JSONDecodeError:
                continue
            if d.get("type") != "derived-from":
                continue
            for s in d.get("sessions") or []:
                if isinstance(s, dict) and s.get("id") and s.get("via") != "launch" and s["id"] not in out:
                    out.append(s["id"])
    return out[1:]


def inherited(path: Path, msgs) -> dict[tuple[str, str], str]:
    """(timestamp, session) of each message copied from a parent session -> that parent's id.
    A fork keeps the parent's timestamps, so a message is inherited when the parent's
    transcript, if it can be found, has the same words at the same time."""
    out = {}
    for pid in parents(path):
        try:
            theirs = {(ts, _norm(text)) for ts, _, text in human_messages(resolve(pid))}
        except SystemExit:
            continue  # the parent's transcript isn't here
        for ts, sid, text in msgs:
            if (ts, _norm(text)) in theirs:
                out.setdefault((ts, sid), pid)
    return out


def _norm(s: str) -> str:
    return re.sub(r"\s+", " ", s).strip()


SEPARATOR = "\n\n---\n\n"  # between messages in one entry (see render below)
# Starts the optional block of the agent's questions, after the human's words.
VERBATIM_MARK = "<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->"
EDITED_MARK = ("<!-- Human input, lightly edited without changing its meaning (see edits: above); the words as "
               "typed are in the session's transcript. Do not edit. Corrections or changes of mind go in a NEW "
               "entry. -->")
CONTEXT_MARK = "<!-- Not intent: "
CONTEXT_NOTE = (CONTEXT_MARK + "the agent's question(s) these words answer, quoted from the same session so "
                "the words above can be understood. -->")


def agent_messages(path: Path):
    """Return [(timestamp, text)] for the agent's own text in the main conversation (not subagents')."""
    out = []
    with path.open(encoding="utf-8") as f:
        for line in f:
            try:
                d = json.loads(line)
            except json.JSONDecodeError:
                continue
            if d.get("type") != "assistant" or d.get("isSidechain"):
                continue
            content = (d.get("message") or {}).get("content")
            if isinstance(content, str):
                text = content
            elif isinstance(content, list):
                text = "\n".join(b.get("text", "") for b in content if isinstance(b, dict) and b.get("type") == "text")
            else:
                continue
            if text.strip():
                out.append((d.get("timestamp", ""), text))
    return out


def quoted_question(q: str, said: list[tuple[str, str]], before: str) -> bool:
    """True if q is the agent's own words (whitespace aside) from before `before`."""
    n = _norm(q)
    return bool(n) and any(n in _norm(text) for ts, text in said if ts < before)


def _words(s: str) -> list[str]:
    """The words of s for comparing: lowercase, punctuation at the edges dropped. A redaction
    marker ([projects], [REDACTED:ab12]) keeps its brackets, so it's told from a word."""
    out = []
    for w in s.split():
        if re.search(r"\[[^\[\]]+\]", w):
            out.append("[]")
            continue
        w = re.sub(r"^\W+|\W+$", "", w.lower())
        if w:
            out.append(w)
    return out


LIGHT_EDIT_KEPT = 0.75  # at least this share of the words is the same, in the same order
LIGHT_EDIT_SMALL = 3    # or no more than this many words differ: a short message, lightly edited


def light_edit(original: str, edited: str) -> bool:
    """True if edited reads as original with light edits: most words the same and in the same
    order, with a redaction marker counted as the word it replaced. This catches a rewrite or
    a summary. It can't tell whether a small edit changes the meaning; that's for the agent."""
    a, b = _words(original), _words(edited)
    if not b:
        return False
    kept = changed = 0
    for op, a1, a2, b1, b2 in difflib.SequenceMatcher(None, a, b, autojunk=False).get_opcodes():
        if op == "equal":
            kept += a2 - a1
            continue
        marked = min(b[b1:b2].count("[]"), a2 - a1)  # each marker stands for a word it replaced
        kept += marked
        changed += (a2 - a1) + (b2 - b1) - 2 * marked
    return changed <= LIGHT_EDIT_SMALL or 2 * kept / (len(a) + len(b)) >= LIGHT_EDIT_KEPT


def entry_messages(text: str) -> list[str]:
    """The verbatim messages in one intent entry: the body after the front matter and the
    'Verbatim human input' comment, split where render() joined them."""
    body = text
    if body.startswith("---"):
        parts = body.split("\n---\n", 1)  # end of front matter
        body = parts[1] if len(parts) == 2 else body
    body = re.sub(r"^\s*<!--.*?-->\s*", "", body, count=1, flags=re.S)
    body = body.split(CONTEXT_MARK, 1)[0]  # the agent's questions, if any, aren't the human's words
    return [m for m in body.strip().split(SEPARATOR) if m.strip()]


def entry_sources(text: str) -> set[tuple[str, str]]:
    """(session, timestamp) of each message an intent entry says it was captured from, read
    from its front matter (`captured_from: session <id>`, `message_timestamps: [...]`)."""
    if not text.startswith("---"):
        return set()
    head = text.split("\n---\n", 1)[0]
    sid = re.search(r"^captured_from:\s*session\s+(\S+)\s*$", head, re.M)
    stamps = re.search(r"^message_timestamps:\s*\[(.*)\]\s*$", head, re.M)
    if not (sid and stamps):
        return set()
    return {(sid.group(1), t.strip().strip("'\"")) for t in stamps.group(1).split(",") if t.strip()}


def captured_messages() -> tuple[set[str], set[tuple[str, str]]]:
    """What's already in an intent entry on main or on this branch: the messages'
    whitespace-normalized words, and the (session, timestamp) each entry says it was captured
    from. Words match by whole message: a short message ("yes") isn't counted as captured just
    because those words appear inside a longer one. The source match covers entries whose
    words no longer match, such as a redacted one, and a message that contains a line of
    `---`."""
    texts = {p.rsplit("/", 1)[-1]: main_file_text(p) for p in main_tree_files(LOG) if p.endswith(".md")}
    here = REPO / LOG  # entries made on this branch, not landed yet
    if here.is_dir():
        texts.update({p.name: p.read_text(encoding="utf-8") for p in here.glob("*.md")})
    words, sources = set(), set()
    for text in texts.values():
        words.update(_norm(m) for m in entry_messages(text))
        sources |= entry_sources(text)
    return words, sources


def cited_messages() -> set[tuple[str, str]]:
    """(session, timestamp) of messages the config cites as sources (onboarding answers)."""
    try:
        here = REPO / CONFIG_NAME
        text = here.read_text(encoding="utf-8") if here.is_file() else main_file_text(CONFIG_NAME)
        sources = json.loads(text or "{}").get("sources", {})
    except json.JSONDecodeError:
        return set()
    return {(r.get("session", ""), r.get("message", "")) for refs in sources.values()
            for r in refs if isinstance(r, dict)}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("transcript")
    ap.add_argument("--list", action="store_true")
    ap.add_argument("--slug", help="short name; writes the entry")
    ap.add_argument("--msg", type=int, nargs="+", help="message numbers from --list")
    ap.add_argument("--supersedes", default="", help="comma-separated intent ids")
    ap.add_argument("--tags", default="")
    ap.add_argument("--on-behalf-of", default="", metavar="NAME",
                    help="the speaker is relaying NAME's wishes; the entry stays the speaker's")
    ap.add_argument("--author", default="", help="only when the session's author isn't known")
    ap.add_argument("--question", action="append", default=[],
                    help="an agent question the words can't be understood without, quoted exactly")
    ap.add_argument("--question-file", action="append", default=[], help="the same, read from a file")
    ap.add_argument("--written-by-person", action="store_true",
                    help="a message --list marks [program?] was written by the person after all")
    ap.add_argument("--edited-file", metavar="FILE",
                    help="the chosen messages' words with light edits (a redaction, dictation cleanup); "
                         "never a paraphrase. Needs --edit-note")
    ap.add_argument("--edit-note", default="", metavar="TEXT",
                    help="what was edited and why, in a few words; recorded in the entry as edits:")
    ap.add_argument("--no-commit", action="store_true",
                    help="write and check the entry but don't commit it: the next "
                         "`entry.py docs` commits it with the documents, in one commit")
    from entry import add_secret_options
    add_secret_options(ap)
    a = ap.parse_args()

    path = resolve(a.transcript)
    msgs = human_messages(path)
    sid = msgs[0][1] if msgs else path.stem.split("_")[-1]
    known = session_author(sid) or (my_name() if is_local_transcript(path) else "")
    sent, came = program_written(path), inherited(path, msgs)
    if a.list or not a.slug:
        (done, done_at), cited, asked = captured_messages(), cited_messages(), dialogs(path)
        n_done = n_cited = 0
        for i, (ts, sid, text) in enumerate(msgs, 1):
            if _norm(text) in done or (sid, ts) in done_at or (came.get((ts, sid)), ts) in done_at:
                mark = "*"
                n_done += 1
            elif (sid, ts) in cited:
                mark = "c"
                n_cited += 1
            else:
                mark = " "
            shown = (("[dialog] " if (ts, sid) in asked else "") + ("[inherited] " if (ts, sid) in came else "")
                     + ("[program?] " if (ts, sid) in sent else "") + text)
            print(f"{i:3d}{mark} {ts[:19]}  {shown[:90].replace(chr(10), ' ')}")
        print(f"\nSession author: {known or 'unknown (see --author)'}")
        print(f"\n{n_done} of {len(msgs)} message(s) are in an intent entry on main or this branch (*)"
              + (f", {n_cited} are cited by {CONFIG_NAME} as setup answers (c)" if n_cited else "")
              + ". Not every message is intent; check each unmarked one.")
        if any(k in sent for k in ((ts, sid) for ts, sid, _ in msgs)):
            print("[program?] marks a message a program probably sent (a script's or another session's prompt), "
                  "not one the person typed. Capture one only if the person wrote it, with --written-by-person.")
        if came:
            print("[inherited] marks a message copied from the session this one was forked from; capturing it "
                  "cites that session.")
        return

    if not a.msg:
        sys.exit("--slug needs --msg")
    if any(n < 1 or n > len(msgs) for n in a.msg):
        sys.exit(f"--msg numbers run from 1 to {len(msgs)}; see --list")
    chosen = [msgs[n - 1] for n in a.msg]
    by_program = [str(n) for n, (ts, sid, _) in zip(a.msg, chosen) if (ts, sid) in sent]
    if by_program and not a.written_by_person:
        sys.exit(f"message {', '.join(by_program)} was probably sent by a program (a script's or another "
                 "session's prompt), not typed by the person, and an entry holds only a person's own words. "
                 "If the person did write it, run again with --written-by-person")
    froms = {came.get((ts, sid), sid) for ts, sid, _ in chosen}
    if len(froms) > 1:
        sys.exit("these messages come from more than one session (some were copied in from the session this "
                 "one was forked from; --list marks them [inherited]). Capture each session's in its own entry")
    said_in = froms.pop()  # the session the words were said in: the parent's, for an inherited message
    author = a.author.strip()
    if author and known and author != known:
        sys.exit(f"this session is {known}'s; its words can't be recorded as {author}'s. If {known} is "
                 f"passing on {author}'s wishes, use --on-behalf-of {author!r}")
    author = author or known
    if not author:
        sys.exit("whose session is this? Nothing records it" + (
            ": this clone hasn't been told who works in it. Ask them what to call them, then run "
            f"python {TOOLS_REL}/kit.py whoami --set \"<name>\"" if is_local_transcript(path) else
            ". Ask the person whose session it was, then pass --author \"<name>\""))
    behalf = a.on_behalf_of.strip()
    if behalf == author:
        behalf = ""
    questions = [q.strip() for q in a.question + [Path(f).read_text(encoding="utf-8") for f in a.question_file]]
    if questions:
        said, last = agent_messages(path), max(ts for ts, _, _ in chosen)
        bad = [q for q in questions if not quoted_question(q, said, last)]
        if bad:
            sys.exit("not the agent's words from earlier in this session (quote the question exactly): "
                     + "; ".join(repr(q[:60]) for q in bad))
    asked = dialogs(path)  # a dialog answer always carries its questions, straight from the record
    questions = [asked[(ts, sid)] for ts, sid, _ in chosen if (ts, sid) in asked] + questions

    words = [text.strip() for _, _, text in chosen]
    note = " ".join(a.edit_note.split())
    if note and not a.edited_file:
        sys.exit("--edit-note goes with --edited-file")
    if a.edited_file:
        if not note:
            sys.exit("--edited-file needs --edit-note: what was edited and why, in a few words")
        edited = [m.strip() for m in Path(a.edited_file).read_text(encoding="utf-8").strip().split(SEPARATOR)
                  if m.strip()]
        if len(edited) != len(words):
            sys.exit(f"{a.edited_file} holds {len(edited)} message(s) and --msg names {len(words)}: separate "
                     "them with a line of --- with a blank line on each side, in the same order")
        if edited == words:
            sys.exit(f"{a.edited_file} is the same as what was typed; leave --edited-file out")
        heavy = [str(n) for n, was, now in zip(a.msg, words, edited) if not light_edit(was, now)]
        if heavy:
            sys.exit(f"message {', '.join(heavy)}: {a.edited_file} reads as a rewrite, not a light edit. An entry "
                     "holds the person's own words: redact or clean up, but don't paraphrase or summarize")
        words = edited

    def lst(s):
        return "[" + ", ".join(x.strip() for x in s.split(",") if x.strip()) + "]"

    def render(eid):
        front = [
            "---",
            f"id: {eid}",
            f"date: {chosen[0][0][:10]}",
            f"captured_from: session {said_in}",
            f"author: {yaml_str(author)}",
            *([f"on_behalf_of: {yaml_str(behalf)}"] if behalf else []),
            f"message_timestamps: [{', '.join(ts for ts, _, _ in chosen)}]",
            f"supersedes: {lst(a.supersedes)}",
            f"tags: {lst(a.tags)}",
            *([f"edits: {yaml_str(note)}"] if note else []),
            "---",
            "",
            EDITED_MARK if note else VERBATIM_MARK,
            "",
        ]
        body = SEPARATOR.join(words)
        if questions:
            quotes = "\n\n".join("\n".join(("> " + ln).rstrip() for ln in q.splitlines()) for q in questions)
            body += "\n\n" + CONTEXT_NOTE + "\n\n" + quotes
        return "\n".join(front) + body + "\n"

    from entry import add_entry
    add_entry("intent", a.slug, render, f"Capture {{ID}}: {a.slug}", a.secrets, commit=not a.no_commit)


if __name__ == "__main__":
    main()
