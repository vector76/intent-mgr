"""T1: several user turns to one `claude -p` process over stream-json stdin."""
import json
import time

from headless import Claude, result_summary, transcript_path, transcript_summary

c = Claude("t1_multiturn", ["--tools", ""])
out = {"cmd": c.cmd}

time.sleep(3)
out["events_before_first_input"] = c.kinds()  # is anything emitted before we send?

c.user("Reply with exactly the word: apple")
r1 = c.read_result()
out["turn1"] = result_summary(r1)
out["alive_after_turn1"] = c.alive()

time.sleep(2)
c.user("What word did you reply with last turn? Reply with just that word.")
r2 = c.read_result()
out["turn2"] = result_summary(r2)
out["alive_after_turn2"] = c.alive()

c.close_stdin()
out["exit_code_after_stdin_close"] = c.wait(30)
out["event_kinds"] = c.kinds()
out["session_ids_seen"] = c.session_ids()
sid = c.session_ids()[0]
out["transcript"] = transcript_summary(transcript_path(sid, c.cwd))
out["stderr"] = c.stderr[-5:]
print(json.dumps(out, indent=1))
