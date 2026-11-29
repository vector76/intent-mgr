package hub

import (
	"strings"
	"testing"
	"time"
)

// W-945B (R-HGS2, I-9JXD): Inbox & work shows every run the hub starts but the stewards'
// turns, a global audit included, with its state and a link to its run.

// Checks 1 and 2: a global audit started with Audit now shows on Inbox & work while it goes
// (its ID, project, state and run) and after it ends (how, and its findings).
func TestInboxShowsGlobalAudit(t *testing.T) {
	th := newTestHub(t, "auditglobal")
	root := makeProject(t, true)
	gitInit(t, root)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})
	th.mu.Lock()
	v0 := th.version
	th.mu.Unlock()
	if out := th.must("POST", "/v1/projects/notes/audit", nil); !strings.Contains(out, "started") {
		t.Fatalf("audit: %s", out)
	}
	th.mu.Lock()
	a := *th.lastGlobalAudit(th.st.project("notes").ID)
	v1 := th.version
	th.mu.Unlock()
	if v1 == v0 {
		t.Error("starting the audit didn't change the page's version, so open pages don't update")
	}
	if a.CreatedAt == "" {
		t.Error("the audit has no CreatedAt")
	}
	if a.State == AuRunning || a.State == AuQueued {
		page := th.page("/")
		mustHave(t, "Inbox & work while the audit goes", page, `id="audit-`+a.ID+`"`, "Global audit of project notes",
			`href="/runs/`+a.Run+`"`, ">"+a.State+"<")
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		th.mu.Lock()
		a = *th.st.audit(a.ID)
		th.mu.Unlock()
		if a.State == AuDone || a.State == AuFailed || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if a.State != AuDone || len(a.Findings) != 1 {
		t.Fatalf("audit: %+v", a)
	}
	page := th.page("/")
	mustHave(t, "Inbox & work after the audit", page, `id="audit-`+a.ID+`"`, "Global audit of project notes",
		`href="/runs/`+a.Run+`"`, ">done<", "Ended done", "1 finding(s) about the project", "Its findings (1)",
		a.Findings[0].Followup, `/ui/audits/`+a.ID+`/archive`)
}

// Checks 3, 4 and 5: items show as before, an item's audit on its item's row, a commit task as
// an item, a global audit on a row of its own placed by when it was asked for, and nothing of a
// steward's turn.
func TestInboxRowsAndStewardTurns(t *testing.T) {
	h := limitHub(t, t.TempDir())
	t0 := time.Now().UTC()
	at := func(m int) string { return t0.Add(time.Duration(m) * time.Minute).Format(time.RFC3339) }
	h.mu.Lock()
	h.st.Projects = append(h.st.Projects, &Project{ID: "P-1", Name: "notes", Path: t.TempDir()})
	h.st.Items = append(h.st.Items,
		&Item{ID: "W-OLDR", Project: "P-1", Title: "older item", Status: StDone, CreatedAt: at(0), EndedAt: at(1)},
		&Item{ID: "W-AUDT", Project: "P-1", Title: "item being audited", Status: StRunning, CreatedAt: at(2), Audit: "AU-2", Worker: "amber-heron"},
		&Item{ID: "W-COMT", Project: "P-1", Title: "Commit 2 done work items", Status: StRunning, CreatedAt: at(4), CommitTask: true, CommitFor: []string{"W-OLDR"}})
	h.st.Audits = append(h.st.Audits,
		&Audit{ID: "AU-1", Project: "P-1", State: AuRunning, Run: "run-1", CreatedAt: at(1), StartedAt: at(1)},
		&Audit{ID: "AU-2", Project: "P-1", Item: "W-AUDT", State: AuRunning, Run: "run-2", CreatedAt: at(3)},
		&Audit{ID: "AU-3", Project: "P-1", State: AuQueued, CreatedAt: at(5)})
	h.st.Runs = append(h.st.Runs,
		&Run{ID: "run-1", Worker: "AU-1", Project: "P-1", Kind: "audit", StartedAt: at(1)},
		&Run{ID: "run-2", Worker: "AU-2", Item: "W-AUDT", Project: "P-1", Kind: "audit", StartedAt: at(3)},
		&Run{ID: "run-77", Worker: "steward-notes", Project: "P-1", Kind: "turn", StartedAt: at(5)})
	h.st.Stewards = append(h.st.Stewards, &Steward{Project: "P-1", Name: "steward-notes", State: "running"})
	h.procs["run-1"], h.procs["run-2"], h.procs["run-77"] = &proc{}, &proc{item: "W-AUDT"}, &proc{}
	h.mu.Unlock()

	page := homePage(t, h, "/")
	mustHave(t, "Inbox & work", page, `href="/items/W-OLDR"`, `href="/items/W-COMT"`, `href="/items/W-AUDT"`,
		`id="audit-AU-1"`, `href="/runs/run-1"`, ">running<", `id="audit-AU-3"`, ">queued<", "Waiting to start",
		"audit AU-2 running")
	if strings.Contains(page, `id="audit-AU-2"`) {
		t.Error("an item's audit has a row of its own")
	}
	if strings.Contains(page, "run-77") || strings.Contains(page, "steward-notes</td>") {
		t.Error("a steward's turn shows on Inbox & work")
	}
	// Newest first: AU-3, W-COMT, W-AUDT, AU-1, W-OLDR.
	order := []string{`id="audit-AU-3"`, `href="/items/W-COMT"`, `href="/items/W-AUDT"`, `id="audit-AU-1"`, `href="/items/W-OLDR"`}
	table := page[strings.Index(page, "<h2>Work items</h2>"):]
	last := -1
	for _, s := range order {
		i := strings.Index(table, s)
		if i < last {
			t.Errorf("%s is out of order", s)
		}
		last = i
	}
	// A running audit can't be archived.
	if strings.Contains(page, "/ui/audits/AU-1/archive") {
		t.Error("a running audit has an Archive button")
	}
}

// Ended global audits are archived like ended items; an item's audit and one still going aren't.
func TestArchiveGlobalAudit(t *testing.T) {
	h := archiveHub(t)
	h.mu.Lock()
	h.st.Audits = append(h.st.Audits,
		&Audit{ID: "AU-1", Project: "P-1", State: AuDone, CreatedAt: now(), EndedAt: now()},
		&Audit{ID: "AU-2", Project: "P-1", State: AuRunning, CreatedAt: now()},
		&Audit{ID: "AU-3", Project: "P-1", Item: "W-DONE", State: AuDone, EndedAt: now()},
		&Audit{ID: "AU-4", Project: "P-1", State: AuFailed, CreatedAt: now(), EndedAt: now()})
	h.mu.Unlock()
	if _, err := h.Archive([]string{"AU-2"}); err == nil || !strings.Contains(err.Error(), "still running") {
		t.Errorf("archiving a running audit: %v", err)
	}
	if _, err := h.Archive([]string{"AU-3"}); err == nil || !strings.Contains(err.Error(), "W-DONE's audit") {
		t.Errorf("archiving an item's audit: %v", err)
	}
	ok(t)(h.Archive([]string{"au-1"}))
	page := homePage(t, h, "/")
	mustHave(t, "home page", page, `<tr class="audit-row archived" id="audit-AU-1">`, "/ui/audits/AU-1/unarchive", "/ui/audits/AU-4/archive")
	loc := uiPost(h, "/ui/audits/AU-1/unarchive", "application/x-www-form-urlencoded", strings.NewReader("back=/"))
	if !strings.HasPrefix(loc, "/?msg=") || h.st.audit("AU-1").ArchivedAt != "" {
		t.Errorf("UI unarchive: %s", loc)
	}
	out, err := h.ArchiveAllEnded()
	if err != nil || !strings.Contains(out, "3 ended work item(s) and 2 ended global audit(s)") {
		t.Errorf("archive all ended: %q %v", out, err)
	}
	if h.st.audit("AU-2").ArchivedAt != "" || h.st.audit("AU-3").ArchivedAt != "" {
		t.Error("archive all ended archived a running audit or an item's audit")
	}
}

// Ended global audits are deleted on the same schedule as ended items, with their runs; the
// follow-ups their findings raised stay with the steward.
func TestRetentionPurgesGlobalAudits(t *testing.T) {
	h := archiveHub(t)
	old := time.Now().Add(-100 * 24 * time.Hour).UTC().Format(time.RFC3339)
	h.mu.Lock()
	h.st.Items = nil
	h.st.Audits = append(h.st.Audits,
		&Audit{ID: "AU-1", Project: "P-1", State: AuDone, EndedAt: old, Findings: []*AuditFinding{{ID: "F-1", About: AboutProject, Followup: "FU-1"}}},
		&Audit{ID: "AU-2", Project: "P-1", State: AuDone, EndedAt: now()},
		&Audit{ID: "AU-3", Project: "P-1", State: AuQueued})
	h.st.Runs = append(h.st.Runs, &Run{ID: "run-9", Worker: "AU-1", Project: "P-1", Kind: "audit", StartedAt: old, EndedAt: old})
	h.st.Followups = append(h.st.Followups, &Followup{ID: "FU-1", Project: "P-1", Worker: "AU-1", Title: "a finding"})
	h.mu.Unlock()
	if n := h.purgeEnded(time.Now()); n != 1 {
		t.Errorf("purged %d, want 1", n)
	}
	if h.st.audit("AU-1") != nil || h.st.run("run-9") != nil {
		t.Error("the old audit or its run is still there")
	}
	if h.st.audit("AU-2") == nil || h.st.audit("AU-3") == nil || h.st.followup("FU-1") == nil {
		t.Error("a recent or queued audit, or the steward's follow-up, was deleted")
	}
}
