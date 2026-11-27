"""Shared helpers for E-QF07: run small headless sessions and look at their transcripts.

Reuses the stream-json driver from E-BRWF (headless.py) and the kit's own extractor
(intent-kit/tools/extract_human_messages.py), imported as installed in this repository.
"""
import json
import os
import pathlib
import re
import sys
import tempfile

HERE = pathlib.Path(__file__).resolve().parent
REPO = HERE.parents[2]
RAW = HERE / "raw"          # full logs and case list, not committed
SAMPLES = HERE / "samples"  # trimmed, structure only
WORK = pathlib.Path(tempfile.gettempdir()) / "intent-mgr-E-QF07-work"  # scratch cwd: no hooks, no CLAUDE.md
os.environ.setdefault("EBRWF_WORKDIR", str(WORK))

sys.path.insert(0, str(HERE.parent / "E-BRWF-headless-driving"))
sys.path.insert(0, str(REPO / "intent-kit" / "tools"))
import headless  # noqa: E402

headless.RAW = RAW
from headless import Claude, transcript_path  # noqa: E402,F401
import extract_human_messages as extractor  # noqa: E402

HOME = str(pathlib.Path.home())
CASES = RAW / "cases.json"


def clean(s, n=120):
    """A string made publishable: home paths replaced, cut to n characters."""
    for h in (HOME, HOME.replace("\\", "\\\\"), HOME.replace("\\", "/")):
        s = s.replace(h, "~")
    s = re.sub(r"C--Users-[A-Za-z0-9]+", "~", s)
    s = re.sub(r"[\w.+-]+@[\w-]+\.[\w.]+", "<email>", s)
    return s if len(s) <= n else s[:n] + f"...(+{len(s) - n} chars)"


def trim(o, n=120):
    if isinstance(o, str):
        return clean(o, n)
    if isinstance(o, list):
        return [trim(x, n) for x in o[:4]] + ([f"<+{len(o) - 4} more>"] if len(o) > 4 else [])
    if isinstance(o, dict):
        return {k: trim(v, n) for k, v in o.items() if k not in ("signature", "accountUuid", "organizationUuid", "preCompactOrganizations")}
    return o


def records(path):
    out = []
    p = pathlib.Path(path)
    if not p.is_file():
        return out
    for line in p.read_text(encoding="utf-8").splitlines():
        try:
            out.append(json.loads(line))
        except ValueError:
            out.append({"type": "?unparsed"})
    return out


def kind(rec):
    """A record's type, with the detail that tells its sub-kinds apart."""
    t = rec.get("type", "?")
    if t == "attachment":
        return "attachment/" + str((rec.get("attachment") or {}).get("type"))
    if t == "queue-operation":
        return "queue-operation/" + str(rec.get("operation"))
    if t == "system" and rec.get("subtype"):
        return "system/" + rec["subtype"]
    return t


FLAGS = ("isMeta", "isSidechain", "isCompactSummary", "isVisibleInTranscriptOnly")


def _start(text):
    """How a text begins, as far as that says who wrote it: a tag, a bracketed marker, or neither."""
    s = text.lstrip()
    if s.startswith("<"):
        return "<" + re.split(r"[\s>]", s[1:], maxsplit=1)[0] + ">"
    m = re.match(r"\[[A-Za-z][A-Za-z -]{2,60}", s)
    if m:
        return m.group(0).rstrip() + ("]" if s[m.end():m.end() + 1] == "]" else " ...]")
    return "plain text"


def user_shape(rec):
    """What a record typed "user" (or a queue-operation enqueue) looks like, without its text."""
    c = (rec.get("message") or {}).get("content") if rec.get("type") == "user" else rec.get("content")
    if isinstance(c, str):
        content = "string: " + _start(c)
    elif isinstance(c, list):
        kinds = sorted({b.get("type", "?") for b in c if isinstance(b, dict)})
        content = "list: " + ",".join(kinds)
        texts = [b.get("text", "") for b in c if isinstance(b, dict) and b.get("type") == "text"]
        if texts and kinds == ["text"]:
            content += " (" + _start(texts[0]) + ")"
    else:
        content = type(c).__name__
    return {
        "type": kind(rec),
        "content": content,
        "flags": [f for f in rec if f.startswith("is") and rec[f] is True],
        "origin.kind": (rec.get("origin") or {}).get("kind"),
        "promptSource": rec.get("promptSource"),
        "has_toolUseResult": "toolUseResult" in rec,
    }


def listed(path):
    """What the kit's extractor lists for a transcript: [(timestamp, session id, text)]."""
    return extractor.human_messages(pathlib.Path(path))


def save_case(case):
    RAW.mkdir(exist_ok=True)
    cases = json.loads(CASES.read_text(encoding="utf-8")) if CASES.is_file() else {}
    cases[case["name"]] = case
    CASES.write_text(json.dumps(cases, indent=1), encoding="utf-8")
