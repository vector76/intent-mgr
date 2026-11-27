"""T4: exit codes and final events for failures. None of these should reach the model
except the last (max-turns), which makes one tiny tool call."""
import json
import subprocess
import uuid

from headless import Claude, MODEL, WORKDIR, child_env, claude_exe, result_summary

out = {}
WORKDIR.mkdir(parents=True, exist_ok=True)


def plain(args, stdin_text=""):
    """Run claude to completion with no stream handling; report exit code, stdout, stderr."""
    r = subprocess.run(
        [claude_exe()] + args, cwd=WORKDIR, env=child_env(), input=stdin_text.encode(), capture_output=True, timeout=120
    )
    return {
        "args": args,
        "exit_code": r.returncode,
        "stdout": r.stdout.decode("utf-8", "replace")[:400],
        "stderr": r.stderr.decode("utf-8", "replace")[:400],
    }


def streamed(name, args, lines=None, raw=None):
    c = Claude(name, args)
    if raw is not None:
        c.send_raw(raw)
    for text in lines or []:
        c.user(text)
    r = c.read_result(60)
    c.close_stdin()
    code = c.wait(60)
    return {"result": result_summary(r), "exit_code": code, "event_kinds": c.kinds(), "stderr": c.stderr[-4:]}


SJ = ["-p", "--output-format", "stream-json", "--verbose", "--model", MODEL]

# a. unknown flag
out["a_bad_flag"] = plain(["-p", "--no-such-flag", "hi"])

# b. resume an ID that does not exist (valid UUID), and one that is not a UUID
out["b_resume_missing_uuid"] = plain(SJ + ["--resume", str(uuid.uuid4())], "hi")
out["b_resume_not_uuid"] = plain(SJ + ["--resume", "no-such-session"], "hi")

# c. stream-json output without --verbose
out["c_stream_json_without_verbose"] = plain(["-p", "--output-format", "stream-json", "--model", MODEL], "hi")

# d. --session-id that is not a UUID
out["d_session_id_not_uuid"] = plain(SJ + ["--session-id", "abc"], "hi")

# e. no prompt at all (empty stdin)
out["e_no_input"] = plain(SJ)

# f. a line on stdin that is not JSON
out["f_malformed_stdin"] = streamed("t4f_malformed_stdin", ["--tools", ""], raw="this is not json\n")

# g. valid JSON of an unknown type
out["g_unknown_type_stdin"] = streamed("t4g_unknown_type", ["--tools", ""], raw='{"type":"bogus"}\n')

# h. a model name that does not exist: fails inside the run
out["h_bad_model"] = plain(["-p", "--output-format", "stream-json", "--verbose", "--model", "no-such-model-xyz"], "hi")

# i. run stopped by --max-turns (not in --help, but the SDK passes it)
out["i_max_turns"] = streamed(
    "t4i_max_turns",
    ["--allowedTools", "Bash(echo:*)", "--max-turns", "1"],
    lines=["Use the Bash tool to run `echo hi`, then reply: done"],
)

print(json.dumps(out, indent=1))
