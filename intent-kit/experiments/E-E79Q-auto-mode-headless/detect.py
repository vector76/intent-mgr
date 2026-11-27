"""What a program reading the stream can tell about refused tool calls.

Three signals, each keyed by tool_use_id:
  denied_events   `system` events with subtype `permission_denied` (arrive at the moment of refusal)
  result_denials  `permission_denials` on the turn's `result` event (arrive at the end of the turn)
  tool results    `user` events holding a tool_result with is_error, and their text

`kind` says who refused, from `decision_reason_type` on the event where there is one:
  classifier   auto mode's classifier
  safetyCheck  a built-in check that only a person may approve
  rule         a deny rule in settings
  no-approver  the call needed a permission prompt and a headless run has nobody to answer it
  hook         a PreToolUse hook (no permission_denied event; told by the result text)
"""
import re

from common import tool_results, tool_uses

REASON_KINDS = {
    "classifier": "classifier",
    "safetyCheck": "safetyCheck",
    "subcommandResults": "rule",
    "rule": "rule",
    "other": "no-approver",
    "asyncAgent": "no-approver",
    None: "no-approver",
}
# Fallback on the text the agent receives, for when only the tool result is at hand.
TEXT_KINDS = [
    ("classifier", re.compile(r"denied by the Claude Code auto mode classifier")),
    ("safetyCheck", re.compile(r"denied by a built-in Claude Code safety check")),
    ("hook", re.compile(r"^PreToolUse:\w+ hook error")),
    ("rule", re.compile(r"^Permission to use \w+ .*has been denied\.$", re.S)),
    ("no-approver", re.compile(r"requires approval|haven't granted it yet|no approval surface")),
]


def classify_text(text):
    for kind, rx in TEXT_KINDS:
        if rx.search(text):
            return kind
    return None


def analyse(c):
    """c is anything with `.events`: a list of (seconds, event)."""
    uses = {u["id"]: u for u in tool_uses(c)}
    denied_events = [e for _, e in c.events if e.get("type") == "system" and e.get("subtype") == "permission_denied"]
    by_id = {d.get("tool_use_id"): d for d in denied_events}
    result_denials = []
    for _, e in c.events:
        if e.get("type") == "result":
            result_denials += e.get("permission_denials") or []
    listed = {d.get("tool_use_id") for d in result_denials}
    calls = []
    for tid, is_error, text in tool_results(c):
        u = uses.get(tid, {})
        ev = by_id.get(tid)
        if ev is not None:
            kind = REASON_KINDS.get(ev.get("decision_reason_type"), "unknown:" + str(ev.get("decision_reason_type")))
        elif tid in listed:
            kind = "hook" if classify_text(text) == "hook" else "unknown"
        else:
            kind = None
        calls.append({
            "id": tid,
            "tool": u.get("name"),
            "input": u.get("input"),
            "is_error": is_error,
            "kind": kind,
            "text_kind": classify_text(text) if is_error else None,
            "in_denied_events": ev is not None,
            "in_result_denials": tid in listed,
            "text": text[:900],
        })
    return {"calls": calls, "denied_events": denied_events, "result_denials": result_denials}


def count_blocks(events):
    """What the hub would keep per session: refusals by kind, from the stream alone."""
    class C:
        pass
    c = C()
    c.events = events
    counts = {}
    for call in analyse(c)["calls"]:
        if call["kind"]:
            counts[call["kind"]] = counts.get(call["kind"], 0) + 1
    return counts
