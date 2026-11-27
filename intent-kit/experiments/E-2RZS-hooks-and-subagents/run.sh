#!/usr/bin/env bash
# usage: run.sh <lab-folder> <run-name> <prompt> [extra claude args...]
# Runs `claude -p` in the lab folder (see make_lab.py) with a clean environment,
# so that what the hooks see is what claude sets and not what the calling
# session leaked. Output: <lab>/logs/<run-name>/{stream.jsonl,stderr.txt,hooks.jsonl}
# MODEL=sonnet picks another model (default haiku, to save quota).
lab="$1"; name="$2"; prompt="$3"; shift 3
cd "$lab" || exit 1
mkdir -p "logs/$name"
env -i PATH="$PATH" SYSTEMROOT="$SYSTEMROOT" WINDIR="$WINDIR" COMSPEC="$COMSPEC" \
  PATHEXT="$PATHEXT" USERPROFILE="$USERPROFILE" HOMEDRIVE="$HOMEDRIVE" \
  HOMEPATH="$HOMEPATH" APPDATA="$APPDATA" LOCALAPPDATA="$LOCALAPPDATA" \
  TEMP="$TEMP" TMP="$TMP" USERNAME="$USERNAME" PROGRAMFILES="$PROGRAMFILES" \
  PROGRAMDATA="$PROGRAMDATA" SYSTEMDRIVE="$SYSTEMDRIVE" HUB_SESSION=hub-test-1 \
  claude -p "$prompt" --model "${MODEL:-haiku}" --output-format stream-json --verbose "$@" \
  < /dev/null > "logs/$name/stream.jsonl" 2> "logs/$name/stderr.txt"
echo "exit=$?"
[ -f logs/hooks.jsonl ] && mv logs/hooks.jsonl "logs/$name/hooks.jsonl"
