package kit

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// imgr extract against the kit's extract_human_messages.py: on the same transcripts the list
// is the same, marker for marker, and capturing the same messages with the same options
// writes the same entry and commit, refusals included (W-0JJR's acceptance checks).

func jsonl(t *testing.T, path string, recs ...map[string]any) {
	t.Helper()
	var b bytes.Buffer
	for _, r := range recs {
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func human(ts, sid string, content any) map[string]any {
	return map[string]any{"type": "user", "timestamp": ts, "sessionId": sid, "origin": map[string]any{"kind": "human"},
		"message": map[string]any{"role": "user", "content": content}}
}

func agent(ts, sid, text string, extra ...string) map[string]any {
	r := map[string]any{"type": "assistant", "timestamp": ts, "sessionId": sid,
		"message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}}}}
	for _, f := range extra {
		r[f] = true
	}
	return r
}

const (
	sidA = "aaaa1111-0000-4000-8000-000000000001" // local: in Claude's folders for the project
	sidB = "bbbb2222-0000-4000-8000-000000000002" // forked from A, known from the record
	sidC = "cccc3333-0000-4000-8000-000000000003" // from the record, whose author isn't noted
)

// sessions writes the three sessions for a fixture rooted at root, with home as the user's
// home folder (where Claude keeps its transcripts).
func sessions(t *testing.T, root, home string) {
	ts := func(s string) string { return "2026-11-29T10:" + s + ".000Z" }
	dialog := map[string]any{"type": "user", "timestamp": ts("08:00"), "sessionId": sidA,
		"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "content": "answered"}}},
		"toolUseResult": map[string]any{
			"questions": []any{
				map[string]any{"question": "Which database?", "options": []any{
					map[string]any{"label": "SQLite", "description": "one file"}, map[string]any{"label": "Postgres"}}},
				map[string]any{"question": "Which colors?", "multiSelect": true, "options": []any{
					map[string]any{"label": "Red"}, map[string]any{"label": "Blue"}, map[string]any{"label": "Green"}}},
				map[string]any{"question": "Anything else?", "options": []any{map[string]any{"label": "No"}}},
				map[string]any{"question": "Skipped?", "options": []any{map[string]any{"label": "x"}}},
			},
			"answers": map[string]any{"Which database?": "SQLite", "Which colors?": "Red, Blue", "Anything else?": "Keep it small",
				"Skipped?": "[User did not answer this question]"},
			"annotations": map[string]any{"Which database?": map[string]any{"notes": "small is fine"}},
		}}
	a := filepath.Join(home, ".claude", "projects", mangle(resolve(root)), sidA+".jsonl")
	jsonl(t, a,
		map[string]any{"type": "user", "timestamp": ts("01:00"), "sessionId": sidA,
			"message": map[string]any{"role": "user", "content": "Build the notes tool, as the brief says."}},
		agent(ts("02:00"), sidA, "Which format? Should exports be Markdown or PDF?\nAnd should they\n  be dated?"),
		agent(ts("02:30"), sidA, "Sidechain question?", "isSidechain"),
		human(ts("03:00"), sidA, "Markdown, please."),
		map[string]any{"type": "queue-operation", "operation": "enqueue", "timestamp": ts("04:00"), "sessionId": sidA, "content": "Also keep it fast."},
		map[string]any{"type": "queue-operation", "operation": "remove", "timestamp": ts("04:30"), "sessionId": sidA, "content": "Also keep it fast."},
		map[string]any{"type": "queue-operation", "operation": "enqueue", "timestamp": ts("05:00"), "sessionId": sidA, "content": "yes"},
		human(ts("05:01"), sidA, "yes"),
		map[string]any{"type": "user", "timestamp": ts("06:00"), "sessionId": sidA, "isMeta": true,
			"message": map[string]any{"role": "user", "content": "meta words"}},
		human(ts("07:00"), sidA, "<system-reminder>not the person</system-reminder>"),
		dialog,
		agent(ts("09:00"), sidA, "Did you mean to paste that token?"),
		human(ts("10:00"), sidA, "My token is "+fakeToken()+" for the export service"),
		human(ts("11:00"), sidA, "Use the notes folder at C:\\Users\\someone\\notes for everything we store, um, please"),
		human(ts("12:00"), sidA, "Alice wants dark mode."),
		human(ts("13:00"), sidA, []any{map[string]any{"type": "text", "text": "[Request interrupted by user]"}}),
		map[string]any{"type": "user", "timestamp": ts("14:00"), "sessionId": sidA, "origin": map[string]any{"kind": "task-notification"},
			"message": map[string]any{"role": "user", "content": "A task finished."}},
		map[string]any{"type": "queue-operation", "operation": "enqueue", "timestamp": ts("13:59"), "sessionId": sidA, "content": "A task finished."},
		human(ts("15:00"), sidA, "<div>pasted HTML is the person's</div>"),
		human(ts("16:00"), sidA, "yes"),
		human(ts("17:00"), sidA, "Notes are plain text, \u00e9t\u00e9 included \U0001F600, and the list stays readable when a message runs on well past ninety characters."),
	)
	rec := filepath.Join(root, "intent-kit", "record", "sessions")
	b := filepath.Join(rec, "2026-11-29_"+sidB+".jsonl")
	jsonl(t, b,
		map[string]any{"type": "derived-from", "sessions": []any{map[string]any{"id": sidA, "via": "fork"}, map[string]any{"id": "launcher", "via": "launch"}}},
		human(ts("03:00"), sidB, "Markdown, please."),
		human(ts("12:00"), sidB, "Alice wants dark mode."),
		agent(ts("19:00"), sidB, "Anything more?"),
		human(ts("20:00"), sidB, "And add search."),
	)
	os.WriteFile(filepath.Join(rec, "2026-11-29_"+sidB+".author"), []byte("Owner\n"), 0o600)
	jsonl(t, filepath.Join(rec, "2026-11-29_"+sidC+".jsonl"),
		map[string]any{"type": "user", "timestamp": ts("30:00"), "sessionId": sidC, "promptSource": "sdk",
			"message": map[string]any{"role": "user", "content": "A headless prompt."}},
		human(ts("31:00"), sidC, "Somebody's words."),
	)
}

func runPy(t *testing.T, py, root string, env []string, args ...string) (int, string, string) {
	cmd := exec.Command(py, append([]string{filepath.Join("intent-kit", "tools", "extract_human_messages.py")}, args...)...)
	cmd.Dir, cmd.Env = root, env
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return code, universal([]byte(out.String())), universal([]byte(errb.String()))
}

func goExtract(dir string, env []string, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := Extract(dir, env, args, &out, &errb)
	return code, out.String(), errb.String()
}

func withEnv(env []string, kv ...string) []string {
	out := append([]string(nil), env...)
	return append(out, kv...)
}

func TestExtractParityWithPython(t *testing.T) {
	py := findPython()
	if py == "" {
		t.Skip("python is needed to compare with extract_human_messages.py")
	}
	if _, err := os.Stat(filepath.Join("..", "..", "intent-kit", "tools", "extract_human_messages.py")); err != nil {
		t.Skip("this project's extract_human_messages.py isn't here")
	}
	dir := t.TempDir()
	d := func(name, text string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(text), 0o600)
		return p
	}
	light := d("light.md", "Use the notes folder at [home]\\notes for everything we store, please\n")
	rewrite := d("rewrite.md", "Store everything in one place under the home folder.\n")
	same := d("same.md", "Use the notes folder at C:\\Users\\someone\\notes for everything we store, um, please\n")
	two := d("two.md", "Markdown, please.\n\n---\n\nAlso keep it quick.\n")
	qfile := d("q.md", "Should exports be Markdown or PDF?\r\nAnd should they be dated?\n")

	steps := [][]string{
		{sidA, "--list"},
		{sidA},
		{sidB, "--list"},
		{sidC, "--list"},
		{"--list", "intent-kit/record/sessions/2026-11-29_" + sidC + ".jsonl"},
		{sidA, "--slug", "markdown", "--msg", "2", "--question", "Should exports be Markdown or PDF?"},
		{sidA, "--slug", "bad-q", "--msg", "2", "--question", "Sidechain question?"},
		{sidA, "--slug", "bad-q", "--msg", "2", "--question", "Did you mean to paste that token?"},
		{sidA, "--slug", "q-file", "--msg", "3", "--question-file", qfile, "--question", "Which format?"},
		{sidA, "--slug", "brief", "--msg", "1"},
		{sidA, "--slug", "brief", "--msg", "1", "--written-by-person"},
		{sidA, "--slug", "database", "--msg", "5"},
		{sidA, "--slug", "token", "--msg", "6"},
		{sidA, "--slug", "token", "--msg", "6", "--redact-secrets"},
		{sidA, "--slug", "token-kept", "--msg", "6", "--keep-secrets", "--no-commit"},
		{sidA, "--slug", "folder", "--msg", "7", "--edited-file", light, "--edit-note", "a home-directory  path replaced, filler dropped"},
		{sidA, "--slug", "folder", "--msg", "7", "--edited-file", rewrite, "--edit-note", "rewritten"},
		{sidA, "--slug", "folder", "--msg", "7", "--edited-file", same, "--edit-note", "nothing"},
		{sidA, "--slug", "folder", "--msg", "7", "--edit-note", "no file"},
		{sidA, "--slug", "folder", "--msg", "7", "--edited-file", light},
		{sidA, "--slug", "folder", "--msg", "7", "--edited-file", two, "--edit-note", "count"},
		{sidA, "--slug", "two", "--msg", "2", "3", "--edited-file", two, "--edit-note", "fast made quick", "--tags", " a, b ,", "--supersedes", "I-0001"},
		{sidA, "--slug", "dark-mode", "--msg", "8", "--on-behalf-of", "Alice"},
		{sidA, "--slug", "dark-mode", "--msg", "8", "--on-behalf-of", "Owner"},
		{sidA, "--slug", "other", "--msg", "8", "--author", "Some One"},
		{sidA, "--slug", "mine", "--msg", "9", "--author", "Owner", "--tags", "x"},
		{sidA, "--slug", "range", "--msg", "99"},
		{sidA, "--slug", "nomsg"},
		{sidA, "--slug", "Bad Slug", "--msg", "4"},
		{sidA, "--list"},
		{sidB, "--list"},
		{sidB, "--slug", "mixed", "--msg", "1", "3"},
		{sidB, "--slug", "inherited", "--msg", "2"},
		{sidB, "--slug", "search", "--msg", "3", "--question", "Anything more?"},
		{sidB, "--list"},
		{sidC, "--slug", "somebody", "--msg", "2"},
		{sidC, "--slug", "somebody", "--msg", "2", "--author", "Some One"},
		{sidC, "--slug", "headless", "--msg", "1", "--author", "Some One"},
		{sidC, "--list"},
		{"no-such-session", "--list"},
		{sidA, "--msg", "x"},
		{sidA, "--bogus"},
		{"--list"},
	}

	for _, separate := range []bool{false, true} {
		name := "tracked"
		if separate {
			name = "separate"
		}
		t.Run(name, func(t *testing.T) {
			pyRoot, env := fixture(t, separate)
			goRoot, _ := fixture(t, separate)
			pyHome, goHome := t.TempDir(), t.TempDir()
			sessions(t, pyRoot, pyHome)
			sessions(t, goRoot, goHome)
			pyEnv := withEnv(env, "HOME="+pyHome, "USERPROFILE="+pyHome)
			goEnv := withEnv(env, "HOME="+goHome, "USERPROFILE="+goHome)
			known := map[string]bool{"I-0001": true, "D-AAAA": true, "R-AB12": true}
			for _, id := range anyIDRe.FindAllString(readAll(t, filepath.Join(pyRoot, "intent-kit", "tools")), -1) {
				known[id] = true
			}
			pn := &normalizer{ids: map[string]string{}, known: known, roots: []string{pyHome, pyRoot, dir}}
			gn := &normalizer{ids: map[string]string{}, known: known, roots: []string{goHome, goRoot, dir}}
			for i, args := range steps {
				pcode, pout, perr := runPy(t, py, pyRoot, pyEnv, args...)
				gcode, gout, gerr := goExtract(goRoot, goEnv, args...)
				if pcode != gcode {
					t.Errorf("step %d %v: exit %d from Python, %d from Go\npy: %s%s\ngo: %s%s", i, args, pcode, gcode, pout, perr, gout, gerr)
					continue
				}
				if pcode == 2 {
					continue // a wrong command line: argparse's wording isn't kept
				}
				po, ge := pn.norm(asImgr(pout+"|"+perr)), gn.norm(gout+"|"+gerr)
				t.Logf("step %d %v: %d %s", i, args, pcode, po)
				if po != ge {
					t.Errorf("step %d %v:\nPython: %q\nGo:     %q", i, args, po, ge)
				}
			}
			pRepo, gRepo := kitRepo(pyRoot, separate), kitRepo(goRoot, separate)
			logArgs := []string{"log", "-p", "--no-color", "--format=commit%n%B", "--no-renames"}
			if pl, gl := pn.norm(gitOut(t, pRepo, logArgs...)), gn.norm(gitOut(t, gRepo, logArgs...)); pl != gl {
				t.Errorf("the histories differ:\n--- Python:\n%s\n--- Go:\n%s", pl, gl)
			} else {
				t.Logf("history:\n%s", gl)
			}
			if ps, gs := gitOut(t, pRepo, "status", "--porcelain", "-uall"), gitOut(t, gRepo, "status", "--porcelain", "-uall"); pn.norm(ps) != gn.norm(gs) {
				t.Errorf("the checkouts differ: %q, %q", ps, gs)
			}
			// the uncommitted entry (--no-commit) is the same too
			log := filepath.Join("intent-kit", "intent", "log")
			if separate {
				log = filepath.Join("intent", "log")
			}
			pw, _ := filepath.Glob(filepath.Join(pRepo, log, "*token-kept.md"))
			gw, _ := filepath.Glob(filepath.Join(gRepo, log, "*token-kept.md"))
			if len(pw) != 1 || len(gw) != 1 {
				t.Fatalf("the waiting entries: %v, %v", pw, gw)
			}
			pd, _ := os.ReadFile(pw[0])
			gd, _ := os.ReadFile(gw[0])
			if pn.norm(string(pd)) != gn.norm(string(gd)) {
				t.Errorf("the waiting entries differ:\n%s\n%s", pd, gd)
			}
		})
	}
}

// The list for the real transcripts on this machine (the project's record and Claude's
// folders for it: forked, resumed, with dialog answers and program-sent messages) is the
// same from both, marker for marker. It reads the project as it is and writes nothing.
// By default a sample covering each kind is compared; IMGR_PARITY_ALL=1 compares them all.
func TestExtractListParityRealTranscripts(t *testing.T) {
	py := findPython()
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	if py == "" || !isFile(filepath.Join(root, "intent-kit", "tools", "extract_human_messages.py")) {
		t.Skip("python and this project's extract_human_messages.py are needed")
	}
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "IMGR_") {
			env = append(env, kv)
		}
	}
	env = append(env, "PYTHONUTF8=1", "PYTHONIOENCODING=utf-8", "PYTHONDONTWRITEBYTECODE=1")
	k, err := Open(filepath.Join(root, "intent-kit"), env)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(k.sessionsDir(), "*.jsonl"))
	for _, d := range k.transcriptDirs() {
		more, _ := filepath.Glob(filepath.Join(d, "*.jsonl"))
		files = append(files, more...)
	}
	if len(files) == 0 {
		t.Skip("no transcripts on this machine")
	}
	sort.Strings(files)
	all := os.Getenv("IMGR_PARITY_ALL") == "1"
	feature := map[string]int{}
	var picked []string
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		s := string(data)
		var kinds []string
		for name, needle := range map[string]string{"forked": `"derived-from"`, "dialog": `"answers"`, "queued": `"enqueue"`,
			"program": `"promptSource"`, "labelled": `"kind":"human"`, "compacted": `"isCompactSummary"`} {
			if strings.Contains(s, needle) {
				kinds = append(kinds, name)
			}
		}
		take := all || len(picked) < 3
		for _, kd := range kinds {
			if feature[kd] < 3 {
				take = true
			}
		}
		if !take {
			continue
		}
		for _, kd := range kinds {
			feature[kd]++
		}
		picked = append(picked, f)
	}
	t.Logf("comparing %d of %d transcripts (%v)", len(picked), len(files), feature)
	for _, f := range picked {
		// by path, and the record's copies by bare session id too (found where Python finds them)
		targets := []string{f}
		if base := stem(f); strings.Contains(base, "_") {
			targets = append(targets, base[strings.LastIndex(base, "_")+1:])
		}
		for _, target := range targets {
			pcode, pout, perr := runPy(t, py, root, env, target, "--list")
			gcode, gout, gerr := goExtract(root, env, target, "--list")
			if pcode != gcode || pout != gout || perr != gerr {
				t.Errorf("%s: Python (%d):\n%s%s\nGo (%d):\n%s%s", target, pcode, pout, perr, gcode, gout, gerr)
			}
		}
	}
}
