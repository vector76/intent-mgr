"""Shared helpers for the intent-kit tools.

Managed by intent-kit: `bootstrap.py upgrade` replaces this file. Project-specific
choices live in the kit folder's config.json, not here.

Everything the kit adds to a project lives in one folder (intent-kit/ unless the project
chose another name at setup): the tools, the commit hook, the config, the intent log, the
vision and plan, the optional layers and the private record. Only CLAUDE.md's import line
and the hooks in .claude/settings.json are outside it. The folder is wherever these tools
are: <repo>/<kit folder>/tools/.
"""
import json
import os
import re
import subprocess
import sys
from pathlib import Path

TOOLS = Path(__file__).resolve().parent
KIT_HOME = TOOLS.parent  # this checkout's kit folder


def _git(args, cwd, input=None, env=None):
    return subprocess.run(["git", "-C", str(cwd), *args], capture_output=True, text=True,
                          encoding="utf-8", input=input, env=env)


def _toplevel(path: Path) -> Path | None:
    r = _git(["rev-parse", "--show-toplevel"], path)
    out = r.stdout.strip()
    return Path(out).resolve() if r.returncode == 0 and out else None


REPO = _toplevel(TOOLS) or KIT_HOME.parent  # this checkout (may be a worktree)
# The kit is either a folder the project's repository tracks (REPO is the project's checkout)
# or its own repository inside the project folder, which the project's repository ignores
# (REPO is the kit folder itself). Either way the project folder, where Claude Code runs and
# CLAUDE.md and .claude/ are, holds the kit folder.
SEPARATE = REPO == KIT_HOME
PROJECT = KIT_HOME.parent if SEPARATE else REPO  # the project folder (CLAUDE.md, .claude/)
if SEPARATE:
    KIT_DIR = "."  # the kit folder, relative to its repo: the repo itself
else:
    try:
        KIT_DIR = KIT_HOME.relative_to(REPO).as_posix()  # the kit folder, relative to the repo: "intent-kit"
    except ValueError:
        KIT_DIR = "intent-kit"
KIT_NAME = KIT_HOME.name if SEPARATE else KIT_DIR  # the kit folder, relative to the project folder


def kp(rel: str) -> str:
    """A repo-relative path inside the kit folder."""
    return rel if SEPARATE else f"{KIT_DIR}/{rel}"


def pp(rel: str) -> str:
    """A path inside the kit folder relative to the project folder, where people and agents
    work and run the tools from: the same as kp() when the project tracks the kit."""
    return f"{KIT_NAME}/{rel}"


def shown(rel: str) -> str:
    """A repo-relative path inside the kit folder as it reads from the project folder."""
    return pp(rel) if SEPARATE else rel


def repo_rel(path: str) -> str:
    """A path given on the command line as repo-relative: one relative to the project folder
    (intent-kit/intent/log/...) is taken as such too, when the kit is its own repository."""
    if SEPARATE and path.startswith(KIT_NAME + "/"):
        return path[len(KIT_NAME) + 1:]
    return path


CONFIG_NAME = kp("config.json")
TOOLS_REL = pp("tools")  # as run from the project folder: python intent-kit/tools/...
TOOLS_DIR = kp("tools")  # repo-relative


def _main_checkout() -> Path:
    """The main checkout, even when running inside a git worktree."""
    r = _git(["rev-parse", "--path-format=absolute", "--git-common-dir"], REPO)
    if r.returncode == 0 and r.stdout.strip():
        return Path(r.stdout.strip()).resolve().parent
    return REPO


MAIN = _main_checkout()

DEFAULTS = {
    "kit_version": "0.0.0",
    "project": "",
    "summary": "",
    "main_branch": "main",
    "python": "python",                # the command the hooks and rules use to run the tools
    "visibility": "confidential",      # confidential | publishable
    "layers": [],                      # research, concepts, experiments
    "stances": [],                     # wide-search, forward-plausibility
    "landing": "linear",               # linear (rebase + fast-forward) | merge
    "push_on_land": True,
    "agents": "claude-only",           # claude-only | any
    "backplane": False,
    "record_commit_every": 10,
    "not_human_prefixes": [],
    "sources": {},                     # setting -> [intent ids that set it]
}


def load_config(root: Path | None = None) -> dict:
    for base in ([root] if root else [REPO, MAIN]):
        p = Path(base) / CONFIG_NAME
        if p.is_file():
            data = json.loads(p.read_text(encoding="utf-8"))
            return {**DEFAULTS, **data}
    return dict(DEFAULTS)


CFG = load_config()
TARGET = CFG["main_branch"]
RECORD = MAIN / kp("record")
SESSIONS = RECORD / "sessions"
KNOWN_DIRS = RECORD / "transcript-dirs.txt"       # transcript folders seen by the hooks
STATE = REPO / kp(".state")                        # ignored, per checkout
CURRENT = STATE / "current-session"                # each worktree tags its own commits
TURNS = STATE / "record-turns"                     # per-session turn counts


def git(*args, cwd=None, check=False, input=None, env=None, tool="kit"):
    r = _git(args, cwd or REPO, input=input, env=env)
    if check and r.returncode != 0:
        sys.exit(f"{tool}: FAILED: git {' '.join(args)}:\n{r.stderr.strip() or r.stdout.strip()}")
    return r


def out(*args, cwd=None, tool="kit") -> str:
    return git(*args, cwd=cwd, check=True, tool=tool).stdout.strip()


def current_branch(cwd=None) -> str:
    return git("symbolic-ref", "--short", "-q", "HEAD", cwd=cwd).stdout.strip()


def session_id() -> str:
    """This session's id: Claude Code's own variable, else the checkout's session file."""
    sid = os.environ.get("CLAUDE_CODE_SESSION_ID", "").strip()
    if sid:
        return sid
    return CURRENT.read_text(encoding="utf-8").strip() if CURRENT.is_file() else ""


def with_trailer(msg: str) -> str:
    sid = session_id()
    if sid and f"Session: {sid}" not in msg:
        msg = msg.rstrip() + f"\n\nSession: {sid}\n"
    return msg


# --- worktrees and transcripts -------------------------------------------------------

def worktrees() -> list[dict]:
    """Every checkout of this repo: [{'path': Path, 'branch': 'main' | None}]."""
    wts, cur = [], None
    for line in git("worktree", "list", "--porcelain", cwd=MAIN).stdout.splitlines():
        if line.startswith("worktree "):
            cur = {"path": Path(line[len("worktree "):]).resolve(), "branch": None}
            wts.append(cur)
        elif line.startswith("branch refs/heads/") and cur is not None:
            cur["branch"] = line[len("branch refs/heads/"):]
    return wts


def checkout_of(branch: str) -> Path | None:
    """The checkout that has `branch` checked out, if any."""
    for wt in worktrees():
        if wt["branch"] == branch:
            return wt["path"]
    return None


def mangle(p) -> str:
    """Claude Code's name for a working folder's transcript directory."""
    return re.sub(r"[^A-Za-z0-9]", "-", str(p))


def projects_root() -> Path:
    return Path.home() / ".claude" / "projects"


def known_dir_names() -> set[str]:
    try:
        return {ln.strip() for ln in KNOWN_DIRS.read_text(encoding="utf-8").splitlines() if ln.strip()}
    except OSError:
        return set()


def remember_transcript_dir(transcript: Path):
    """Note the folder a session's transcript lives in, so a sweep finds it again even
    after its worktree is gone or its path was too long to guess."""
    name = transcript.parent.name
    if not name or not RECORD.is_dir() or name in known_dir_names():
        return
    with KNOWN_DIRS.open("a", encoding="utf-8", newline="\n") as f:
        f.write(name + "\n")


def transcript_dirs() -> list[Path]:
    """Every folder holding this project's transcripts: the main checkout's, every current
    worktree's, worktrees inside the repo that are gone (<main>--...), and any folder the
    hooks have seen. Not a sibling project's (myproj2/)."""
    root = projects_root()
    if not root.is_dir():
        return []
    mains = [mangle(MAIN)]
    names = {mangle(wt["path"]) for wt in worktrees()} | known_dir_names()
    if SEPARATE:
        # Claude Code runs in the project folder, not in the kit's own repository: its
        # sessions are filed under the project folder and the project repository's checkouts.
        mains.append(mangle(PROJECT))
        if _toplevel(PROJECT) == PROJECT:  # not a repository further up that holds the project folder
            r = _git(["worktree", "list", "--porcelain"], PROJECT)
            names |= {mangle(Path(ln[len("worktree "):]).resolve()) for ln in r.stdout.splitlines()
                      if r.returncode == 0 and ln.startswith("worktree ")}
    names |= set(mains)
    dirs = {root / n for n in names}
    for main in mains:
        dirs |= {d for d in root.glob(main + "--*") if d.is_dir()}
    return sorted(d for d in dirs if d.is_dir())


def find_transcript(sid: str) -> Path | None:
    for d in transcript_dirs():
        if (d / f"{sid}.jsonl").is_file():
            return d / f"{sid}.jsonl"
    return None


def record_problem(need_repo: bool = True) -> str | None:
    """None if record/ is safely private (ignored by this repo, not tracked by it) and, with
    need_repo, set up as its own git repository."""
    rec = kp("record")
    where = "the kit's repository" if SEPARATE else "the project repository"
    if git("ls-files", "--", rec, cwd=MAIN).stdout.strip():
        return f"{shown(rec)}/ is tracked by {where}"
    if git("check-ignore", "-q", "--no-index", kp("record/sessions/x.jsonl"), cwd=MAIN).returncode != 0:
        return f"{shown(rec)}/ is not ignored ({shown('.gitignore')} should list /record/)"
    if need_repo and not (RECORD / ".git").exists():
        return (f"{shown(rec)}/ is not set up as its own git repository (in the main checkout: "
                f"python {TOOLS_REL}/kit.py record [--remote <private url>])")
    return None


# --- who is working here --------------------------------------------------------------
# Each person names themself once per clone; it's kept in the clone's own git config
# (shared by its worktrees, never committed). A session is one person's: it can't be
# shared or handed over, so the person set up where it runs is its author.

NAME_KEY = "intent-kit.name"


def my_name() -> str:
    """The name of the person working in this clone, or "" if they haven't been asked yet."""
    return git("config", "--get", NAME_KEY, cwd=MAIN).stdout.strip()


def set_my_name(name: str):
    git("config", "--local", NAME_KEY, name.strip(), cwd=MAIN, check=True)


def suggested_name() -> str:
    """A default for "what shall I call you?": Claude Code's name for its signed-in account,
    else git's user.name. Never an email address."""
    try:
        acct = json.loads((Path.home() / ".claude.json").read_text(encoding="utf-8")).get("oauthAccount") or {}
        for key in ("displayName", "fullName"):
            v = str(acct.get(key) or "").strip()
            if v and "@" not in v:
                return v
    except (OSError, ValueError, AttributeError):
        pass
    v = git("config", "--get", "user.name", cwd=MAIN).stdout.strip()
    return v if "@" not in v else ""


def author_file(transcript_copy: Path) -> Path:
    """The record's note of whose session a copied transcript is: <date>_<id>.author."""
    return transcript_copy.with_suffix(".author")


def session_author(sid: str) -> str:
    """Whose session this was, as the record noted it when the session was copied ("" if unknown)."""
    for p in SESSIONS.glob(f"*{sid}.author"):
        return p.read_text(encoding="utf-8").strip()
    return ""


def is_local_transcript(path: Path) -> bool:
    """True for a transcript in this machine's Claude folders (so the person set up here wrote it),
    False for one known only from the record (it may be anyone's)."""
    try:
        Path(path).resolve().relative_to(projects_root().resolve())
        return True
    except ValueError:
        return False


def yaml_str(s: str) -> str:
    """A front-matter value: bare when safe, else quoted."""
    return s if re.fullmatch(r"[A-Za-z0-9][\w .'()-]*", s) and not s.endswith(" ") else json.dumps(s)


MIN_PYTHON = (3, 10)


def python_version(cmd: str) -> tuple[int, int] | None:
    """The (major, minor) version that `cmd` runs, or None if it doesn't run."""
    try:
        argv = [cmd] if Path(cmd).is_file() else cmd.split()  # "python3", "py -3" or a full path
        r = subprocess.run([*argv, "-c", "import sys; print(*sys.version_info[:2])"],
                           capture_output=True, text=True, timeout=30)
        if r.returncode == 0:
            major, minor = (int(x) for x in r.stdout.split()[:2])
            return major, minor
    except (OSError, ValueError, subprocess.TimeoutExpired):
        pass
    return None


# --- numbered entries and current-view documents -------------------------------------

BASE_KINDS = {  # kind: (folder, ID prefix, digits, entry is a folder)
    "intent": ("intent/log", "I", 4, False),
    "decision": ("plan/decisions", "D", 4, False),
    "lesson": ("plan/lessons", "L", 4, False),
}
LAYER_KINDS = {  # layer name in the config: kind
    "research": ("research", ("research", "N", 4, False)),
    "concepts": ("concept", ("concepts", "C", 4, False)),
    "experiments": ("experiment", ("experiments", "E", 4, True)),
}


def kinds(cfg=None) -> dict:
    """kind: (repo-relative folder, ID prefix, digits, entry is a folder)."""
    cfg = cfg or CFG
    k = dict(BASE_KINDS)
    for layer in cfg.get("layers", []):
        if layer in LAYER_KINDS:
            name, spec = LAYER_KINDS[layer]
            k[name] = spec
    return {name: (kp(folder), *rest) for name, (folder, *rest) in k.items()}


# current-view documents (a separate kit's repository doesn't hold CLAUDE.md: the project's does,
# and the kit's own project rules are in PROJECT-RULES.md instead)
DOCS = [kp("intent/vision.md"), kp("plan"), CONFIG_NAME, *([kp("PROJECT-RULES.md")] if SEPARATE else ["CLAUDE.md"]),
        kp("METHOD-RULES.md")]


# --- identifiers ------------------------------------------------------------------------
# An entry's identifier is its kind's prefix and four random characters (I-K7QM). There's no
# central arbiter: people commit separately and merge, so identifiers are drawn to avoid
# collisions, checked against everything that can be seen, and a collision that still
# happens is found explicitly and left to a person. Older entries keep their numbers.

ID_ALPHABET = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"  # Crockford's base 32: no I, L, O or U
ID_LENGTH = 4
REQUIREMENTS = kp("plan/requirements.md")
REQ_DEF = re.compile(r"\*\*(R-[0-9A-Z]{3,4})\b")  # where a requirement is defined: **R-K7QM (hard).**


def visible_refs() -> list[str]:
    """Every local branch and every branch fetched from a remote."""
    r = git("for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes", cwd=MAIN)
    return [x for x in r.stdout.split() if not x.endswith("/HEAD")]


ID_TOKEN = re.compile(r"(?<![A-Za-z0-9])([A-Z]-[0-9A-Z]{3,4})(?![A-Za-z0-9])")

# Tools the kit no longer has, and what replaced them (keep in step with bootstrap.py's
# DROPPED_TOOLS, which removes the files on upgrade).
REMOVED_TOOLS = {"to_main.py": "entry.py"}
ENTRY_PART = re.compile(r"^[A-Z]-[0-9A-Z]{3,4}-")  # an entry's file or folder name: I-K7QM-slug.md


def removed_tool_mentions(root: Path) -> dict[str, list[str]]:
    """Files in the kit folder, and CLAUDE.md, that still name a tool the kit no longer has:
    {path: [tool, ...]}. An upgrade replaces the kit's own files but not the project's (the
    starter READMEs, say), so those can go on telling agents to run a tool that's gone.
    Entries are left out: they're a record of what was true when they were written. So are
    the tools and the record."""
    files = git("ls-files", "--cached", "--others", "--exclude-standard", "--", KIT_DIR,
                *([] if SEPARATE else ["CLAUDE.md"]), cwd=root).stdout.splitlines()
    out = {}
    for rel in files:
        parts = rel.split("/")
        if not rel.endswith((".md", ".json")) or rel.startswith((TOOLS_DIR + "/", kp("record") + "/")):
            continue
        if any(ENTRY_PART.match(part) for part in parts):
            continue
        try:
            text = (root / rel).read_text(encoding="utf-8")
        except (OSError, UnicodeDecodeError):
            continue
        named = [tool for tool in REMOVED_TOOLS if tool in text]
        if named:
            out[shown(rel)] = named
    return out


def ids_in_names() -> set[str]:
    """Identifiers in the names of the kit folder's files on every visible branch and in every
    checkout (untracked files included, ignored ones such as the record not)."""
    names = set()
    for ref in visible_refs():
        names.update(git("ls-tree", "-r", "--name-only", ref, "--", KIT_DIR, cwd=MAIN).stdout.splitlines())
    for wt in worktrees():
        names.update(git("ls-files", "--cached", "--others", "--exclude-standard", "--", KIT_DIR,
                         cwd=wt["path"]).stdout.splitlines())
    return {m.group(1) for n in names for m in ID_TOKEN.finditer(n)}


def id_in_use(eid: str, names: set[str] | None = None) -> bool:
    """True if eid names a file, or appears in one, in the kit folder on a visible branch or in
    any checkout (committed or not)."""
    if eid in (ids_in_names() if names is None else names):
        return True
    refs = visible_refs()
    if refs and git("grep", "-q", "-F", "-w", "-e", eid, *refs, "--", KIT_DIR, cwd=MAIN).returncode == 0:
        return True
    return any(git("grep", "-q", "--untracked", "-F", "-w", "-e", eid, "--", KIT_DIR, cwd=wt["path"]).returncode == 0
               for wt in worktrees())


def new_id(prefix: str) -> str:
    """A new identifier for an entry of this prefix, not used anywhere that can be seen."""
    import secrets
    names = ids_in_names()
    for _ in range(200):
        s = "".join(secrets.choice(ID_ALPHABET) for _ in range(ID_LENGTH))
        if s.isdigit():
            continue  # always a letter in it, so it can't be mistaken for an older number
        eid = f"{prefix}-{s}"
        if not id_in_use(eid, names):
            return eid
    sys.exit(f"kit: FAILED: couldn't find an unused {prefix}- identifier")


def id_definitions(ref: str | None = None, cwd=None) -> dict[str, list[str]]:
    """identifier -> where it's defined (an entry's file or folder, or a requirement), on a
    branch or tree, or in the files of the checkout `cwd` when ref is None."""
    cwd = Path(cwd or REPO)
    defs = {}
    for folder, prefix, _, _ in kinds().values():
        if ref:
            r = git("ls-tree", "--name-only", f"{ref}:{folder}", cwd=cwd)
            names = r.stdout.split() if r.returncode == 0 else []
        else:
            names = [p.name for p in (cwd / folder).iterdir()] if (cwd / folder).is_dir() else []
        for n in names:
            m = re.match(rf"({prefix}-[0-9A-Z]{{3,4}})(?=[-.]|$)", n)
            if m:
                defs.setdefault(m.group(1), []).append(f"{folder}/{n}")
    if ref:
        r = git("show", f"{ref}:{REQUIREMENTS}", cwd=cwd)
        text = r.stdout if r.returncode == 0 else ""
    else:
        p = cwd / REQUIREMENTS
        text = p.read_text(encoding="utf-8") if p.is_file() else ""
    for m in REQ_DEF.finditer(text):
        defs.setdefault(m.group(1), []).append(REQUIREMENTS)
    return defs


def duplicate_ids(ref: str | None = None, cwd=None) -> dict[str, list[str]]:
    return {eid: where for eid, where in id_definitions(ref, cwd).items() if len(where) > 1}


def duplicate_problem(eid: str, where: list[str], place: str) -> str:
    return (f"{eid} is used more than once in {place} ({', '.join(where)}). Tell the owner: a person decides "
            f"which keeps it, gives the other a new identifier (python {TOOLS_REL}/entry.py id {eid[0]}) and "
            "fixes the citations of the one that changed")


def is_doc(path: str) -> bool:
    return any(path == d or path.startswith(d + "/") for d in DOCS)


def main_tree_files(folder: str) -> list[str]:
    """Paths under `folder` on the main branch (empty if main or the folder doesn't exist yet)."""
    r = git("ls-tree", "-r", "--name-only", TARGET, "--", folder, cwd=MAIN)
    return r.stdout.split() if r.returncode == 0 else []


def main_file_text(path: str) -> str:
    r = git("show", f"{TARGET}:{path}", cwd=MAIN)
    return r.stdout if r.returncode == 0 else ""
