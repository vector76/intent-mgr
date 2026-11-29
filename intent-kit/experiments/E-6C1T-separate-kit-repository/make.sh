#!/bin/bash
# make.sh SRC_KIT DEST LAYOUT   (LAYOUT: separate | tracked)
set -e
SRC="$1"; DEST="$2"; LAYOUT="$3"
rm -rf "$DEST"; mkdir -p "$DEST"; cd "$DEST"
git init -q -b main .
git config user.name Lab; git config user.email lab@example.invalid
echo "code" > main.go
mkdir -p .claude
if [ "$LAYOUT" = separate ]; then
  # the upstream's own CLAUDE.md, untouched (R-K2X9); the hooks in an untracked local settings file (R-P0TK)
  printf '# Lab\n\nThe upstream project.\n' > CLAUDE.md
  cp "$SRC/../.claude/settings.json" .claude/settings.local.json
  echo "/.claude/settings.local.json" >> .git/info/exclude
else
  cp "$SRC/../.claude/settings.json" .claude/settings.json
  printf '# Lab\n\n@intent-kit/METHOD-RULES.md\n' > CLAUDE.md
fi
mkdir -p intent-kit/intent/log intent-kit/plan/decisions intent-kit/plan/lessons intent-kit/experiments intent-kit/research intent-kit/concepts
cp -r "$SRC/tools" "$SRC/githooks" intent-kit/
rm -rf intent-kit/tools/__pycache__
cp "$SRC/config.json" "$SRC/METHOD.md" "$SRC/METHOD-RULES.md" "$SRC/.gitignore" intent-kit/
cp "$SRC/intent/README.md" intent-kit/intent/
printf '# Vision\n\nA lab.\n\n## Open questions and tensions\n\nNone.\n' > intent-kit/intent/vision.md
printf '# Requirements\n\n- **R-0AAA (target).** A thing. (I-0001)\n' > intent-kit/plan/requirements.md
for d in decisions lessons; do touch intent-kit/plan/$d/.keep; done
for d in experiments research concepts intent/log; do touch intent-kit/$d/.keep; done
if [ "$LAYOUT" = separate ]; then
  echo "/intent-kit/" >> .git/info/exclude
  git add -A; git commit -q -m "code only"
  (cd intent-kit && git init -q -b main . && git config user.name Lab && git config user.email lab@example.invalid \
     && git config core.hooksPath githooks && git config intent-kit.name Lab && (cd .. && python intent-kit/tools/kit.py render >/dev/null) && git add -A && git update-index --chmod=+x githooks/prepare-commit-msg && git commit -q -m "kit")
else
  git config core.hooksPath intent-kit/githooks; git config intent-kit.name Lab
  git add -A; git update-index --chmod=+x intent-kit/githooks/prepare-commit-msg; git commit -q -m "project with kit"
fi
