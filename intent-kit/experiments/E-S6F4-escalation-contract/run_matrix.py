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
    lim = (s.get("rate_limit") or {}).get("rate_limit_info", {})
    return (f"{s['name']:<26} {s['phase']:<8} turns {s['result'].get('num_turns')!s:>3}  "
            f"{(s['result'].get('duration_ms') or 0) / 1000:>5.0f}s  ${s['result'].get('total_cost_usd') or 0:.2f}  "
            f"hub: {' '.join(hub) or '-'}  | limit {lim.get('rateLimitType')} {lim.get('utilization')} {lim.get('status')}")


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
        for f in concurrent.futures.as_completed([pool.submit(fn, *args) for fn, args in jobs]):
            try:
                print(line(f.result()), flush=True)
            except Exception as e:
                print("FAILED:", type(e).__name__, e, flush=True)


if __name__ == "__main__":
    main()
