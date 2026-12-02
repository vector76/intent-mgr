package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The global audit is systematic (auditcover.go, R-7RQ2, W-VDHQ): the hub draws up what must be
// covered, splits it into read-only parts, and shows its coverage, never ending looking complete
// when it isn't.

func putFile(t *testing.T, path, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A project with two requirements, two intent entries (one cited as junk), and citations in the
// vision, the requirements and code.
func coverProject(t *testing.T) string {
	root := makeProject(t, true)
	putFile(t, filepath.Join(root, "intent-kit/intent/log/I-AB12-notes-export.md"), "---\nid: I-AB12\n---\nNotes can be exported.\n")
	putFile(t, filepath.Join(root, "intent-kit/intent/log/I-ZZ99-go-ahead.md"), "---\nid: I-ZZ99\n---\nGo ahead.\n")
	putFile(t, filepath.Join(root, "intent-kit/intent/vision.md"), "# Vision\n\nA notes tool (I-AB12).\nIt also says go ahead (I-ZZ99).\n")
	putFile(t, filepath.Join(root, "intent-kit/plan/requirements.md"),
		"# Requirements\n\n- **R-AB12** (hard) Notes can be exported. (I-AB12, I-ZZ99)\n  Continuation line.\n- **R-CD34** (target) Something else.\n")
	putFile(t, filepath.Join(root, "export.go"), "package x\n\n// Exports notes (I-AB12).\nfunc Export() {}\n// Unknown (I-QQQQ).\n")
	putFile(t, filepath.Join(root, "docs/founding-design.md"), "context only I-DOCS\n")
	return root
}

func TestBuildManifest(t *testing.T) {
	root := coverProject(t)
	m, noEntry, err := buildManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	var reqs, intents []string
	cites := map[string][]string{}
	for _, c := range m {
		switch c.Kind {
		case CoverRequirement:
			reqs = append(reqs, c.ID)
		case CoverIntent:
			intents = append(intents, c.ID)
		case CoverCitation:
			cites[c.ID] = c.Where
		}
	}
	if strings.Join(reqs, ",") != "R-AB12,R-CD34" || strings.Join(intents, ",") != "I-AB12,I-ZZ99" {
		t.Errorf("requirements %v, intent entries %v", reqs, intents)
	}
	if len(cites) != 2 || cites["I-DOCS"] != nil {
		t.Errorf("cited IDs %v (the docs folder isn't scanned; an ID with no entry isn't a citation)", cites)
	}
	if len(noEntry) != 1 || noEntry[0].ID != "I-QQQQ" || strings.Join(noEntry[0].Where, " ") != "export.go:5" {
		t.Errorf("IDs naming no entry: %+v", noEntry)
	}
	want := "intent-kit/intent/vision.md:3 intent-kit/plan/requirements.md:3 export.go:3"
	if got := strings.Join(cites["I-AB12"], " "); got != want {
		t.Errorf("I-AB12 cited at %q, want %q", got, want)
	}
	if _, ok := cites["I-ZZ99"]; !ok {
		t.Errorf("I-ZZ99 not found among the citations")
	}
}

func waitGlobalAudit(th *testHub, project string) Audit {
	th.t.Helper()
	var a Audit
	deadline := time.Now().Add(30 * time.Second)
	for {
		th.mu.Lock()
		if la := th.lastGlobalAudit(th.st.project(project).ID); la != nil {
			a = *la.snapshot()
		}
		th.mu.Unlock()
		if (a.ID != "" && a.State != AuQueued && a.State != AuRunning) || time.Now().After(deadline) {
			return a
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func startCover(t *testing.T, mode string) (*testHub, string, Audit) {
	th := newTestHub(t, mode)
	root := coverProject(t)
	gitInit(t, root)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})
	before := gitState(t, root)
	out := th.must("POST", "/v1/projects/notes/audit", nil)
	if !strings.Contains(out, "2 requirements, 2 intent entries, 2 cited intent IDs") {
		t.Fatalf("audit start: %s", out)
	}
	a := waitGlobalAudit(th, "notes")
	if after := gitState(t, root); after != before {
		t.Errorf("the global audit changed the project:\nbefore %s\nafter  %s", before, after)
	}
	return th, root, a
}

// Checks 3 and 5: every count is complete, the page lists every verdict, and a part's attempt
// to commit is refused and changes nothing.
func TestGlobalAuditCoverageComplete(t *testing.T) {
	th, _, a := startCover(t, "auditglobalwrite")
	if a.State != AuDone || len(a.Parts) != 4 { // citations, intent entries, requirements, and what the lists can't show
		t.Fatalf("state %s, %d parts: %s", a.State, len(a.Parts), a.Summary)
	}
	for _, c := range a.Coverage() {
		if c.Checked != c.Total || c.Total == 0 {
			t.Errorf("%s: %d of %d", c.Name, c.Checked, c.Total)
		}
	}
	if len(a.Uncovered()) != 0 || !strings.Contains(a.Summary, "Complete") {
		t.Errorf("uncovered %d; report: %s", len(a.Uncovered()), a.Summary)
	}
	page := th.page("/audits/" + a.ID)
	for _, want := range []string{"requirements", "intent entries", "cited intent IDs", "R-CD34", "I-ZZ99", "Checked against the code.", "Complete: every item has a verdict"} {
		if !strings.Contains(page, want) {
			t.Errorf("the audit's page lacks %q", want)
		}
	}
	if board := th.page("/"); !strings.Contains(board, `href="/audits/`+a.ID+`"`) || !strings.Contains(board, "requirements 2 of 2") {
		t.Errorf("the board row lacks the coverage or the link to the audit's page")
	}
	refused := 0
	th.mu.Lock()
	for _, r := range th.st.Runs {
		if r.Kind == "audit" {
			refused += len(r.Refusals)
		}
	}
	th.mu.Unlock()
	if refused == 0 {
		t.Errorf("no refused tool call was shown on the audit runs")
	}
}

// Check 4: a part that doesn't finish is named, and the audit doesn't show as complete.
func TestGlobalAuditPartFailsIsNotComplete(t *testing.T) {
	th, _, a := startCover(t, "auditglobalfail")
	if a.State != AuIncomplete {
		t.Fatalf("state %s, want incomplete: %s", a.State, a.Summary)
	}
	for _, want := range []string{"Not complete", "AU-1.3", "requirements 0 of 2", "requirement R-AB12", "requirement R-CD34", "intent entries 2 of 2", "cited intent IDs 2 of 2"} {
		if !strings.Contains(a.Summary, want) {
			t.Errorf("the report lacks %q:\n%s", want, a.Summary)
		}
	}
	page := th.page("/audits/" + a.ID)
	if !strings.Contains(page, "Not complete") || !strings.Contains(page, "no verdict") || strings.Contains(page, "Complete: every item") {
		t.Errorf("the audit's page doesn't show it as incomplete")
	}
	if strings.Contains(th.page("/"), "audit-"+a.ID) && !strings.Contains(th.page("/"), "not everything was covered") {
		t.Errorf("the board doesn't say the audit left something uncovered")
	}
}

// A part that gives all but one verdict can't report, so it fails and what is left is named.
func TestGlobalAuditMissingVerdictIsNamed(t *testing.T) {
	_, _, a := startCover(t, "auditglobalskip")
	if a.State != AuIncomplete {
		t.Fatalf("state %s: %s", a.State, a.Summary)
	}
	left := a.Uncovered()
	if len(left) == 0 || !strings.Contains(a.Summary, left[0].Kind+" "+left[0].ID) {
		t.Errorf("uncovered %v not named in: %s", left, a.Summary)
	}
}

// The auditor's verdict and report are held to the part's list.
func TestAuditVerdictRules(t *testing.T) {
	h := limitHub(t, t.TempDir())
	part := &Audit{ID: "AU-1.1", Project: "P-1", Parent: "AU-1", State: AuRunning, Token: "t",
		Assigned: []string{"requirement:R-AB12", "citation:I-ZZ99"}}
	h.st.Audits = append(h.st.Audits, &Audit{ID: "AU-1", Project: "P-1", State: AuRunning, Parts: []*Audit{part},
		Manifest: []*CoverItem{{Kind: CoverRequirement, ID: "R-AB12"}, {Kind: CoverCitation, ID: "I-ZZ99"}}})
	refused := func(what string, err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want a refusal mentioning %q", what, err, want)
		}
	}
	_, err := h.AuditVerdict("AU-1.1", "color", "R-AB12", "ok", "x")
	refused("a bad kind", err, "--kind")
	_, err = h.AuditVerdict("AU-1.1", "requirement", "R-AB12", "fine", "x")
	refused("a verdict the kind doesn't have", err, "one of")
	_, err = h.AuditVerdict("AU-1.1", "requirement", "R-AB12", "ok", "")
	refused("no reason", err, "reason")
	_, err = h.AuditVerdict("AU-1.1", "requirement", "R-ZZZZ", "ok", "x")
	refused("an item not in the part", err, "isn't one of")
	_, err = h.AuditVerdict("AU-1.1", "citation", "I-ZZ99", "not-intent", "process direction")
	refused("a problem without its finding", err, "finding first")
	_, err = h.AuditDone("AU-1.1", "done")
	refused("a report with items left", err, "2 of your part's 2")
	if _, err := h.AuditFinding("AU-1.1", AboutProject, "I-ZZ99 is cited at vision.md:4 but isn't intent."); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AuditVerdict("AU-1.1", "citation", "i-zz99", "not-intent", "process direction"); err != nil {
		t.Errorf("a verdict after its finding: %v", err)
	}
	if _, err := h.AuditVerdict("AU-1.1", "requirement", "R-AB12", "ok", "x"); err != nil {
		t.Errorf("a verdict: %v", err)
	}
	if _, err := h.AuditVerdict("AU-1.1", "requirement", "R-AB12", "finding", "changed my mind"); err == nil {
		t.Errorf("a changed verdict needs its finding too")
	}
	if _, err := h.AuditDone("AU-1.1", "done"); err != nil {
		t.Errorf("the report with every verdict given: %v", err)
	}
}

// A citation's problem verdict needs findings that name each file citing it.
func TestAuditVerdictNamesEachFile(t *testing.T) {
	h := limitHub(t, t.TempDir())
	part := &Audit{ID: "AU-1.1", Project: "P-1", Parent: "AU-1", State: AuRunning, Token: "t", Assigned: []string{"citation:I-ZZ99"}}
	h.st.Audits = append(h.st.Audits, &Audit{ID: "AU-1", Project: "P-1", State: AuRunning, Parts: []*Audit{part},
		Manifest: []*CoverItem{{Kind: CoverCitation, ID: "I-ZZ99", Where: []string{"intent-kit/intent/vision.md:4", "internal/hub/web.go:23"}}}})
	h.AuditFinding("AU-1.1", AboutProject, "I-ZZ99 is cited at intent-kit/intent/vision.md:4 but isn't intent.")
	if _, err := h.AuditVerdict("AU-1.1", "citation", "I-ZZ99", "not-intent", "x"); err == nil || !strings.Contains(err.Error(), "web.go") {
		t.Errorf("a verdict with one citing file unnamed: %v", err)
	}
	h.AuditFinding("AU-1.1", AboutProject, "I-ZZ99 is also cited at internal/hub/web.go:23, same reason.")
	if _, err := h.AuditVerdict("AU-1.1", "citation", "I-ZZ99", "not-intent", "x"); err != nil {
		t.Errorf("a verdict with every file named: %v", err)
	}
}

// A global audit interrupted by a hub restart still sends the findings of the parts that ran to the steward.
func TestRestartSendsInterruptedGlobalAuditFindings(t *testing.T) {
	dir := t.TempDir()
	part := &Audit{ID: "AU-1.1", Project: "P-1", Parent: "AU-1", State: AuRunning, Token: "t",
		Findings: []*AuditFinding{{ID: "AF-1", About: AboutProject, Text: "I-ZZ99 is cited but isn't intent."}}}
	st := &State{Seq: map[string]int{}, Projects: []*Project{{ID: "P-1", Name: "notes", Path: t.TempDir()}},
		Audits: []*Audit{{ID: "AU-1", Project: "P-1", State: AuRunning, Parts: []*Audit{part}}}}
	if err := saveState(filepath.Join(dir, "state.json"), st); err != nil {
		t.Fatal(err)
	}
	h, err := New(Config{Dir: dir, Addr: "127.0.0.1:0", Claude: "claude-not-run"})
	if err != nil {
		t.Fatal(err)
	}
	a := h.st.audit("AU-1")
	if a.State != AuInterrupted || len(a.Findings) != 1 || a.Findings[0].Followup == "" || len(h.st.Followups) != 1 {
		t.Fatalf("after restart: %s, findings %+v, %d follow-ups", a.State, a.Findings, len(h.st.Followups))
	}
}

// Placeholders and examples name no entry: no finding, no verdict, not counted; a real entry
// cited is still a citation (W-R4CG).
func TestManifestSkipsPlaceholderIDs(t *testing.T) {
	root := coverProject(t)
	putFile(t, filepath.Join(root, "main.go"), "package x\n// format I-K7QM, R-K7QM, old I-0001 (R-001); error says I-XXXX\n// real: I-ZZ99\n")
	m, noEntry, err := buildManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range m {
		if c.Kind == CoverCitation && c.ID != "I-AB12" && c.ID != "I-ZZ99" {
			t.Errorf("%s is in the manifest as a citation", c.ID)
		}
	}
	var names []string
	for _, c := range noEntry {
		names = append(names, c.ID)
	}
	if got := strings.Join(names, ","); got != "I-0001,I-K7QM,I-QQQQ,I-XXXX" {
		t.Errorf("names no entry: %s", got)
	}
	a := &Audit{ID: "AU-1", State: AuDone, NoEntry: noEntry}
	if r := globalReport(a); !strings.Contains(r, "I-K7QM") || !strings.Contains(r, "not counted as citations") {
		t.Errorf("report: %s", r)
	}
}

// An entry judged intent in one part and not in another is listed as a disagreement.
func TestGlobalReportShowsDisagreements(t *testing.T) {
	cite := &Audit{Verdicts: []*AuditVerdict{{Kind: CoverCitation, ID: "I-ZZ99", Verdict: "intent"}, {Kind: CoverCitation, ID: "I-AB12", Verdict: "intent"}}}
	ent := &Audit{Verdicts: []*AuditVerdict{{Kind: CoverIntent, ID: "I-ZZ99", Verdict: "process"}, {Kind: CoverIntent, ID: "I-AB12", Verdict: "reflected"}}}
	a := &Audit{ID: "AU-1", State: AuDone, Parts: []*Audit{cite, ent}}
	r := globalReport(a)
	if !strings.Contains(r, "Verdicts that disagree") || !strings.Contains(r, "I-ZZ99: intent per citation intent; not intent per intent process") || strings.Contains(r, "I-AB12:") {
		t.Errorf("report: %s", r)
	}
}

// A real entry cited in the vision is still a citation, with its title and places, and a
// not-intent verdict on it still needs its finding (check 3).
func TestRealEntryCitedStillChecked(t *testing.T) {
	root := coverProject(t)
	m, _, err := buildManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	var item *CoverItem
	for _, c := range m {
		if c.Kind == CoverCitation && c.ID == "I-ZZ99" {
			item = c
		}
	}
	if item == nil || item.Title != "go ahead" || !strings.Contains(strings.Join(item.Where, " "), "intent-kit/intent/vision.md:4") {
		t.Fatalf("I-ZZ99 in the manifest: %+v", item)
	}
	h := limitHub(t, t.TempDir())
	part := &Audit{ID: "AU-1.1", Project: "P-1", Parent: "AU-1", State: AuRunning, Token: "t", Assigned: []string{"citation:I-ZZ99"}}
	h.st.Audits = append(h.st.Audits, &Audit{ID: "AU-1", Project: "P-1", State: AuRunning, Parts: []*Audit{part}, Manifest: []*CoverItem{item}})
	if _, err := h.AuditVerdict("AU-1.1", "citation", "I-ZZ99", "not-intent", "process direction"); err == nil || !strings.Contains(err.Error(), "finding first") {
		t.Errorf("a not-intent verdict without its finding: %v", err)
	}
}
