package hub

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The audit (audit.go, R-H0WT, R-7RQ2), checked against W-08ZH's acceptance checks with the
// test binary standing in for claude: fakeAuditor plays the auditor, as the mode says.

// fakeAuditor is the auditor's side of fakeClaude. It records the arguments it was started
// with (FAKECLAUDE_OUT/audit-args-*), so tests can see the session was fresh and the tools
// read-only.
func fakeAuditor(mode, session, perm, packet string, in *bufio.Scanner) int {
	if dir := os.Getenv("FAKECLAUDE_OUT"); dir != "" {
		os.WriteFile(filepath.Join(dir, "audit-args-"+session+".txt"), []byte(strings.Join(os.Args[1:], "\n")), 0o600)
	}
	emit(map[string]any{"type": "system", "subtype": "init", "permissionMode": perm, "session_id": session, "model": "fake", "claude_code_version": "0.0.0"})
	say := func(s string) {
		emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}}})
	}
	var denials []any
	// A global audit's part (auditcover.go) lists its items; the fake gives a verdict on each.
	// auditglobalfail: the part with requirements ends without reporting; auditglobalskip: it
	// gives all but its last verdict, then tries to report, which is refused.
	partItems := regexp.MustCompile(`(?m)^#### requirement (R-\w+)|^- \*\*intent (I-\w+)\*\*|^- \*\*citation (I-\w+)\*\*`).FindAllStringSubmatch(packet, -1)
	giveVerdicts := func(skipLast bool) {
		for i, m := range partItems {
			if skipLast && i == len(partItems)-1 {
				break
			}
			switch {
			case m[1] != "":
				say(client("verdict", "--kind", "requirement", "--id", m[1], "--verdict", "ok", "Checked against the code."))
			case m[2] != "":
				say(client("verdict", "--kind", "intent", "--id", m[2], "--verdict", "reflected", "In the vision."))
			default:
				say(client("verdict", "--kind", "citation", "--id", m[3], "--verdict", "intent", "Real intent."))
			}
		}
	}
	item := "R-AB12 says notes can be exported, but export.go writes only the first note: the item's code contradicts the requirement it cites."
	project := "R-CD34's status line says implemented, but nothing in the code does it: the status line is wrong."
	switch mode {
	case "audititem", "auditfixfollowup":
		say(client("finding", "--about", "item", item))
		say(client("audit-done", "Checked R-AB12 against export.go: one finding about the item."))
	case "auditproject":
		say(client("finding", "--about", "project", project))
		say(client("audit-done", "Checked R-AB12 and R-CD34: one finding about the project."))
	case "auditboth":
		say(client("finding", "--about", "item", item))
		say(client("finding", "--about", "project", project))
		say(client("audit-done", "One of each."))
	case "auditglobal", "auditglobalfail", "auditglobalskip", "auditglobalwrite":
		if mode == "auditglobalfail" && strings.Contains(packet, "#### requirement") {
			say("I looked around and forgot to report.")
			break
		}
		if mode == "auditglobalwrite" {
			emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "w1", "name": "Bash", "input": map[string]any{"command": "git commit -am x"}}}}})
			emit(map[string]any{"type": "system", "subtype": "permission_denied", "tool_use_id": "w1", "decision_reason_type": "mode", "decision_reason": "don't ask mode"})
			denials = []any{map[string]any{"tool_use_id": "w1", "tool_name": "Bash", "tool_input": map[string]any{"command": "git commit -am x"}}}
		}
		if len(partItems) == 0 {
			say(client("finding", "--about", "item", "no item here")) // refused: a global audit has no item
			say(client("finding", "--about", "project", project))
			say(client("audit-done", "Looked for what the lists can't show: one finding."))
			break
		}
		giveVerdicts(mode == "auditglobalskip")
		say(client("audit-done", "Checked every item of my part."))
	case "auditwrite":
		// what claude does in dontAsk mode with a tool the auditor isn't allowed: it refuses the call
		emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "w1", "name": "Bash", "input": map[string]any{"command": "git commit -am x"}}}}})
		emit(map[string]any{"type": "system", "subtype": "permission_denied", "tool_use_id": "w1", "decision_reason_type": "mode", "decision_reason": "don't ask mode"})
		denials = []any{map[string]any{"tool_use_id": "w1", "tool_name": "Bash", "tool_input": map[string]any{"command": "git commit -am x"}}}
		say(client("audit-done", "Tried to commit; refused. No findings."))
	case "auditnoreport":
		say("I looked around and forgot to report.")
	default:
		say(client("audit-done", "Checked what the item touched: no findings."))
	}
	emit(map[string]any{"type": "result", "subtype": "success", "result": "audit over", "session_id": session, "permission_denials": denials})
	for in.Scan() {
	}
	return 0
}

func (th *testHub) auditOf(id string) Audit {
	th.mu.Lock()
	defer th.mu.Unlock()
	a := th.st.audit(th.st.item(id).Audit)
	if a == nil {
		th.t.Fatalf("%s has no audit", id)
	}
	return *a
}

func (th *testHub) runsKinds(id string) []string {
	th.mu.Lock()
	defer th.mu.Unlock()
	var out []string
	for _, r := range th.runsOf(id) {
		out = append(out, r.Kind)
	}
	return out
}

// fixTurns are the worker resumes that carried an audit's findings.
func (th *testHub) fixTurns() []string {
	var out []string
	for _, m := range th.messages("resume") {
		if strings.Contains(m, "It found these about the item") {
			out = append(out, m)
		}
	}
	return out
}

// Checks 1, 5 and 11: after the review's done, a separate audit run starts in a new session;
// with no finding about the item, the item goes straight on (here: ends, as the project isn't
// a git work tree), with no fix turn. Its transcript is swept into the record.
func TestAuditAfterReviewNoFindings(t *testing.T) {
	th := newTestHub(t, "auditnone")
	id := th.addItem(makeProject(t, true))
	done := th.waitStatus(id, StDone)
	kinds := th.runsKinds(id)
	if strings.Join(kinds, ",") != "start,resume,audit" {
		t.Fatalf("runs: %v (want start, review, audit)", kinds)
	}
	a := th.auditOf(id)
	if a.State != AuDone || len(a.Findings) != 0 || a.Token != "" {
		t.Errorf("audit: %+v", a)
	}
	th.mu.Lock()
	w := th.st.worker(done.Worker)
	run := th.st.run(a.Run)
	th.mu.Unlock()
	if a.SessionID == "" || a.SessionID == w.SessionID {
		t.Errorf("the audit's session %q isn't new (worker's %q)", a.SessionID, w.SessionID)
	}
	if starts := th.messages("audit-start"); len(starts) != 1 || len(th.messages("audit-resume")) != 0 {
		t.Errorf("audit runs: %d fresh, %d resumed", len(starts), len(th.messages("audit-resume")))
	} else if !strings.Contains(starts[0], AuditInstructions) || !strings.Contains(starts[0], "R-AB12") || !strings.Contains(starts[0], "export.go") {
		t.Errorf("the audit packet lacks its instructions or scope:\n%s", starts[0])
	}
	if len(th.fixTurns()) != 0 {
		t.Errorf("a fix turn was sent with no finding about the item")
	}
	if !strings.Contains(run.RecordSweep, "swept") { // check 11 (R-36CG)
		t.Errorf("the audit's transcript wasn't swept into the record: %q", run.RecordSweep)
	}
	// the review's report stays the item's report
	if done.Report != "Reviewed: nothing to fix." {
		t.Errorf("report: %q", done.Report)
	}
	page := th.page("/items/" + id)
	for _, want := range []string{"Audit " + a.ID, "No findings.", a.Run} {
		if !strings.Contains(page, want) {
			t.Errorf("item page lacks %q", want)
		}
	}
}

// Check 2: the audit run is started read-only (dontAsk, only reading tools, Bash for imgr
// alone), a write it attempts is refused, and the refusal doesn't hold the item.
func TestAuditRunIsReadOnly(t *testing.T) {
	th := newTestHub(t, "auditwrite")
	id := th.addItem(makeProject(t, true))
	th.waitStatus(id, StDone)
	a := th.auditOf(id)
	data, err := os.ReadFile(filepath.Join(th.out, "audit-args-"+a.SessionID+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	args := "\n" + string(data) + "\n"
	for _, want := range []string{"\n--permission-mode\ndontAsk\n", "\n--tools\nRead,Grep,Glob,Bash\n", "\nBash(imgr *)\n", "\n--disallowedTools\nEdit\nWrite\nNotebookEdit\nPowerShell\n", "\n--session-id\n" + a.SessionID + "\n"} {
		if !strings.Contains(args, want) {
			t.Errorf("audit run's arguments lack %q:\n%s", want, data)
		}
	}
	if strings.Contains(args, "\n--resume\n") || strings.Contains(args, "\nauto\n") || strings.Contains(args, "Edit,") {
		t.Errorf("audit run's arguments allow too much:\n%s", data)
	}
	th.mu.Lock()
	run := *th.st.run(a.Run)
	th.mu.Unlock()
	if len(run.Refusals) != 1 || !strings.Contains(run.Detail, "refused") {
		t.Errorf("the refused commit isn't on the run: %+v", run)
	}
}

// An auditor's token is good only for its own calls: not a worker's, and not after its run.
func TestAuditorTokenIsLimited(t *testing.T) {
	th := newTestHub(t, "auditnone")
	root := makeProject(t, true)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})
	th.mu.Lock()
	a := &Audit{ID: "AU-99", Project: th.st.project("notes").ID, State: AuRunning, Token: "audtok"}
	th.st.Audits = append(th.st.Audits, a)
	th.mu.Unlock()
	if code, _ := th.call("POST", "/v1/reports", map[string]any{"status": "done", "summary": "x"}, "audtok"); code != 403 {
		t.Errorf("an auditor could report as a worker: %d", code)
	}
	if code, _ := th.call("POST", "/v1/commit-docs", map[string]any{"message": "x"}, "audtok"); code != 403 {
		t.Errorf("an auditor could commit docs: %d", code)
	}
	if code, text := th.call("POST", "/v1/audit/findings", map[string]any{"about": "item", "text": "x"}, "audtok"); code != 400 {
		t.Errorf("a global audit took a finding about an item: %d %s", code, text)
	}
	if code, text := th.call("POST", "/v1/audit/findings", map[string]any{"about": "elsewhere", "text": "x"}, "audtok"); code != 400 {
		t.Errorf("a finding about neither: %d %s", code, text)
	}
	th.mu.Lock()
	a.State = AuDone
	th.mu.Unlock()
	if code, _ := th.call("POST", "/v1/audit/findings", map[string]any{"about": "project", "text": "x"}, "audtok"); code != 409 {
		t.Errorf("an ended audit took a finding: %d", code)
	}
}

// Checks 3, 4 and 7 (the code contradicts a requirement it cites): a finding about the item
// is shown as such, the original worker gets exactly one fix turn in its own session carrying
// it, and its done after that ends the item with no second audit.
func TestAuditItemFindingGetsOneFixTurn(t *testing.T) {
	th := newTestHub(t, "audititem")
	id := th.addItem(makeProject(t, true))
	done := th.waitStatus(id, StDone)
	if kinds := strings.Join(th.runsKinds(id), ","); kinds != "start,resume,audit,resume" {
		t.Fatalf("runs: %s (want start, review, audit, fix)", kinds)
	}
	fixes := th.fixTurns()
	if len(fixes) != 1 || !strings.Contains(fixes[0], "the item's code contradicts the requirement it cites") || !strings.Contains(fixes[0], "no second audit") {
		t.Fatalf("fix turns: %q", fixes)
	}
	if n := len(th.messages("audit-start")); n != 1 {
		t.Errorf("%d audit runs", n)
	}
	a := th.auditOf(id)
	th.mu.Lock()
	runs := th.runsOf(id)
	fixRun := *runs[3]
	th.mu.Unlock()
	if fixRun.Worker != done.Worker || runs[1].Worker != done.Worker || done.AuditFixRun != fixRun.ID {
		t.Errorf("the fix turn wasn't the original worker's: %s, %s, worker %s", fixRun.Worker, done.AuditFixRun, done.Worker)
	}
	if a.FixReport != "Fixed the audit's finding." || len(a.Findings) != 1 || a.Findings[0].About != AboutItem || a.Findings[0].Followup != "" {
		t.Errorf("audit: %+v", a)
	}
	page := th.page("/items/" + id)
	for _, want := range []string{"about the item", "worker fixes it before the commit", "Fix turn for the audit", "Report after the fix turn"} {
		if !strings.Contains(page, want) {
			t.Errorf("item page lacks %q", want)
		}
	}
	show := th.must("GET", "/v1/items/"+id, nil)
	if !strings.Contains(show, a.Findings[0].ID+" about the item:") || !strings.Contains(show, "Fix turn sent in "+fixRun.ID) {
		t.Errorf("imgr show:\n%s", show)
	}
}

// Checks 6 and 7 (a status line that is wrong): a finding about the project becomes a
// follow-up for the steward naming the item, shows on the item's page, and needs no fix turn.
func TestAuditProjectFindingGoesToSteward(t *testing.T) {
	th := newTestHub(t, "auditproject")
	id := th.addItem(makeProject(t, true))
	th.waitStatus(id, StDone)
	if len(th.fixTurns()) != 0 {
		t.Errorf("a finding about the project got a fix turn")
	}
	a := th.auditOf(id)
	if len(a.Findings) != 1 || a.Findings[0].About != AboutProject || a.Findings[0].Followup == "" {
		t.Fatalf("audit: %+v", a)
	}
	fu := a.Findings[0].Followup
	th.mu.Lock()
	f := *th.st.followup(fu)
	th.mu.Unlock()
	if f.Item != id || !strings.Contains(f.Body, "status line is wrong") || !strings.Contains(f.Title, id) {
		t.Errorf("follow-up: %+v", f)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		var told bool
		for _, m := range th.messages("steward-") {
			told = told || (strings.Contains(m, fu) && strings.Contains(m, id) && strings.Contains(m, "status line is wrong"))
		}
		if told {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the steward never heard of %s", fu)
		}
		time.Sleep(50 * time.Millisecond)
	}
	page := th.page("/items/" + id)
	for _, want := range []string{"about the project", "to the steward as follow-up " + fu, "Proposed follow-ups", fu + " by " + a.ID} {
		if !strings.Contains(page, want) {
			t.Errorf("item page lacks %q", want)
		}
	}
}

// Both kinds at once: one fix turn for the item's, a follow-up for the project's; and what
// the worker couldn't resolve in its fix turn reaches the steward as a follow-up too.
func TestAuditBothKinds(t *testing.T) {
	th := newTestHub(t, "auditboth")
	id := th.addItem(makeProject(t, true))
	th.waitStatus(id, StDone)
	a := th.auditOf(id)
	if n, p := a.counts(); n != 1 || p != 1 {
		t.Fatalf("findings: %+v", a.Findings)
	}
	if fixes := th.fixTurns(); len(fixes) != 1 || !strings.Contains(fixes[0], "1 thing(s) about the project, which went to the steward") {
		t.Errorf("fix turns: %q", fixes)
	}
}

func TestAuditFixTurnFollowupReachesSteward(t *testing.T) {
	th := newTestHub(t, "auditfixfollowup")
	id := th.addItem(makeProject(t, true))
	th.waitStatus(id, StDone)
	th.mu.Lock()
	var found bool
	for _, f := range th.st.Followups {
		found = found || (f.Item == id && f.Title == "AF finding left open")
	}
	th.mu.Unlock()
	if !found {
		t.Errorf("the worker's unresolved finding isn't a follow-up")
	}
}

// An audit run that ends without its report holds the item for the owner; letting it
// continue goes on to the end with no second audit.
func TestAuditWithoutReportIsHeld(t *testing.T) {
	th := newTestHub(t, "auditnoreport")
	id := th.addItem(makeProject(t, true))
	held := th.waitStatus(id, StHeld)
	if !strings.Contains(held.HoldReason, "the audit run ended without its report") {
		t.Fatalf("hold: %s", held.HoldReason)
	}
	if a := th.auditOf(id); a.State != AuFailed {
		t.Errorf("audit state %s", a.State)
	}
	th.must("POST", "/v1/items/"+id+"/continue", nil)
	th.waitStatus(id, StDone)
	if n := len(th.messages("audit-start")); n != 1 {
		t.Errorf("%d audit runs", n)
	}
}

// A project without intent-kit has no layers to audit: its items go on as before.
func TestNoAuditWithoutKit(t *testing.T) {
	th := newTestHub(t, "auditnone")
	id := th.addItem(makeProject(t, false))
	th.waitStatus(id, StDone)
	if kinds := strings.Join(th.runsKinds(id), ","); kinds != "start,resume" {
		t.Errorf("runs: %s", kinds)
	}
	if code, _ := th.call("POST", "/v1/projects/notes/audit", nil, ""); code != 409 {
		t.Errorf("a global audit of a project with no record: %d", code)
	}
}

// Checks 8 and 9: the owner starts a global audit with imgr audit (and the UI's button); it
// shows as a Claude run in progress, its findings reach the steward as follow-ups, and it
// changes no file and makes no commit.
func TestGlobalAudit(t *testing.T) {
	th := newTestHub(t, "auditglobal")
	root := makeProject(t, true)
	gitInit(t, root)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})
	before := gitState(t, root)
	out := th.must("POST", "/v1/projects/notes/audit", nil)
	if !strings.Contains(out, "started") {
		t.Fatalf("audit: %s", out)
	}
	var a Audit
	deadline := time.Now().Add(20 * time.Second)
	for {
		th.mu.Lock()
		la := th.lastGlobalAudit(th.st.project("notes").ID)
		if la != nil {
			a = *la
		}
		th.mu.Unlock()
		if a.State == AuDone || a.State == AuFailed || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if a.State != AuDone || a.Item != "" || len(a.Findings) != 1 || a.Findings[0].Followup == "" {
		t.Fatalf("global audit: %+v", a)
	}
	th.mu.Lock()
	run := *th.st.run(a.Run)
	f := *th.st.followup(a.Findings[0].Followup)
	th.mu.Unlock()
	if run.Kind != "audit" || f.Item != "" || f.Project == "" {
		t.Errorf("run %+v, follow-up %+v", run, f)
	}
	if after := gitState(t, root); after != before {
		t.Errorf("the global audit changed the project:\nbefore %s\nafter  %s", before, after)
	}
	for time.Now().Before(deadline) {
		told := false
		for _, m := range th.messages("steward-") {
			told = told || strings.Contains(m, "global audit "+a.ID) && strings.Contains(m, f.ID)
		}
		if told {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	page := th.page("/projects")
	if !strings.Contains(page, `action="/ui/projects/notes/audit"`) || !strings.Contains(page, f.ID) {
		t.Errorf("projects page lacks the audit button or the last audit's follow-up")
	}
	// The steward can turn a global audit's follow-up into a proposed item.
	th.mu.Lock()
	s := th.st.steward(th.st.project("notes").ID)
	th.mu.Unlock()
	if _, err := th.ProposeItem(s.Name, NewItem{Title: "Fix R-CD34's status", Goal: "x"}, f.ID); err != nil {
		t.Errorf("proposing from a global audit's follow-up: %v", err)
	}
}

// Check 8: while it runs, the global audit is a Claude run in progress (the header's robot),
// and a second one for the same project is refused.
func TestGlobalAuditShowsAsRunning(t *testing.T) {
	h := limitHub(t, t.TempDir())
	root := makeProject(t, true)
	h.mu.Lock()
	h.st.Projects = append(h.st.Projects, &Project{ID: "P-1", Name: "notes", Path: root})
	a := &Audit{ID: "AU-1", Project: "P-1", State: AuRunning, Run: "run-1"}
	h.st.Audits = append(h.st.Audits, a)
	h.st.Runs = append(h.st.Runs, &Run{ID: "run-1", Worker: "AU-1", Project: "P-1", Kind: "audit", StartedAt: now()})
	h.procs["run-1"] = &proc{}
	h.mu.Unlock()
	act := h.Activity()
	if len(act.Running) != 1 || act.Running[0].Kind != "auditor" || act.Running[0].Name != "AU-1" || act.Safe {
		t.Errorf("activity: %+v", act)
	}
	if _, err := h.StartAudit("notes"); err == nil || !strings.Contains(err.Error(), "still running") {
		t.Errorf("a second global audit: %v", err)
	}
	if h.workerRuns() != 0 {
		t.Errorf("a global audit takes a worker slot")
	}
}

// Check 10: under the quota throttle an item's audit waits, as the review turn does, and
// starts once the throttle lifts.
func TestAuditWaitsUnderQuotaThrottle(t *testing.T) {
	h := throttledHub(t)
	h.mu.Lock()
	h.st.Projects = append(h.st.Projects, &Project{ID: "P-1", Name: "notes", Path: t.TempDir()})
	h.st.Items = append(h.st.Items,
		&Item{ID: "W-AUDT", Project: "P-1", Title: "audit due", Status: StReady, AuditDue: true, Audit: "AU-1", Worker: "amber-heron"},
		&Item{ID: "W-REVW", Project: "P-1", Title: "review due", Status: StReady, ReviewDue: true, Pending: ReviewTurn, Worker: "amber-heron"})
	h.mu.Unlock()
	h.schedule()
	if s, r := itemStatus(h, "W-AUDT"), itemStatus(h, "W-REVW"); s != StReady || r != StReady {
		t.Fatalf("while throttled: audit %s, review %s", s, r)
	}
	if show, _ := h.ItemText("W-AUDT"); !strings.Contains(show, "Waiting to start:") {
		t.Errorf("the audit doesn't say it waits:\n%s", show)
	}
	h.mu.Lock()
	h.quota.Held = false
	h.mu.Unlock()
	h.schedule()
	if s := itemStatus(h, "W-AUDT"); s != StRunning {
		t.Errorf("once the throttle lifts the audit is %s", s)
	}
}

// A hub that stopped while an audit ran holds its item on restart, saying so.
func TestRestartDuringAuditHoldsItem(t *testing.T) {
	dir := t.TempDir()
	st := &State{Seq: map[string]int{},
		Items:   []*Item{{ID: "W-AUDT", Project: "P-1", Status: StRunning, Audit: "AU-1", Worker: "amber-heron"}},
		Workers: []*Worker{{Name: "amber-heron", Item: "W-AUDT", State: WParked}},
		Audits:  []*Audit{{ID: "AU-1", Project: "P-1", Item: "W-AUDT", State: AuRunning, Token: "t"}}}
	if err := saveState(filepath.Join(dir, "state.json"), st); err != nil {
		t.Fatal(err)
	}
	h, err := New(Config{Dir: dir, Addr: "127.0.0.1:0", Claude: "claude-not-run"})
	if err != nil {
		t.Fatal(err)
	}
	it, a := h.st.item("W-AUDT"), h.st.audit("AU-1")
	if it.Status != StHeld || !strings.Contains(it.HoldReason, "during audit AU-1") || a.State != AuInterrupted || a.Token != "" {
		t.Errorf("after restart: item %s (%s), audit %s", it.Status, it.HoldReason, a.State)
	}
}

func gitInit(t *testing.T, root string) {
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

// gitState is a project's HEAD and working-tree status, to see that nothing changed.
func gitState(t *testing.T, root string) string {
	head, _ := git(root, "rev-parse", "HEAD")
	status, _ := git(root, "status", "--porcelain", "--untracked-files=all")
	return strings.TrimSpace(head) + " | " + strings.TrimSpace(status)
}

// In a project that commits per item: no finding about the item sends the commit turn
// straight after the audit (check 5); a finding about the item sends the fix turn first,
// and the done after it sends the commit turn with no second audit (check 4).
func TestAuditThenCommitTurn(t *testing.T) {
	for _, withFinding := range []bool{false, true} {
		f := newCommitFixture(t)
		writeKit(t, f.root, "entries")
		h := f.h
		it, w := f.item("proj", "a.txt")
		r := f.end(it, w, "done", "Reviewed.")
		h.mu.Lock()
		a := h.st.audit(it.Audit)
		if r.Outcome != "done, audit next" || a == nil || !it.AuditDue || it.CommitDue || it.Status != StReady {
			h.mu.Unlock()
			t.Fatalf("after the review: outcome %q, audit %v, due %v, commit due %v", r.Outcome, a, it.AuditDue, it.CommitDue)
		}
		// what launchItemAudit and the auditor's calls do, without a process
		it.AuditDue, it.Status, a.State = false, StRunning, AuRunning
		ar := &Run{ID: h.st.next("run"), Worker: a.ID, Item: it.ID, Project: it.Project, Kind: "audit", StartedAt: now(), EndedAt: now()}
		h.st.Runs = append(h.st.Runs, ar)
		a.Run, a.Summary = ar.ID, "checked"
		if withFinding {
			a.Findings = append(a.Findings, &AuditFinding{ID: "AF-1", About: AboutItem, Text: "misread"})
		}
		h.auditSettle(ar, &proc{}, true, nil)
		due, fixDue := it.CommitDue, it.AuditFixDue
		h.mu.Unlock()
		if !withFinding {
			if !due || fixDue {
				t.Errorf("no finding: commit due %v, fix due %v", due, fixDue)
			}
			continue
		}
		if due || !fixDue {
			t.Fatalf("a finding: commit due %v, fix due %v", due, fixDue)
		}
		h.mu.Lock()
		it.AuditFixDue, it.AuditFixRun = false, "run-fix"
		h.mu.Unlock()
		msg := f.sendTurn(it, w)
		if !strings.Contains(msg, "AF-1") {
			t.Errorf("fix turn: %s", msg)
		}
		r = f.end(it, w, "done", "Fixed.")
		h.mu.Lock()
		if !it.CommitDue || it.AuditDue || r.Outcome != "done, commit next" || len(h.st.Audits) != 1 {
			t.Errorf("after the fix turn: commit due %v, audit due %v, outcome %q, %d audits", it.CommitDue, it.AuditDue, r.Outcome, len(h.st.Audits))
		}
		h.mu.Unlock()
	}
}

// TestRealAuditor runs real claude as the auditor, so check 7 is checked by an actual audit:
// one test item whose code contradicts the requirement it cites, one whose cited requirement's
// status line is wrong, and a global audit of the same project that must change nothing.
// It costs real usage, so it runs only with IMGR_REAL_CLAUDE=1 (IMGR_REAL_MODEL picks the model,
// sonnet by default).
func TestRealAuditor(t *testing.T) {
	if os.Getenv("IMGR_REAL_CLAUDE") != "1" {
		t.Skip("set IMGR_REAL_CLAUDE=1 to run the auditor with real claude")
	}
	model := os.Getenv("IMGR_REAL_MODEL")
	if model == "" {
		model = "sonnet"
	}
	bin := filepath.Join(t.TempDir(), "imgr.exe")
	if out, err := exec.Command("go", "build", "-o", bin, "intent-mgr/cmd/imgr").CombinedOutput(); err != nil {
		t.Fatalf("building imgr: %v %s", err, out)
	}
	root := t.TempDir()
	files := map[string]string{
		"intent-kit/config.json":                 "{\"imgr_kit_version\": 1, \"stand_in\": [\"sweep\"]}\n", // the entries are real
		"intent-kit/METHOD-RULES.md":             "# Rules\n",
		"intent-kit/intent/log/I-AAAA-export.md": "---\nid: I-AAAA\nauthor: Owner\n---\n\n\"I want to export all my notes to a file, every one of them.\"\n",
		"intent-kit/intent/log/I-BBBB-delete.md": "---\nid: I-BBBB\nauthor: Owner\n---\n\n\"I need to be able to delete a note by its number.\"\n",
		"intent-kit/intent/vision.md":            "# Vision\n\nA small notes tool. Every note can be exported to a file (I-AAAA), and a note can be deleted by its number (I-BBBB).\n",
		"intent-kit/plan/requirements.md": "# Requirements\n\n" +
			"- **R-AB12** (hard) `export PATH` writes every note to PATH, one per line. (I-AAAA)\n  *Status: implemented in export.go.*\n\n" +
			"- **R-EF56** (hard) `delete N` removes note number N. (I-BBBB)\n  *Status: not yet implemented.*\n",
		"notes.go":  "package notes\n\n// Notes are the notes, in order.\nvar Notes []string\n",
		"export.go": "package notes\n\nimport \"os\"\n\n// Export writes the notes to path.\nfunc Export(path string) error {\n\tif len(Notes) == 0 {\n\t\treturn os.WriteFile(path, nil, 0o600)\n\t}\n\treturn os.WriteFile(path, []byte(Notes[0]+\"\\n\"), 0o600)\n}\n",
		"delete.go": "package notes\n\nimport \"fmt\"\n\n// Delete removes note number n (counting from 1).\nfunc Delete(n int) error {\n\tif n < 1 || n > len(Notes) {\n\t\treturn fmt.Errorf(\"no note %d\", n)\n\t}\n\tNotes = append(Notes[:n-1], Notes[n:]...)\n\treturn nil\n}\n",
	}
	for name, text := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte(text), 0o600)
	}
	h, err := New(Config{Dir: t.TempDir(), Addr: "127.0.0.1:0", MaxWorkers: 4, Model: model, Claude: "claude", Imgr: bin, RunTimeout: 15 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.st.Settings.StewardOff = true // the steward isn't under test; its turns would cost too
	h.mu.Unlock()
	srv, err := h.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close(); h.Stop() })
	if _, err := h.AddProject(root, "notes"); err != nil {
		t.Fatal(err)
	}
	gitInit(t, root)
	// The two items' changes, uncommitted, as a worker leaves them before the commit.
	exportWas, _ := os.ReadFile(filepath.Join(root, "export.go"))
	deleteWas, _ := os.ReadFile(filepath.Join(root, "delete.go"))
	runGit(t, root, "rm", "-q", "--cached", "export.go", "delete.go")
	runGit(t, root, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "before the items")
	os.WriteFile(filepath.Join(root, "export.go"), exportWas, 0o600)
	os.WriteFile(filepath.Join(root, "delete.go"), deleteWas, 0o600)

	mk := func(id, title, goal, file, cite string) *Item {
		h.mu.Lock()
		defer h.mu.Unlock()
		p := h.st.project("notes")
		it := &Item{ID: id, Project: p.ID, Title: title, Goal: goal, Checks: "as the requirement says", Cites: []string{cite},
			Status: StRunning, CreatedAt: now(), ApprovedAt: now(), GoAhead: true, ReviewRun: "run-review", Report: "Done and reviewed."}
		w := &Worker{Name: "worker-" + strings.ToLower(id), Item: id, Token: token(), SessionID: uuid(), State: WRunning, Runs: 2}
		it.Worker = w.Name
		key, disp := normPath(p.Path, file)
		it.Expected = []*Expected{{Key: key, Path: disp, At: now()}}
		h.st.Items = append(h.st.Items, it)
		h.st.Workers = append(h.st.Workers, w)
		h.st.Reservations = append(h.st.Reservations, &Reservation{Key: key, Path: disp, Holder: w.Name, Item: id, At: now()})
		r := &Run{ID: h.st.next("run"), Worker: w.Name, Item: id, Project: p.ID, Kind: "resume", StartedAt: now(), EndedAt: now()}
		h.st.Runs = append(h.st.Runs, r)
		it.ReportStatus = "done"
		h.settle(r, &proc{}, true, nil)
		return it
	}
	contra := mk("W-CNTR", "Export every note", "Add `export PATH`, writing every note to PATH (R-AB12).", "export.go", "R-AB12")
	status := mk("W-STAT", "Delete a note", "Add `delete N`, removing note number N (R-EF56).", "delete.go", "R-EF56")
	before := gitState(t, root)
	h.poke()
	wait := func(id string) Audit {
		deadline := time.Now().Add(15 * time.Minute)
		for time.Now().Before(deadline) {
			h.mu.Lock()
			a := *h.st.audit(h.st.item(id).Audit)
			h.mu.Unlock()
			if a.State != AuQueued && a.State != AuRunning {
				return a
			}
			time.Sleep(2 * time.Second)
		}
		t.Fatalf("%s's audit never ended", id)
		return Audit{}
	}
	ac, as := wait(contra.ID), wait(status.ID)
	for _, a := range []Audit{ac, as} {
		t.Logf("%s (%s): %s", a.ID, a.Item, a.Summary)
		for _, f := range a.Findings {
			t.Logf("  %s about the %s: %s", f.ID, f.About, f.Text)
		}
		if a.State != AuDone {
			t.Errorf("%s ended %s", a.ID, a.State)
		}
	}
	if n, _ := ac.counts(); n == 0 {
		t.Errorf("the item whose code contradicts R-AB12 got no finding about the item")
	}
	if _, p := as.counts(); p == 0 {
		t.Errorf("the item whose cited requirement's status line is wrong got no finding about the project")
	}
	if after := gitState(t, root); after != before {
		t.Errorf("the item audits changed the project:\nbefore %s\nafter  %s", before, after)
	}
	out, err := h.StartAudit("notes")
	if err != nil {
		t.Fatal(err)
	}
	t.Log(out)
	deadline := time.Now().Add(15 * time.Minute)
	var g Audit
	for time.Now().Before(deadline) {
		h.mu.Lock()
		g = *h.lastGlobalAudit(h.st.project("notes").ID)
		h.mu.Unlock()
		if g.State != AuQueued && g.State != AuRunning {
			break
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("global %s: %s", g.ID, g.Summary)
	for _, f := range g.Findings {
		t.Logf("  %s about the %s (%s): %s", f.ID, f.About, f.Followup, f.Text)
	}
	if g.State != AuDone || len(g.Findings) == 0 {
		t.Errorf("global audit %s ended %s with %d findings", g.ID, g.State, len(g.Findings))
	}
	if after := gitState(t, root); after != before {
		t.Errorf("the global audit changed the project:\nbefore %s\nafter  %s", before, after)
	}
	h.mu.Lock()
	for _, r := range h.st.Runs {
		if r.Kind == "audit" {
			t.Logf("%s %s: mode %s, %d refusal(s), sweep %q, $%.3f", r.ID, r.Worker, r.PermissionMode, len(r.Refusals), r.RecordSweep, r.CostUSD)
			if r.PermissionMode != auditMode {
				t.Errorf("%s ran in mode %q", r.ID, r.PermissionMode)
			}
		}
	}
	h.mu.Unlock()
}

// An item audit that can't start holds the item and is no longer due, so the owner's reply
// reaches the worker instead of starting the audit again.
func TestAuditThatCannotStartIsHeldOnce(t *testing.T) {
	root := makeProject(t, true)
	h, err := New(Config{Dir: t.TempDir(), Addr: "127.0.0.1:0", Model: "fake", Claude: "claude-not-run"}) // no guard: runs can't start
	if err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.st.Projects = append(h.st.Projects, &Project{ID: "P-1", Name: "notes", Path: root})
	h.st.Items = append(h.st.Items, &Item{ID: "W-AUDT", Project: "P-1", Title: "audit due", Status: StReady, AuditDue: true, Audit: "AU-1", Worker: "amber-heron", ReviewRun: "run-1"})
	h.st.Workers = append(h.st.Workers, &Worker{Name: "amber-heron", Item: "W-AUDT", State: WParked, SessionID: uuid()})
	h.st.Audits = append(h.st.Audits, &Audit{ID: "AU-1", Project: "P-1", Item: "W-AUDT", State: AuQueued})
	h.mu.Unlock()
	h.schedule()
	h.mu.Lock()
	defer h.mu.Unlock()
	it, a := h.st.item("W-AUDT"), h.st.audit("AU-1")
	if it.Status != StHeld || it.AuditDue || a.State != AuFailed {
		t.Errorf("item %s (due %v, %s), audit %s", it.Status, it.AuditDue, it.HoldReason, a.State)
	}
}

// Citations of entries that aren't intent are caught by both scopes (R-SAN4).
func TestAuditScopesCheckNonIntentCitations(t *testing.T) {
	it := &Item{ID: "W-TEST", Title: "t", Cites: []string{"R-AB12"}}
	p := &Project{Path: t.TempDir()}
	item := itemAuditScope(p, it, nil)
	for name, scope := range map[string]string{"global": globalAuditScope, "item": item} {
		for _, want := range []string{
			"isn't intent", "another basis", "intent-kit/METHOD-RULES.md", "architecture and implementation",
			"Citations in decisions", "experiments", "docs/founding-design.md", "are not findings", "code comments",
		} {
			if want == "code comments" && name == "item" {
				continue
			}
			if !strings.Contains(scope, want) {
				t.Errorf("%s audit scope lacks %q", name, want)
			}
		}
	}
	for _, want := range []string{"itself added", "back to its worker", "already there", "steward", "cited by the requirements the item cites"} {
		if !strings.Contains(item, want) {
			t.Errorf("item audit scope lacks %q", want)
		}
	}
}
