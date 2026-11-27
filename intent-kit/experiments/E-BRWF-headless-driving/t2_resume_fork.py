"""T2: session IDs, --resume, --fork-session, --session-id, and resuming from another directory."""
import json
import pathlib
import tempfile
import uuid

from headless import Claude, WORKDIR, result_summary, transcript_path, transcript_summary

out = {}


def one_shot(name, args, prompt, cwd=None):
    """Plain `claude -p` with the prompt as text on stdin, stream-json output.

    The prompt goes on stdin, not as an argument: `--tools` and `--allowedTools`
    take several values, so a prompt placed after them is taken as a tool name
    (observed: "Input must be provided either through stdin or as a prompt argument").
    """
    c = Claude(name, args, cwd=cwd, stream_input=False)
    c.send_raw(prompt)
    c.close_stdin()
    r = c.read_result(120)
    code = c.wait(60)
    return c, {
        "result": result_summary(r),
        "exit_code": code,
        "session_ids_seen": c.session_ids(),
        "event_kinds": c.kinds(),
        "stderr": c.stderr[-5:],
    }


def tsum(sid, cwd=WORKDIR):
    s = transcript_summary(transcript_path(sid, cwd))
    s.pop("types", None)
    return s


# a. base session
c, out["a_base"] = one_shot("t2a_base", ["--tools", ""], "The code word is kiwi. Reply with just: ok")
A = c.session_ids()[0]
out["a_base"]["transcript"] = tsum(A)

# b. resume: same ID, same file?
c, out["b_resume"] = one_shot("t2b_resume", ["--tools", "", "--resume", A], "What is the code word? One word.")
out["b_resume"]["same_id_as_base"] = c.session_ids() == [A]
out["b_resume"]["base_transcript_after"] = tsum(A)

# c. fork: new ID, new file; what is in it, and is the original left alone?
c, out["c_fork"] = one_shot(
    "t2c_fork", ["--tools", "", "--resume", A, "--fork-session"], "What is the code word? One word."
)
B = c.session_ids()[0]
out["c_fork"]["new_id"] = B != A
out["c_fork"]["fork_transcript"] = tsum(B)
out["c_fork"]["base_transcript_after"] = tsum(A)
fork_first = json.loads(transcript_path(B, WORKDIR).read_text(encoding="utf-8").splitlines()[0])
out["c_fork"]["fork_first_record_keys"] = sorted(fork_first)
recs = [json.loads(l) for l in transcript_path(B, WORKDIR).read_text(encoding="utf-8").splitlines()]
out["c_fork"]["records_with_forkedFrom"] = sum(1 for r in recs if "forkedFrom" in r)
out["c_fork"]["forkedFrom_example"] = next((r["forkedFrom"] for r in recs if "forkedFrom" in r), None)

# d. caller-chosen ID for a new session
chosen = str(uuid.uuid4())
c, out["d_session_id"] = one_shot("t2d_session_id", ["--tools", "", "--session-id", chosen], "Reply with just: ok")
out["d_session_id"]["got_chosen_id"] = c.session_ids() == [chosen]

# e. same chosen ID again (already in use)
c, out["e_session_id_reused"] = one_shot(
    "t2e_session_id_reused", ["--tools", "", "--session-id", chosen], "Reply with just: ok"
)

# f. caller-chosen ID for a fork
chosen_fork = str(uuid.uuid4())
c, out["f_fork_with_chosen_id"] = one_shot(
    "t2f_fork_chosen",
    ["--tools", "", "--resume", A, "--fork-session", "--session-id", chosen_fork],
    "What is the code word? One word.",
)
out["f_fork_with_chosen_id"]["got_chosen_id"] = c.session_ids() == [chosen_fork]

# g. resume with stream-json input, two more turns in one process
c = Claude("t2g_resume_stream", ["--tools", "", "--resume", A])
c.user("Reply with the code word backwards. One word.")
r1 = c.read_result()
c.user("And how many letters does it have? Just the number.")
r2 = c.read_result()
c.close_stdin()
out["g_resume_stream_input"] = {
    "turn1": result_summary(r1),
    "turn2": result_summary(r2),
    "exit_code": c.wait(30),
    "same_id_as_base": c.session_ids() == [A],
}

# h. resume from a different working directory
other = pathlib.Path(tempfile.gettempdir()) / "intent-mgr-E-BRWF-other"
c, out["h_resume_other_cwd"] = one_shot(
    "t2h_resume_other_cwd", ["--tools", "", "--resume", A], "What is the code word? One word.", cwd=other
)

out["ids"] = {"A_base": A, "B_fork": B}
print(json.dumps(out, indent=1))
