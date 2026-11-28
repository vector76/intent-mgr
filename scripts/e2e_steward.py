"""End-to-end check of the steward with real headless runs.

On a scratch copy of the notes project (see e2e.py) it:
  1. tells the steward in chat what the owner wants, and waits for the reply;
  2. checks the owner's words became an intent entry verbatim, the vision changed and was
     committed, and a work item was proposed (not approved);
  3. approves that item so a worker runs; if the worker asks a question, checks the steward
     saw it (a restatement or a merge is optional), answers it, and waits for the worker;
  4. checks the steward was told the answer.

Usage: python scripts/e2e_steward.py [--steward-model sonnet] [--worker-model haiku]
Uses the subscription: a few steward turns and one or two worker runs.
"""
import argparse
import json
import pathlib
import shutil
import subprocess
import sys
import time

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import e2e  # noqa: E402

WORDS = ("The notes tool should be able to export all notes to a single file that other programs can import: "
         "the reporting scripts and the mobile app team will build importers against it. "
         "Please record that and propose a work item for it.")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--steward-model", default="sonnet")
    ap.add_argument("--worker-model", default="haiku")
    ap.add_argument("--kit", default=str(e2e.HERE.parent / "intent-kit"))
    a = ap.parse_args()
    work = e2e.WORK.parent / "intent-mgr-e2e-steward"
    shutil.rmtree(work, ignore_errors=True)
    bindir, home, proj = work / "bin", work / "home", work / "notes"
    bindir.mkdir(parents=True)
    home.mkdir()
    imgr = bindir / "imgr.exe"
    e2e.sh("go", "build", "-o", imgr, "./cmd/imgr", cwd=e2e.HERE)
    e2e.make_project(proj, pathlib.Path(a.kit))
    env = e2e.child_env(home)
    log = open(work / "hub.log", "w", encoding="utf-8")
    hub = subprocess.Popen([str(imgr), "serve", "--port", "0", "--model", a.worker_model, "--run-timeout", "15m"],
                           env=env, stdout=log, stderr=subprocess.STDOUT)
    result = {}

    def run(*args, check=True):
        return e2e.sh(imgr, *args, env=env, check=check).stdout.strip()

    def state():
        return json.loads((home / "state.json").read_text(encoding="utf-8"))

    def wait(cond, what, timeout=900):
        end = time.time() + timeout
        while time.time() < end:
            v = cond()
            if v:
                return v
            time.sleep(3)
        sys.exit(f"FAILED: timed out waiting for {what}")

    try:
        env["IMGR_OWNER_TOKEN"] = e2e.owner_token(home, work / "hub.log")
        print(run("add-project", proj, "--name", "notes"))
        print(run("settings", "--steward-model", a.steward_model))
        head0 = e2e.sh("git", "rev-parse", "HEAD", cwd=proj).stdout.strip()

        msg = work / "msg.txt"
        msg.write_text(WORDS, encoding="utf-8")
        t0 = time.time()
        reply = run("chat", "--project", "notes", "--file", msg)
        result["first_reply_seconds"] = round(time.time() - t0)
        print("\n--- steward's reply ---\n" + reply + "\n")

        st = state()
        owner_msgs = [m for m in st["Chat"] if m["From"] == "owner"]
        result["captured"] = bool(owner_msgs and owner_msgs[0].get("IntentID"))
        entries = [p for p in (proj / "intent-kit/intent/log").glob("*.md")
                   if "chat with the steward" in p.read_text(encoding="utf-8")]
        result["entry_verbatim"] = bool(entries) and WORDS in entries[0].read_text(encoding="utf-8")
        log_since = e2e.sh("git", "log", "--format=%s", f"{head0}..HEAD", cwd=proj).stdout
        result["commits_since"] = log_since.strip().splitlines()
        result["vision_changed"] = "intent-kit/intent/vision.md" in e2e.sh(
            "git", "diff", "--name-only", head0, "HEAD", cwd=proj).stdout
        proposed = [i for i in st["Items"] if i.get("ProposedBy") == "steward"]
        result["proposed"] = [(i["ID"], i["Title"], i["Status"], i.get("Cites")) for i in proposed]
        result["tree_clean"] = not e2e.sh("git", "status", "--porcelain", cwd=proj).stdout.strip()
        if not proposed:
            raise SystemExit("FAILED: the steward proposed no work item\n" + json.dumps(result, indent=1))
        item = proposed[0]["ID"]
        print(run("show", item))

        # Approve it and let a worker run.
        print(run("approve", item))
        it = wait(lambda: next((i for i in state()["Items"] if i["ID"] == item and i["Status"] in ("parked", "held", "done", "failed")), None), "the worker")
        result["worker_first"] = it["Status"]
        if it["Status"] == "parked":
            q = next(q for q in state()["Questions"] if q["Item"] == item)
            # Give the steward a chance to look at the question.
            wait(lambda: next((s for s in state()["Stewards"] if s["State"] == "idle" and not s.get("Inbox")), None), "the steward to see the question", 600)
            q = next(x for x in state()["Questions"] if x["ID"] == q["ID"])
            result["restated"] = q.get("Restated", "")
            print(run("inbox"))
            ans = work / "answer.txt"
            ans.write_text(e2e.ANSWER, encoding="utf-8")
            print(run("answer", q["ID"], "--file", ans))
            it = wait(lambda: next((i for i in state()["Items"] if i["ID"] == item and i["Status"] in ("held", "done", "failed")), None), "the resumed worker")
            result["worker_final"] = it["Status"]
            # The steward was told the answer, and took a turn on it.
            wait(lambda: next((s for s in state()["Stewards"] if s["State"] == "idle" and not s.get("Inbox")), None), "the steward to take the answer", 600)
        result["steward_turns"] = [(r["ID"], r["Kind"], r["Outcome"], r["Model"]) for r in state()["Runs"] if r["Worker"].startswith("steward")]
        result["worker_runs"] = [(r["ID"], r["Kind"], r["Outcome"]) for r in state()["Runs"] if not r["Worker"].startswith("steward")]
        print(run("chat-log", "notes"))
        print(json.dumps(result, indent=1))
        ok = result["captured"] and result["entry_verbatim"] and result["vision_changed"] and proposed[0]["Status"] == "proposed"
        print("STEWARD E2E PASSED" if ok else "STEWARD E2E FAILED")
        return 0 if ok else 1
    finally:
        hub.terminate()
        try:
            hub.wait(20)
        except subprocess.TimeoutExpired:
            hub.kill()
        log.close()


if __name__ == "__main__":
    sys.exit(main())
