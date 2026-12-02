package hub

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The global audit is systematic, not a spot check (R-7RQ2, R-SAN4). The hub, not the auditor,
// draws up from the files what must be covered: every requirement in requirements.md, every
// intent entry in the log, and every intent ID cited by the vision, the requirements or code
// comments, with where each citation is (the manifest, a list of CoverItem). It splits the
// manifest into parts, each a read-only run in a fresh session (an Audit whose Parent is the
// global audit), run one after another. The auditor gives a verdict on each item with
// `imgr verdict`; it can't report its part done while one is missing. The global audit shows
// as done only when every manifest item has a verdict and every part finished: otherwise its
// report says what it didn't cover, and its state is incomplete (or failed, stopped,
// interrupted). The audit's page lists every verdict.

// The kinds of thing an audit must give a verdict on.
const (
	CoverRequirement = "requirement"
	CoverIntent      = "intent"   // an intent entry in the log
	CoverCitation    = "citation" // an intent ID cited by the vision, the requirements or code comments
)

// coverKinds is the kinds in the order a report lists them.
var coverKinds = []string{CoverRequirement, CoverIntent, CoverCitation}

// coverNames says each kind in the plural, for reports.
var coverNames = map[string]string{CoverRequirement: "requirements", CoverIntent: "intent entries", CoverCitation: "cited intent IDs"}

// How many items a part takes, so one session can cover them well. A requirement needs the
// code read, so fewer of them fit.
var partSize = map[string]int{CoverRequirement: 10, CoverIntent: 30, CoverCitation: 20}

// CoverItem is one thing the audit must give a verdict on.
type CoverItem struct {
	Kind, ID string
	Title    string   `json:",omitempty"`
	Where    []string `json:",omitempty"` // a citation's places, file:line
}

// Key is the item's identity within the manifest.
func (c *CoverItem) Key() string { return c.Kind + ":" + c.ID }

// AuditVerdict is an auditor's verdict on one manifest item, with its reason.
type AuditVerdict struct {
	Kind, ID, Verdict, Reason, At string
}

// verdictSets are the verdicts each kind allows; true means the verdict is a problem, so a
// finding naming the item must have been recorded first.
var verdictSets = map[string]map[string]bool{
	CoverRequirement: {"ok": false, "finding": true},
	CoverIntent:      {"reflected": false, "superseded": false, "process": false, "not-reflected": true},
	CoverCitation:    {"intent": false, "not-intent": true, "unsupported": true, "unknown-id": true},
}

// verdictHelp is what each verdict means, for the auditor's instructions.
const verdictHelp = `- **requirement** (` + "`--kind requirement`" + `): ` + "`ok`" + ` when the code does what the requirement says, its status line says truly how far, and the intent and research it cites support it; ` +
	"`finding`" + ` when any of that is wrong (record the finding first).
- **intent entry** (` + "`--kind intent`" + `): first decide whether it is intent under rule 1 of ` + "`intent-kit/METHOD-RULES.md`" + `. ` + "`reflected`" + `: it is intent and the vision reflects it; ` +
	"`superseded`" + `: it is intent but a later entry replaced or refined it and the vision follows the later one (name that entry); ` +
	"`process`" + `: it isn't intent (process direction with no bearing on the product), so the vision deliberately doesn't carry it; ` +
	"`not-reflected`" + `: it is intent, nothing replaced it, and the vision doesn't reflect it (record the finding first).
- **cited intent ID** (` + "`--kind citation`" + `): judge the entry cited, and what each place that cites it says. ` + "`intent`" + `: the entry is intent and supports the point at every place; ` +
	"`not-intent`" + `: the entry isn't intent (R-SAN4), so each place that cites it is a finding; ` + "`unsupported`" + `: the entry is intent but doesn't support the point where it is cited; ` +
	"`unknown-id`" + `: no such entry in the log. For the last three, record the finding first, one per place, each naming the ID, the file and line, why, and whether the point has another basis (a real intent entry or a decision, by ID) or none.`

var (
	reqLine    = regexp.MustCompile(`^\s*[-*]\s+\*\*(R-[0-9A-Z]{3,4})\*\*\s*(.*)$`)
	reqHeading = regexp.MustCompile(`^#{1,6}\s+(R-[0-9A-Z]{3,4})\b[:\s-]*(.*)$`)
	intentFile = regexp.MustCompile(`^(I-[0-9A-Z]{4})(?:-(.*))?\.md$`)
	intentCite = regexp.MustCompile(`\bI-[0-9A-Z]{4}\b`)
)

// codeExts are the files whose comments are scanned for citations.
var codeExts = map[string]bool{".go": true, ".py": true, ".js": true, ".mjs": true, ".ts": true, ".html": true, ".css": true,
	".ps1": true, ".bat": true, ".cmd": true, ".sh": true}

// skipDirs are never scanned for code: the record itself, other documents, and what is built or fetched.
var skipDirs = map[string]bool{"intent-kit": true, "docs": true, "node_modules": true, "bin": true, "obj": true, "dist": true, "vendor": true}

const maxScanFile = 2 << 20

// buildManifest draws up what a global audit of the project at root must cover, from its files.
//
// An ID-shaped text that names no entry in the log (a format example, a placeholder in help text,
// an error message or a test) isn't a citation of intent: it is left out of the manifest and
// returned apart, for the report to list once.
func buildManifest(root string) ([]*CoverItem, []*CoverItem, error) {
	var out []*CoverItem
	reqPath := filepath.Join(root, "intent-kit", "plan", "requirements.md")
	visionPath := filepath.Join(root, "intent-kit", "intent", "vision.md")

	// Requirements, in file order.
	seen := map[string]bool{}
	if err := eachLine(reqPath, func(_ int, l string) {
		m := reqLine.FindStringSubmatch(l)
		if m == nil {
			m = reqHeading.FindStringSubmatch(l)
		}
		if m != nil && !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, &CoverItem{Kind: CoverRequirement, ID: m[1], Title: oneLine(m[2], 120)})
		}
	}); err != nil && !os.IsNotExist(err) {
		return nil, nil, err
	}

	// Intent entries, by identifier.
	entries, err := os.ReadDir(filepath.Join(root, "intent-kit", "intent", "log"))
	if err != nil && !os.IsNotExist(err) {
		return nil, nil, err
	}
	var intents []*CoverItem
	for _, e := range entries {
		if m := intentFile.FindStringSubmatch(e.Name()); m != nil && !e.IsDir() {
			intents = append(intents, &CoverItem{Kind: CoverIntent, ID: m[1], Title: strings.ReplaceAll(m[2], "-", " ")})
		}
	}
	sort.Slice(intents, func(i, j int) bool { return intents[i].ID < intents[j].ID })
	out = append(out, intents...)

	// Citations: the vision, the requirements and code, each ID with every place it is cited.
	where := map[string][]string{}
	scan := func(path string) error {
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		err := eachLine(path, func(n int, l string) {
			for _, id := range intentCite.FindAllString(l, -1) {
				where[id] = append(where[id], fmt.Sprintf("%s:%d", rel, n))
			}
		})
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := scan(visionPath); err != nil {
		return nil, nil, err
	}
	if err := scan(reqPath); err != nil {
		return nil, nil, err
	}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable: left out of the scan, not a reason to stop
		}
		if d.IsDir() {
			if path != root && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !codeExts[strings.ToLower(filepath.Ext(d.Name()))] {
			return nil
		}
		if info, err := d.Info(); err != nil || info.Size() > maxScanFile {
			return nil
		}
		return scan(path)
	})
	if err != nil {
		return nil, nil, err
	}
	titles := map[string]string{}
	for _, it := range intents {
		titles[it.ID] = it.Title
	}
	var cited, noEntry []*CoverItem
	for id, w := range where {
		if _, real := titles[id]; !real {
			noEntry = append(noEntry, &CoverItem{Kind: CoverCitation, ID: id, Where: dedupe(w)})
			continue
		}
		cited = append(cited, &CoverItem{Kind: CoverCitation, ID: id, Title: titles[id], Where: dedupe(w)})
	}
	sort.Slice(cited, func(i, j int) bool { return cited[i].ID < cited[j].ID })
	sort.Slice(noEntry, func(i, j int) bool { return noEntry[i].ID < noEntry[j].ID })
	return append(out, cited...), noEntry, nil
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// eachLine calls f with each line of a file, numbered from 1.
func eachLine(path string, f func(n int, line string)) error {
	fh, err := os.Open(path)
	if err != nil {
		return err
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	n := 0
	for sc.Scan() {
		n++
		f(n, sc.Text())
	}
	return sc.Err()
}

// makeParts splits a manifest into parts: the cited IDs first (the check R-SAN4 asks for), then
// the intent entries, then the requirements, then one part with no list that looks for what the
// lists can't show. Each is an Audit of its own, run in turn. Callers hold h.mu.
func (h *Hub) makeParts(a *Audit) {
	by := map[string][]*CoverItem{}
	for _, c := range a.Manifest {
		by[c.Kind] = append(by[c.Kind], c)
	}
	n := 0
	add := func(label string, items []*CoverItem) {
		n++
		p := &Audit{ID: fmt.Sprintf("%s.%d", a.ID, n), Project: a.Project, Parent: a.ID, Label: label, State: AuQueued, CreatedAt: now()}
		for _, c := range items {
			p.Assigned = append(p.Assigned, c.Key())
		}
		a.Parts = append(a.Parts, p)
	}
	for _, kind := range []string{CoverCitation, CoverIntent, CoverRequirement} {
		items, size := by[kind], partSize[kind]
		for i := 0; i < len(items); i += size {
			end := min(i+size, len(items))
			label := fmt.Sprintf("%s %s to %s (%d of %d)", coverNames[kind], items[i].ID, items[end-1].ID, end-i, len(items))
			if len(items) <= size {
				label = fmt.Sprintf("all %d %s", len(items), coverNames[kind])
			}
			add(label, items[i:end])
		}
	}
	add("what the lists can't show: code no requirement asks for, and what the owner asked for that no requirement has", nil)
}

// item is the manifest item key names, or nil.
func (a *Audit) manifestItem(key string) *CoverItem {
	for _, c := range a.Manifest {
		if strings.EqualFold(c.Key(), key) {
			return c
		}
	}
	return nil
}

// verdictOf is the verdict given on the item, from whichever part recorded it, or nil.
func (a *Audit) verdictOf(c *CoverItem) *AuditVerdict {
	for _, p := range a.Parts {
		for _, v := range p.Verdicts {
			if v.Kind == c.Kind && v.ID == c.ID {
				return v
			}
		}
	}
	return nil
}

// CoverCount is how many items of one kind have a verdict, out of how many there are.
type CoverCount struct {
	Kind, Name     string
	Checked, Total int
}

// ownsRun says whether a run of the worker named belongs to this global audit: the audit's own,
// or one of its parts'.
func (a *Audit) ownsRun(worker string) bool {
	if worker == a.ID {
		return true
	}
	for _, p := range a.Parts {
		if p.ID == worker {
			return true
		}
	}
	return false
}

// Left is how many items of the kind have no verdict.
func (c CoverCount) Left() int { return c.Total - c.Checked }

// Coverage counts each kind's verdicts against its manifest.
func (a *Audit) Coverage() []CoverCount {
	if len(a.Manifest) == 0 {
		return nil
	}
	var out []CoverCount
	for _, k := range coverKinds {
		c := CoverCount{Kind: k, Name: coverNames[k]}
		for _, it := range a.Manifest {
			if it.Kind == k {
				c.Total++
				if a.verdictOf(it) != nil {
					c.Checked++
				}
			}
		}
		out = append(out, c)
	}
	return out
}

// Uncovered lists the manifest items with no verdict.
func (a *Audit) Uncovered() []*CoverItem {
	var out []*CoverItem
	for _, it := range a.Manifest {
		if a.verdictOf(it) == nil {
			out = append(out, it)
		}
	}
	return out
}

// CoverageLine is the coverage in one line, for the board and the report.
func (a *Audit) CoverageLine() string {
	var parts []string
	for _, c := range a.Coverage() {
		parts = append(parts, fmt.Sprintf("%s %d of %d", c.Name, c.Checked, c.Total))
	}
	return strings.Join(parts, "; ")
}

// Disagreements lists each entry judged intent by one verdict and not intent by another (as a
// cited ID in one part, as an entry in another), so the report shows it for the steward to resolve.
func (a *Audit) Disagreements() []string {
	judged := map[string]map[bool][]string{} // ID -> isIntent -> the verdicts that say so
	for _, v := range a.AllVerdicts() {
		var isIntent bool
		switch {
		case v.Kind == CoverCitation && (v.Verdict == "intent" || v.Verdict == "unsupported"):
			isIntent = true
		case v.Kind == CoverCitation && v.Verdict == "not-intent":
		case v.Kind == CoverIntent && v.Verdict == "process":
		case v.Kind == CoverIntent:
			isIntent = true
		default:
			continue // unknown-id: no entry to judge
		}
		if judged[v.ID] == nil {
			judged[v.ID] = map[bool][]string{}
		}
		judged[v.ID][isIntent] = append(judged[v.ID][isIntent], v.Kind+" "+v.Verdict)
	}
	var ids []string
	for id, m := range judged {
		if len(m[true]) > 0 && len(m[false]) > 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	var out []string
	for _, id := range ids {
		out = append(out, fmt.Sprintf("- %s: intent per %s; not intent per %s", id, strings.Join(judged[id][true], ", "), strings.Join(judged[id][false], ", ")))
	}
	return out
}

// PartsDone is how many of the parts reported, and how many there are.
func (a *Audit) PartsDone() (done, total int) {
	for _, p := range a.Parts {
		if p.State == AuDone {
			done++
		}
	}
	return done, len(a.Parts)
}

// gather copies the findings of the parts into the global audit, once, so its findings are
// the whole's (the steward is told at the end).
func (a *Audit) gather() {
	have := map[string]bool{}
	for _, f := range a.Findings {
		have[f.ID] = true
	}
	for _, p := range a.Parts {
		for _, f := range p.Findings {
			if !have[f.ID] {
				have[f.ID] = true
				a.Findings = append(a.Findings, f)
			}
		}
	}
}

// missing lists the part's assigned items that have no verdict yet.
func (a *Audit) missing() []string {
	have := map[string]bool{}
	for _, v := range a.Verdicts {
		have[v.Kind+":"+v.ID] = true
	}
	var out []string
	for _, k := range a.Assigned {
		if !have[k] {
			out = append(out, k)
		}
	}
	return out
}

// --- running the parts ----------------------------------------------------------------

// launchGlobalAudit starts a global audit: it draws up the manifest from the files, splits it
// into parts, and starts the first. Callers hold h.mu.
func (h *Hub) launchGlobalAudit(a *Audit, model string) error {
	p := h.st.project(a.Project)
	if p == nil {
		return fmt.Errorf("its project is gone")
	}
	if len(a.Parts) == 0 {
		m, noEntry, err := buildManifest(p.Path)
		if err != nil {
			return fmt.Errorf("the hub couldn't draw up what to cover: %v", err)
		}
		a.Manifest, a.NoEntry = m, noEntry
		h.makeParts(a)
	}
	a.State = AuRunning
	if a.StartedAt == "" {
		a.StartedAt = now()
	}
	h.startNextPart(a, model)
	return nil
}

// startNextPart starts the next part that hasn't run, or ends the audit when none is left.
// A part that can't start is failed and the next tried: it is reported as not covered.
// Callers hold h.mu.
func (h *Hub) startNextPart(a *Audit, model string) {
	for _, part := range a.Parts {
		if part.State != AuQueued {
			continue
		}
		if err := h.launchAudit(part, model); err != nil {
			part.State, part.Summary, part.EndedAt = AuFailed, "the part's run could not start: "+err.Error(), now()
			continue
		}
		a.Run = part.Run
		h.changed()
		return
	}
	h.finishGlobalAudit(a, "")
}

// finishGlobalAudit settles the global audit after its last part: done only if every part
// reported and every manifest item has a verdict, whatever else ended it otherwise (end: the
// state a stop or interruption forces, "" for none). It writes the report, which says
// what wasn't covered, and sends the findings to the steward. Callers hold h.mu.
func (h *Hub) finishGlobalAudit(a *Audit, end string) {
	a.gather()
	a.EndedAt, a.Token = now(), ""
	for _, p := range a.Parts {
		if p.State == AuQueued {
			p.State = AuNotRun
		}
	}
	done, total := a.PartsDone()
	unc := a.Uncovered()
	switch {
	case end != "":
		a.State = end
	case done == total && len(unc) == 0:
		a.State = AuDone
	case done == 0 && len(a.AllVerdicts()) == 0:
		a.State = AuFailed
	default:
		a.State = AuIncomplete
	}
	a.Summary = globalReport(a)
	a.Run = lastRun(a)
	h.auditFollowups(a)
	if p := h.st.project(a.Project); p != nil {
		h.st.log("", fmt.Sprintf("global audit %s of project %s ended: %s (%s)", a.ID, p.Name, a.State, a.CoverageLine()))
	}
	h.changed()
}

// Verdicts are all the verdicts the parts gave.
func (a *Audit) AllVerdicts() []*AuditVerdict {
	var out []*AuditVerdict
	for _, p := range a.Parts {
		out = append(out, p.Verdicts...)
	}
	return out
}

func lastRun(a *Audit) string {
	for i := len(a.Parts) - 1; i >= 0; i-- {
		if a.Parts[i].Run != "" {
			return a.Parts[i].Run
		}
	}
	return a.Run
}

// globalReport is the global audit's report, made by the hub from what was recorded, not
// by an auditor: the coverage, what wasn't covered, and each part's closing report.
func globalReport(a *Audit) string {
	var b strings.Builder
	done, total := a.PartsDone()
	unc := a.Uncovered()
	if a.State == AuDone {
		fmt.Fprintf(&b, "Complete: every part reported (%d of %d) and every item has a verdict.\n", done, total)
	} else {
		fmt.Fprintf(&b, "**Not complete** (%s): %d of %d parts reported, and %d item(s) have no verdict.\n", a.State, done, total, len(unc))
	}
	fmt.Fprintf(&b, "\nCoverage, items with a verdict out of all of them: %s.\n", a.CoverageLine())
	var np int
	for _, f := range a.Findings {
		if f.About == AboutProject {
			np++
		}
	}
	fmt.Fprintf(&b, "Findings about the project: %d. Every verdict, with its reason, is on the audit's page.\n", np)
	if len(a.NoEntry) > 0 {
		var ids []string
		for _, c := range a.NoEntry {
			ids = append(ids, c.ID)
		}
		fmt.Fprintf(&b, "\nID-shaped text that names no entry (placeholders and examples, not audited, not counted as citations): %s.\n", strings.Join(ids, ", "))
	}
	if dis := a.Disagreements(); len(dis) > 0 {
		b.WriteString("\n**Verdicts that disagree** (the steward resolves each: the entry was judged intent in one place and not in the other):\n" + strings.Join(dis, "\n") + "\n")
	}
	var bad []string
	for _, p := range a.Parts {
		if p.State != AuDone {
			why := p.Summary
			if why == "" {
				why = "it never ran"
			}
			bad = append(bad, fmt.Sprintf("- Part %s (%s), %s: %s", p.ID, p.Label, p.State, oneLine(why, 300)))
		}
	}
	if len(bad) > 0 {
		b.WriteString("\nParts that didn't finish:\n" + strings.Join(bad, "\n") + "\n")
	}
	if len(unc) > 0 {
		b.WriteString("\nNot covered (no verdict):\n")
		for i, c := range unc {
			if i == 60 {
				fmt.Fprintf(&b, "- and %d more\n", len(unc)-i)
				break
			}
			fmt.Fprintf(&b, "- %s %s\n", c.Kind, c.ID)
		}
	}
	return strings.TrimSpace(b.String())
}

// partScope is what a global audit's part adds to the scope: its list, with each item's
// particulars, and what a verdict means.
func (h *Hub) partScope(p *Project, part *Audit) string {
	var b strings.Builder
	parent := h.st.audit(part.Parent)
	fmt.Fprintf(&b, "\n\n## Your part: %s\n\nThis is part %s of global audit %s. The hub drew up what must be covered from the files, and other parts cover the rest; ", part.Label, part.ID, part.Parent)
	if len(part.Assigned) == 0 {
		b.WriteString("this one has no list. Look for what the lists can't show: code, tests or docs that implement something no requirement asks for, and things the owner asked for (the intent log and the vision) that no requirement covers. " +
			"Read the vision and requirements in full and walk the project's files. Record each as a finding. Then report.\n")
		return b.String()
	}
	fmt.Fprintf(&b, "you must give a verdict on every one of the %d item(s) below, with its reason, and not sample. `imgr audit-done` is refused until each has one. "+
		"Take them one at a time, in order; read the files before you judge.\n\n", len(part.Assigned))
	b.WriteString("Give a verdict with `imgr verdict --kind KIND --id ID --verdict VERDICT \"REASON\"`, the reason as the argument, in quotes, one sentence or more saying what you found. " +
		"Where the verdict is a problem, record the finding first with `imgr finding --about project \"TEXT\"`, naming the ID: the verdict is refused without one. The verdicts:\n\n" + verdictHelp + "\n\n")
	b.WriteString("### Items\n\n")
	for _, k := range part.Assigned {
		c := parent.manifestItem(k)
		if c == nil {
			continue
		}
		switch c.Kind {
		case CoverRequirement:
			text := requirementText(p.Path, c.ID)
			if text == "" {
				text = c.ID + ": " + c.Title
			}
			fmt.Fprintf(&b, "#### requirement %s\n\n%s\n\n", c.ID, oneBlock(text, 2500))
		case CoverIntent:
			fmt.Fprintf(&b, "- **intent %s**: `intent-kit/intent/log/%s*.md` (%s)\n", c.ID, c.ID, orNone(c.Title))
		case CoverCitation:
			fmt.Fprintf(&b, "- **citation %s** (entry: %s), cited at: %s\n", c.ID, orNone(c.Title), strings.Join(c.Where, ", "))
		}
	}
	return b.String()
}

// oneBlock cuts text to at most n characters, saying so.
func oneBlock(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n(cut; read the rest in intent-kit/plan/requirements.md)"
}

// --- the auditor's verdict ------------------------------------------------------------

// AuditVerdict records the auditor's verdict on one of its part's items. A verdict that is a
// problem needs a finding of the part that names the item; giving a verdict again replaces
// the earlier one.
func (h *Hub) AuditVerdict(auditor, kind, id, verdict, reason string) (string, error) {
	kind, id, verdict = strings.ToLower(strings.TrimSpace(kind)), strings.TrimSpace(id), strings.ToLower(strings.TrimSpace(verdict))
	reason = strings.TrimSpace(reason)
	set := verdictSets[kind]
	if set == nil {
		return "", refuse(400, "--kind must be requirement, intent or citation, not %q", kind)
	}
	needsFinding, ok := set[verdict]
	if !ok {
		var names []string
		for v := range set {
			names = append(names, v)
		}
		sort.Strings(names)
		return "", refuse(400, "a %s's verdict is one of: %s; not %q", kind, strings.Join(names, ", "), verdict)
	}
	if reason == "" {
		return "", refuse(400, "a verdict needs its reason")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	a, err := h.auditCaller(auditor)
	if err != nil {
		return "", err
	}
	if a.Parent == "" {
		return "", refuse(400, "this audit has no list of items to give verdicts on")
	}
	key, assigned := kind+":"+id, false
	for _, k := range a.Assigned {
		assigned = assigned || strings.EqualFold(k, key)
	}
	if !assigned {
		return "", refuse(400, "%s %s isn't one of your part's items (see the list in your instructions)", kind, id)
	}
	if needsFinding {
		var text strings.Builder // the part's findings that name the item
		for _, f := range a.Findings {
			if strings.Contains(strings.ToUpper(f.Text), strings.ToUpper(id)) {
				text.WriteString(strings.ToUpper(f.Text) + "\n")
			}
		}
		if text.Len() == 0 {
			return "", refuse(409, "record the finding first (imgr finding --about project \"TEXT\", naming %s, with the file and line), then give this verdict", id)
		}
		// A citation's findings must name every file that cites it (R-SAN4: each finding says where).
		if parent := h.st.audit(a.Parent); kind == CoverCitation && parent != nil {
			if c := parent.manifestItem(key); c != nil {
				for _, w := range c.Where {
					file, _, _ := strings.Cut(w, ":")
					if !strings.Contains(text.String(), strings.ToUpper(filepath.Base(file))) {
						return "", refuse(409, "%s is cited in %s, and no finding of yours naming %s mentions that file: record a finding for it (file and line), then give this verdict", id, file, id)
					}
				}
			}
		}
	}
	for _, k := range a.Assigned { // the identifier as the manifest spells it
		if strings.EqualFold(k, key) {
			id = strings.TrimPrefix(k, kind+":")
		}
	}
	v := &AuditVerdict{Kind: kind, ID: id, Verdict: verdict, Reason: reason, At: now()}
	replaced := false
	for i, old := range a.Verdicts {
		if old.Kind == kind && old.ID == id {
			a.Verdicts[i], replaced = v, true
		}
	}
	if !replaced {
		a.Verdicts = append(a.Verdicts, v)
	}
	h.changed()
	left := a.missing()
	if len(left) == 0 {
		return fmt.Sprintf("Verdict on %s %s recorded. Every item of your part has a verdict: report with imgr audit-done.", kind, id), nil
	}
	return fmt.Sprintf("Verdict on %s %s recorded; %d of your %d item(s) still need one.", kind, id, len(left), len(a.Assigned)), nil
}

// CoverageTotals says how much the manifest holds, for the message that starts the audit.
func (a *Audit) CoverageTotals() string {
	var parts []string
	for _, c := range a.Coverage() {
		parts = append(parts, fmt.Sprintf("%d %s", c.Total, c.Name))
	}
	return strings.Join(parts, ", ")
}

// partSettled acts on a part's run that has ended: it goes on to the next part, or ends the
// whole when the owner stopped it, the hub is stopping, or the run's permissions were wrong
// (nothing more is started then). A part that failed otherwise doesn't stop the rest: they
// still run, and the report names what the failed one left uncovered. Callers hold h.mu.
func (h *Hub) partSettled(part *Audit, r *Run, pr *proc, why string) {
	if r.Outcome == "" {
		r.Outcome = "audit " + part.State
		r.Detail = fmt.Sprintf("part %s: %d of %d item(s) with a verdict, %d finding(s)", part.ID, len(part.Verdicts), len(part.Assigned), len(part.Findings))
		if why != "" {
			r.Detail = oneLine(why, 200)
		}
	}
	if len(r.Refusals) > 0 {
		defer func() { r.Detail += fmt.Sprintf("; %d tool call(s) refused (the auditor only reads)", len(r.Refusals)) }()
	}
	parent := h.st.audit(part.Parent)
	if parent == nil || parent.State != AuRunning {
		return
	}
	parent.gather()
	switch {
	case part.State == AuStopped:
		h.finishGlobalAudit(parent, AuStopped)
	case part.State == AuInterrupted:
		h.finishGlobalAudit(parent, AuInterrupted)
	case pr.notAuto != "" || pr.noMode:
		h.finishGlobalAudit(parent, AuFailed) // it wasn't read-only as asked: nothing more is started
	case h.stopped():
		parent.State = AuQueued // the next part waits until the owner turns the stop off (stop.go)
		h.st.log("", fmt.Sprintf("global audit %s waits before its next part: %s", parent.ID, stopWaitReason))
		h.changed()
	default:
		h.startNextPart(parent, h.model())
	}
}
