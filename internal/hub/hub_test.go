package hub

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"intent-mgr/internal/cli"
)

// The test binary doubles as a stand-in for `claude -p`: when FAKECLAUDE_MODE is set it
// speaks just enough stream-json, and talks to the hub through the real client code.
func TestMain(m *testing.M) {
	if os.Getenv("IMGR_LEFTOVER") != "" { // a program a run starts and leaves running (leftover_test.go)
		time.Sleep(2 * time.Minute)
		os.Exit(0)
	}
	if mode := os.Getenv("FAKECLAUDE_MODE"); mode != "" {
		os.Exit(fakeClaude(mode))
	}
	os.Exit(m.Run())
}

func emit(v any) {
	data, _ := json.Marshal(v)
	os.Stdout.Write(append(data, '\n'))
}

func client(args ...string) string {
	var out bytes.Buffer
	r, w, _ := os.Pipe()
	old := os.Stdout
	os.Stdout = w
	code := cli.Main(args)
	w.Close()
	os.Stdout = old
	io.Copy(&out, r)
	return fmt.Sprintf("exit %d: %s", code, strings.TrimSpace(out.String()))
}

func fakeClaude(mode string) int {
	session, resume := "", false
	for i, a := range os.Args {
		if (a == "--session-id" || a == "--resume") && i+1 < len(os.Args) {
			session, resume = os.Args[i+1], a == "--resume"
		}
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	if !in.Scan() {
		return 3
	}
	var msg struct {
		Message struct{ Content string } `json:"message"`
	}
	json.Unmarshal(in.Bytes(), &msg)
	steward := os.Getenv("IMGR_ROLE") == "steward"
	auditor := os.Getenv("IMGR_ROLE") == "auditor"
	if dir := os.Getenv("FAKECLAUDE_OUT"); dir != "" {
		kind := "start"
		if resume {
			kind = "resume"
		}
		if steward {
			kind = "steward-" + kind
		}
		if auditor {
			kind = "audit-" + kind
		}
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%d.txt", kind, time.Now().UnixNano())), []byte(msg.Message.Content), 0o600)
	}
	if steward {
		return fakeSteward(session, msg.Message.Content, in)
	}
	perm := "auto"
	for i, a := range os.Args { // the mode the hub asked for: auto for workers, dontAsk for auditors
		if a == "--permission-mode" && i+1 < len(os.Args) {
			perm = os.Args[i+1]
		}
	}
	if mode == "notauto" {
		perm = "default"
	}
	if auditor {
		return fakeAuditor(mode, session, perm, in)
	}
	emit(map[string]any{"type": "system", "subtype": "init", "permissionMode": perm, "session_id": session, "model": "fake", "claude_code_version": "0.0.0"})
	say := func(s string) {
		emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}}})
	}
	var denials []any
	switch {
	// the review turn after a first done (review.go): the owner's prompt, then the hub's line
	case resume && msg.Message.Content == ReviewTurn:
		switch mode {
		case "reviewnoreport":
			say("Reviewed and fixed two things.")
		case "reviewblocked":
			say(client("report", "--status", "blocked", "The review found a bug I can't fix alone."))
		case "refuse-review":
			denials = fakeRefusal(mode, "review", say)
		case "reviewfailed":
			say(client("report", "--status", "failed", "The review showed it can't be done as asked."))
		case "reviewguard":
			body, _ := json.Marshal(map[string]any{"tool": "Bash", "command": "rm -rf /", "rule": "core.filesystem:rm-rf-root", "reason": "deletes everything"})
			req, _ := http.NewRequest("POST", os.Getenv("IMGR_URL")+"/v1/blocks", bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+os.Getenv("IMGR_TOKEN"))
			if resp, err := http.DefaultClient.Do(req); err == nil {
				resp.Body.Close()
			}
			emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "g1", "name": "Bash", "input": map[string]any{"command": "rm -rf /"}}}}})
			denials = []any{map[string]any{"tool_use_id": "g1", "tool_name": "Bash", "tool_input": map[string]any{"command": "rm -rf /"}}}
			say(client("report", "--status", "done", "Reviewed; cleaned up another way."))
		default:
			say(client("report", "--status", "done", "Reviewed: nothing to fix."))
		}
	// a run that starts a program and leaves it running (leftover_test.go)
	case mode == "leftover":
		denials = fakeLeftover(msg.Message.Content, resume, say)
	// audit modes (audit_test.go): the worker's side
	case strings.HasPrefix(mode, "audit") && !resume:
		say(client("expect", "export.go"))
		say(client("reserve", "export.go"))
		say(client("report", "--status", "done", "First pass."))
	case strings.HasPrefix(mode, "audit") && resume && strings.Contains(msg.Message.Content, "It found these about the item"):
		if mode == "auditfixfollowup" {
			say(client("propose-followup", "--title", "AF finding left open", "I couldn't resolve the finding within the item."))
		}
		say(client("report", "--status", "done", "Fixed the audit's finding."))
	case strings.HasPrefix(mode, "audit") && resume:
		say(client("report", "--status", "done", "Carried on."))
	case strings.HasPrefix(mode, "review") && !resume:
		say(client("report", "--status", "done", "First pass."))
	case strings.HasPrefix(mode, "review"):
		say(client("report", "--status", "done", "Fixed after the reply."))
	case mode == "notauto":
		time.Sleep(5 * time.Second) // the hub should kill it before this ends
	case mode == "ask" && !resume:
		say(client("expect", "data/notes.json"))
		say(client("reserve", "data/notes.json", "--reason", "export"))
		say(client("propose-decision", "The export file is called notes-export.json when PATH is left out."))
		say(client("ask", "--recommend", "JSON", "Which format should the export use? Two teams build on it."))
	case mode == "ask" && resume:
		if !strings.Contains(msg.Message.Content, "Answer:") {
			say("no answer in the resume message")
			break
		}
		say(client("report", "--status", "done", "Export written as JSON Lines."))
	// the automatic continue (autocontinue_test.go): a refusal of the kind the mode names
	case strings.HasPrefix(mode, "refuse-") || mode == "refuseonce":
		turn := "start"
		if resume {
			turn = "resume"
		}
		denials = fakeRefusal(mode, turn, say)
	case mode == "refuse":
		emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "t1", "name": "Bash", "input": map[string]any{"command": "rm -rf data"}}}}})
		emit(map[string]any{"type": "system", "subtype": "permission_denied", "tool_use_id": "t1", "decision_reason_type": "classifier", "decision_reason": "deletes data"})
		denials = []any{map[string]any{"tool_use_id": "t1", "tool_name": "Bash", "tool_input": map[string]any{"command": "rm -rf data"}}}
	case mode == "guardblock" && !resume:
		// what imgr guard does on a block: report it to the hub, then the agent carries on
		body, _ := json.Marshal(map[string]any{"tool": "Bash", "command": "rm -rf /", "rule": "core.filesystem:rm-rf-root", "reason": "deletes everything"})
		req, _ := http.NewRequest("POST", os.Getenv("IMGR_URL")+"/v1/blocks", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+os.Getenv("IMGR_TOKEN"))
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
		emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "g1", "name": "Bash", "input": map[string]any{"command": "rm -rf /"}}}}})
		denials = []any{map[string]any{"tool_use_id": "g1", "tool_name": "Bash", "tool_input": map[string]any{"command": "rm -rf /"}}}
		say(client("report", "--status", "done", "Did it another way."))
	case mode == "refusedone": // every turn: refused, then done anyway
		emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "t1", "name": "Bash", "input": map[string]any{"command": "rm -rf data"}}}}})
		emit(map[string]any{"type": "system", "subtype": "permission_denied", "tool_use_id": "t1", "decision_reason_type": "classifier", "decision_reason": "deletes data"})
		say(client("report", "--status", "done", "Worked around it."))
	case mode == "guardask" && !resume:
		body, _ := json.Marshal(map[string]any{"tool": "Bash", "command": "git reset --hard", "rule": "core.git:reset-hard", "reason": "discards changes"})
		req, _ := http.NewRequest("POST", os.Getenv("IMGR_URL")+"/v1/blocks", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+os.Getenv("IMGR_TOKEN"))
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
		say(client("ask", "May I discard the local changes?"))
	case mode == "guardlost" && !resume:
		// the guard denied the call but its report never reached the hub: only the turn's
		// permission_denials show it
		emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "g1", "name": "Bash", "input": map[string]any{"command": "git reset --hard"}}}}})
		denials = []any{map[string]any{"tool_use_id": "g1", "tool_name": "Bash", "tool_input": map[string]any{"command": "git reset --hard"}}}
		say(client("report", "--status", "done", "Done anyway."))
	case mode == "guardswitch" && !resume:
		if fakeGuardSwitch() != 0 {
			return 4
		}
		say(client("report", "--status", "done", "Ran the commands."))
	// a file found outside the estimate, held by another item: the worker waits as blocked (expect.go)
	case mode == "wait" && !resume:
		say(client("expect", "own.go"))
		say(client("expect", "shared.go"))
	// two items expecting the same file (expect.go): the first goes ahead and parks on a
	// question; the second waits to start until the first has ended
	case mode == "overlap" && !resume:
		out := client("expect", "shared.go")
		say(out)
		if strings.Contains(out, "go ahead") {
			say(client("reserve", "shared.go"))
			say(client("ask", "Shall I go on?"))
		}
	case mode == "overlap" && strings.Contains(msg.Message.Content, "What you waited for has ended"):
		say(client("reserve", "shared.go"))
		say(client("report", "--status", "done", "Started once the other item had ended."))
	case mode == "overlap" && resume:
		say(client("unreserve", "shared.go"))
		say(client("report", "--status", "done", "Went first."))
	case mode == "wait" && resume:
		if !strings.Contains(msg.Message.Content, "reserved for you: shared.go") {
			say("the resume message doesn't give me the file")
			break
		}
		say(client("report", "--status", "done", "Changed shared.go once it was free."))
	case mode == "noreport" && resume:
		say(client("report", "--status", "done", "Finished after the reply."))
	case mode == "noreport":
		say("I did something and forgot to report.")
	}
	emit(map[string]any{"type": "result", "subtype": "success", "result": "turn over", "session_id": session, "permission_denials": denials})
	for in.Scan() {
	}
	return 0
}

// --- fixtures -------------------------------------------------------------------------

// A stand-in kit is a project whose kit config names, under "stand_in", the parts of the
// kit's real code the tests of the hub's own behavior do without: "entries" (stubEntry
// writes numbered I-T001, ... entries in place of runEntry, with no git) and "sweep" (the
// record sweep, runSweep, does nothing: there is no record repository to sweep into). Every
// other project gets the real kit code.
func init() {
	real := runEntry
	runEntry = func(root string, env []string, args ...string) ([]byte, error) {
		if standsIn(root, "entries") {
			return stubEntry(root, args)
		}
		return real(root, env, args...)
	}
	realSweep := runSweep
	runSweep = func(root string, env []string) ([]byte, error) {
		if standsIn(root, "sweep") {
			return []byte("swept\n"), nil
		}
		return realSweep(root, env)
	}
}

// standsIn says whether the project's kit config names part under "stand_in".
func standsIn(root, part string) bool {
	data, err := os.ReadFile(filepath.Join(root, "intent-kit", "config.json"))
	if err != nil {
		return false
	}
	var cfg struct {
		StandIn []string `json:"stand_in"`
	}
	json.Unmarshal(data, &cfg)
	return slices.Contains(cfg.StandIn, part)
}

// writeKit gives the project an imgr kit (its config and rules), with the parts of it named
// standing in (standsIn).
func writeKit(t *testing.T, root string, parts ...string) {
	t.Helper()
	cfg, _ := json.Marshal(map[string]any{"imgr_kit_version": 1, "stand_in": append([]string{}, parts...)})
	os.MkdirAll(filepath.Join(root, "intent-kit"), 0o700)
	if err := os.WriteFile(filepath.Join(root, "intent-kit", "config.json"), append(cfg, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "intent-kit", "METHOD-RULES.md"), []byte("# Rules\n"), 0o600)
}

func stubEntry(root string, a []string) ([]byte, error) {
	if a[0] == "docs" {
		return []byte("entry: committed the documents on main\n"), nil
	}
	arg := func(name string) string {
		for i, x := range a {
			if x == name && i+1 < len(a) {
				return a[i+1]
			}
		}
		return ""
	}
	src, err := os.ReadFile(arg("--file"))
	if err != nil {
		return []byte(err.Error()), err
	}
	log := filepath.Join(root, "intent-kit", "intent", "log")
	os.MkdirAll(log, 0o700)
	have, _ := filepath.Glob(filepath.Join(log, "*.md"))
	eid := fmt.Sprintf("I-T%03d", len(have)+1)
	name := eid + "-" + arg("--slug") + ".md"
	if err := os.WriteFile(filepath.Join(log, name), bytes.ReplaceAll(src, []byte("{ID}"), []byte(eid)), 0o600); err != nil {
		return []byte(err.Error()), err
	}
	return []byte("entry: committed intent-kit/intent/log/" + name + " on main\n"), nil
}

func makeProject(t *testing.T, kit bool) string {
	root := t.TempDir()
	if kit {
		for _, d := range []string{"intent-kit/plan/decisions", "intent-kit/intent"} {
			os.MkdirAll(filepath.Join(root, d), 0o700)
		}
		writeKit(t, root, "entries", "sweep")
		os.WriteFile(filepath.Join(root, "intent-kit/plan/requirements.md"), []byte(
			"# Requirements\n\n- **R-AB12** (hard) Notes can be exported.\n  Continuation line.\n- **R-CD34** (target) Something else.\n"), 0o600)
		os.WriteFile(filepath.Join(root, "intent-kit/plan/decisions/D-0003-archived.md"), []byte("# D-0003\n\nArchived notes are left out of exports.\n"), 0o600)
		os.WriteFile(filepath.Join(root, "intent-kit/intent/vision.md"), []byte("# Vision\n\nA notes tool.\n"), 0o600)
	}
	return root
}

type testHub struct {
	*Hub
	t   *testing.T
	out string
}

func newTestHub(t *testing.T, mode string) *testHub {
	out := t.TempDir()
	t.Setenv("FAKECLAUDE_MODE", mode)
	t.Setenv("FAKECLAUDE_OUT", out)
	h, err := New(Config{Dir: t.TempDir(), Addr: "127.0.0.1:0", MaxWorkers: 2, Model: "fake",
		Claude: os.Args[0], Imgr: os.Args[0], RunTimeout: 30 * time.Second, ForceGuard: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(mode, "guard") {
		// The guard is off by default (I-6PKP); the fake workers that test its blocks run
		// with it on, as if the owner had turned it on.
		h.st.Settings.GuardOn = true
	}
	srv, err := h.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close(); h.Stop() })
	return &testHub{h, t, out}
}

func (th *testHub) call(method, path string, body any, tok string) (int, string) {
	var rd io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		rd = bytes.NewReader(data)
	}
	req, _ := http.NewRequest(method, th.URL()+path, rd)
	if tok == "" {
		tok = th.OwnerToken()
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		th.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]string
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out["result"] + out["error"]
}

func (th *testHub) must(method, path string, body any) string {
	code, text := th.call(method, path, body, "")
	if code != 200 {
		th.t.Fatalf("%s %s: %d %s", method, path, code, text)
	}
	return text
}

func (th *testHub) item(id string) Item {
	th.mu.Lock()
	defer th.mu.Unlock()
	return *th.st.item(id)
}

func (th *testHub) waitStatus(id string, want ...string) Item {
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		it := th.item(id)
		for _, w := range want {
			if it.Status == w {
				return it
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	th.t.Fatalf("%s never reached %v; it is %s (%s)", id, want, th.item(id).Status, th.item(id).HoldReason)
	return Item{}
}

func (th *testHub) addItem(root string) string {
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})
	return th.newItem(NewItem{Project: "notes", Title: "Add export", Goal: "Add `export [PATH]`.",
		Checks: "export writes every note", Cites: []string{"R-AB12"}, Approve: true})
}

// newItem adds a work item for a test, in the hub's own process: the hub offers no route for
// the owner to add one (R-5NJS), only the steward's proposal. It returns the item's ID.
func (th *testHub) newItem(n NewItem) string {
	th.t.Helper()
	out, err := th.AddItem(n)
	if err != nil {
		th.t.Fatalf("adding %q: %v", n.Title, err)
	}
	return strings.Fields(out)[2]
}

func (th *testHub) messages(kind string) []string {
	ents, _ := os.ReadDir(th.out)
	var out []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), kind) {
			data, _ := os.ReadFile(filepath.Join(th.out, e.Name()))
			out = append(out, string(data))
		}
	}
	return out
}

// resumes are the worker resumes other than the review turn (review.go).
func (th *testHub) resumes() []string {
	var out []string
	for _, m := range th.messages("resume") {
		if m != ReviewTurn {
			out = append(out, m)
		}
	}
	return out
}

// --- the whole loop ---------------------------------------------------------------------

func TestAskParkAnswerResume(t *testing.T) {
	th := newTestHub(t, "ask")
	root := makeProject(t, true)
	id := th.addItem(root)

	it := th.waitStatus(id, StParked)
	th.mu.Lock()
	parkedToken := th.st.worker(it.Worker).Token
	th.mu.Unlock()
	starts := th.messages("start")
	if len(starts) != 1 {
		t.Fatalf("%d first turns", len(starts))
	}
	packet := starts[0]
	for _, want := range []string{"<goal-packet>", "</goal-packet>", "Work item " + id, "R-AB12** (hard) Notes can be exported.\n  Continuation line.",
		"Archived notes are left out", "**Blocking**: other people or programs will build on the choice", "--- imgr ask ---", "export writes every note"} {
		if !strings.Contains(packet, want) {
			t.Errorf("packet lacks %q", want)
		}
	}
	for _, not := range []string{"--- imgr answer ---", "R-CD34"} {
		if strings.Contains(packet, not) {
			t.Errorf("packet has %q", not)
		}
	}
	inbox := th.must("GET", "/v1/inbox", nil)
	if !strings.Contains(inbox, "Q-1") || !strings.Contains(inbox, "Which format should the export use?") || !strings.Contains(inbox, "Recommends: JSON") {
		t.Fatalf("inbox: %s", inbox)
	}
	if res := th.must("GET", "/v1/reservations", nil); !strings.Contains(res, "data/notes.json  reserved  held by "+it.Worker) ||
		!strings.Contains(res, "data/notes.json  expected  by "+id) {
		t.Fatalf("reservations: %s", res)
	}
	if d := th.must("GET", "/v1/digest", nil); !strings.Contains(d, "PD-1") {
		t.Fatalf("digest: %s", d)
	}

	answer := "JSON Lines, with exactly five fields.\nAnd a `.jsonl` default name."
	out := th.must("POST", "/v1/questions/Q-1/answer", map[string]any{"answer": answer})
	if !strings.Contains(out, "recorded as I-T001") {
		t.Fatalf("answer: %s", out)
	}
	entry, err := os.ReadFile(filepath.Join(root, "intent-kit/intent/log/I-T001-answer-q-1.md"))
	if err != nil {
		t.Fatal(err)
	}
	e := string(entry)
	for _, want := range []string{"id: I-T001\n", "captured_from: hub, answer to Q-1 on work item " + id, "-->\n" + answer + "\n",
		"<!-- Not intent: the worker's question", "> Which format should the export use? Two teams build on it."} {
		if !strings.Contains(e, want) {
			t.Errorf("entry lacks %q:\n%s", want, e)
		}
	}

	done := th.waitStatus(id, StDone)
	if done.FirstReport != "Export written as JSON Lines." {
		t.Errorf("report: %q", done.FirstReport)
	}
	resumes := th.resumes()
	if len(resumes) != 1 || !strings.HasPrefix(resumes[0], "<hub-message>") || !strings.Contains(resumes[0], "Answer: "+answer) {
		t.Fatalf("resume message: %q", resumes)
	}
	th.mu.Lock()
	w := *th.st.worker(done.Worker)
	runs := th.runsOf(id)
	nres := len(th.st.Reservations)
	th.mu.Unlock()
	if w.State != WEnded || nres != 0 {
		t.Errorf("worker %s, %d reservations left", w.State, nres)
	}
	// the answer's resume reports done, the review turn after it, then the item's audit
	// (R-H0WT), with no finding about the item, ends it (R-KA7S)
	if len(runs) != 4 || runs[0].Outcome != "parked" || runs[1].Outcome != "done, review next" || runs[1].Kind != "resume" ||
		runs[2].Outcome != "done, audit next" || runs[2].Kind != "resume" || runs[3].Kind != "audit" ||
		!strings.HasPrefix(runs[3].Detail, "no finding about the item") || runs[0].RecordSweep != "swept into the record" {
		t.Errorf("runs: %+v", runs)
	}
	if runs[0].PermissionMode != "auto" {
		t.Errorf("permission mode %q", runs[0].PermissionMode)
	}
	// the worker's token is cleared and no longer works for anything (R-G0KR)
	if w.Token != "" {
		t.Errorf("ended worker keeps its token")
	}
	if code, msg := th.call("POST", "/v1/notes", map[string]any{"note": "late"}, parkedToken); code != 401 || !strings.Contains(msg, "unknown token") {
		t.Errorf("late note: %d %s", code, msg)
	}
	if txt := th.must("GET", "/v1/runs/"+runs[0].ID, nil); !strings.Contains(txt, "Question Q-1 recorded") {
		t.Errorf("run text lacks the client's output:\n%s", txt)
	}
}

func TestNotAutoModeIsHeld(t *testing.T) {
	th := newTestHub(t, "notauto")
	id := th.addItem(makeProject(t, false))
	it := th.waitStatus(id, StHeld)
	if !strings.Contains(it.HoldReason, `permission mode "default", not auto`) {
		t.Fatalf("hold: %s", it.HoldReason)
	}
}

func TestRefusalIsHeldNotRetried(t *testing.T) {
	th := newTestHub(t, "refuse")
	id := th.addItem(makeProject(t, true))
	it := th.waitStatus(id, StHeld)
	if !strings.Contains(it.HoldReason, "refused (auto mode classifier: Bash") {
		t.Fatalf("hold: %s", it.HoldReason)
	}
	time.Sleep(4 * time.Second) // a scheduler tick or more
	th.mu.Lock()
	runs := th.runsOf(id)
	th.mu.Unlock()
	// The first refusal used the item's one automatic continue (R-QVRA); the second holds
	// it, and nothing more runs.
	if len(runs) != 2 || len(runs[0].Refusals) != 1 || len(runs[1].Refusals) != 1 {
		t.Fatalf("%d runs", len(runs))
	}
	for _, m := range th.resumes() {
		if l := strings.ToLower(m); strings.Contains(l, "try again") || strings.Contains(l, "retry it") || !strings.Contains(m, "The block stands: don't run") {
			t.Errorf("the resume repeats or retries the refused call:\n%s", m)
		}
	}
}

func TestNoReportThenReply(t *testing.T) {
	th := newTestHub(t, "noreport")
	root := makeProject(t, true)
	id := th.addItem(root)
	it := th.waitStatus(id, StHeld)
	if !strings.Contains(it.HoldReason, "without a report") {
		t.Fatalf("hold: %s", it.HoldReason)
	}
	if code, msg := th.call("POST", "/v1/questions/Q-1/answer", map[string]any{"answer": "x"}, ""); code != 404 {
		t.Errorf("answer to nothing: %d %s", code, msg)
	}
	out := th.must("POST", "/v1/items/"+id+"/reply", map[string]any{"text": "Go on and report when done."})
	if strings.Contains(out, "I-T") || intentFiles(t, root) != 0 {
		t.Fatalf("reply recorded intent: %s", out)
	}
	th.waitStatus(id, StDone)
	if r := th.resumes(); len(r) != 1 || !strings.Contains(r[0], "The owner replied:\nGo on and report when done.") {
		t.Fatalf("resume: %q", r)
	}
}

// --- the API on its own ---------------------------------------------------------------

func TestAPIRoles(t *testing.T) {
	th := newTestHub(t, "noreport")
	if code, _ := th.call("POST", "/v1/questions", map[string]any{"question": "q"}, ""); code != 403 {
		t.Errorf("owner asking: %d", code)
	}
	if code, _ := th.call("GET", "/v1/inbox", nil, "wrong"); code != 401 {
		t.Errorf("bad token: %d", code)
	}
	if code, msg := th.call("POST", "/v1/projects", map[string]any{"path": t.TempDir(), "color": "red"}, ""); code != 400 || !strings.Contains(msg, "unknown field") {
		t.Errorf("unknown field: %d %s", code, msg)
	}
	req, _ := http.NewRequest("GET", th.URL()+"/v1/inbox", nil)
	req.Host = "evil.example"
	req.Header.Set("Authorization", "Bearer "+th.OwnerToken())
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 403 {
		t.Errorf("foreign Host header accepted")
	}
	form, _ := http.NewRequest("POST", th.URL()+"/ui/projects", strings.NewReader("path=x"))
	form.Header.Set("Origin", "http://evil.example")
	form.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if resp, err := http.DefaultClient.Do(form); err != nil || resp.StatusCode != 403 {
		t.Errorf("cross-origin form accepted")
	}
}

// Every client command is a route with the same method, path, role and fields, and every
// route is reachable from the client.
func TestClientMatchesRoutes(t *testing.T) {
	routes := map[string]Route{}
	for _, r := range Routes {
		routes[r.Method+" "+r.Path] = r
	}
	used := map[string]bool{}
	for _, c := range cli.Commands {
		key := c.Method + " " + c.Path
		r, ok := routes[key]
		if !ok {
			t.Errorf("imgr %s calls %s, which isn't a route", c.Name, key)
			continue
		}
		used[key] = true
		if c.NoIDPath != "" { // the same command, its ID left out
			alt := c.Method + " " + c.NoIDPath
			if ar, ok := routes[alt]; !ok {
				t.Errorf("imgr %s without its ID calls %s, which isn't a route", c.Name, alt)
			} else if ar.Role != c.Role {
				t.Errorf("imgr %s is for %s, the route %s for %s", c.Name, c.Role, alt, ar.Role)
			}
			used[alt] = true
		}
		if r.Role != c.Role {
			t.Errorf("imgr %s is for %s, the route for %s", c.Name, c.Role, r.Role)
		}
		fields := map[string]bool{}
		for _, f := range r.Fields {
			fields[f.Name] = true
		}
		for _, f := range c.BodyFields() {
			if !fields[f] {
				t.Errorf("imgr %s sends %q, which %s doesn't take", c.Name, f, key)
			}
		}
		for _, f := range r.Fields {
			if f.Required && !contains(c.BodyFields(), f.Name) {
				t.Errorf("%s needs %q, which imgr %s can't send", key, f.Name, c.Name)
			}
		}
	}
	used["POST /v1/blocks"] = true // called by the guard hook (imgr guard), not the client
	used["GET /v1/guard"] = true   // asked by the guard hook (imgr guard), not the client
	for _, k := range routeKeys() {
		if !used[k] {
			t.Errorf("route %s has no client command", k)
		}
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestOpenAPI(t *testing.T) {
	doc := OpenAPI("http://127.0.0.1:7420")
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	paths := doc["paths"].(map[string]any)
	for _, r := range Routes {
		if _, ok := paths[r.Path].(map[string]any)[strings.ToLower(r.Method)]; !ok {
			t.Errorf("OpenAPI lacks %s %s", r.Method, r.Path)
		}
	}
	if !strings.Contains(string(data), `"required":["question"]`) {
		t.Error("required fields missing from the description")
	}
}

func TestRequirementText(t *testing.T) {
	root := makeProject(t, true)
	os.WriteFile(filepath.Join(root, "intent-kit/plan/requirements.md"), []byte(
		"# R\n\n- **R-AB12** (hard) One.\n  More.\n\n- **R-AB123** wrong\n\n### R-EF56 Heading style\n\nBody.\n\n### Next\n"), 0o600)
	if got := requirementText(root, "R-AB12"); got != "- **R-AB12** (hard) One.\n  More." {
		t.Errorf("list item: %q", got)
	}
	if got := requirementText(root, "R-EF56"); got != "### R-EF56 Heading style\n\nBody." {
		t.Errorf("heading: %q", got)
	}
	if got := requirementText(root, "R-ZZZZ"); got != "" {
		t.Errorf("missing: %q", got)
	}
}

func TestRestartMarksRunningWorkersInterrupted(t *testing.T) {
	dir := t.TempDir()
	st := &State{Seq: map[string]int{}}
	st.Projects = []*Project{{ID: "P-1", Name: "p", Path: dir}}
	st.Items = []*Item{{ID: "W-AAAA", Project: "P-1", Status: StRunning, Worker: "amber-heron"}}
	st.Workers = []*Worker{{Name: "amber-heron", Item: "W-AAAA", State: WRunning}}
	st.Runs = []*Run{{ID: "run-1", Worker: "amber-heron", Item: "W-AAAA"}}
	if err := saveState(filepath.Join(dir, "state.json"), st); err != nil {
		t.Fatal(err)
	}
	h, err := New(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if it := h.st.item("W-AAAA"); it.Status != StHeld || !strings.Contains(it.HoldReason, "interrupted") {
		t.Errorf("item: %+v", it)
	}
	if w := h.st.worker("amber-heron"); w.State != WInterrupted {
		t.Errorf("worker: %s", w.State)
	}
	if r := h.st.run("run-1"); r.Outcome != "interrupted" {
		t.Errorf("run: %+v", r)
	}
}

func TestPurgeEndedItems(t *testing.T) {
	dir := t.TempDir()
	h, err := New(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-100 * 24 * time.Hour).UTC().Format(time.RFC3339)
	recent := time.Now().Add(-10 * 24 * time.Hour).UTC().Format(time.RFC3339)
	h.st.Items = []*Item{
		{ID: "W-OLD1", Status: StDone, EndedAt: old},
		{ID: "W-OLD2", Status: StFailed, EndedAt: old},  // kept: a decision waits
		{ID: "W-NEW1", Status: StDone, EndedAt: recent}, // kept: too recent
		{ID: "W-HELD", Status: StHeld},                  // kept: not ended
	}
	h.st.Workers = []*Worker{{Name: "a", Item: "W-OLD1"}, {Name: "b", Item: "W-NEW1"}}
	h.st.Runs = []*Run{{ID: "run-1", Item: "W-OLD1", Log: "run-1.jsonl"}, {ID: "run-2", Item: "W-NEW1", Log: "run-2.jsonl"}}
	os.WriteFile(filepath.Join(dir, "runs", "run-1.jsonl"), []byte("{}\n"), 0o600)
	h.st.Questions = []*Question{{ID: "Q-1", Item: "W-OLD1"}}
	h.st.Decisions = []*Decision{{ID: "PD-1", Item: "W-OLD2", Status: "unconfirmed"}, {ID: "PD-2", Item: "W-OLD1", Status: "confirmed"}}
	h.st.History = []*Event{{Item: "W-OLD1"}, {Item: "W-NEW1"}}

	if n := h.purgeEnded(time.Now()); n != 1 {
		t.Fatalf("purged %d", n)
	}
	var ids []string
	for _, it := range h.st.Items {
		ids = append(ids, it.ID)
	}
	if strings.Join(ids, ",") != "W-OLD2,W-NEW1,W-HELD" {
		t.Errorf("left: %v", ids)
	}
	if len(h.st.Workers) != 1 || len(h.st.Runs) != 1 || len(h.st.Questions) != 0 || len(h.st.Decisions) != 1 || len(h.st.History) != 1 {
		t.Errorf("leftovers: %d workers, %d runs, %d questions, %d decisions, %d history",
			len(h.st.Workers), len(h.st.Runs), len(h.st.Questions), len(h.st.Decisions), len(h.st.History))
	}
	if _, err := os.Stat(filepath.Join(dir, "runs", "run-1.jsonl")); !os.IsNotExist(err) {
		t.Error("the purged run's log is still there")
	}
	// a shorter retention takes the recent one too
	if _, err := h.ChangeSettings("", "5", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if n := h.purgeEnded(time.Now()); n != 1 {
		t.Errorf("with 5 days, purged %d", n)
	}
}

func TestSettings(t *testing.T) {
	th := newTestHub(t, "noreport")
	out := th.must("POST", "/v1/settings", map[string]any{})
	if !strings.Contains(out, "worker model: fake (the one imgr serve was given)") || !strings.Contains(out, "90 days") {
		t.Fatalf("show: %s", out)
	}
	out = th.must("POST", "/v1/settings", map[string]any{"model": "opus", "retain_days": "30"})
	if !strings.Contains(out, "worker model: opus") || !strings.Contains(out, "30 days") {
		t.Fatalf("change: %s", out)
	}
	if code, _ := th.call("POST", "/v1/settings", map[string]any{"retain_days": "soon"}, ""); code != 400 {
		t.Errorf("bad days accepted")
	}
	root := makeProject(t, false)
	id := th.addItem(root)
	th.waitStatus(id, StHeld)
	th.mu.Lock()
	m := th.runsOf(id)[0].Model
	th.mu.Unlock()
	if m != "opus" {
		t.Errorf("run used model %q", m)
	}
	out = th.must("POST", "/v1/settings", map[string]any{"model": "default"})
	if !strings.Contains(out, "worker model: fake") {
		t.Errorf("back to default: %s", out)
	}
}

func TestUILive(t *testing.T) {
	th := newTestHub(t, "noreport")
	get := func(path string) map[string]any {
		resp, err := http.Get(th.URL() + path)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %v %v", path, err, resp)
		}
		defer resp.Body.Close()
		var m map[string]any
		json.NewDecoder(resp.Body).Decode(&m)
		return m
	}
	v0 := get("/ui/version")["version"].(float64)
	id := th.addItem(makeProject(t, false))
	th.waitStatus(id, StHeld)
	if v1 := get("/ui/version")["version"].(float64); v1 <= v0 {
		t.Errorf("version didn't move: %v then %v", v0, v1)
	}
	lines := get("/ui/runs/run-1/lines?from=0")
	if lines["ended"] != true || len(anyList(lines["lines"])) == 0 {
		t.Errorf("run lines: %v", lines)
	}
	next := lines["next"].(float64)
	if more := get(fmt.Sprintf("/ui/runs/run-1/lines?from=%d", int(next))); len(anyList(more["lines"])) != 0 {
		t.Errorf("lines after the end: %v", more)
	}
	for _, p := range []string{"/", "/items/" + id, "/runs/run-1", "/digest", "/projects", "/chat"} {
		resp, err := http.Get(th.URL() + p)
		if err != nil || resp.StatusCode != 200 {
			t.Errorf("%s: %v", p, err)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		// Live updates come over one event stream per browser, shared by its tabs (D-GQQK),
		// never by asking the hub on a timer, and the "Updated. Show it" notice is gone (R-SK68).
		b := string(body)
		if strings.Contains(b, "template error") {
			t.Errorf("%s failed to render", p)
		}
		for _, want := range []string{`new EventSource("/v1/events")`, `navigator.locks.request("imgr-events"`, `new BroadcastChannel("imgr-events")`, `<meta name="imgr-version"`} {
			if !strings.Contains(b, want) {
				t.Errorf("%s doesn't have %s", p, want)
			}
		}
		for _, not := range []string{"setInterval", "/ui/version", "Show it", `id="stale"`} {
			if strings.Contains(b, not) {
				t.Errorf("%s still has %q", p, not)
			}
		}
	}
}

// fakeSteward answers a steward turn: it captures owner messages that ask for it, proposes
// a work item when asked, restates a worker's question, and replies.
func fakeSteward(session, content string, in *bufio.Scanner) int {
	emit(map[string]any{"type": "system", "subtype": "init", "permissionMode": "auto", "session_id": session, "model": "fake", "claude_code_version": "0.0.0"})
	var said []string
	for _, m := range regexp.MustCompile(`Message (M-\d+) from the owner:\n([^\n]*)`).FindAllStringSubmatch(content, -1) {
		id, text := m[1], m[2]
		switch {
		case strings.Contains(text, "please capture"):
			said = append(said, client("capture", id, "--slug", "chat-test", "--question", "What should the export look like?"))
		case strings.Contains(text, "propose it"):
			said = append(said, client("propose-item", "--title", "Export as JSON Lines", "--cites", "R-AB12", "--checks", "export writes .jsonl", "Add the export."))
			said = append(said, client("commit-docs", "Vision: export format"))
		}
	}
	if q := regexp.MustCompile(`asked the owner (Q-\d+)`).FindStringSubmatch(content); q != nil {
		said = append(said, client("restate", q[1], "Which file format should exports use?"))
	}
	// what this session has been told before, as a real session would remember it
	var remembered []string
	if dir := os.Getenv("FAKECLAUDE_OUT"); dir != "" && session != "" {
		path := filepath.Join(dir, "memory-"+session+".txt")
		old, _ := os.ReadFile(path)
		for _, m := range regexp.MustCompile(`Message M-\d+ from the owner:\n([^\n]*)`).FindAllStringSubmatch(string(old), -1) {
			remembered = append(remembered, m[1])
		}
		os.WriteFile(path, append(old, []byte(content+"\n")...), 0o600)
	}
	reply := "What should the export look like?"
	if strings.Contains(content, "what do you remember") {
		reply = "I remember: " + strings.Join(remembered, " | ")
	}
	if len(said) > 0 {
		reply = "Done: " + strings.Join(said, " | ")
	}
	emit(map[string]any{"type": "result", "subtype": "success", "result": reply, "session_id": session})
	for in.Scan() {
	}
	return 0
}

func (th *testHub) waitReply(id string) string {
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		code, text := th.call("GET", "/v1/chat/"+id+"/reply", nil, "")
		if code == 200 {
			return text
		}
		time.Sleep(50 * time.Millisecond)
	}
	th.t.Fatalf("no reply to %s", id)
	return ""
}

func TestStewardChat(t *testing.T) {
	th := newTestHub(t, "noreport")
	root := makeProject(t, true)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})

	sent := th.must("POST", "/v1/chat", map[string]any{"project": "notes", "text": "I want an export."})
	m1 := strings.Fields(sent)[0]
	if code, _ := th.call("GET", "/v1/chat/"+m1+"/reply", nil, ""); code != 200 && code != 202 {
		t.Fatalf("reply status %d", code)
	}
	if r := th.waitReply(m1); !strings.Contains(r, "What should the export look like?") {
		t.Fatalf("first reply: %s", r)
	}
	starts := th.messages("steward-start")
	if len(starts) != 1 || !strings.Contains(starts[0], "<goal-packet>") || !strings.Contains(starts[0], "--- imgr capture ---") ||
		strings.Contains(starts[0], "--- imgr answer ---") || !strings.Contains(starts[0], "Message "+m1+" from the owner:\nI want an export.") {
		t.Fatalf("steward's first turn: %q", starts)
	}

	words := "JSON Lines, please capture this.\nWith five fields."
	m2 := strings.Fields(th.must("POST", "/v1/chat", map[string]any{"project": "notes", "text": words}))[0]
	r := th.waitReply(m2)
	if !strings.Contains(r, "Recorded "+m2+" as I-T001") {
		t.Fatalf("capture reply: %s", r)
	}
	if res := th.messages("steward-resume"); len(res) != 1 || !strings.HasPrefix(res[0], "<hub-message>") {
		t.Fatalf("second turn should resume: %q", res)
	}
	entry, _ := os.ReadFile(filepath.Join(root, "intent-kit/intent/log/I-T001-chat-test.md"))
	for _, want := range []string{"captured_from: hub, chat with the steward of notes, message(s) " + m2, "-->\n" + words + "\n",
		"> What should the export look like?"} {
		if !strings.Contains(string(entry), want) {
			t.Errorf("entry lacks %q:\n%s", want, entry)
		}
	}
	// a capture can't take words the steward never said, or a message twice
	th.mu.Lock()
	stw := th.st.Stewards[0].Name
	th.mu.Unlock()
	if _, err := th.Capture(stw, []string{m2}, nil, "again", nil); err == nil {
		t.Error("captured the same message twice")
	}
	if _, err := th.Capture(stw, []string{m1}, []string{"words never said"}, "bad", nil); err == nil {
		t.Error("accepted a question the steward never said")
	}

	m3 := strings.Fields(th.must("POST", "/v1/chat", map[string]any{"project": "notes", "text": "Good, propose it."}))[0]
	if r := th.waitReply(m3); !strings.Contains(r, "proposed. The owner approves") || !strings.Contains(r, "committed the documents") {
		t.Fatalf("propose reply: %s", r)
	}
	th.mu.Lock()
	var proposed *Item
	for _, it := range th.st.Items {
		if it.ProposedBy == "steward" {
			proposed = it
		}
	}
	th.mu.Unlock()
	if proposed == nil || proposed.Status != StProposed {
		t.Fatalf("no proposed item: %+v", proposed)
	}
	log := th.must("GET", "/v1/projects/notes/chat", nil)
	if !strings.Contains(log, m2+" owner") || !strings.Contains(log, "[recorded as I-T001]") {
		t.Errorf("chat log:\n%s", log)
	}
}

func TestStewardSeesWorkersQuestions(t *testing.T) {
	th := newTestHub(t, "ask")
	root := makeProject(t, true)
	id := th.addItem(root)
	th.waitStatus(id, StParked)
	deadline := time.Now().Add(20 * time.Second)
	for {
		th.mu.Lock()
		q := *th.st.question("Q-1")
		th.mu.Unlock()
		if q.Restated != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the steward never restated Q-1")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if inbox := th.must("GET", "/v1/inbox", nil); !strings.Contains(inbox, "The steward's restatement:") || !strings.Contains(inbox, "Which file format should exports use?") {
		t.Errorf("inbox:\n%s", inbox)
	}
	// turning the steward off keeps workers' questions away from it
	th.must("POST", "/v1/settings", map[string]any{"steward": "off"})
	th.mu.Lock()
	th.notifySteward(th.st.Items[0].Project, "x", false)
	n := len(th.st.Stewards[0].Inbox)
	th.mu.Unlock()
	if n != 0 {
		t.Errorf("steward off, but its inbox has %d", n)
	}
}

func TestMergedQuestionsShareAnAnswer(t *testing.T) {
	th := newTestHub(t, "noreport")
	root := makeProject(t, false)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "p"})
	th.mu.Lock()
	p := th.st.Projects[0]
	s := th.stewardFor(p)
	th.st.Settings.StewardOff = true
	for i, w := range []string{"amber-heron", "brisk-otter"} {
		id := fmt.Sprintf("W-000%d", i)
		th.st.Items = append(th.st.Items, &Item{ID: id, Project: p.ID, Status: StParked, Worker: w, Title: "t"})
		th.st.Workers = append(th.st.Workers, &Worker{Name: w, Item: id, State: WParked, SessionID: uuid(), Runs: 1})
		th.st.Questions = append(th.st.Questions, &Question{ID: fmt.Sprintf("Q-%d", i+1), Item: id, Worker: w, Text: "Which format?"})
	}
	th.mu.Unlock()
	if _, err := th.MergeQuestion(s.Name, "Q-2", "Q-1"); err != nil {
		t.Fatal(err)
	}
	if code, msg := th.call("POST", "/v1/questions/Q-2/answer", map[string]any{"answer": "x"}, ""); code != 409 || !strings.Contains(msg, "merged into Q-1") {
		t.Errorf("answering the merged one: %d %s", code, msg)
	}
	out := th.must("POST", "/v1/questions/Q-1/answer", map[string]any{"answer": "JSON Lines."})
	if !strings.Contains(out, "It also answers Q-2") {
		t.Fatalf("answer: %s", out)
	}
	th.waitStatus("W-0000", StHeld, StDone)
	th.waitStatus("W-0001", StHeld, StDone)
	n := 0
	for _, m := range th.messages("resume") {
		if strings.Contains(m, "Answer: JSON Lines.") {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d workers got the answer", n)
	}
}

func TestGuardBlockHoldsTheItem(t *testing.T) {
	th := newTestHub(t, "guardblock")
	id := th.addItem(makeProject(t, false))
	it := th.waitStatus(id, StHeld)
	if !strings.Contains(it.HoldReason, "command guard blocked 1 command(s); the first, by rule core.filesystem:rm-rf-root: rm -rf /") ||
		!strings.Contains(it.HoldReason, "reported done: Did it another way.") {
		t.Fatalf("hold: %s", it.HoldReason)
	}
	th.mu.Lock()
	r := *th.runsOf(id)[0]
	th.mu.Unlock()
	if len(r.GuardBlocks) != 1 || len(r.Refusals) != 1 || r.Refusals[0].Kind != "command guard" {
		t.Errorf("run: blocks %+v refusals %+v", r.GuardBlocks, r.Refusals)
	}
	data, err := os.ReadFile(th.guardSettings)
	if err != nil || !strings.Contains(string(data), `"args": [`) || !strings.Contains(string(data), `"guard"`) || !strings.Contains(string(data), "Bash|PowerShell") {
		t.Errorf("guard settings: %s %v", data, err)
	}
}

// A refusal holds the item even when the worker carried on and reported done (R-SP1X): the
// first one uses the item's automatic continue (R-QVRA), the second holds it.
func TestRefusalThenDoneIsHeld(t *testing.T) {
	th := newTestHub(t, "refusedone")
	id := th.addItem(makeProject(t, false))
	it := th.waitStatus(id, StHeld, StDone)
	if it.Status != StHeld || !strings.Contains(it.HoldReason, "refused (auto mode classifier: Bash") ||
		!strings.Contains(it.HoldReason, "reported done: Worked around it.") {
		t.Fatalf("%s: %s", it.Status, it.HoldReason)
	}
}

// A guard block holds the item even when the worker then asked a question; the question
// can still be answered (R-KVHS).
func TestGuardBlockThenQuestionIsHeld(t *testing.T) {
	th := newTestHub(t, "guardask")
	id := th.addItem(makeProject(t, false))
	it := th.waitStatus(id, StHeld, StParked)
	if it.Status != StHeld || !strings.Contains(it.HoldReason, "rule core.git:reset-hard") ||
		!strings.Contains(it.HoldReason, "1 question(s) from the worker also wait") {
		t.Fatalf("%s: %s", it.Status, it.HoldReason)
	}
	if inbox := th.must("GET", "/v1/inbox", nil); !strings.Contains(inbox, "May I discard") || !strings.Contains(inbox, "core.git:reset-hard") {
		t.Errorf("inbox:\n%s", inbox)
	}
	th.must("POST", "/v1/questions/Q-1/answer", map[string]any{"answer": "No, stash them."})
}

// A block whose report to the hub was lost is still recognized and holds the item.
func TestLostGuardReportStillHolds(t *testing.T) {
	th := newTestHub(t, "guardlost")
	id := th.addItem(makeProject(t, false))
	it := th.waitStatus(id, StHeld, StDone)
	if it.Status != StHeld || !strings.Contains(it.HoldReason, "command guard blocked 1 command(s)") ||
		!strings.Contains(it.HoldReason, "core.git:reset-hard") {
		t.Fatalf("%s: %s", it.Status, it.HoldReason)
	}
}

// Without the guard no run starts: the item is held with the reason (R-ANHM).
func TestNoGuardNoRuns(t *testing.T) {
	old := guardReady
	guardReady = func() bool { return false }
	defer func() { guardReady = old }()
	t.Setenv("FAKECLAUDE_MODE", "noreport")
	h, err := New(Config{Dir: t.TempDir(), Addr: "127.0.0.1:0", MaxWorkers: 2, Model: "fake",
		Claude: os.Args[0], Imgr: os.Args[0], RunTimeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	h.st.Settings.GuardOn = true // R-ANHM holds while the owner has the guard on
	srv, err := h.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { srv.Close(); h.Stop() }()
	th := &testHub{h, t, t.TempDir()}
	id := th.addItem(makeProject(t, false))
	it := th.waitStatus(id, StHeld)
	if !strings.Contains(it.HoldReason, "rules failed to load") || !strings.Contains(it.HoldReason, "no agent runs without it") {
		t.Fatalf("hold: %s", it.HoldReason)
	}
	th.mu.Lock()
	n := len(th.runsOf(id))
	th.mu.Unlock()
	if n != 0 {
		t.Errorf("%d runs started without the guard", n)
	}
}

// The owner's answers reach the steward even when workers' messages don't (D-5PMA 3).
func TestOwnerWordsReachStewardWhenOff(t *testing.T) {
	th := newTestHub(t, "noreport")
	root := makeProject(t, false)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "p"})
	th.must("POST", "/v1/settings", map[string]any{"steward": "off"})
	th.mu.Lock()
	p := th.st.Projects[0]
	s := th.stewardFor(p)
	s.State = "running" // keep the turn from starting, so the inbox can be read
	th.tellStewardOwnerWords(p.ID, "answered Q-1", "I-T001", "JSON Lines.")
	th.notifySteward(p.ID, "a worker's question", false)
	n := len(s.Inbox)
	th.mu.Unlock()
	if n != 1 {
		t.Errorf("steward inbox has %d, want only the owner's answer", n)
	}
}

// The owner can change a work item's model after adding it (R-53Y1); imgr show says so.
func TestSetItemModel(t *testing.T) {
	th := newTestHub(t, "noreport")
	id := th.addItem(makeProject(t, false))
	th.waitStatus(id, StHeld)
	if out := th.must("POST", "/v1/items/"+id+"/model", map[string]any{"model": "opus"}); !strings.Contains(out, "use opus from the next run on") {
		t.Fatalf("set: %s", out)
	}
	if m := th.item(id).Model; m != "opus" {
		t.Fatalf("model %q", m)
	}
	show := th.must("GET", "/v1/items/"+id, nil)
	if !strings.Contains(show, "Model: opus") || !strings.Contains(show, "History:") || !strings.Contains(show, "model set to opus") {
		t.Errorf("show:\n%s", show)
	}
	th.must("POST", "/v1/items/"+id+"/model", map[string]any{"model": "default"})
	if m := th.item(id).Model; m != "" {
		t.Errorf("default left %q", m)
	}
	if code, _ := th.call("POST", "/v1/items/"+id+"/model", map[string]any{"model": "two words"}, ""); code != 400 {
		t.Errorf("bad model name: %d", code)
	}
	if code, _ := th.call("POST", "/v1/items/"+id+"/model", map[string]any{"model": "opus"}, th.workerToken()); code != 403 {
		t.Errorf("a worker changed a model: %d", code)
	}
	th.must("POST", "/v1/items/"+id+"/stop", nil)
	if code, _ := th.call("POST", "/v1/items/"+id+"/model", map[string]any{"model": "opus"}, ""); code != 409 {
		t.Errorf("ended item: %d", code)
	}
}

// A follow-up becomes a proposed item or is set aside with a reason (R-PW58).
func TestFollowupsProposedOrSetAside(t *testing.T) {
	th := newTestHub(t, "noreport")
	id := th.addItem(makeProject(t, false))
	th.waitStatus(id, StHeld)
	th.mu.Lock()
	it := th.st.item(id)
	p := th.st.project(it.Project)
	s := th.stewardFor(p)
	s.State = "running"
	th.st.Followups = append(th.st.Followups,
		&Followup{ID: "FU-1", Item: id, Worker: it.Worker, Title: "Import too", Body: "Add import.", At: now()},
		&Followup{ID: "FU-2", Item: id, Worker: it.Worker, Title: "Colors", Body: "Color the output.", At: now()})
	th.mu.Unlock()
	if _, err := th.ProposeItem(s.Name, NewItem{Title: "Import", Goal: "Add import.", Checks: "import reads a file"}, "FU-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := th.SetAside(s.Name, "FU-2", ""); err == nil {
		t.Error("set aside with no reason")
	}
	if _, err := th.SetAside(s.Name, "FU-2", "not asked for"); err != nil {
		t.Fatal(err)
	}
	show := th.must("GET", "/v1/items/"+id, nil)
	if !strings.Contains(show, "FU-1 proposed follow-up: Import too (proposed as W-") || !strings.Contains(show, "FU-2 proposed follow-up: Colors (set aside: not asked for)") {
		t.Errorf("show:\n%s", show)
	}
	th.mu.Lock()
	defer th.mu.Unlock()
	for _, x := range th.st.Items {
		if x.ProposedBy == "steward" && x.Status != StProposed {
			t.Errorf("the item from a follow-up is %s, not proposed", x.Status)
		}
	}
}

func (th *testHub) workerToken() string {
	th.mu.Lock()
	defer th.mu.Unlock()
	for _, w := range th.st.Workers {
		return w.Token
	}
	th.t.Fatal("no worker")
	return ""
}

// Only the steward creates work items (R-5NJS): the Inbox & work page has no form for adding
// one, the form's old web handler and the owner's POST /v1/items are refused and create
// nothing, the route is gone from the OpenAPI description, and the steward's proposal still
// shows on the page as proposed, for the owner to approve.
func TestOnlyTheStewardCreatesItems(t *testing.T) {
	th, approved, stok := reviseHub(t)
	items := func() int {
		th.mu.Lock()
		defer th.mu.Unlock()
		return len(th.st.Items)
	}
	before := items()

	home := th.page("/")
	for _, bad := range []string{"Add a work item", `action="/ui/items"`, `id="add-item"`} {
		if strings.Contains(home, bad) {
			t.Errorf("the Inbox & work page still has %q", bad)
		}
	}

	resp := postForm(t, th.URL()+"/ui/items", url.Values{"back": {"/"}, "project": {"notes"}, "title": {"x"},
		"goal": {"g"}, "checks": {"c"}, "approve": {"on"}}, th.OwnerToken())
	if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST /ui/items: HTTP %d, want 404 or 405", resp.StatusCode)
	}
	if code, out := th.call("POST", "/v1/items", map[string]any{"project": "notes", "title": "x", "goal": "g",
		"checks": "c", "approve": true}, ""); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
		t.Errorf("POST /v1/items with the owner's token: %d %s, want 404 or 405", code, out)
	}
	if n := items(); n != before {
		t.Fatalf("%d work items, want %d: a refused call created one", n, before)
	}

	paths := OpenAPI("http://x")["paths"].(map[string]any)
	if pi, _ := paths["/v1/items"].(map[string]any); pi["post"] != nil || pi["get"] == nil {
		t.Errorf("OpenAPI /v1/items: %v, want only get", pi)
	}

	id := th.propose(stok)
	if id == approved || items() != before+1 {
		t.Fatalf("the steward's proposal made no new item (%s)", id)
	}
	home = th.page("/")
	if !regexp.MustCompile(`href="/items/` + id + `">` + id + `</a></td><td><span class="st proposed">`).MatchString(home) {
		t.Errorf("the proposed item %s isn't listed as proposed on the Inbox & work page", id)
	}
	th.must("POST", "/v1/items/"+id+"/approve", nil)
	if st := th.item(id).Status; st == StProposed {
		t.Errorf("%s is still proposed after the owner approved it", id)
	}
}
