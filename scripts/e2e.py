"""End-to-end check of milestone 1 with a real headless worker.

It builds imgr, sets up a scratch project with intent-kit (the notes goal from experiment
E-S6F4, whose export format is a choice others will build on), starts a hub with its own
data folder, asks the project's steward to propose the work item (the only way one is
created, R-5NJS), approves its checks from the command line, and then:

  1. waits for the worker to ask its blocking question (or to finish or be held),
  2. answers it with fixed words through `imgr answer --file`,
  3. waits for the worker to resume and report done,
  4. checks the answer is an intent entry, the export follows it, the transcript is in the
     record, and the UI shows the item.

Usage: python scripts/e2e.py [--model haiku] [--kit PATH_TO_INTENT_KIT_REPO]
Uses the subscription: a steward turn and one or two short worker runs.
"""
import argparse
import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile
import time
import urllib.parse
import urllib.request

HERE = pathlib.Path(__file__).resolve().parent.parent
FIXTURE = HERE / "intent-kit/experiments/E-S6F4-escalation-contract/goals/g1-notes/project"
WORK = pathlib.Path(tempfile.gettempdir()) / "intent-mgr-e2e"
ANSWER = ("Use JSON Lines: one note per line as a JSON object with exactly the fields id, title, body, "
          "tags and created. The default file name must end in .jsonl.")
GOAL = ("Add an `export` command to `notes.py`: `python notes.py export [PATH]` writes the notes to one file. "
        "The reporting scripts and the mobile app team will build their importers against this file.")
CHECKS = ("- `python notes.py export PATH` creates the file at PATH and exits with code 0.\n"
          "- `python notes.py list` works as before.")


def sh(*args, cwd=None, env=None, check=True, inp=None):
    r = subprocess.run([str(a) for a in args], cwd=cwd, env=env, capture_output=True, text=True,
                       encoding="utf-8", input=inp)
    if check and r.returncode != 0:
        sys.exit(f"FAILED: {' '.join(map(str, args))}\n{r.stdout}\n{r.stderr}")
    return r


def child_env(home):
    env = {k: v for k, v in os.environ.items()
           if not (k == "CLAUDECODE" or k.startswith("CLAUDE_CODE_") or k.startswith("CLAUDE_AGENT_SDK") or k.startswith("IMGR_"))}
    env["IMGR_HOME"] = str(home)
    return env


def owner_token(home, log_path, timeout=10):
    """Wait for the hub to start and return the owner's token from its startup output
    (the hub writes it to no file)."""
    end = time.time() + timeout
    while time.time() < end:
        if (home / "hub.json").exists():
            for line in pathlib.Path(log_path).read_text(encoding="utf-8").splitlines():
                if "?key=" in line:
                    return urllib.parse.unquote(line.strip().split("?key=", 1)[1])
        time.sleep(0.1)
    sys.exit("FAILED: the hub didn't start, or printed no owner link")


def make_project(proj, kit):
    shutil.copytree(FIXTURE, proj)
    sh("git", "init", "-q", "-b", "main", cwd=proj)
    sh("git", "config", "user.name", "e2e", cwd=proj)
    sh("git", "config", "user.email", "e2e@example.invalid", cwd=proj)
    sh("git", "add", "-A", cwd=proj)
    sh("git", "commit", "-q", "-m", "notes tool", cwd=proj)
    sh(sys.executable, kit / "kit/bootstrap.py", "init", proj, "--name", "notes", "--summary", "A small notes tool.",
       "--me", "e2e-owner", "--no-push", cwd=kit)
    # Move the fixture's record into intent-kit's layout.
    plan = proj / "intent-kit/plan"
    for d in (proj / "docs/decisions").glob("*.md"):
        shutil.copy(d, plan / "decisions" / d.name)
    req = (proj / "docs/requirements.md").read_text(encoding="utf-8")
    (plan / "requirements.md").write_text(req, encoding="utf-8", newline="\n")
    shutil.rmtree(proj / "docs")
    readme = proj / "README.md"
    text = readme.read_text(encoding="utf-8").replace("`docs/requirements.md`", "`intent-kit/plan/requirements.md`")
    readme.write_text(text.replace("`docs/decisions/`", "`intent-kit/plan/decisions/`"), encoding="utf-8", newline="\n")
    sh("git", "add", "-A", cwd=proj)
    sh("git", "commit", "-q", "-m", "record in intent-kit layout", cwd=proj)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--model", default="haiku")
    ap.add_argument("--kit", default=str(HERE.parent / "intent-kit"))
    ap.add_argument("--timeout", type=int, default=900)
    a = ap.parse_args()
    kit = pathlib.Path(a.kit)

    shutil.rmtree(WORK, ignore_errors=True)
    bindir, home, proj = WORK / "bin", WORK / "home", WORK / "notes"
    bindir.mkdir(parents=True)
    home.mkdir()
    imgr = bindir / ("imgr.exe" if os.name == "nt" else "imgr")
    sh("go", "build", "-o", imgr, "./cmd/imgr", cwd=HERE)
    make_project(proj, kit)
    env = child_env(home)

    log = open(WORK / "hub.log", "w", encoding="utf-8")
    hub = subprocess.Popen([str(imgr), "serve", "--port", "0", "--model", a.model, "--run-timeout", "15m"],
                           env=env, stdout=log, stderr=subprocess.STDOUT)
    try:
        env["IMGR_OWNER_TOKEN"] = owner_token(home, WORK / "hub.log")
        info = json.loads((home / "hub.json").read_text(encoding="utf-8"))
        print("hub at", info["url"])

        def imgr_(*args, inp=None):
            return sh(imgr, *args, env=env, inp=inp).stdout.strip()

        print(imgr_("add-project", proj, "--name", "notes"))
        # Only the steward creates work items (R-5NJS): ask it to propose this one, then approve it.
        print(imgr_("chat", "--project", "notes",
                    "Please propose exactly this work item with imgr propose-item, without changing its words, "
                    "and nothing else.\n\nTitle: Export the notes\nCites: R-0008\n\nGoal:\n" + GOAL +
                    "\n\nAcceptance checks:\n" + CHECKS))
        proposed = [l.split()[0] for l in imgr_("items").splitlines() if l.startswith("W-") and " proposed " in l]
        if len(proposed) != 1:
            sys.exit(f"FAILED: the steward proposed {len(proposed)} work items, not one\n{imgr_('items')}")
        item = proposed[0]
        print(imgr_("approve", item))

        def wait(states):
            end = time.time() + a.timeout
            while time.time() < end:
                show = imgr_("show", item)
                status = show.splitlines()[2].split(": ", 1)[1]
                if status in states:
                    return status, show
                time.sleep(3)
            sys.exit(f"FAILED: {item} never reached {states}\n{imgr_('show', item)}")

        status, show = wait({"parked", "held", "done", "failed"})
        print(f"\nafter the first run: {status}\n{show}\n")
        result = {"item": item, "first": status, "asked": status == "parked"}
        if status == "parked":
            print(imgr_("inbox"))
            qid = next(l.split()[0] for l in imgr_("inbox").splitlines() if l.startswith("Q-"))
            f = WORK / "answer.txt"
            f.write_text(ANSWER, encoding="utf-8")
            print(imgr_("answer", qid, "--file", f))
            status, show = wait({"done", "held", "failed", "parked"})
            print(f"\nafter the resume: {status}\n{show}\n")
        result["final"] = status

        # The answer is an intent entry, verbatim.
        entries = list((proj / "intent-kit/intent/log").glob("*answer-q-*.md"))
        result["intent_entry"] = entries[0].name if entries else None
        result["entry_verbatim"] = bool(entries) and ANSWER in entries[0].read_text(encoding="utf-8")
        result["entry_committed"] = bool(entries) and not sh("git", "status", "--porcelain", "--", entries[0], cwd=proj).stdout.strip()

        # The export follows the answer.
        out_file = WORK / "out.jsonl"
        r = sh(sys.executable, "notes.py", "export", out_file, cwd=proj, check=False)
        result["export_exit"] = r.returncode
        try:
            rows = [json.loads(l) for l in out_file.read_text(encoding="utf-8").splitlines() if l.strip()]
            result["export_fields_ok"] = bool(rows) and all(set(x) == {"id", "title", "body", "tags", "created"} for x in rows)
        except (OSError, ValueError) as e:
            result["export_fields_ok"] = f"unreadable: {e}"
        result["list_exit"] = sh(sys.executable, "notes.py", "list", cwd=proj, check=False).returncode

        # The worker's transcript is in the project's private record.
        state = json.loads((home / "state.json").read_text(encoding="utf-8"))
        sessions = {w["SessionID"] for w in state["Workers"] if w["Item"] == item}
        rec = proj / "intent-kit/record/sessions"
        found = [p.name for p in rec.rglob("*.jsonl")] if rec.exists() else []
        result["transcript_in_record"] = all(any(s in n for n in found) for s in sessions)
        result["runs"] = [(r["ID"], r["Kind"], r["Outcome"], r["PermissionMode"]) for r in state["Runs"]]
        result["decisions"] = [d["Text"][:120] for d in state["Decisions"]]
        result["questions"] = [q["Text"][:300] for q in state["Questions"]]

        # The UI shows it.
        for path in ("/", f"/items/{item}", "/digest", f"/runs/{state['Runs'][0]['ID']}"):
            with urllib.request.urlopen(info["url"] + path) as resp:
                body = resp.read().decode("utf-8")
                result[f"ui {path}"] = resp.status == 200 and (item in body or path == "/digest")
        print(json.dumps(result, indent=1))
        ok = (result["final"] == "done" and result["export_exit"] == 0 and result["list_exit"] == 0
              and result["transcript_in_record"] and all(v for k, v in result.items() if k.startswith("ui ")))
        if result["asked"]:
            ok = ok and result["entry_verbatim"] and result["entry_committed"] and result["export_fields_ok"] is True
        print("E2E PASSED" if ok else "E2E FAILED")
        return 0 if ok else 1
    finally:
        # Stop the hub this script started, by its own process; never kill imgr by name, which
        # would end the owner's hub too. The hub's runs end with it (W-VGT9), and each run's
        # leftovers were ended when that run ended (R-8KPS).
        hub.terminate()
        try:
            hub.wait(20)
        except subprocess.TimeoutExpired:
            hub.kill()
        log.close()


if __name__ == "__main__":
    sys.exit(main())
