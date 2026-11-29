#!/bin/bash
# run.sh PROJECT  -- exercise the kit's tools from the project folder; HOME isolated
P="$1"; L="$(cd "$(dirname "$P")" && pwd)"  # drafts and the isolated home go beside the scratch project
export USERPROFILE="$L/home-$(basename "$P")" HOME="$L/home-$(basename "$P")"
unset CLAUDE_CODE_SESSION_ID
export GIT_AUTHOR_NAME=Lab GIT_AUTHOR_EMAIL=lab@example.invalid GIT_COMMITTER_NAME=Lab GIT_COMMITTER_EMAIL=lab@example.invalid
cd "$P"
SID=11111111-2222-3333-4444-555555555555
MANG=$(python -c "import re,sys,pathlib;print(re.sub(r'[^A-Za-z0-9]','-',str(pathlib.Path(sys.argv[1]).resolve())))" "$P")
mkdir -p "$HOME/.claude/projects/$MANG"
printf '%s\n' '{"type":"user","sessionId":"'$SID'","timestamp":"2026-11-28T10:00:00.000Z","message":{"role":"user","content":"I want the lab to keep its kit separate."}}' \
  '{"type":"assistant","sessionId":"'$SID'","timestamp":"2026-11-28T10:00:05.000Z","message":{"role":"assistant","content":[{"type":"text","text":"OK."}]}}' > "$HOME/.claude/projects/$MANG/$SID.jsonl"
step() { echo; echo "=== $*"; "$@" 2>&1 | sed 's/^/    /'; echo "    [exit ${PIPESTATUS[0]}]"; }
step python intent-kit/tools/kit.py record
step python intent-kit/tools/capture_session.py --all --commit
step python intent-kit/tools/extract_human_messages.py $SID --list
printf -- '---\nid: {ID}\ndate: 2026-11-28\nauthor: Lab\nsession: %s\n---\n\nI want the lab to keep its kit separate.\n' $SID > "$L/intent.md"
step python intent-kit/tools/entry.py intent --slug lab-one --file "$L/intent.md"
step python intent-kit/tools/entry.py intent --slug lab-two --file "$L/intent.md" --no-commit
W=$(ls intent-kit/intent/log/I-*-lab-two.md 2>/dev/null)
echo "    (waiting entry: $W)"
echo "more" >> intent-kit/intent/vision.md
step python intent-kit/tools/entry.py docs -m "lab vision" --entry "$W"
step python intent-kit/tools/entry.py intent --slug lab-three --file "$L/intent.md" --no-commit
step python intent-kit/tools/entry.py docs --entries-only
printf -- '---\nid: {ID}\ndate: 2026-11-28\nstatus: provisional\nfrom: [R-0AAA]\nagreed_by: []\n---\n# A lab decision\n\n**Decision:** x.\n' > "$L/dec.md"
step python intent-kit/tools/entry.py decision --slug lab-dec --file "$L/dec.md"
step python intent-kit/tools/entry.py id R
step python intent-kit/tools/kit.py check
echo; echo "=== code repo"; git status --short; git log --oneline
if [ -d intent-kit/.git ]; then echo "=== kit repo"; git -C intent-kit status --short; git -C intent-kit log --oneline; fi
echo "=== record repo"; git -C intent-kit/record log --oneline
