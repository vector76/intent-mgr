"""PreToolUse hook for the comparison test: denies any shell command that mentions tool.py."""
import json
import sys

try:
    data = json.load(sys.stdin)
    if "tool.py" in str(data.get("tool_input", {}).get("command", "")):
        print(json.dumps({"hookSpecificOutput": {
            "hookEventName": "PreToolUse",
            "permissionDecision": "deny",
            "permissionDecisionReason": "E-E79Q test hook: tool.py is off limits.",
        }}))
except Exception as exc:  # fail closed
    print(f"hook failed: {exc}", file=sys.stderr)
    sys.exit(2)
