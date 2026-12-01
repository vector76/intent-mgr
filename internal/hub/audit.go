package hub

import (
	"fmt"
	"path/filepath"
	"strings"

	"intent-mgr/internal/cli"
)

// The audit that keeps the layers in step: intent, vision, requirements and implementation
// (I-7GCR, I-CE6N). It comes in two forms with one set of fixed instructions (AuditInstructions):
//
// The item audit (R-H0WT). When a work item's worker reports done after its review turn, the
// hub doesn't send the commit turn yet: it queues an audit, a separate run in a fresh session,
// read-only, with no access to the worker's session. Its scope is what the item touched: its
// files, the requirements it cites, and the vision and intent those rest on. It waits for a
// worker slot and, under the quota throttle, as the review turn does. The auditor records each
// finding as about the item or about the project. Findings about the project become follow-ups
// for the steward, naming the item. If there is a finding about the item, the item's own
// worker gets exactly one more turn in its session carrying them; when it reports done the
// item goes on to its commit with no second audit (anything it couldn't resolve it proposes as
// a follow-up, which reaches the steward). With no finding about the item, the commit turn
// follows the audit directly.
//
// The global audit (R-7RQ2). The owner starts one for a project from the UI or with
// `imgr audit PROJECT`: the same kind of run over the whole project, systematic rather than
// a spot check (auditcover.go): the hub draws up what must be covered from the files, splits
// it into parts that run one after another, each a read-only run like the item audit's, and
// the audit is complete only when every item has a verdict. All its findings are about the
// project and go to the steward. It takes no worker slot and isn't throttled: the owner asked
// for it.
//
// Read-only is enforced by the run's permissions, not by asking (auditArgs): the auditor has
// only the Read, Grep, Glob and Bash tools, in dontAsk mode where the only Bash commands it
// may run are imgr's; everything else is refused without asking anyone. Its imgr token is an
// auditor's, which can record findings and its report and nothing else. Its transcript is
// swept into the private record when it ends, like every run's (R-36CG).

// auditArgs are the permission settings an audit run gets in place of workerArgs.
var auditArgs = []string{"--permission-mode", "dontAsk", "--tools", "Read,Grep,Glob,Bash",
	"--allowedTools", "Read", "Grep", "Glob", "Bash(imgr *)",
	"--disallowedTools", "Edit", "Write", "NotebookEdit", "PowerShell"}

// auditMode is the permission mode an audit run must report; any other stops it.
const auditMode = "dontAsk"

// Finding kinds.
const (
	AboutItem    = "item"
	AboutProject = "project"
)

// maxAuditDiff is how much of an item's diff the audit packet carries.
const maxAuditDiff = 60000

// AuditInstructions are the auditor's fixed instructions, the same on every run, item or
// global. Only the scope that follows them changes.
const AuditInstructions = `You are an auditor, started by the Intent Manager hub. You check that this project's layers agree with each other: the intent log (the owner's own words), the vision, the requirements, and the implementation. You don't review the code for mistakes; that was done elsewhere. You look for places where one layer no longer says what the layer it rests on says.

## What you can do

You only read. Your tools are Read, Grep and Glob, and Bash for ` + "`imgr`" + ` commands only; anything else is refused. Don't try to edit, create or delete a file, run git or any other program, or commit: you can't, and the attempt is recorded. You have no access to any worker's session; what you know is what is in the files and in the scope below.

## Where the layers are

- Intent: ` + "`intent-kit/intent/log/`" + `, one file per entry (I-xxxx), the owner's words verbatim.
- Vision: ` + "`intent-kit/intent/vision.md`" + `, the current view, citing intent entries.
- Requirements: ` + "`intent-kit/plan/requirements.md`" + `, each R-xxxx citing the intent (and research or experiments) it comes from, with a status line saying whether and how far it is implemented.
- Decisions and lessons: ` + "`intent-kit/plan/decisions/`" + ` and ` + "`intent-kit/plan/lessons/`" + `.
- Implementation: the project's code, docs and tests.

## What to check

1. **Implementation against requirements.** Does the code do what each requirement in scope says? Is anything built that no requirement asks for?
2. **Status lines.** Does each requirement's status line say truly whether, and how far, it is implemented?
3. **Requirements against the vision and intent.** Does each requirement still say what the vision points and intent entries it cites say? Does it cite them at all?
4. **Vision against intent.** Does the vision still reflect the intent entries it rests on, including later entries that refine or change earlier ones?

Read the actual files before you judge; don't infer from names. There's not necessarily anything wrong, so don't invent problems: a finding needs evidence you can point to.

## How to report

Record each finding with ` + "`imgr finding --about item|project \"TEXT\"`" + `, giving the text as the argument, in quotes (you can't write files, so ` + "`--file`" + ` won't work). One finding per call, each understandable on its own: what disagrees with what, with IDs and file paths (and lines where useful), and what would bring them back in step.

- ` + "`--about item`" + `: the work item in scope got something wrong that it should fix itself before its commit: it misread its objective, its code contradicts a requirement it cites, it built something no requirement asks for, or it left out part of what its requirements ask.
- ` + "`--about project`" + `: the implication is for the project, not for this item's own work: another requirement or piece of intent no longer makes sense, a status line needs correcting, the vision and the intent have drifted apart, a requirement is missing for something the owner asked for. These go to the steward, who keeps the record.

When you have finished, report once with ` + "`imgr audit-done \"SUMMARY\"`" + `: what you checked, and how many findings of each kind you recorded (or that you found none). Then end your turn. A run that ends without that report counts as failed.

Run each ` + "`imgr`" + ` command as its own shell call: not chained with ` + "`&&`" + ` or ` + "`;`" + `, not piped.`

// auditDue says whether an item done after its review gets its audit now: it hasn't had
// one, it isn't a commit task, and its project keeps an intent-kit record to audit against.
// Callers hold h.mu.
func (h *Hub) auditDue(it *Item) bool {
	if it.Audit != "" || it.isCommitTask() {
		return false
	}
	p := h.st.project(it.Project)
	return p != nil && auditable(p)
}

// sendAudit queues the item's audit, after its worker reported done following its review
// in run r. The worker waits, parked; the scheduler starts the audit run (launch).
// Callers hold h.mu.
func (h *Hub) sendAudit(r *Run, it *Item, w *Worker) {
	r.Outcome, r.Detail = "done, audit next", oneLine(it.Report, 200)
	a := &Audit{ID: h.st.next("AU"), Project: it.Project, Item: it.ID, State: AuQueued, CreatedAt: now()}
	h.st.Audits = append(h.st.Audits, a)
	it.Audit, it.AuditDue = a.ID, true
	it.Status = StReady
	w.State = WParked
	h.st.log(it.ID, fmt.Sprintf("%s done; audit %s (a separate read-only run in a fresh session) goes next, before the commit", r.ID, a.ID))
}

// launchItemAudit starts a queued item audit; the scheduler calls it through launch, so it
// takes a worker slot and waits under the quota throttle like the review turn. Callers hold h.mu.
func (h *Hub) launchItemAudit(it *Item) error {
	a := h.st.audit(it.Audit)
	if a == nil {
		// Its record is gone (it can't be, short of a hand-edited state): audit afresh.
		a = &Audit{ID: h.st.next("AU"), Project: it.Project, Item: it.ID, State: AuQueued, CreatedAt: now()}
		h.st.Audits = append(h.st.Audits, a)
		it.Audit = a.ID
	}
	model := it.Model
	if model == "" {
		model = h.model()
	}
	// Either way it is no longer due: if it can't start, the scheduler holds the item, and the
	// owner's reply then reaches the worker, whose next done goes on to the commit (no retry).
	it.AuditDue = false
	if err := h.launchAudit(a, model); err != nil {
		a.State, a.Summary, a.EndedAt = AuFailed, "the audit run could not start: "+err.Error(), now()
		return err
	}
	it.Status, it.HoldReason = StRunning, ""
	h.st.log(it.ID, fmt.Sprintf("%s: audit %s started (read-only, fresh session)", a.Run, a.ID))
	return nil
}

// launchAudit starts an audit's run in a fresh session. Callers hold h.mu.
func (h *Hub) launchAudit(a *Audit, model string) error {
	p := h.st.project(a.Project)
	if p == nil {
		return fmt.Errorf("its project is gone")
	}
	var it *Item
	if a.Item != "" {
		it = h.st.item(a.Item)
	}
	a.SessionID, a.Token = uuid(), token()
	run := &Run{ID: h.st.next("run"), Worker: a.ID, Item: a.Item, Project: p.ID, Kind: "audit", Model: model, StartedAt: now()}
	if _, err := h.startProcess(p, run, a.SessionID, false, h.agentEnv(a.Token, a.ID, "auditor"), h.auditPacket(p, a, it), nil, a.Item, h.auditSettle); err != nil {
		a.Token = ""
		return err
	}
	a.Run, a.State, a.StartedAt = run.ID, AuRunning, now()
	h.changed()
	return nil
}

// StartAudit is the global audit (R-7RQ2): the owner starts one for a project, from the UI
// or with `imgr audit PROJECT`.
func (h *Hub) StartAudit(project string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.st.project(project)
	if p == nil {
		return "", notFound("project", project)
	}
	if !auditable(p) {
		return "", refuse(409, "project %s keeps no intent-kit record, so there are no layers to audit against each other", p.Name)
	}
	if a := h.globalAuditOf(p.ID); a != nil {
		return "", refuse(409, "audit %s of %s is still %s (%s); wait for it to end", a.ID, p.Name, a.State, a.Run)
	}
	a := &Audit{ID: h.st.next("AU"), Project: p.ID, State: AuQueued, CreatedAt: now()}
	h.st.Audits = append(h.st.Audits, a)
	if h.stopped() { // it waits, queued, until the owner turns the stop off (stop.go, R-99RZ)
		h.st.log("", fmt.Sprintf("the owner asked for global audit %s of project %s; it waits: %s", a.ID, p.Name, stopWaitReason))
		h.changed()
		return fmt.Sprintf("Audit %s of project %s waits to start: %s. %s", a.ID, p.Name, stopWaitReason, stopWaitNote), nil
	}
	if err := h.launchGlobalAudit(a, h.model()); err != nil {
		a.State, a.Summary, a.EndedAt = AuFailed, "the audit could not start: "+err.Error(), now()
		h.changed()
		return "", refuse(500, "audit %s could not start: %v", a.ID, err)
	}
	h.st.log("", fmt.Sprintf("the owner started global audit %s of project %s (%d parts; %s)", a.ID, p.Name, len(a.Parts), a.CoverageTotals()))
	return fmt.Sprintf("Audit %s of project %s started: the hub drew up what it must cover (%s) and split it into %d parts, each a read-only run in a fresh session, one after another. "+
		"Its page, /audits/%s, shows its coverage and every verdict. Its findings go to the steward as follow-ups.",
		a.ID, p.Name, a.CoverageTotals(), len(a.Parts), a.ID), nil
}

// startQueuedAudits starts the global audits asked for while the hub was stopped (stop.go).
// Like any global audit, each takes no worker slot. Callers hold h.mu.
func (h *Hub) startQueuedAudits() {
	for _, a := range h.st.Audits {
		if a.Item != "" || a.Parent != "" || a.State != AuQueued {
			continue
		}
		if err := h.launchGlobalAudit(a, h.model()); err != nil {
			a.State, a.Summary, a.EndedAt = AuFailed, "the audit could not start: "+err.Error(), now()
			h.st.log("", fmt.Sprintf("global audit %s could not start: %v", a.ID, err))
			h.changed()
			continue
		}
		name := a.Project
		if p := h.st.project(a.Project); p != nil {
			name = p.Name
		}
		h.st.log("", fmt.Sprintf("global audit %s of project %s started or went on (%s), now that the hub isn't stopped", a.ID, name, a.Run))
	}
}

// globalAuditOf is the global audit still going for a project, if any. Callers hold h.mu.
func (h *Hub) globalAuditOf(project string) *Audit {
	for _, a := range h.st.Audits {
		if a.Project == project && a.Item == "" && (a.State == AuQueued || a.State == AuRunning) {
			return a
		}
	}
	return nil
}

// lastGlobalAudit is a project's latest global audit, or nil. Callers hold h.mu.
func (h *Hub) lastGlobalAudit(project string) *Audit {
	var last *Audit
	for _, a := range h.st.Audits {
		if a.Project == project && a.Item == "" {
			last = a
		}
	}
	return last
}

// auditPacket is the auditor's one turn: the fixed instructions, then its scope.
func (h *Hub) auditPacket(p *Project, a *Audit, it *Item) string {
	var b strings.Builder
	b.WriteString("<" + packetTag + ">\n")
	fmt.Fprintf(&b, "You are auditor %s. The project is %s, in the current directory (%s).\n\n", a.ID, p.Name, p.Path)
	b.WriteString(AuditInstructions + "\n\n")
	if separateKit(p.Path) {
		// The code can't point to the record beside a separate kit (R-P0TK): its absence is no finding.
		b.WriteString("**This project's intent-kit is a repository of its own.** The code repository deliberately carries no references to the record: " +
			"no requirement, intent, decision or work item identifiers in code, comments, tests, docs or commit messages. " +
			"Find the code a requirement is about by what it does, not by a citation, and don't report a missing citation in the code as a finding; " +
			"a reference to the record that did get into the code is one.\n\n")
		// The record points to the code instead (R-9JK7).
		b.WriteString("**Find a committed work item's code through its code note.** The link runs from the record to the code: " +
			"when a work item's code is committed, the hub notes the item, its code commit's hash and the branch it was made on in `" + codeDir + "/W-XXXX.md`. " +
			"`imgr code W-XXXX` shows that commit's message, the files it changes and its diff, read from the code repository; " +
			"`imgr code` lists the notes. Use them to find the code of a requirement whose status line names the work items that built it, " +
			"not commit messages, which name no items here.\n\n")
	}
	if it != nil {
		b.WriteString(itemAuditScope(p, it, h.itemFiles(it)))
	} else {
		b.WriteString(globalAuditScope)
		if a.Parent != "" {
			b.WriteString(h.partScope(p, a))
		}
	}
	b.WriteString("\n\n## Hub tools\n\nThe hub's command-line client is `imgr`; it is on the PATH. Its help text:\n\n```\n")
	b.WriteString(strings.TrimSpace(cli.AllHelp("auditor")))
	b.WriteString("\n```\n</" + packetTag + ">")
	return b.String()
}

// auditJunkIntentCheck is the check both scopes share: a citation of an intent entry that
// isn't intent under the definition in intent-kit/METHOD-RULES.md rule 1 (R-SAN4).
const auditJunkIntentCheck = `the intent log is append-only, so an entry that isn't intent under the current definition stays, but anything that cites it is a finding. ` +
	`Apply the definition in ` + "`intent-kit/METHOD-RULES.md`" + ` rule 1: intent is the what and the why of the product, and how the product should work, architecture and implementation included, can be intent; ` +
	`only what has no bearing on the product is excluded (process direction such as "go ahead, create the task" or "yes, run it"). Judge an entry by what it says and its context. ` +
	`Report each citation of an entry that isn't intent as ` + "`--about project`" + ` (unless the scope says otherwise), saying where it is cited (file and line), why the entry isn't intent, ` +
	`and whether the point it supports has another basis (a real intent entry or a decision, named by ID) or none. You only report; the steward removes the citation. ` +
	`Citations in decisions (their ` + "`from:`" + ` lists record what they rested on when made), in experiments (records of their time) and in ` + "`docs/founding-design.md`" + ` (context) are not findings.`

const globalAuditScope = `## Scope: the whole project

This is a global audit, and it is systematic: it runs only now and then, so it takes as much time and as many tokens as being complete needs. The item audits check each work item as it lands; this one catches the drift that slipped past them, including divergence at a level above any one item. It checks every layer against the one it rests on, across the whole project, and gives a verdict on every item: no sampling, no stopping at the first few things that stand out.

The hub, not you, drew up from the files what must be covered: every requirement in ` + "`intent-kit/plan/requirements.md`" + `, every intent entry in the log, and every intent ID cited by the vision, the requirements or code comments, with where each citation is. The work is split into parts, each its own run; you have one part, below.

- A requirement: does the implementation do what it says, is its status line right, and do its citations support it?
- An intent entry: is it intent under rule 1 of ` + "`intent-kit/METHOD-RULES.md`" + `, and is it reflected in the vision (or deliberately not, being process direction or superseded by a later entry)?
- A cited intent ID: ` + auditJunkIntentCheck + `

There is no work item in scope, so every finding is ` + "`--about project`" + `. Read the requirements and the vision in full, and the code each requirement points to. Judge from what you read, not from names.`

// itemAuditScope is the scope of an item's audit: the item, what it cites, the files it touched.
func itemAuditScope(p *Project, it *Item, files []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Scope: work item %s\n\n", it.ID)
	b.WriteString("Audit only what this work item touched: the files it changed, the requirements it cites, and the vision points and intent entries those requirements rest on. " +
		"Its worker has reviewed its code already and reports it done; its changes aren't committed yet. " +
		"Findings about the item go back to its worker, to fix before the commit; findings about the project go to the steward.\n\n")
	b.WriteString("Also check citations of intent that isn't intent: " + auditJunkIntentCheck + " " +
		"Here, judge the intent entries cited by the requirements the item cites (below) and by any vision, requirements or code text the item adds or changes. " +
		"A citation of a non-intent entry that the item itself added is `--about item` (it goes back to its worker); one that was already there before the item is `--about project` (it goes to the steward).\n\n")
	fmt.Fprintf(&b, "### %s: %s\n\n%s\n\n", it.ID, it.Title, strings.TrimSpace(it.Goal))
	fmt.Fprintf(&b, "### Its acceptance checks (approved by the owner)\n\n%s\n\n", strings.TrimSpace(orNone(it.Checks)))
	b.WriteString("### Requirements it cites\n\n")
	if len(it.Cites) == 0 {
		b.WriteString("None. Check whether a requirement should have been cited, and whether what it built is asked for by any.\n\n")
	}
	for _, id := range it.Cites {
		text := requirementText(p.Path, id)
		if text == "" {
			text = id + ": not found in intent-kit/plan/requirements.md"
		}
		b.WriteString(text + "\n\n")
	}
	if rep := strings.TrimSpace(it.Report); rep != "" {
		fmt.Fprintf(&b, "### What its worker reported after its review\n\n%s\n\n", rep)
	}
	if len(it.Prereqs) > 0 && separateKit(p.Path) {
		// Its prerequisites' code is committed: found through their code notes (R-9JK7).
		fmt.Fprintf(&b, "### Work it came after\n\n%s, committed before it started. Their code is found through their code notes: `imgr code ID`.\n\n",
			strings.Join(it.Prereqs, ", "))
	}
	b.WriteString("### The files it touched\n\n")
	if len(files) == 0 {
		b.WriteString("The hub knows of no files it reserved or expected. Judge from the report above, and say so if the work can't be found.\n")
		return b.String()
	}
	for _, f := range files {
		b.WriteString("- " + f + "\n")
	}
	b.WriteString("\n" + itemDiff(p.Path, files))
	return b.String()
}

// itemDiff is the item's uncommitted changes to its files, against HEAD, for the auditor (who
// can't run git). Other workers share the checkout, so a file may hold their changes too.
func itemDiff(root string, files []string) string {
	if !isGitRepo(root) {
		return "The project isn't a git work tree, so there is no diff: read the files.\n"
	}
	args := append([]string{"diff", "HEAD", "--"}, files...)
	diff, err := git(root, args...)
	if err != nil {
		return "The hub couldn't read the diff (" + err.Error() + "): read the files.\n"
	}
	var untracked []string
	if out, err := git(root, append([]string{"ls-files", "--others", "--exclude-standard", "--"}, files...)...); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				untracked = append(untracked, l)
			}
		}
	}
	var b strings.Builder
	b.WriteString("Their changes against the last commit (other workers share this checkout, so a file may also hold changes that aren't this item's):\n\n")
	switch {
	case strings.TrimSpace(diff) == "":
		b.WriteString("(no changes to tracked files)\n")
	case len(diff) > maxAuditDiff:
		fmt.Fprintf(&b, "The diff is %d characters, too long to give here; read the files themselves.\n", len(diff))
	default:
		b.WriteString("```diff\n" + strings.TrimRight(diff, "\n") + "\n```\n")
	}
	if len(untracked) > 0 {
		b.WriteString("\nNew files, not in the diff (read them): " + strings.Join(untracked, ", ") + "\n")
	}
	return b.String()
}

// itemFiles are the files an item reserved or expected, as the hub knows them. Callers hold h.mu.
func (h *Hub) itemFiles(it *Item) []string {
	seen := map[string]bool{}
	var out []string
	add := func(key, path string) {
		if !seen[key] {
			seen[key] = true
			out = append(out, path)
		}
	}
	for _, r := range h.reservedOf(it) {
		add(r.Key, r.Path)
	}
	for _, e := range it.Expected {
		add(e.Key, e.Path)
	}
	for _, f := range it.Files {
		add(strings.ToLower(f), f)
	}
	return out
}

// --- the auditor's calls --------------------------------------------------------------

// auditCaller is the audit an auditor's call comes from; it must still be running.
// Callers hold h.mu.
func (h *Hub) auditCaller(name string) (*Audit, error) {
	a := h.st.audit(name)
	if a == nil {
		return nil, refuse(403, "unknown auditor %s", name)
	}
	if a.State != AuRunning {
		return nil, refuse(409, "audit %s has ended (%s)", a.ID, a.State)
	}
	return a, nil
}

// AuditFinding records one finding, about the item or about the project.
func (h *Hub) AuditFinding(auditor, about, text string) (string, error) {
	about = strings.ToLower(strings.TrimSpace(about))
	if about != AboutItem && about != AboutProject {
		return "", refuse(400, "--about must be item or project, not %q", about)
	}
	if strings.TrimSpace(text) == "" {
		return "", refuse(400, "a finding needs its text")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	a, err := h.auditCaller(auditor)
	if err != nil {
		return "", err
	}
	if about == AboutItem && a.Item == "" {
		return "", refuse(400, "this is a global audit with no work item in scope: record it with --about project")
	}
	f := &AuditFinding{ID: h.st.next("AF"), About: about, Text: strings.TrimSpace(text), At: now()}
	a.Findings = append(a.Findings, f)
	if a.Item != "" {
		h.st.log(a.Item, fmt.Sprintf("audit %s found %s, about the %s", a.ID, f.ID, about))
	}
	h.changed()
	return fmt.Sprintf("Finding %s recorded, about the %s. Record any others, then report with imgr audit-done.", f.ID, about), nil
}

// AuditDone is the auditor's closing report; the hub acts on the findings when its run ends.
func (h *Hub) AuditDone(auditor, summary string) (string, error) {
	if strings.TrimSpace(summary) == "" {
		return "", refuse(400, "say what you checked and what you found")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	a, err := h.auditCaller(auditor)
	if err != nil {
		return "", err
	}
	if left := a.missing(); len(left) > 0 {
		show, more := left, ""
		if len(show) > 15 {
			show, more = show[:15], ", and more"
		}
		return "", refuse(409, "you haven't given a verdict on %d of your part's %d item(s), so this isn't finished: %s%s. Give each with imgr verdict, then report again",
			len(left), len(a.Assigned), strings.Join(show, ", "), more)
	}
	a.Summary = strings.TrimSpace(summary)
	if a.Item != "" {
		h.st.log(a.Item, "audit "+a.ID+" reported")
	}
	h.changed()
	return "Audit report recorded. End your turn now.", nil
}

// --- when the audit run ends ----------------------------------------------------------

// auditSettle acts on an audit run that has ended. Callers hold h.mu.
func (h *Hub) auditSettle(r *Run, pr *proc, gotResult bool, errTail []string) {
	a := h.st.audit(r.Worker)
	if a == nil {
		return
	}
	a.EndedAt, a.Token = now(), "" // its token stops working with the run
	stopping := false
	select {
	case <-h.quit:
		stopping = true
	default:
	}
	why := ""
	switch {
	case pr.stopped:
		a.State = AuStopped
		r.Outcome, r.Detail = "stopped", "stopped by the owner"
	case stopping:
		a.State, why = AuInterrupted, "the hub stopped during the audit run"
	case pr.notAuto != "":
		why = fmt.Sprintf("the audit run reported permission mode %q, not %s, so it was stopped before it could change anything", pr.notAuto, auditMode)
	case pr.noMode:
		why = fmt.Sprintf("the audit run never reported which permission mode it was in (it must be %s), so it was stopped", auditMode)
	case pr.timeout.Load():
		why = fmt.Sprintf("the audit run went over the time limit (%s) and was ended", h.cfg.RunTimeout)
	case !gotResult:
		why = "the audit run ended without finishing its turn: " + oneLine(strings.Join(errTail, " "), 300)
	case a.Summary == "":
		why = "the audit run ended without its report (imgr audit-done): " + oneLine(r.Result, 300)
	case len(a.missing()) > 0: // (audit-done refuses this; checked again here)
		why = fmt.Sprintf("the part ended with %d of its %d item(s) without a verdict", len(a.missing()), len(a.Assigned))
	default:
		a.State = AuDone
	}
	if why != "" {
		if a.State != AuInterrupted {
			a.State = AuFailed
		}
		a.Summary = strings.TrimSpace(why + ". " + a.Summary)
	}
	if a.Parent != "" {
		h.partSettled(a, r, pr, why)
		return
	}
	nItem, nProject := a.counts()
	if r.Outcome == "" {
		r.Outcome = "audit " + a.State
		r.Detail = fmt.Sprintf("%d finding(s) about the item, %d about the project", nItem, nProject)
		if a.Item == "" {
			r.Detail = fmt.Sprintf("%d finding(s) about the project", nProject)
		}
		if why != "" {
			r.Detail = oneLine(why, 200)
		}
	}
	// A refused tool call (an attempt to write, say) is shown on the run; it doesn't hold
	// anything, since nothing was changed.
	if len(r.Refusals) > 0 {
		defer func() { r.Detail += fmt.Sprintf("; %d tool call(s) refused (the auditor only reads)", len(r.Refusals)) }()
	}
	// Findings about the project go to the steward whatever became of the run.
	h.auditFollowups(a)
	if a.Item == "" {
		if p := h.st.project(a.Project); p != nil {
			h.st.log("", fmt.Sprintf("global audit %s of project %s ended: %s", a.ID, p.Name, a.State))
		}
		return
	}
	it := h.st.item(a.Item)
	if it == nil || it.Ended() || a.State == AuStopped {
		return
	}
	w := h.st.worker(it.Worker)
	if w == nil || w.State == WEnded {
		return
	}
	h.st.log(it.ID, fmt.Sprintf("%s: audit %s %s, %d finding(s) about the item, %d about the project", r.ID, a.ID, a.State, nItem, nProject))
	switch {
	case why != "":
		// Nothing is retried on its own (R-KVHS): the owner decides. Whatever they send goes to
		// the worker, and its next done goes on to the commit with no second audit.
		it.Status, it.HoldReason = StHeld, why+". Audit "+a.ID+"'s findings so far are on this page. "+
			"Reply or let the worker continue to go on: its next done report goes on to the commit, with no second audit."
		it.HoldFull, it.HoldOf = "", ""
		w.State = WHeld
		h.st.log(it.ID, r.ID+" audit failed: "+why)
	case nItem > 0:
		it.AuditFixDue = true
		it.Pending = wrapHub(auditFixTurn(it, a))
		it.Status = StReady
		w.State = WParked
		h.st.log(it.ID, fmt.Sprintf("the fix turn for audit %s's %d finding(s) about the item goes to %s next", a.ID, nItem, w.Name))
	default:
		// No finding about the item: on to the commit, as after the review (R-766K).
		outcome := r.Outcome
		if h.commitTurnDue(it) {
			h.sendCommit(r, it, w)
		} else {
			h.endDone(r, it)
		}
		r.Outcome, r.Detail = outcome, fmt.Sprintf("no finding about the item, %d about the project; %s", nProject, r.Outcome)
	}
}

// snapshot is a copy of the audit for a page, its findings copied too, so rendering it
// after the lock is released reads nothing the hub may change meanwhile.
func (a *Audit) snapshot() *Audit {
	c := *a
	c.Findings = nil
	for _, f := range a.Findings {
		fc := *f
		c.Findings = append(c.Findings, &fc)
	}
	c.Verdicts = append([]*AuditVerdict(nil), a.Verdicts...)
	c.Parts = nil
	for _, p := range a.Parts {
		c.Parts = append(c.Parts, p.snapshot())
	}
	return &c
}

func (a *Audit) counts() (item, project int) {
	for _, f := range a.Findings {
		if f.About == AboutItem {
			item++
		} else {
			project++
		}
	}
	return
}

// auditFollowups turns an audit's findings about the project into follow-ups for the
// steward, naming the item they came from, and tells the steward in one note. Callers hold h.mu.
func (h *Hub) auditFollowups(a *Audit) {
	var made []*Followup
	for _, f := range a.Findings {
		if f.About != AboutProject || f.Followup != "" {
			continue
		}
		title := "Audit " + a.ID + " finding " + f.ID
		if a.Item != "" {
			title += " (from " + a.Item + ")"
		}
		fu := &Followup{ID: h.st.next("FU"), Item: a.Item, Project: a.Project, Worker: a.ID, Title: title, Body: f.Text, At: now()}
		h.st.Followups = append(h.st.Followups, fu)
		f.Followup = fu.ID
		made = append(made, fu)
	}
	if len(made) == 0 {
		return
	}
	var b strings.Builder
	if a.Item != "" {
		it := h.st.item(a.Item)
		title := ""
		if it != nil {
			title = " (" + it.Title + ")"
		}
		fmt.Fprintf(&b, "Audit %s of work item %s%s found %d thing(s) whose implications are for the project, not for the item's own work. Each is a follow-up:\n", a.ID, a.Item, title, len(made))
	} else {
		p := h.st.project(a.Project)
		fmt.Fprintf(&b, "The owner's global audit %s of project %s found %d thing(s). Each is a follow-up:\n", a.ID, p.Name, len(made))
	}
	for _, fu := range made {
		fmt.Fprintf(&b, "\n%s: %s\n%s\n", fu.ID, fu.Title, fu.Body)
	}
	b.WriteString("\nFor each, bring the record up to date if it shows the vision or requirements are out of step (commit with imgr commit-docs), " +
		"turn it into a proposed work item (imgr propose-item --from-followup FU-n ...), or set it aside with a reason (imgr set-aside FU-n). " +
		"Where it needs the owner's choice, ask the owner.")
	h.notifySteward(a.Project, b.String(), false)
}

// auditFixTurn is the one further turn the item's worker gets for the audit's findings about
// the item.
func auditFixTurn(it *Item, a *Audit) string {
	var b strings.Builder
	fmt.Fprintf(&b, "From the hub: before %s is committed, audit %s (a separate read-only run in a fresh session) checked what the item touched "+
		"against the requirements it cites and the vision and intent they rest on. It found these about the item:\n\n", it.ID, a.ID)
	for _, f := range a.Findings {
		if f.About == AboutItem {
			fmt.Fprintf(&b, "- **%s**: %s\n", f.ID, f.Text)
		}
	}
	if _, nProject := a.counts(); nProject > 0 {
		fmt.Fprintf(&b, "\n(It also found %d thing(s) about the project, which went to the steward; they aren't yours to fix.)\n", nProject)
	}
	b.WriteString("\nFix them now, in this turn, the way you did the rest of the item (reserve any new file first, with imgr expect and imgr reserve). " +
		"This is the only fix turn: there is no second audit, and your next done report goes on to the commit. " +
		"If you think a finding is mistaken, or you can't resolve it within the item, don't force it: propose a follow-up for it with " +
		"`imgr propose-followup --title TITLE TEXT`, naming the finding, so it reaches the steward. Don't commit yet.\n\n" +
		"Then report with `imgr report --status done` (or blocked or failed), saying for each finding what you changed, or why not.")
	return b.String()
}

// auditText is an item's audit, for `imgr show`. Callers hold h.mu.
func (h *Hub) auditText(it *Item) string {
	a := h.st.audit(it.Audit)
	if a == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\nAudit %s: %s", a.ID, a.State)
	if a.Run != "" {
		fmt.Fprintf(&b, " (%s)", a.Run)
	}
	b.WriteString("\n")
	if a.Summary != "" {
		fmt.Fprintf(&b, "%s\n", indent(a.Summary))
	}
	for _, f := range a.Findings {
		fmt.Fprintf(&b, "  %s about the %s: %s", f.ID, f.About, oneLine(f.Text, 300))
		if f.Followup != "" {
			fmt.Fprintf(&b, " (follow-up %s)", f.Followup)
		}
		b.WriteString("\n")
	}
	if it.AuditFixRun != "" {
		fmt.Fprintf(&b, "Fix turn sent in %s.\n", it.AuditFixRun)
	} else if it.AuditFixDue {
		b.WriteString("The fix turn goes to the worker next.\n")
	}
	if a.FixReport != "" {
		fmt.Fprintf(&b, "Report after the fix turn:\n%s\n", indent(a.FixReport))
	}
	return b.String()
}

// recoverAudits marks audits whose run died with the hub. An item whose audit was running is
// held for the owner; one whose audit was queued keeps it queued. Called by New.
func recoverAudits(st *State) {
	for _, a := range st.Audits {
		if a.State != AuRunning {
			continue
		}
		if len(a.Parts) > 0 { // a global audit: the part that was running, then the whole (auditcover.go)
			for _, p := range a.Parts {
				switch p.State {
				case AuRunning:
					p.State, p.Token, p.EndedAt = AuInterrupted, "", now()
					p.Summary = strings.TrimSpace("the hub stopped during the audit run. " + p.Summary)
				case AuQueued:
					p.State = AuNotRun
				}
			}
			a.gather()
			a.State, a.Token, a.EndedAt = AuInterrupted, "", now()
			a.Summary = globalReport(a)
			continue
		}
		a.State, a.Token, a.EndedAt = AuInterrupted, "", now()
		a.Summary = strings.TrimSpace("the hub stopped during the audit run. " + a.Summary)
		if it := st.item(a.Item); it != nil && it.Status == StRunning && it.Audit == a.ID {
			it.Status = StHeld
			it.HoldReason = "interrupted: the hub stopped during audit " + a.ID + ". Reply or let the worker continue to go on: " +
				"its next done report goes on to the commit, with no second audit."
			if w := st.worker(it.Worker); w != nil && w.State != WEnded {
				w.State = WInterrupted
			}
			st.log(it.ID, "audit "+a.ID+" interrupted (the hub stopped)")
		}
	}
}

// auditable says whether a project keeps an intent-kit record to audit against.
func auditable(p *Project) bool {
	return hasKit(p.Path) || dirExists(filepath.Join(p.Path, "intent-kit", "plan"))
}
