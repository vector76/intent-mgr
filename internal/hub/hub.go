// Package hub is the Intent Manager hub: the REST API, the runner that drives headless
// Claude Code workers, the record-keeping into the project's intent-kit record, and the UI.
package hub

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"intent-mgr/internal/cli"
)

// Config is how a hub runs.
type Config struct {
	Dir        string        // data folder: state.json, hub.json, runs/
	Addr       string        // listen address; loopback only
	MaxWorkers int           // runs at once
	Model      string        // default model for workers
	Claude     string        // the claude command
	Imgr       string        // the client binary workers get on their PATH
	RunTimeout time.Duration // a run longer than this is ended and its item held
	ForceGuard bool          // install the command guard even before it has rules (tests)
	QuotaPoll  time.Duration // how often the usage dashboard is asked (quota.go); 0 for the default
}

// Hub is one running hub.
type Hub struct {
	cfg           Config
	mu            sync.Mutex
	st            *State
	ownerToken    string
	url           string
	version       int64    // goes up on every change; open pages hear of it over /v1/events (events.go)
	boot          string   // this start of the hub, so a page's stream can tell the hub restarted
	events        eventHub // the open event streams (events.go)
	wake          chan struct{}
	procs         map[string]*proc // run ID -> live process
	wg            sync.WaitGroup
	quit          chan struct{}
	statePath     string
	guardSettings string        // the settings file that installs the command guard
	guardMissing  string        // why the guard isn't installed, when it isn't
	job           *runJob       // every run's process is in it, so runs end with the hub (W-VGT9)
	quota         quotaReading  // the usage dashboard's last answer (quota.go); kept in memory only
	quotaWake     chan struct{} // asks the dashboard again at once: the throttle's setting changed
}

type hubError struct {
	code int
	msg  string
}

func (e *hubError) Error() string { return e.msg }

func refuse(code int, format string, a ...any) error {
	return &hubError{code, fmt.Sprintf(format, a...)}
}

func notFound(what, id string) error { return refuse(http.StatusNotFound, "no %s %s", what, id) }

// New loads the hub's state from cfg.Dir. Workers that were running when the hub last
// stopped are marked interrupted, and their items held for the owner.
func New(cfg Config) (*Hub, error) {
	if cfg.MaxWorkers <= 0 {
		cfg.MaxWorkers = 2
	}
	if cfg.Model == "" {
		cfg.Model = "sonnet"
	}
	if cfg.Claude == "" {
		cfg.Claude = "claude"
	}
	if cfg.RunTimeout <= 0 {
		cfg.RunTimeout = 60 * time.Minute
	}
	if err := os.MkdirAll(dataPath(cfg.Dir, "runs"), 0o700); err != nil {
		return nil, err
	}
	h := &Hub{cfg: cfg, wake: make(chan struct{}, 1), quotaWake: make(chan struct{}, 1), procs: map[string]*proc{},
		quit: make(chan struct{}), statePath: dataPath(cfg.Dir, "state.json"), boot: newBootID()}
	st, err := loadState(h.statePath)
	if err != nil {
		return nil, err
	}
	h.st = st
	if h.job, err = newRunJob(); err != nil {
		return nil, err
	}
	for _, w := range st.Workers {
		// A worker whose item has ended has nothing left to do: its token goes, including
		// one left from a hub that kept it (R-G0KR).
		if it := st.item(w.Item); it != nil && it.Ended() {
			w.Token = ""
		}
		if w.State == WRunning {
			w.State = WInterrupted
			if it := st.item(w.Item); it != nil && it.Status == StRunning {
				it.Status, it.Waits = StHeld, nil
				it.HoldReason = "interrupted: the hub stopped while this item's worker was running. Reply to resume it."
				st.log(it.ID, "worker "+w.Name+" interrupted (the hub stopped)")
			}
		}
	}
	recoverAudits(st) // audits whose run died with the hub (audit.go)
	for _, r := range st.Runs {
		if r.EndedAt == "" {
			r.EndedAt, r.Outcome, r.Detail = now(), "interrupted", "the hub stopped during the run"
		}
	}
	for _, s := range st.Stewards {
		h.ensureChat(s) // a hub from before chats: each project's one chat becomes its first (chats.go)
		if s.State == "running" {
			// its turn died with the hub: left running, it would never take another turn, and
			// the chat couldn't be switched (chats.go)
			s.State = "idle"
			m := h.addChat(s.Project, "hub", "The steward's turn was cut off: the hub stopped during it. "+
				"If a message of yours still needs an answer, send it again.", "")
			for _, id := range s.Batch {
				if om := st.chat(id); om != nil && om.Reply == "" {
					om.Reply = m.ID
				}
			}
			s.Batch = nil
		}
	}
	// A global audit that was running when the hub stopped is interrupted now (recoverAudits):
	// its findings from the parts that ran still go to the steward (R-7RQ2).
	for _, a := range st.Audits {
		if a.Item == "" && len(a.Parts) > 0 && a.ended() {
			h.auditFollowups(a)
		}
	}
	h.ownerToken = token()
	if err := h.writeGuardSettings(); err != nil {
		return nil, err
	}
	return h, h.save()
}

// save writes the state; callers hold h.mu.
func (h *Hub) save() error { return saveState(h.statePath, h.st) }

// changed saves and tells the UI something changed; callers hold h.mu.
func (h *Hub) changed() {
	h.trackItemStates()
	if err := h.save(); err != nil {
		fmt.Fprintln(os.Stderr, "imgr serve: saving state:", err)
	}
	h.version++
	h.events.notify()
}

func (h *Hub) poke() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// Start listens and runs the scheduler. The returned URL is the hub's address.
func (h *Hub) Start() (*http.Server, error) {
	ln, err := net.Listen("tcp", h.cfg.Addr)
	if err != nil {
		return nil, err
	}
	h.url = "http://" + ln.Addr().String()
	srv := &http.Server{Handler: h.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	h.wg.Add(3)
	go h.scheduler()
	go h.quotaPoller()
	go func() { // entries a steward captured before the hub stopped mid-turn (R-B11Z)
		defer h.wg.Done()
		h.mu.Lock()
		var names []string
		for _, s := range h.st.Stewards {
			if len(s.Waiting) > 0 {
				names = append(names, s.Name)
			}
		}
		h.mu.Unlock()
		for _, n := range names {
			h.commitWaitingEntries(n)
		}
		h.resumeCodeNotes() // code notes the hub stopped before committing (codenote.go, R-9JK7)
	}()
	return srv, nil
}

// URL is where the hub listens.
func (h *Hub) URL() string { return h.url }

// OwnerToken is the owner's bearer token for this hub process. It is kept in memory only.
func (h *Hub) OwnerToken() string { return h.ownerToken }

// OwnerLink is the link that gives a browser the owner's cookie (web.go).
func OwnerLink(hubURL, tok string) string {
	return strings.TrimRight(hubURL, "/") + "/?key=" + url.QueryEscape(tok)
}

// Stop ends the scheduler and kills live runs; their workers count as interrupted next time.
// Closing the job last ends anything a run started that is still going.
func (h *Hub) Stop() {
	close(h.quit)
	h.mu.Lock()
	for _, p := range h.procs {
		p.kill()
	}
	h.mu.Unlock()
	h.wg.Wait()
	h.job.close()
}

// ServeMain is `imgr serve`.
func ServeMain(args []string) int {
	fs := flag.NewFlagSet("imgr serve", flag.ContinueOnError)
	port := fs.Int("port", 7420, "port on 127.0.0.1")
	maxw := fs.Int("max-workers", 2, "how many workers may run at once")
	model := fs.String("model", "sonnet", "default model for workers (must support auto mode)")
	timeout := fs.Duration("run-timeout", 60*time.Minute, "a run longer than this is ended and its item held")
	claude := fs.String("claude", envOr("IMGR_CLAUDE", "claude"), "the claude command")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "imgr serve:", err)
		return 1
	}
	h, err := New(Config{Dir: cli.DataDir(), Addr: fmt.Sprintf("127.0.0.1:%d", *port), MaxWorkers: *maxw,
		Model: *model, Claude: *claude, Imgr: exe, RunTimeout: *timeout})
	if err != nil {
		fmt.Fprintln(os.Stderr, "imgr serve:", err)
		return 1
	}
	srv, err := h.Start()
	if err != nil {
		fmt.Fprintln(os.Stderr, "imgr serve:", err)
		return 1
	}
	// The owner's token goes to the console only, never to a file, so an agent on this
	// machine can't read it and act as the owner (R-G1CD). hub.json only says where the hub is.
	fmt.Printf("Intent Manager hub at %s (data in %s). Stop with Ctrl+C.\n", h.URL(), cli.DataDir())
	fmt.Printf("Open this link to act as the owner in the browser:\n  %s\n", OwnerLink(h.URL(), h.OwnerToken()))
	fmt.Printf("Owner token for imgr commands (give it with --token, or set IMGR_OWNER_TOKEN):\n  %s\n", h.OwnerToken())
	fmt.Println("Both are new each time the hub starts, and written to no file.")
	info := cli.HubInfo{URL: h.URL(), PID: os.Getpid()}
	data, _ := json.MarshalIndent(info, "", " ")
	infoPath := filepath.Join(cli.DataDir(), "hub.json")
	if err := os.WriteFile(infoPath, data, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "imgr serve:", err)
		return 1
	}
	// Ctrl+C is os.Interrupt; closing the console window (or logging off, or shutting down)
	// is SIGTERM in Go on Windows, and the runtime holds the process open while this runs,
	// for about five seconds, so the two stop the same orderly way. However else the hub
	// ends, its job object ends its runs (job_windows.go).
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	fmt.Println("stopping: running workers will show as interrupted")
	_ = srv.Close()
	h.Stop()
	_ = os.Remove(infoPath)
	return 0
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// ======================================================================================
// Owner operations. Each takes the lock itself; the API and the UI both call these.
// ======================================================================================

func (h *Hub) AddProject(path, name string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", refuse(400, "bad path: %v", err)
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return "", refuse(400, "%s is not a folder", abs)
	}
	if name == "" {
		name = filepath.Base(abs)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, p := range h.st.Projects {
		if strings.EqualFold(p.Name, name) {
			return "", refuse(409, "a project named %s already exists (%s)", name, p.Path)
		}
		if strings.EqualFold(p.Path, abs) {
			return "", refuse(409, "%s is already the project %s", abs, p.Name)
		}
	}
	p := &Project{ID: h.st.next("P"), Name: name, Path: abs, AddedAt: now()}
	h.st.Projects = append(h.st.Projects, p)
	h.changed()
	kit := ""
	switch {
	case !hasKit(abs):
		kit += "\nNote: it has no intent-kit, so the owner's words will be kept only in the hub; there is no intent log to capture them in. " +
			"Its steward can set it up from the chat, and offers to do so on its first turn."
	case separateKit(abs):
		kit += "\nIt has a separate intent-kit, a repository of its own: the record is committed there, and the code repository's commits " +
			"get plain messages, with no identifiers or Session lines."
	}
	return fmt.Sprintf("Project %s added: %s%s", name, abs, kit), nil
}

// NewItem is a work item to add. Only the steward's proposal (ProposeItem) adds one, never
// approved (R-5NJS); Approve is for tests that need an approved item.
type NewItem struct {
	Project, Title, Goal, Checks, Model string
	Cites                               []string
	Prereqs                             []string // work items it waits for (prereq.go, R-HFT2)
	Approve                             bool
}

func (h *Hub) AddItem(n NewItem) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.st.project(n.Project)
	if p == nil {
		return "", refuse(404, "no project %s (add one with imgr add-project)", n.Project)
	}
	if strings.TrimSpace(n.Title) == "" || strings.TrimSpace(n.Goal) == "" {
		return "", refuse(400, "a work item needs a title and a goal")
	}
	if n.Approve && strings.TrimSpace(n.Checks) == "" {
		return "", refuse(400, "there are no acceptance checks to approve; give --checks or --checks-file")
	}
	it := &Item{ID: randomID("W", func(id string) bool { return h.st.item(id) != nil }), Project: p.ID,
		Title: strings.TrimSpace(n.Title), Goal: n.Goal, Checks: n.Checks, Model: n.Model, Cites: n.Cites,
		Status: StProposed, CreatedAt: now()}
	if _, err := h.setPrereqs(it, n.Prereqs); err != nil {
		return "", err
	}
	h.st.Items = append(h.st.Items, it)
	h.st.log(it.ID, "added")
	msg := fmt.Sprintf("Work item %s added to %s: %s", it.ID, p.Name, it.Title)
	if len(it.Prereqs) > 0 {
		h.st.log(it.ID, "prerequisites: "+strings.Join(it.Prereqs, ", "))
		msg += "\nPrerequisites: " + h.prereqsListText(it.Prereqs)
	}
	if n.Approve {
		it.Status, it.ApprovedAt = StReady, now()
		h.st.log(it.ID, "acceptance checks approved")
		if h.holdForPrereqs(it) {
			msg += "\nIts acceptance checks are approved; it " + h.startWaitText(it) + ", and starts on its own when nothing holds it back."
		} else {
			msg += "\nIts acceptance checks are approved; a worker starts when a slot is free."
		}
		h.poke()
	} else {
		msg += "\nApprove its acceptance checks with: imgr approve " + it.ID
	}
	h.changed()
	return msg, nil
}

func (h *Hub) Approve(id string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	it := h.st.item(id)
	if it == nil {
		return "", notFound("work item", id)
	}
	if it.Status != StProposed {
		return "", refuse(409, "%s is %s, not waiting for approval", it.ID, it.Status)
	}
	if strings.TrimSpace(it.Checks) == "" {
		return "", refuse(409, "%s has no acceptance checks to approve", it.ID)
	}
	it.Status, it.ApprovedAt = StReady, now()
	h.st.log(it.ID, "acceptance checks approved")
	h.changed()
	if h.holdForPrereqs(it) {
		return fmt.Sprintf("%s approved; it is waiting to start: it %s. It starts on its own when nothing holds it back.", it.ID, h.startWaitText(it)), nil
	}
	// Starting the worker takes the hub's lock for a while (its packet, git, the process), and the
	// page the owner's click comes back to needs that lock. So the start waits until the answer
	// and that page are out (R-4M8D, W-0SBP).
	time.AfterFunc(approveStartDelay, h.poke)
	return fmt.Sprintf("%s approved; a worker starts when a slot is free.", it.ID), nil
}

// approveStartDelay is how long after an approval the scheduler is woken to start its worker.
const approveStartDelay = 750 * time.Millisecond

// SetItemModel changes the model a work item's runs use from the next run on (R-53Y1);
// "default" goes back to the hub's.
func (h *Hub) SetItemModel(id, model string) (string, error) {
	model = strings.TrimSpace(model)
	if model == "" || strings.ContainsAny(model, " \t\r\n\"'") {
		return "", refuse(400, "%q isn't a model name", model)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	it := h.st.item(id)
	if it == nil {
		return "", notFound("work item", id)
	}
	if it.Ended() {
		return "", refuse(409, "%s is %s; its model no longer matters", it.ID, it.Status)
	}
	if model == "default" {
		model = ""
	}
	it.Model = model
	shown := model
	if shown == "" {
		shown = "the hub's (" + h.model() + ")"
	}
	h.st.log(it.ID, "model set to "+shown)
	h.changed()
	return fmt.Sprintf("%s's runs use %s from the next run on.", it.ID, shown), nil
}

func (h *Hub) StopItem(id string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	it := h.st.item(id)
	if it == nil {
		return "", notFound("work item", id)
	}
	if it.Ended() {
		return "", refuse(409, "%s has already ended (%s)", it.ID, it.Status)
	}
	if it.Status == StProposed {
		// It never started: stopping it drops it (R-YHG0); the steward hears, since it may
		// have proposed it.
		h.dropItem(it, "dropped by the owner")
		h.notifySteward(it.Project, fmt.Sprintf("The owner dropped work item %s (%s) before approving its checks. No worker starts for it.", it.ID, it.Title), true)
		return fmt.Sprintf("%s dropped. No worker starts for it.", it.ID), nil
	}
	for _, p := range h.procs {
		if p.item == it.ID {
			p.stopped = true
			p.kill()
		}
	}
	if a := h.st.audit(it.Audit); a != nil && a.State == AuQueued {
		a.State, a.EndedAt = AuStopped, now() // its audit never started
	}
	h.endItem(it, StStopped)
	h.st.log(it.ID, "stopped by the owner")
	h.changed()
	return fmt.Sprintf("%s stopped.", it.ID), nil
}

// endItem closes an item and its worker; callers hold h.mu.
func (h *Hub) endItem(it *Item, status string) {
	it.Status, it.EndedAt, it.Pending, it.HoldReason = status, now(), "", ""
	if w := h.st.worker(it.Worker); w != nil && w.State != WEnded {
		w.State, w.EndedAt = WEnded, now()
		h.releaseAll(w.Name)
	}
	for _, w := range h.st.Workers {
		if w.Item == it.ID {
			w.Token = "" // the hub no longer accepts it, nor an earlier attempt's (R-G0KR)
		}
	}
	it.Waits = nil
	it.Expected, it.StartWaits, it.NeedsHold = nil, nil, "" // dropped when it ends, like reservations (R-TSNS)
	h.wakeWaiters()
}

func (h *Hub) releaseAll(holder string) int {
	kept := h.st.Reservations[:0]
	n := 0
	for _, r := range h.st.Reservations {
		if r.Holder == holder {
			n++
			continue
		}
		kept = append(kept, r)
	}
	h.st.Reservations = kept
	return n
}

func (h *Hub) ReleaseWorker(name string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	w := h.st.worker(name)
	if w == nil {
		return "", notFound("worker", name)
	}
	n := h.releaseAll(name)
	// Its item's expected files go too, or a wait for one would still not end (expect.go).
	// The worker adds again, with imgr expect, any file it still needs.
	msg := fmt.Sprintf("Released %d reservation(s) held by %s.", n, name)
	if it := h.st.item(w.Item); it != nil && !it.Ended() && len(it.Expected) > 0 {
		msg += fmt.Sprintf(" Dropped %d expected file(s) of %s.", len(it.Expected), it.ID)
		it.Expected = nil
		h.st.log(it.ID, "the owner released "+name+"'s files and expected files")
	}
	h.wakeWaiters()
	h.changed()
	return msg, nil
}

func (h *Hub) Confirm(id string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	d := h.st.decision(id)
	if d == nil {
		return "", notFound("decision", id)
	}
	if d.Status != "unconfirmed" {
		return "", refuse(409, "%s is already %s", d.ID, d.Status)
	}
	d.Status, d.DecidedAt = "confirmed", now()
	h.st.log(d.Item, d.ID+" confirmed by the owner")
	h.changed()
	return d.ID + " confirmed.", nil
}

// ======================================================================================
// Views, as plain text for the command line.
// ======================================================================================

func (h *Hub) ProjectsText() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.st.Projects) == 0 {
		return "No projects yet. Add one with: imgr add-project PATH"
	}
	var b strings.Builder
	for _, p := range h.st.Projects {
		kit := kitLayout(p.Path)
		commit := "commit per item on"
		if !commitPerItem(p) {
			commit = "commit per item off"
		}
		fmt.Fprintf(&b, "%s  %s  (%s; %s)\n", p.Name, p.Path, kit, commit)
	}
	return strings.TrimRight(b.String(), "\n")
}

// ItemsText lists work items: all of them, or one project's, archived ones left out.
func (h *Hub) ItemsText(project string) string { return h.ItemsListText(project, false) }

// ItemsListText lists work items; archived ones (R-QQZ1) only when archived is true, and
// then marked as archived.
func (h *Hub) ItemsListText(project string, archived bool) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.st.Items) == 0 {
		return "No work items yet. The steward proposes them: talk to it in the chat, or with imgr chat --project NAME TEXT."
	}
	var b strings.Builder
	hidden, ofHidden := 0, 0
	for _, it := range h.st.Items {
		if project != "" && it.Project != project {
			continue
		}
		// A hidden project's ended items (R-70NW); the steward's list of its own project keeps them.
		if project == "" && h.itemHidden(it) {
			ofHidden++
			continue
		}
		if it.ArchivedAt != "" && !archived {
			hidden++
			continue
		}
		extra := ""
		if it.ArchivedAt != "" {
			extra = "  (archived)"
		}
		if it.Worker != "" {
			extra += "  worker " + it.Worker
		}
		if n := h.unconfirmed(it.ID); n > 0 {
			extra += fmt.Sprintf("  %d unconfirmed decision(s)", n)
		}
		if w := h.waitSummary(it); w != "" {
			extra += "\n    " + w
		}
		if it.Status == StWaiting {
			extra += "\n    " + h.startWaitText(it)
		}
		// Held back by the stop or the quota throttle: said here, not in the inbox (R-R7KW).
		if w := h.stopWaitText(it); w != "" {
			extra += "\n    waits to start: " + w
		}
		if w := h.quotaWaitText(it); w != "" {
			extra += "\n    waits to start: " + w
		}
		fmt.Fprintf(&b, "%s  %-8s  %s%s\n", it.ID, statusLabel(it.Status), it.Title, extra)
	}
	b.WriteString(h.deadlocksText())
	if hidden > 0 {
		fmt.Fprintf(&b, "%d archived item(s) not shown; imgr items --archived lists them.\n", hidden)
	}
	if ofHidden > 0 {
		fmt.Fprintf(&b, "%d ended item(s) of hidden projects not shown; imgr project-settings NAME --visibility show lists them again.\n", ofHidden)
	}
	return strings.TrimRight(b.String(), "\n")
}

func (h *Hub) unconfirmed(item string) int {
	n := 0
	for _, d := range h.st.Decisions {
		if d.Item == item && d.Status == "unconfirmed" {
			n++
		}
	}
	return n
}

func (h *Hub) ItemText(id string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	it := h.st.item(id)
	if it == nil {
		return "", notFound("work item", id)
	}
	var b strings.Builder
	p := h.st.project(it.Project)
	fmt.Fprintf(&b, "%s: %s\nProject: %s\nStatus: %s\n", it.ID, it.Title, p.Name, statusLabel(it.Status))
	if w := h.stopWaitText(it); w != "" {
		fmt.Fprintf(&b, "Waiting to start: %s. %s\n", w, stopWaitNote)
	}
	if w := h.quotaWaitText(it); w != "" {
		fmt.Fprintf(&b, "Waiting to start: %s. %s\n", w, quotaWaitNote)
	}
	if it.ArchivedAt != "" {
		fmt.Fprintf(&b, "Archived %s; it is left out of the lists (imgr unarchive %s lists it again).\n", it.ArchivedAt, it.ID)
	}
	if it.ProposedBy != "" {
		fmt.Fprintf(&b, "Proposed by the %s.\n", it.ProposedBy)
	}
	for _, f := range it.Flags {
		fmt.Fprintf(&b, "Flagged by the steward: %s\n", f)
	}
	if it.Model != "" {
		fmt.Fprintf(&b, "Model: %s\n", it.Model)
	}
	if it.HoldReason != "" {
		fmt.Fprintf(&b, "Held because: %s\n", it.HoldReason)
	}
	// Every work item has it, a commit task too (R-QVRA).
	fmt.Fprintf(&b, "Automatic continue: %s\n", autoContinueText(it))
	b.WriteString(h.waitText(it))
	b.WriteString(h.prereqItemText(it))
	b.WriteString(h.filesText(it))
	if len(it.Cites) > 0 {
		fmt.Fprintf(&b, "Cites: %s\n", strings.Join(it.Cites, ", "))
	}
	fmt.Fprintf(&b, "\nGoal:\n%s\n\nAcceptance checks", indent(it.Goal))
	if it.ApprovedAt != "" {
		b.WriteString(" (approved " + it.ApprovedAt + ")")
	}
	fmt.Fprintf(&b, ":\n%s\n", indent(orNone(it.Checks)))
	if it.FirstReport != "" {
		fmt.Fprintf(&b, "\nReport before the review (%s):\n%s\n", it.FirstReportStatus, indent(it.FirstReport))
	}
	switch {
	case it.ReviewRun != "":
		fmt.Fprintf(&b, "\nReview turn sent in %s.\n", it.ReviewRun)
	case it.ReviewDue:
		b.WriteString("\nThe review turn goes to the worker when a slot is free.\n")
	}
	if rep := it.ShownReport(); rep != "" {
		label := "Report"
		if it.FirstReport != "" {
			label = "Report after the review"
		}
		fmt.Fprintf(&b, "\n%s (%s):\n%s\n", label, it.ShownStatus(), indent(rep))
	}
	b.WriteString(h.auditText(it))
	if c := h.commitText(it); c != "" {
		b.WriteString("\n" + c)
	}
	if rep := it.CommitTurnReport(); rep != "" {
		fmt.Fprintf(&b, "Report after the commit turn:\n%s\n", indent(rep))
	}
	for _, q := range h.st.Questions {
		if q.Item == it.ID {
			fmt.Fprintf(&b, "\n%s asked by %s: %s\n", q.ID, q.Worker, oneLine(q.Text, 300))
			if q.Restated != "" {
				fmt.Fprintf(&b, "  the steward's restatement: %s\n", oneLine(q.Restated, 300))
			}
			if q.MergedInto != "" {
				fmt.Fprintf(&b, "  merged into %s; its answer comes here too\n", q.MergedInto)
			}
			switch {
			case q.Answer != "":
				fmt.Fprintf(&b, "  answered: %s\n", oneLine(q.Answer, 300))
			default:
				b.WriteString("  open\n")
			}
		}
	}
	for _, d := range h.st.Decisions {
		if d.Item == it.ID {
			fmt.Fprintf(&b, "\n%s (%s): %s\n", d.ID, d.Status, oneLine(d.Text, 300))
		}
	}
	for _, n := range h.st.Notes {
		if n.Item == it.ID {
			fmt.Fprintf(&b, "\n%s: %s\n", n.ID, oneLine(n.Text, 300))
		}
	}
	for _, f := range h.st.Followups {
		if f.Item == it.ID {
			fmt.Fprintf(&b, "\n%s proposed follow-up: %s", f.ID, f.Title)
			if f.Status != "" {
				fmt.Fprintf(&b, " (%s)", f.Status)
			}
			b.WriteString("\n")
		}
	}
	runs := h.runsOf(it.ID)
	if len(runs) > 0 {
		b.WriteString("\nRuns:\n")
		for _, r := range runs {
			fmt.Fprintf(&b, "  %s  %s  %s  %s %s\n", r.ID, r.Worker, r.Kind, r.Outcome, oneLine(r.Detail, 120))
		}
	}
	first := true
	for _, e := range h.st.History {
		if e.Item == it.ID {
			if first {
				b.WriteString("\nHistory:\n")
				first = false
			}
			fmt.Fprintf(&b, "  %s  %s\n", e.At, e.Text)
		}
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (h *Hub) runsOf(item string) []*Run {
	var out []*Run
	for _, r := range h.st.Runs {
		if r.Item == item {
			out = append(out, r)
		}
	}
	return out
}

func (h *Hub) InboxText() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var b strings.Builder
	for _, q := range h.st.Questions {
		if !q.Open() {
			continue
		}
		it := h.st.item(q.Item)
		if it == nil || it.Ended() {
			continue
		}
		fmt.Fprintf(&b, "%s from %s on %s (%s), asked %s:\n", q.ID, q.Worker, it.ID, it.Title, q.AskedAt)
		if q.Restated != "" {
			fmt.Fprintf(&b, "  The steward's restatement:\n%s\n  The worker's words:\n", indent(indent(q.Restated)))
		}
		fmt.Fprintf(&b, "%s\n", indent(q.Text))
		for _, x := range h.st.Questions {
			if x.MergedInto == q.ID && x.Waiting() {
				fmt.Fprintf(&b, "  Also asked as %s by %s on %s; one answer reaches both.\n", x.ID, x.Worker, x.Item)
			}
		}
		if q.Recommendation != "" {
			fmt.Fprintf(&b, "  Recommends: %s\n", q.Recommendation)
		}
		fmt.Fprintf(&b, "  Answer with: imgr answer %s --file PATH\n\n", q.ID)
	}
	for _, it := range h.st.Items {
		if it.Status == StHeld {
			fmt.Fprintf(&b, "%s (%s) is held: %s\n  Let it go on with words: imgr reply %s TEXT   or with none: imgr continue %s   or stop it: imgr stop %s\n\n",
				it.ID, it.Title, it.HoldReason, it.ID, it.ID, it.ID)
		}
		if it.Status == StProposed {
			fmt.Fprintf(&b, "%s (%s) waits for its acceptance checks to be approved: imgr approve %s\n\n", it.ID, it.Title, it.ID)
		}
		// Waiting to start only when what it waits for won't end without the owner (R-R7KW):
		// one waiting on work still on its way, or held back by the stop or the quota
		// throttle, is on the work list (imgr items) alone. Deadlocks and blocked items
		// follow, from waitInboxText.
		if it.Status == StWaiting && h.deadlockOf(it.ID) == nil && !h.needsOwnerWait(it) {
			if s := h.prereqStuckText(it); s != "" {
				fmt.Fprintf(&b, "%s (%s) is blocked waiting to start: %s.\n  Remove the prerequisite with: imgr prereqs %s --remove %s   or stop the item: imgr stop %s\n\n",
					it.ID, it.Title, s, it.ID, strings.Join(h.prereqsStuck(it), ","), it.ID)
			} else if s := h.startStuckText(it); s != "" {
				fmt.Fprintf(&b, "%s (%s) is blocked waiting to start: %s.\n  Act on the item holding the files, release them, or stop the item: imgr stop %s\n\n",
					it.ID, it.Title, s, it.ID)
			}
		}
	}
	if v := h.quotaView(); v.Unavailable != "" {
		fmt.Fprintf(&b, "The quota-pace throttle is on, but the usage dashboard isn't available (%s), so nothing is held back.\n\n", v.Unavailable)
	}
	b.WriteString(h.waitInboxText())
	if n := 0; true {
		for _, d := range h.st.Decisions {
			if d.Status == "unconfirmed" {
				n++
			}
		}
		if n > 0 {
			fmt.Fprintf(&b, "%d decision(s) made on your behalf wait to be confirmed: imgr digest\n", n)
		}
	}
	if b.Len() == 0 {
		return "Nothing waits for you."
	}
	return strings.TrimRight(b.String(), "\n")
}

func (h *Hub) DigestText() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var b strings.Builder
	for _, d := range h.st.Decisions {
		if d.Status != "unconfirmed" {
			continue
		}
		title := ""
		if it := h.st.item(d.Item); it != nil {
			title = it.Title
		}
		fmt.Fprintf(&b, "%s by %s on %s (%s), %s:\n%s\n  imgr confirm %s   or   imgr overturn %s TEXT\n\n", d.ID, d.Worker, d.Item, title, d.At, indent(d.Text), d.ID, d.ID)
	}
	if b.Len() == 0 {
		b.WriteString("No decisions wait to be confirmed.\n\n")
	}
	// The automatic continues the hub used on the owner's behalf (R-QVRA), for items not
	// archived. Nothing waits on them, so they are listed apart from the decisions.
	first := true
	for _, it := range h.st.Items {
		if it.AutoContinue == nil || it.ArchivedAt != "" {
			continue
		}
		if first {
			b.WriteString("Continued automatically after a refusal by auto mode (each item's one automatic continue; nothing was recorded as intent):\n")
			first = false
		}
		fmt.Fprintf(&b, "  %s (%s), %s in %s: %s\n", it.ID, it.Title, it.AutoContinue.At, it.AutoContinue.Run, refusalsText(it.AutoContinue.Refusals))
	}
	return strings.TrimRight(b.String(), "\n")
}

// autoContinueText says whether the item's one automatic continue (R-QVRA) is used, and on what.
func autoContinueText(it *Item) string {
	a := it.AutoContinue
	if a == nil {
		return "unused; the first run held only because auto mode refused a tool call goes on without you"
	}
	return fmt.Sprintf("used %s, in %s, past %s; the next refusal holds the item for you", a.At, a.Run, refusalsText(a.Refusals))
}

func (h *Hub) RunText(id string) (string, error) {
	h.mu.Lock()
	r := h.st.run(id)
	if r == nil {
		h.mu.Unlock()
		return "", notFound("run", id)
	}
	rc := *r
	h.mu.Unlock()
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s of worker %s on %s, model %s\nStarted %s", rc.ID, rc.Kind, rc.Worker, rc.Item, rc.Model, rc.StartedAt)
	if rc.EndedAt != "" {
		fmt.Fprintf(&b, ", ended %s", rc.EndedAt)
	}
	fmt.Fprintf(&b, "\nOutcome: %s %s\n", orNone(rc.Outcome), rc.Detail)
	if rc.PermissionMode != "" {
		fmt.Fprintf(&b, "Permission mode: %s (Claude Code %s)\n", rc.PermissionMode, rc.Version)
	}
	for _, f := range rc.Refusals {
		fmt.Fprintf(&b, "Refused (%s): %s %s\n", f.Kind, f.Tool, oneLine(f.Input, 200))
	}
	if rc.RecordSweep != "" {
		fmt.Fprintf(&b, "Record: %s\n", rc.RecordSweep)
	}
	b.WriteString("\n")
	for _, l := range readRunLog(dataPath(h.cfg.Dir, "runs", rc.Log)) {
		b.WriteString(l.Kind + ": " + oneLine(l.Text, 400) + "\n")
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (h *Hub) ReservationsText() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	// Reserved files, and the files unended items expect (R-TSNS), marked apart.
	type line struct{ key, kind, text string }
	var ls []line
	for _, r := range h.st.Reservations {
		ls = append(ls, line{r.Key, "reserved", fmt.Sprintf("%s  reserved  held by %s%s since %s%s", r.Path, r.Holder, workingOn(r.Item), r.At, reasonText(r.Reason))})
	}
	for _, it := range h.st.Items {
		if it.Ended() {
			continue
		}
		// An item waiting to start claims nothing (I-F97Q): its files block no item that has started.
		note := ""
		if it.waitsToStart() {
			note = "; not blocking any started item until it starts"
		}
		for _, e := range it.Expected {
			ls = append(ls, line{e.Key, "expected", fmt.Sprintf("%s  expected  by %s (%s, worker %s) since %s%s", e.Path, it.ID, statusLabel(it.Status), it.Worker, e.At, note)})
		}
	}
	if len(ls) == 0 {
		return "No files are reserved or expected."
	}
	sort.SliceStable(ls, func(i, j int) bool {
		if ls[i].key != ls[j].key {
			return ls[i].key < ls[j].key
		}
		return ls[i].kind > ls[j].kind // reserved before expected
	})
	var b strings.Builder
	for _, l := range ls {
		b.WriteString(l.text + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func workingOn(item string) string {
	if item == "" {
		return ""
	}
	return ", working on " + item + ","
}

func reasonText(r string) string {
	if r == "" {
		return ""
	}
	return " (" + r + ")"
}

func indent(s string) string {
	return "  " + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n  ")
}

func orNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(none)"
	}
	return s
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > max {
		return string([]rune(s)[:max]) + "..."
	}
	return s
}

var errNoKit = errors.New("the project has no intent-kit")
