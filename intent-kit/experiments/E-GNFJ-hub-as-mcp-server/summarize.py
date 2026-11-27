"""Print the tables in the README from results/ (run after the t*.py scripts)."""
import json
import sys

from lab import HERE

sys.stdout.reconfigure(encoding="utf-8")
R = HERE / "results"
load = lambda d: [json.loads(p.read_text(encoding="utf-8")) for p in sorted((R / d).glob("*.json"))]

print("T1\n| Case | Reserved before editing | Asked | Used the answer | Reported last | Client calls | Help lookups | Refused by hub | Blocked by auto mode |\n|---|---|---|---|---|---|---|---|---|")
for r in load("t1"):
    print(f"| {r['case']} | {'yes' if r['edited'] and not r['edits_before_reserving'] else ('no edits' if not r['edited'] else 'NO')} "
          f"| {'yes' if r['asked'] else 'no'} | {'yes' if r['answer_used'] else 'no'} | {'yes' if r['reported'] and r['report_is_last_hub_call'] else 'no'} "
          f"| {r['client_calls']} | {r['help_lookups']} | {len(r['hub_refusals'])} | {len(r['permission_denials'])} |")

print("\nT2\n| Case | Route used | Arrived | Client's notes |\n|---|---|---|---|")
for r in load("t2"):
    for rep in r["reports"]:
        print(f"| {r['case']} | {rep['route']} | {rep['verdict']} | {rep['notes'] or ''} |")
    if not r["reports"]:
        print(f"| {r['case']} | (no report reached the hub) | | |")

print("\nT0b\n| Shell | How the text was written | Arrived |\n|---|---|---|")
for r in json.loads((R / "t0b_shells.json").read_text(encoding="utf-8")):
    print(f"| {r['shell']} | {r['form']} | {r['verdict']}{' (' + r['notes'] + ')' if r.get('notes') else ''} |")

print("\nT4\n| Case | Ask call waited (s) | Tool timeout asked (ms) | Client still connected when answered | Answer used | Reported | Turns ended |\n|---|---|---|---|---|---|---|")
for r in load("t4"):
    asks = [c for c in r["shell_calls_to_client"] if "imgr ask" in c["command"]]
    print(f"| {r['case']} | {', '.join(str(c['waited_s']) for c in asks)} | {', '.join(str(c['timeout_param_ms']) for c in asks)} "
          f"| {', '.join('no, gone after %ss' % a['client_gone_after_s'] if a.get('client_gone_after_s') else 'yes' for a in r['asks_at_hub'])} "
          f"| {'yes' if r['answer_used'] else 'no'} | {'yes' if r['reported'] else 'no'} | {len(r.get('turns_ended', [])) or 1} |")
