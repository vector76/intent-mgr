package kit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The switch from the Python tools to imgr (R-BY45, R-NWN9): which imgr wrote a project's
// kit files, the hook commands that run imgr and do nothing quietly where it isn't
// installed, and the commit hook's work.

// FilesVersion is the version of the kit files this imgr writes: METHOD-RULES.md, the
// capture hooks, the commit hook and the config's shape. It goes up when imgr starts
// writing them in a way an older imgr would misread. imgr kit render records it in the
// kit's config.json under versionKey; an imgr that finds a higher number there says so and
// leaves the record alone (R-NWN9).
const FilesVersion = 1

// versionKey is the config key naming the version of the kit files a project has.
const versionKey = "imgr_kit_version"

// ErrNewerKit is what every kit command gives when the project's kit files were written by
// a newer imgr than this one.
var ErrNewerKit = errors.New("kit files written by a newer imgr")

// newerKit is that refusal, with what was found.
type newerKit struct{ msg string }

func (e *newerKit) Error() string   { return e.msg }
func (e *newerKit) Is(t error) bool { return t == ErrNewerKit }

// checkVersion refuses a kit whose files say they were written by a newer imgr. A value
// this imgr can't read as a whole number counts as newer: it can't know what it means.
func checkVersion(shownConfig string, raw map[string]any) error {
	v, ok := raw[versionKey]
	if !ok {
		return nil
	}
	n, isNum := v.(float64)
	if isNum && n == float64(int64(n)) && n <= FilesVersion {
		return nil
	}
	return &newerKit{fmt.Sprintf("this project's kit files were written by a newer imgr "+
		"(%s has %q: %v; this imgr writes %d). Update imgr: until then it changes nothing in the "+
		"record, and this session isn't recorded", shownConfig, versionKey, v, FilesVersion)}
}

// The capture hooks' commands. They run imgr capture-session from the project folder where
// imgr is installed, and otherwise do nothing, except that at session start the person is
// told the session isn't recorded and that imgr is the preferred way to work (I-AXBX,
// I-ANDC). A failing imgr never fails the hook: a Stop hook's exit code 2 would keep the
// agent from stopping.
const (
	notInstalledNotice = "intent-kit: imgr (Intent Manager) is not installed here, so this session is " +
		"not being recorded and the record is not being kept. imgr is the preferred way to work in this project."
	notInstalledContext = notInstalledNotice + " Tell the person so. Without imgr, attempt no command on " +
		"the record and change nothing in the kit folder; reading it (the vision, the requirements) is fine."
	failedNotice = "intent-kit: imgr capture-session failed, so this session may not be recorded. " +
		"imgr may be older than the kit files of this project: update it, then run imgr kit check."
	runCapture = `cd "$CLAUDE_PROJECT_DIR" && imgr capture-session`
	haveImgr   = `command -v imgr >/dev/null 2>&1`
)

// startHookOutput is a SessionStart hook's output, on one line: msg shown to the person and, if
// given, context for the agent.
func startHookOutput(msg, context string) string {
	type specific struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	}
	type output struct {
		SystemMessage string    `json:"systemMessage"`
		Specific      *specific `json:"hookSpecificOutput,omitempty"`
	}
	o := output{SystemMessage: msg}
	if context != "" {
		o.Specific = &specific{"SessionStart", context}
	}
	b, _ := json.Marshal(o)
	return string(b)
}

// hookCommandFor is the command the capture hook for this event runs.
func hookCommandFor(event string) string {
	if event != "SessionStart" {
		return "if " + haveImgr + "; then " + runCapture + " || true; fi"
	}
	return "if " + haveImgr + "; then " + runCapture + " || printf '%s\\n' '" + startHookOutput(failedNotice, "") +
		"'; else printf '%s\\n' '" + startHookOutput(notInstalledNotice, notInstalledContext) + "'; fi"
}

// isCaptureCommand says whether a hook command is the kit's capture hook: imgr's, or the
// Python tool's it replaces.
func isCaptureCommand(c string) bool {
	return strings.Contains(c, "imgr capture-session") || strings.Contains(c, "capture_session.py")
}

// CommitHook is the kit's commit hook, <kit folder>/githooks/prepare-commit-msg, in either
// layout. imgr adds the Session line; where imgr isn't installed the session isn't being
// recorded, so nothing is added, and a commit is never stopped over it.
const CommitHook = `#!/bin/sh
# Append "Session: <claude session id>" to commit messages, linking each commit
# to the transcript (in the private record repo) of the session that made it.
# Managed by intent-kit: imgr kit commit-msg does the work. Where imgr isn't installed
# the session isn't recorded, so nothing is added; the commit goes ahead either way.
command -v imgr >/dev/null 2>&1 || exit 0
imgr kit commit-msg "$@" || true
exit 0
`

// CommitMsg is the commit hook's work (git's prepare-commit-msg MSGFILE [SOURCE [SHA]]):
// the Session line of the session making the commit, from CLAUDE_CODE_SESSION_ID or else
// <kit folder>/.state/current-session, added unless the commit is a merge or the message
// has a Session line already. It never fails the commit: what goes wrong is printed.
func (k *Kit) CommitMsg(dir string, args []string, stderr io.Writer) {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "imgr kit commit-msg: git names the message file")
		return
	}
	if len(args) > 1 && args[1] == "merge" {
		return
	}
	sid := k.sessionID()
	if sid == "" {
		return
	}
	file := args[0]
	if !filepath.IsAbs(file) {
		file = filepath.Join(dir, file)
	}
	if _, err := os.Stat(file); err != nil {
		fmt.Fprintln(stderr, "imgr kit commit-msg: "+err.Error())
		return
	}
	if r := k.git(dir, nil, "interpret-trailers", "--parse", file); r.ok() {
		for _, ln := range pySplitLines(r.stdout) {
			if strings.HasPrefix(ln, "Session: ") {
				return
			}
		}
	}
	if r := k.git(dir, nil, "interpret-trailers", "--in-place", "--trailer", "Session: "+sid, file); !r.ok() {
		fmt.Fprintln(stderr, "imgr kit commit-msg: "+strings.TrimSpace(r.stderr))
	}
}

// renderCommitHook writes the commit hook if it isn't CommitHook, saying whether it did.
func (k *Kit) renderCommitHook() (bool, error) {
	p := k.abs(k.hookRel())
	if data, err := os.ReadFile(p); err == nil && universal(data) == CommitHook {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(p, []byte(CommitHook), 0o755)
}

// recordVersion records in the kit's config that its files are this imgr's (FilesVersion),
// next to the Python kit's kit_version, saying whether it changed anything.
func (k *Kit) recordVersion() (bool, error) {
	text, changed, err := k.versionedConfig()
	if err != nil || !changed {
		return false, err
	}
	return true, writeText(k.abs(k.configName()), text)
}

// versionedConfig is the kit's config.json naming this imgr's FilesVersion, and whether that
// differs from what it says now.
func (k *Kit) versionedConfig() (string, bool, error) {
	data, err := os.ReadFile(k.abs(k.configName()))
	if err != nil {
		return "", false, err
	}
	v, err := pyLoads(data)
	if err != nil {
		return "", false, failf("%s is not valid JSON: %v", k.shown(k.configName()), err)
	}
	cfg, ok := v.(*pyObj)
	if !ok {
		return "", false, failf("%s isn't a JSON object", k.shown(k.configName()))
	}
	if have, ok := cfg.get(versionKey); ok {
		if f, isNum := pyNumber(have); isNum && f == FilesVersion {
			return "", false, nil
		}
	}
	want := pyInt(fmt.Sprint(FilesVersion))
	if _, ok := cfg.get(versionKey); ok || !contains(cfg.keys, "kit_version") {
		cfg.set(versionKey, want)
	} else {
		out := newObj()
		for _, key := range cfg.keys {
			out.set(key, cfg.m[key])
			if key == "kit_version" {
				out.set(versionKey, want)
			}
		}
		cfg = out
	}
	return pyDumps(cfg, true) + "\n", true, nil
}
