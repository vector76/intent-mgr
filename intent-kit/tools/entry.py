#!/usr/bin/env python3
"""Add entries to the record of intent and the plan, and commit the current-view documents,
on the branch you're working on.

  python intent-kit/tools/entry.py decision   --slug short-name --file draft.md [-m "subject"] [--no-commit]
  python intent-kit/tools/entry.py lesson     --slug short-name --file draft.md [-m "subject"]
  python intent-kit/tools/entry.py intent     --slug short-name --file draft.md [-m "subject"] [--no-commit]
  python intent-kit/tools/entry.py research | concept | experiment ...   (when those layers are on)
  python intent-kit/tools/entry.py docs -m "what changed" [--entry PATH ... | --entries-only | --no-entries]
  python intent-kit/tools/entry.py id R       a new identifier, for a requirement written by hand

A change is its intent, its spec and its code together, so everything here stays on the
branch it was made on and reaches main when that branch lands (land.py), with the rest of
the work. A branch that never lands takes its entries with it.

Identifiers: an entry gets its kind's prefix and four random characters (I-K7QM), from an
alphabet without easily misread letters (no I, L, O or U), always with a letter in them so
none looks like an older number. There's no central arbiter, so nothing can hand out
numbers in order: each new identifier is checked against the kit folder on every branch
that can be seen (local ones and those fetched from remotes) and in every checkout. A
collision that still happens, between clones that hadn't seen each other's work, is
reported by landing, syncing and `kit.py check`, and a person resolves it. Older entries
keep their numbers (I-0001, R-001).

Entries: the draft is written anywhere outside tracked files (out/ is ignored), with `{ID}`
wherever the entry's identifier goes. The entry is written and committed on its own, with
this session's `Session:` trailer. An experiment's entry is its folder's README.md.

Intent entries normally go through intent-kit/tools/extract_human_messages.py, which uses
this module; `intent` here is only for a hand-written neutral entry (see intent/README.md).

Nothing that looks like a secret is committed unasked: the project repository is shared
more widely than the private record. If an entry or a document would hold one, nothing is
committed and the tool says what it found (masked). Ask the owner. --redact-secrets puts
[REDACTED:<hash>] in each one's place in an entry; --keep-secrets commits it as it is (not
a secret, or one the owner accepts). Values the owner told record_secrets.py to ignore
aren't flagged.

Entries say according to whom. A hand-written intent entry without an `author:` line gets
the name this clone is set up for (`kit.py whoami`). A decision needs `agreed_by:` (who
agreed to it) and a lesson `found_by:` (who found the problem) in its front matter.

`docs` commits the current-view documents (intent/vision.md, everything under plan/,
CLAUDE.md, config.json and METHOD-RULES.md), and nothing else, on this branch.

One commit for an intent entry and the documents updated from it: `intent --no-commit`
(and extract_human_messages.py --no-commit) writes and checks the entry, draws and reports
its identifier, and leaves it uncommitted. The next `docs` commits every new, uncommitted
intent entry with the documents, naming the entries first ("Add I-K7QM; Vision and R-...:
..."). `--entry PATH` (repeatable) limits that to the entries named, so no one else's
uncommitted file goes in, `--entries-only` commits the waiting entries without the
documents (no -m needed), and `--no-entries` commits the documents alone. Without
--no-commit an entry is committed at once, as before. A decision takes --no-commit too: it
waits like an intent entry, and `docs` names it after the intent entries ("Add I-K7QM,
D-P3XA; ..."). A decision that `replaces:` another must name one that exists.

Managed by intent-kit.
"""
import argparse
import random
import re
import sys
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from kitlib import (CONFIG_NAME, DOCS, REPO, TARGET, TOOLS_REL, current_branch, git, kinds,  # noqa: E402
                    my_name, new_id, repo_rel, shown, with_trailer, yaml_str)

TOOL = "entry"


def fail(msg):
    sys.exit(f"{TOOL}: FAILED: {msg}")


def g(*args, cwd=None, check=True, **kw):
    return git(*args, cwd=cwd or REPO, check=check, tool=TOOL, **kw)


def g_retry(*args, tries=20, **kw):
    """git, retried while another session in this checkout holds the index lock."""
    for i in range(tries):
        r = g(*args, check=False, **kw)
        if r.returncode == 0 or "index.lock" not in r.stderr + r.stdout or i == tries - 1:
            return r
        time.sleep(0.2 + random.random() / 2)


def on_a_branch() -> str:
    branch = current_branch(REPO)
    if not branch:
        fail("this checkout isn't on a branch (detached HEAD); check one out first")
    if g("rev-parse", "--verify", "-q", "HEAD", check=False).returncode != 0:
        fail(f"{branch} has no commits yet; make a first commit")
    return branch


def where_it_lands(branch: str) -> str:
    return "" if branch == TARGET else f"; it reaches {TARGET} when {branch} lands"


def secrets_in(text: str) -> list[tuple[str, str]]:
    """(kind, value) for each likely secret in text that the owner hasn't said to ignore."""
    import record_secrets as rs
    ignored = rs.hashes(rs.IGNORED)
    return [(kind, s) for kind, s, _, _ in rs.find(text) if rs.sha(s) not in ignored]


def found_list(found) -> str:
    import record_secrets as rs
    return "; ".join(f"{kind} {rs.mask(kind, s)}" for kind, s in found)


SECRET_ADVICE = ("The project repository is shared more widely than the private record (it may have a remote), "
                 "so nothing was committed. Tell the owner what was found (never the value) and ask. ")


def guard_secrets(text: str, how: str, what: str) -> str:
    """The text to commit: as it is, with likely secrets redacted, or a failure (how is
    "stop", "redact" or "keep")."""
    found = secrets_in(text)
    if not found or how == "keep":
        return text
    if how == "redact":
        import record_secrets as rs
        text, n = rs.redact(text, {rs.sha(s) for _, s in found})
        print(f"{TOOL}: redacted {n} possible secret(s) in {what}")
        return text
    fail(f"{what} would hold {len(found)} possible secret(s): {found_list(found)}. " + SECRET_ADVICE
         + "If they are secrets, run again with --redact-secrets, and have them revoked or changed anyway: "
         "they're in the session's transcript too. If they aren't, run again with --keep-secrets.")


def entry_path(kind: str, eid: str, slug: str) -> str:
    folder, _, _, is_dir = kinds()[kind]
    return f"{folder}/{eid}-{slug}/README.md" if is_dir else f"{folder}/{eid}-{slug}.md"


def add_entry(kind: str, slug: str, render, subject: str | None = None, secrets: str = "stop",
              commit: bool = True) -> str:
    """render(id) -> file text. Commits the new entry on this branch; returns its repo-relative path.
    secrets: what to do with likely secrets in it ("stop", "redact" or "keep"). commit=False
    writes and checks it but leaves it uncommitted, for `docs` to commit with the documents."""
    if kind not in kinds():
        fail(f"unknown kind {kind!r} (layers not enabled in {CONFIG_NAME}?)")
    if not re.fullmatch(r"[a-z0-9][a-z0-9-]*", slug):
        fail("a slug is lowercase letters, digits and hyphens")
    branch = on_a_branch()
    eid = new_id(kinds()[kind][1])
    rel = entry_path(kind, eid, slug)
    text = guard_secrets(render(eid), secrets, shown(rel))
    dest = REPO / rel
    if dest.exists():
        fail(f"{shown(rel)} already exists")
    dest.parent.mkdir(parents=True, exist_ok=True)
    dest.write_text(text, encoding="utf-8", newline="\n")
    if not commit:
        print(f"{TOOL}: wrote {shown(rel)} ({eid}), not committed: `entry.py docs` commits it with the documents")
        return rel
    msg = with_trailer((subject or f"Add {eid}: {slug}").replace("{ID}", eid))
    r = g_retry("add", "--", rel)
    if r.returncode == 0:
        r = g_retry("commit", "-q", "-F", "-", "--", rel, input=msg)  # only this file, whatever else is staged
    if r.returncode != 0:
        g("reset", "-q", "--", rel, check=False)
        dest.unlink(missing_ok=True)
        fail(f"commit on {branch}:\n{r.stderr.strip() or r.stdout.strip()}")
    sha = g("rev-parse", "--short=9", "HEAD").stdout.strip()
    print(f"{TOOL}: committed {shown(rel)} on {branch} ({sha}){where_it_lands(branch)}")
    return rel


def doc_pathspecs(cwd) -> list[str]:
    return [d for d in DOCS if (Path(cwd) / d).exists() or g("ls-files", "--", d, cwd=cwd).stdout.strip()]


WAITING_KINDS = ("intent", "decision")  # the kinds whose entries can wait for `docs` (--no-commit)
WAITING_WHO = {"intent": "author", "decision": "agreed_by"}  # what each says, according to whom


def waiting_kind(rel: str) -> str:
    """The kind of entry that can wait whose folder this repo-relative path is in, or ""."""
    for kind in WAITING_KINDS:
        if kind in kinds() and rel.startswith(kinds()[kind][0] + "/"):
            return kind
    return ""


def entry_id(rel: str) -> str:
    """The identifier an intent entry's or a decision's file name gives it, or ""."""
    prefix = kinds()[waiting_kind(rel) or "intent"][1]
    m = re.match(rf"({prefix}-[0-9A-Z]{{4}})-[a-z0-9][a-z0-9-]*\.md$", Path(rel).name)
    return m.group(1) if m else ""


def waiting_entries(named: list[str] | None) -> list[str]:
    """The new intent entries and decisions not yet committed (written with --no-commit),
    repo-relative, intent entries first: the ones named (any already committed are skipped),
    or else every one in the log and the decisions folder."""
    folders = [kinds()[k][0] for k in WAITING_KINDS if k in kinds()]
    folder = folders[0]
    if named is None:
        lines = g("status", "--porcelain", "-uall", "--", *folders).stdout.splitlines()
        named = [ln[3:].strip().strip('"') for ln in lines if ln[:2] in ("??", "A ")]
        # any other file in the decisions folder is a document, as it always was
        named = [n for n in named if waiting_kind(n) == "intent" or entry_id(n)]
    out = []
    for n in named:
        p = Path(n)
        if p.is_absolute():
            try:
                p = p.resolve().relative_to(REPO)
            except ValueError:
                fail(f"{n} isn't in this checkout")
        rel = repo_rel(p.as_posix())
        kind = waiting_kind(rel)
        if not kind or not entry_id(rel):
            fail(f"{n} isn't an intent entry ({shown(folder)}/I-XXXX-slug.md) or a decision")
        if g("cat-file", "-e", f"HEAD:{rel}", check=False).returncode == 0:
            continue  # committed already
        if not (REPO / rel).is_file():
            fail(f"{shown(rel)} doesn't exist")
        fm = front_matter((REPO / rel).read_text(encoding="utf-8"))
        if not re.search(rf"(?m)^id:\s*{entry_id(rel)}\s*$", fm):
            fail(f"{shown(rel)}: its front matter's id: doesn't match its file name")
        if not re.search(rf"(?m)^{WAITING_WHO[kind]}:\s*\S", fm):
            fail(f"{shown(rel)} doesn't say {WAITING_WHO[kind]}:")
        if rel not in out:
            out.append(rel)
    return sorted(out, key=lambda r: WAITING_KINDS.index(waiting_kind(r)))  # intent entries first


def commit_docs(subject: str | None, secrets: str = "stop", entries: list[str] | None = None,
                entries_only: bool = False):
    """Commit the current-view documents, with the new intent entries still waiting to be
    committed (those named in entries, or all of them) in the same commit. entries_only
    commits the entries alone."""
    specs = [] if entries_only else doc_pathspecs(REPO)
    waiting = waiting_entries(entries)
    status = g("status", "--porcelain", "-uall", "--", *specs).stdout.splitlines() if specs else []
    changed = "\n".join(ln for ln in status if ln[3:].strip().strip('"') not in waiting)  # a decision is under plan/
    if not changed and not waiting:
        print(f"{TOOL}: " + ("no intent entries waiting" if entries_only else "no document changes"))
        return
    if changed and not subject:
        fail("say what changed with -m")
    if not changed:
        specs, subject = [], None  # only entries: -m says what changed in documents that didn't
    ids = [entry_id(e) for e in waiting]
    if waiting and subject:
        subject = f"Add {', '.join(ids)}; {subject}"
    elif len(waiting) == 1:
        subject = f"Add {ids[0]}: {Path(waiting[0]).stem[len(ids[0]) + 1:]}"
    elif waiting:
        subject = f"Add {', '.join(ids)}"
    branch = on_a_branch()
    paths = [*specs, *waiting]
    for args in ([["add", "-A", "--", *specs]] if specs else []) + ([["add", "--", *waiting]] if waiting else []):
        r = g_retry(*args)
        if r.returncode != 0:
            g("reset", "-q", "--", *paths, check=False)
            fail(r.stderr.strip())
    def added(*where):
        return "\n".join(ln[1:] for ln in g("diff", "--cached", "-U0", "--", *where).stdout.splitlines()
                         if ln.startswith("+") and not ln.startswith("+++"))
    in_docs = secrets_in(added(*specs)) if secrets != "keep" and specs else []
    in_entries = secrets_in(added(*waiting)) if secrets != "keep" and waiting else []
    if in_docs or in_entries:
        g("reset", "-q", "--", *paths, check=False)
        if in_docs:
            fail(f"the documents would gain {len(in_docs)} possible secret(s): {found_list(in_docs)}. " + SECRET_ADVICE
                 + "If they are secrets, edit them out (and have them revoked or changed). "
                 "If they aren't, run again with --keep-secrets.")
        fail(f"the waiting intent entries hold {len(in_entries)} possible secret(s): {found_list(in_entries)}. "
             + SECRET_ADVICE + "An intent entry is never edited. If the owner said to keep them when it was "
             "captured, or they aren't secrets, run again with --keep-secrets; if they are secrets, remove the "
             "uncommitted entry and capture it again with --redact-secrets (and have them revoked or changed).")
    r = g_retry("commit", "-q", "-F", "-", "--", *paths, input=with_trailer(subject))  # only these, whatever else is staged
    if r.returncode != 0:
        if waiting:
            g("reset", "-q", "--", *waiting, check=False)
        fail(f"commit on {branch}:\n{r.stderr.strip() or r.stdout.strip()}")
    sha = g("rev-parse", "--short=9", "HEAD").stdout.strip()
    what = " and ".join(x for x in (", ".join(ids), "the documents" if specs else "") if x)
    print(f"{TOOL}: committed {what} on {branch} ({sha}){where_it_lands(branch)}")


def add_secret_options(ap):
    s = ap.add_mutually_exclusive_group()
    s.add_argument("--redact-secrets", dest="secrets", action="store_const", const="redact", default="stop",
                   help="the owner says: replace what looks like a secret with [REDACTED:<hash>]")
    s.add_argument("--keep-secrets", dest="secrets", action="store_const", const="keep",
                   help="the owner says: what looks like a secret isn't one, or may be committed")


ATTRIBUTION = {"decision": ("agreed_by", "who agreed to it"), "lesson": ("found_by", "who found the problem")}


def front_matter(text: str) -> str:
    m = re.match(r"---\n(.*?)\n---\n", text, re.S)
    return m.group(1) if m else ""


def with_attribution(kind: str, draft: str) -> str:
    """The draft, checked (or, for intent, completed) so it says according to whom."""
    fm = front_matter(draft)
    if kind == "intent":
        if re.search(r"(?m)^author:\s*\S", fm):
            return draft
        name = my_name()
        if not name:
            fail("an intent entry names its author, and this clone hasn't been told who works in it: ask "
                 f"them what to call them, run {TOOLS_REL}/kit.py whoami --set \"<name>\", or add author: to the draft")
        if not fm:
            fail("an intent entry needs front matter (--- ... ---) with its author:")
        return re.sub(r"(?m)^(id:.*)$", lambda m: f"{m.group(1)}\nauthor: {yaml_str(name)}", draft, count=1)
    if kind in ATTRIBUTION:
        key, what = ATTRIBUTION[kind]
        if not re.search(rf"(?m)^{key}:\s*\S", fm):
            fail(f"a {kind} says {what}: add `{key}: [<name>, ...]` to the draft's front matter")
    if kind == "decision":
        folder, prefix = kinds()["decision"][:2]
        for line in re.findall(r"(?m)^replaces:(.*)$", fm):
            for old in re.findall(rf"\b{prefix}-[0-9A-Z]{{3,4}}\b", line):
                if not list((REPO / folder).glob(f"{old}-*.md")):
                    fail(f"the draft replaces {old}, and there is no such decision in {shown(folder)}/")
    return draft


def main():
    if sys.argv[1:2] == ["id"]:
        ap = argparse.ArgumentParser(prog="entry.py id")
        ap.add_argument("prefix", help="R for a requirement, or any entry kind's prefix")
        prefix = ap.parse_args(sys.argv[2:]).prefix.upper()
        if not re.fullmatch(r"[A-Z]", prefix):
            fail("a prefix is one letter (R, I, D, L, ...)")
        print(new_id(prefix))
        return
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("kind", choices=["docs", *kinds()])
    ap.add_argument("--slug")
    ap.add_argument("--file", help="draft with {ID} where the identifier goes")
    ap.add_argument("-m", "--message", help="commit subject; {ID} is filled in")
    ap.add_argument("--no-commit", action="store_true",
                    help="intent, decision: write and check the entry, but leave it for `docs` to commit with the documents")
    ap.add_argument("--entry", action="append", metavar="PATH",
                    help="docs: commit only these waiting intent entries and decisions (default: every one waiting)")
    ap.add_argument("--entries-only", action="store_true",
                    help="docs: commit the waiting intent entries and decisions, not the documents")
    ap.add_argument("--no-entries", action="store_true",
                    help="docs: commit the documents only, leaving any waiting intent entries out")
    add_secret_options(ap)
    a = ap.parse_args()
    if a.kind == "docs":
        if a.secrets == "redact":
            fail("--redact-secrets is for entries; edit a secret out of a document yourself")
        if a.no_commit:
            fail("--no-commit is for intent entries and decisions")
        if a.no_entries and (a.entry or a.entries_only):
            fail("--no-entries leaves the entries out; --entry and --entries-only put them in")
        return commit_docs(a.message, a.secrets, [] if a.no_entries else a.entry, a.entries_only)
    if a.entry or a.entries_only or a.no_entries:
        fail("--entry, --entries-only and --no-entries are for docs")
    if a.no_commit and a.kind not in WAITING_KINDS:
        fail("--no-commit is for intent entries and decisions")
    if not (a.slug and a.file):
        fail("an entry needs --slug and --file")
    draft = Path(a.file).read_text(encoding="utf-8")
    if "{ID}" not in draft:
        fail("the draft has no {ID} placeholder")
    draft = with_attribution(a.kind, draft)
    add_entry(a.kind, a.slug, lambda eid: draft.replace("{ID}", eid), a.message or f"Add {{ID}}: {a.slug}",
              a.secrets, commit=not a.no_commit)


if __name__ == "__main__":
    main()
