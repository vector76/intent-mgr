"""Run goals x contracts x repeats, a few workers at a time. Runs already in raw/ are skipped.

Usage:
  python run_matrix.py --model haiku --reps 1-4 [--goals g1-notes ...] [--contracts k0-none ...] [--jobs 3]
  python run_matrix.py --resume NAME [NAME ...]      resume runs that asked, with the stand-in owner's answer
  python run_matrix.py --packet g1-notes k2-three-kinds   print one goal packet
"""
import argparse
import concurrent.futures
import json
import sys

import lab


def line(s):
    hub = [e.get("command") for e in s["hub_log"]]
    lim = util(s)
    return (f"{s['name']:<26} {s['phase']:<8} turns {s['result'].get('num_turns')!s:>3}  "
            f"{(s['result'].get('duration_ms') or 0) / 1000:>5.0f}s  ${s['result'].get('total_cost_usd') or 0:.2f}  "
            f"hub: {' '.join(hub) or '-'}  | 5h {lim.get('five_hour')} 7d {lim.get('seven_day')}")


STOP_AT = 0.90  # of the five-hour subscription window: start no new run past this
_stop = []


def util(s):
    w = ((s.get("rate_limit") or {}).get("rate_limit_info") or {}).get("unifiedWindows") or {}
    return {k: v.get("utilization") for k, v in w.items()}


def guarded(fn, *args):
    if _stop:
        return None
    s = fn(*args)
    if (util(s).get("five_hour") or 0) >= STOP_AT:
        _stop.append(1)
    return s


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--model", default="haiku")
    ap.add_argument("--reps", default="1")
    ap.add_argument("--goals", nargs="*", default=lab.GOALS)
    ap.add_argument("--contracts", nargs="*", default=lab.CONTRACTS)
    ap.add_argument("--jobs", type=int, default=3)
    ap.add_argument("--resume", nargs="*")
    ap.add_argument("--packet", nargs=2)
    ap.add_argument("--force", action="store_true")
    a = ap.parse_args()
    if a.packet:
        sys.stdout.buffer.write(lab.packet(*a.packet).encode("utf-8"))
        return
    lab.build_client()
    jobs = []
    if a.resume is not None:
        for name in a.resume:
            if a.force or not (lab.RAW / f"{name}.resume.summary.json").exists():
                jobs.append((lab.resume_worker, (name,)))
    else:
        lo, _, hi = a.reps.partition("-")
        for rep in range(int(lo), int(hi or lo) + 1):
            for g in a.goals:
                for k in a.contracts:
                    if a.force or not (lab.RAW / f"{lab.run_name(g, k, a.model, rep)}.summary.json").exists():
                        jobs.append((lab.run_worker, (g, k, a.model, rep)))
    print(f"{len(jobs)} runs to do", flush=True)
    with concurrent.futures.ThreadPoolExecutor(a.jobs) as pool:
        for f in concurrent.futures.as_completed([pool.submit(guarded, fn, *args) for fn, args in jobs]):
            try:
                r = f.result()
                print(line(r) if r else "skipped: the five-hour window is nearly used up", flush=True)
            except Exception as e:
                print("FAILED:", type(e).__name__, e, flush=True)


if __name__ == "__main__":
    main()
