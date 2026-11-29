package kit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// W-ZY10's acceptance checks with no Python (the code runs in this process and starts none)
// and no hub (no IMGR_URL or IMGR_TOKEN in the environment), in both layouts: the record set up, a session's transcript copied with its
// author noted and the record committed, a secret listed masked and scrubbed from the
// record and its history, and whoami shown and set.
func TestRecordWithoutPythonOrHub(t *testing.T) {
	for _, separate := range []bool{false, true} {
		name := "tracked"
		if separate {
			name = "separate"
		}
		t.Run(name, func(t *testing.T) {
			root, home, env := kitFixture(t, separate)
			env = withEnv(env, "GIT_AUTHOR_NAME=Rec", "GIT_AUTHOR_EMAIL=rec@example.invalid",
				"GIT_COMMITTER_NAME=Rec", "GIT_COMMITTER_EMAIL=rec@example.invalid")
			rec := filepath.Join(root, "intent-kit", "record")
			run := func(tool string, stdin string, args ...string) (int, string) {
				t.Helper()
				return runGoRecordTool(root, env, tool, args, stdin)
			}
			if code, out := run("kit", "", "record"); code != 0 || !strings.Contains(out, "kit: record/ is now its own git repository") {
				t.Fatalf("record: %d %q", code, out)
			}
			if code, out := run("kit", "", "whoami"); code != 0 || out != "kit: this clone records sessions and intent as Owner's\n|" {
				t.Errorf("whoami: %d %q", code, out)
			}
			m, _, _ := projectDirs(root, home)
			tr := filepath.Join(m, recSidA+".jsonl")
			putTranscript(t, tr, tline("2026-11-29T10:00:00.000Z", "The key is "+leakA+"."), false)
			putTranscript(t, filepath.Join(m, recSidA, "subagents", "a.jsonl"), tline("2026-11-29T10:01:00.000Z", "sub"), false)
			hook := `{"hook_event_name": "SessionEnd", "session_id": "` + recSidA + `", "transcript_path": ` + pyJSONStr(tr, false) + `}`
			if code, out := run("capture", hook); code != 0 || out != "|" {
				t.Fatalf("SessionEnd: %d %q", code, out)
			}
			copyPath := filepath.Join(rec, "sessions", "2026-11-29_"+recSidA+".jsonl")
			if data, _ := os.ReadFile(copyPath); !strings.Contains(string(data), "The key is") {
				t.Errorf("not copied: %q", data)
			}
			if data, _ := os.ReadFile(authorFile(copyPath)); string(data) != "Owner\n" {
				t.Errorf("author: %q", data)
			}
			if !isFile(filepath.Join(rec, "sessions", "2026-11-29_"+recSidA, "subagents", "a.jsonl")) {
				t.Error("the subagent's transcript wasn't copied")
			}
			if log := gitOut(t, rec, "log", "--format=%s", "--name-only", "-1"); !strings.Contains(log, "session "+recSidA) ||
				!strings.Contains(log, "sessions/2026-11-29_"+recSidA+".author") {
				t.Errorf("the record's commit: %q", log)
			}
			code, out := run("secrets", "", "scan")
			id := sha(leakA)[:12]
			if code != 0 || !strings.Contains(out, id+"  GitHub token       ghp_... (44 chars)") || strings.Contains(out, leakA) {
				t.Errorf("scan: %d %q", code, out)
			}
			code, out = run("secrets", "", "scrub", id)
			if code != 0 || !strings.Contains(out, "record_secrets: scrubbed 1 secret(s); 1 commit(s) of the record rewritten") {
				t.Errorf("scrub: %d %q", code, out)
			}
			if all := gitOut(t, rec, "log", "--all", "-p"); strings.Contains(all, leakA) || !strings.Contains(all, "[REDACTED:"+id+"]") {
				t.Error("the secret is still in the record's history")
			}
			if code, out := run("secrets", ""); code != 0 || out != "record_secrets: nothing open\n|" {
				t.Errorf("list: %d %q", code, out)
			}
			if code, out := run("kit", "", "whoami", "--set", "Some One"); code != 0 || !strings.Contains(out, "recorded as Some One's") {
				t.Errorf("whoami --set: %d %q", code, out)
			}
			if got := gitOut(t, kitRepo(root, separate), "config", "--get", "intent-kit.name"); got != "Some One" {
				t.Errorf("name: %q", got)
			}
			remote := root + "-remote.git"
			sh(t, filepath.Dir(root), nil, "init", "-q", "--bare", "-b", "main", remote)
			if code, out := run("kit", "", "record", "--remote", remote); code != 0 || !strings.Contains(out, "pushed to") {
				t.Errorf("record --remote: %d %q", code, out)
			}
			if got := gitOut(t, remote, "log", "--format=%s"); !strings.Contains(got, "Redact 1 secret(s)") {
				t.Errorf("the remote: %q", got)
			}
		})
	}
}

// Commands that decide about a finding, or change the clone's name or record, are the
// owner's; listing, scanning and showing aren't refused inside a run the hub started.
func TestRecordCommandsInRun(t *testing.T) {
	for args, want := range map[string]bool{"": false, "list": false, "scan --full": false, "ignore abc": true, "scrub abc --sources": true, "scrub --help": false} {
		if got := SecretsWrites(strings.Fields(args)); got != want {
			t.Errorf("SecretsWrites(%q) = %v", args, got)
		}
	}
	for args, want := range map[string]bool{"whoami": false, "whoami --set X": true, "whoami --se=X": true, "record": true, "record --remote u": true} {
		if got := KitWrites(strings.Fields(args)); got != want {
			t.Errorf("KitWrites(%q) = %v", args, got)
		}
	}
}

// Text that isn't UTF-8 is read as Python's decode(errors="replace") reads it, so a scan
// finds secrets at the same places and with the same text as the Python kit's scan did.
func TestDecodeReplace(t *testing.T) {
	for in, want := range map[string]string{
		"\xe2\x82A": "�A", "\xe2A": "�A", "\xed\xa0\x80": "���", "\xf0\x9f\x98": "�",
		"\x80\x80": "��", "\xc0\xaf": "��", "\xf4\x90\x80\x80": "����",
		"ok\xf0\x9f\x98\x80": "ok\U0001F600", "a\xf0\x9f": "a�", "\xe0\x80": "��",
	} {
		if got := decodeReplace([]byte(in)); got != want {
			t.Errorf("decodeReplace(%q) = %q, want %q", in, got, want)
		}
	}
}
