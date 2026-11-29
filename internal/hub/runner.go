package hub

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The runner: it starts headless `claude -p` runs with stream-json, checks auto mode at
// the start of each, records refusals as blocks, and decides each run's outcome from what
// the worker told the hub. It never retries a run on its own.

// workerArgs are the permission settings every run gets: auto mode, Git Bash only (the
// PowerShell tool altered text passed as arguments, E-GNFJ), and the client allowed by
// a rule so auto mode never judges it.
var workerArgs = []string{"--permission-mode", "auto", "--disallowedTools", "PowerShell", "--allowedTools", "Bash(imgr *)"}

type proc struct {
	cmd     *exec.Cmd
	item    string
	once    sync.Once
	stopped bool // the owner stopped the item
	// commitTurn: the run carries a work item's commit turn (R-BBA1); it starts without a
	// free worker slot and takes none, so it never keeps another item waiting.
	commitTurn bool
	timeout    atomic.Bool
	mode       string // the permission mode the run must report: auto, or dontAsk for an audit (audit.go)
	notAuto    string // the permission mode the run reported, when it wasn't the one it must
	noMode     bool   // the run used a tool, or started, without reporting its permission mode
	// job holds the run's process and everything it starts (job_windows.go, job_other.go);
	// when the run ends the hub ends what is still in it (R-8KPS).
	job *procJob
}

// kill ends the run: everything in its job, the run's own process with it.
func (p *proc) kill() {
	p.once.Do(func() {
		if p.cmd.Process == nil {
			return
		}
		if p.job != nil {
			p.job.end()
		} else if runtime.GOOS == "windows" {
			_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(p.cmd.Process.Pid)).Run()
		}
		_ = p.cmd.Process.Kill()
	})
}

func (h *Hub) scheduler() {
	defer h.wg.Done()
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	var lastPurge time.Time
	for {
		h.schedule()
		if time.Since(lastPurge) > time.Hour {
			lastPurge = time.Now()
			h.purgeEnded(time.Now())
		}
		select {
		case <-h.quit:
			return
		case <-h.wake:
		case <-tick.C:
		}
	}
}

// schedule starts runs for ready items while slots are free. While the hub is stopped (stop.go,
// R-99RZ), none starts, nor a queued global audit: only the stewards' turns. While the quota-pace throttle
// holds runs back (quota.go), only the runs it lets through start (quotaPasses: commits, and
// resumes with the owner's answer or reply); the stewards' turns start all the same.
// A work item's commit turn starts even when every slot is taken (R-BBA1): the limit
// holds back every other run, ready items behind it included.
func (h *Hub) schedule() {
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-h.quit:
		return
	default:
	}
	if h.stopped() {
		h.scheduleStewards()
		return
	}
	h.startQueuedAudits()
	held := h.quotaHolds()
	for _, it := range h.st.Items {
		if it.Status != StReady || held && !quotaPasses(it) {
			continue
		}
		if h.holdForPrereqs(it) { // never starts before its prerequisites are committed (prereq.go)
			h.changed()
			continue
		}
		if !h.commitTurnReady(it) && h.workerRuns() >= h.maxWorkers() {
			continue
		}
		if err := launchRun(h, it); err != nil {
			it.Status, it.HoldReason = StHeld, "the run could not start: "+err.Error()
			h.st.log(it.ID, "run could not start: "+err.Error())
			h.changed()
		}
	}
	h.scheduleStewards()
}

// launchRun is how the scheduler starts a run; tests replace it to stand in for claude.
var launchRun = (*Hub).launch

// commitTurnReady says whether starting the ready item would send its commit turn to its
// worker (a resume, as launch makes it). That run doesn't wait for a worker slot (R-BBA1);
// the hand-started commit task, a fresh start, does. Callers hold h.mu.
func (h *Hub) commitTurnReady(it *Item) bool {
	if !it.CommitDue || it.isCommitTask() || it.Pending == "" {
		return false
	}
	w := h.st.worker(it.Worker)
	return w != nil && w.State != WEnded
}

// workerRuns counts the live runs that hold a worker slot: not stewards' turns, nor work
// items' commit turns (R-BBA1). Callers hold h.mu.
func (h *Hub) workerRuns() int {
	n := 0
	for _, p := range h.procs {
		if p.item != "" && !p.commitTurn {
			n++
		}
	}
	return n
}

// launch starts a run for a ready item: a resume of its worker's session when a message
// is pending, otherwise a fresh worker with the goal packet. Callers hold h.mu.
func (h *Hub) launch(it *Item) error {
	if it.AuditDue { // the item's audit, a run of its own in a fresh session (audit.go, R-H0WT)
		return h.launchItemAudit(it)
	}
	p := h.st.project(it.Project)
	model := it.Model
	if model == "" {
		model = h.model()
	}
	// The same test the scheduler used to let it start without a free slot (R-BBA1).
	commitTurn := h.commitTurnReady(it)
	w := h.st.worker(it.Worker)
	kind, message := "resume", it.Pending
	if w == nil || w.State == WEnded || it.Pending == "" {
		if w != nil && w.State != WEnded {
			w.State, w.EndedAt = WEnded, now()
			h.releaseAll(w.Name)
			h.wakeWaiters()
		}
		w = &Worker{Name: workerName(func(n string) bool { return h.st.worker(n) != nil }), Item: it.ID,
			Token: token(), SessionID: uuid(), CreatedAt: now()}
		h.st.Workers = append(h.st.Workers, w)
		it.Worker = w.Name
		kind, message = "start", Packet(p, it, w.Name, h.priorsOf(it)...)
		if it.isCommitTask() {
			message = h.commitTaskPacket(p, it, w)
			it.CommitBase = gitHead(p.Path)
		}
	}
	run := &Run{ID: h.st.next("run"), Worker: w.Name, Item: it.ID, Project: p.ID, Kind: kind, Model: model, StartedAt: now()}
	pr, err := h.startProcess(p, run, w.SessionID, kind == "resume", h.agentEnv(w.Token, w.Name, "worker"), message, nil, it.ID, h.settle)
	if err != nil {
		return err
	}
	pr.commitTurn = commitTurn // set while h.mu is held, before anything counts the slots
	w.State, w.Runs = WRunning, w.Runs+1
	it.Status, it.Pending, it.HoldReason, it.AnswerDue = StRunning, "", "", false
	it.ReportStatus, it.Report = "", ""
	h.st.log(it.ID, fmt.Sprintf("%s: %s of worker %s (%s)", run.ID, kind, w.Name, model))
	// A review turn queued before the hub's line was added holds the owner's prompt alone.
	if it.ReviewDue && kind == "resume" && (message == ReviewTurn || message == ReviewPrompt) {
		it.ReviewDue, it.ReviewRun = false, run.ID
		h.st.log(it.ID, run.ID+": review turn sent (the owner's prompt, I-25ZF, then the hub's line asking for a new report)")
	}
	if it.AuditFixDue && kind == "resume" {
		it.AuditFixDue, it.AuditFixRun = false, run.ID
		h.st.log(it.ID, run.ID+": fix turn sent, with audit "+it.Audit+"'s findings about the item")
	}
	if it.CommitDue && kind == "resume" {
		it.CommitDue, it.CommitRun = false, run.ID
		h.st.log(it.ID, run.ID+": commit turn sent")
	}
	h.changed()
	return nil
}

// outputGrace is how long the hub goes on reading a run's output after the run's own process
// has ended, before it takes the output as finished: anything a process wrote before it ended
// is read by then, and a server the steward left running can't hold the turn open.
var outputGrace = 5 * time.Second

// finishFunc settles a run once its process has ended. Callers hold h.mu.
type finishFunc func(r *Run, pr *proc, gotResult bool, errTail []string)

// startProcess starts one headless claude run in the project folder and supervises it;
// finish is called when it ends. Callers hold h.mu.
// images are content blocks sent after the message's text (a steward's turn carries the
// owner's images this way); nil for none.
func (h *Hub) startProcess(p *Project, run *Run, session string, resume bool, env []string, message string, images []map[string]any, item string, finish finishFunc) (*proc, error) {
	guard, err := h.guardArgs()
	if err != nil {
		return nil, err
	}
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--input-format", "stream-json", "--model", run.Model}
	mode := "auto"
	if run.Kind == "audit" { // read-only (audit.go)
		args, mode = append(args, auditArgs...), auditMode
	} else {
		args = append(args, workerArgs...)
	}
	args = append(args, guard...)
	if resume {
		args = append(args, "--resume", session)
	} else {
		args = append(args, "--session-id", session)
	}
	run.Log = run.ID + ".jsonl"
	logf, err := os.Create(dataPath(h.cfg.Dir, "runs", run.Log))
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(h.cfg.Claude, args...)
	cmd.Dir = p.Path
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		logf.Close()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		logf.Close()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		logf.Close()
		return nil, err
	}
	if h.job != nil {
		h.job.prepare(cmd) // starts suspended until it is in the hub's job
	}
	if err := cmd.Start(); err != nil {
		logf.Close()
		return nil, err
	}
	var pj *procJob
	if h.job != nil {
		// A run that can't be put in its jobs isn't let run: it could outlive the hub, or
		// leave behind what it starts. A steward's turn gets no job of its own: what it
		// starts keeps running after the turn and ends with the hub (R-QD62); a worker's or
		// an audit's is ended when the run ends (R-8KPS).
		own := h.st.stewardByName(run.Worker) == nil
		if pj, err = h.job.adopt(cmd.Process, own); err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			logf.Close()
			return nil, err
		}
	}
	pr := &proc{cmd: cmd, item: item, mode: mode, job: pj}
	h.procs[run.ID] = pr
	h.st.Runs = append(h.st.Runs, run)
	h.wg.Add(1)
	go h.supervise(run.ID, pr, stdin, stdout, stderr, logf, message, images, p.Path, finish)
	return pr, nil
}

// childEnv is the hub's environment without what a parent Claude Code session sets.
func childEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k == "CLAUDECODE" || strings.HasPrefix(k, "CLAUDE_CODE_") || strings.HasPrefix(k, "CLAUDE_AGENT_SDK") ||
			strings.HasPrefix(k, "IMGR_") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// agentEnv is a run's environment: the hub's binary first on the PATH, and the hub's
// address, the agent's token, name and role for the client.
func (h *Hub) agentEnv(tok, name, role string) []string {
	env := childEnv()
	dir := filepath.Dir(h.cfg.Imgr)
	for i, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		if strings.EqualFold(k, "PATH") {
			env[i] = k + "=" + dir + string(os.PathListSeparator) + v
		}
	}
	return append(env, "IMGR_URL="+h.url, "IMGR_TOKEN="+tok, "IMGR_WORKER="+name, "IMGR_ROLE="+role)
}

// supervise drives one run to its end, then settles its outcome.
func (h *Hub) supervise(runID string, pr *proc, stdin io.WriteCloser, stdout, stderr io.Reader, logf *os.File, message string, images []map[string]any, root string, finish finishFunc) {
	defer h.wg.Done()
	var logMu sync.Mutex
	writeLog := func(v any) {
		data, _ := json.Marshal(v)
		logMu.Lock()
		logf.Write(append(data, '\n'))
		logMu.Unlock()
		h.events.notifyRun(runID) // an open run page shows the new line (events.go)
	}
	var content any = message
	sent := map[string]any{"_hub": "sent", "text": message}
	if len(images) > 0 {
		blocks := []map[string]any{{"type": "text", "text": message}}
		n := 0
		for _, b := range images {
			blocks = append(blocks, b)
			if b["type"] == "image" {
				n++
			}
		}
		content = blocks
		sent["images"] = n // the log says how many; the images themselves stay in chat-images
	}
	writeLog(sent)
	readDone := make(chan struct{}) // closed once the run's output has been read to its end
	errDone := make(chan struct{})  // and its error output
	if pr.job != nil {
		if ch := pr.job.exited(); ch != nil {
			// The run ends when its own process does: what it started is ended then, not
			// when the hub has finished reading the run's output, which a leftover could
			// hold open. What a steward's turn started isn't ended (R-QD62), and may hold
			// the output open for good, so a while after the run's process has ended the
			// hub stops reading it.
			go func() {
				<-ch
				pr.job.end()
				deadline := time.After(outputGrace)
				for _, d := range []chan struct{}{readDone, errDone} {
					select {
					case <-d:
					case <-deadline:
						for _, r := range []io.Reader{stdout, stderr} {
							if c, ok := r.(io.Closer); ok {
								c.Close()
							}
						}
						return
					}
				}
			}()
		}
	}
	first, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})
	if _, err := stdin.Write(append(first, '\n')); err != nil {
		writeLog(map[string]any{"_hub": "error", "text": "writing the first turn: " + err.Error()})
	}

	var errTail []string
	go func() {
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			errTail = append(errTail, sc.Text())
			if len(errTail) > 20 {
				errTail = errTail[1:]
			}
		}
		close(errDone)
	}()

	timer := time.AfterFunc(h.cfg.RunTimeout, func() { pr.timeout.Store(true); pr.kill() })
	var result map[string]any
	var refusals []Refusal
	tools := map[string][2]string{} // tool_use_id -> name, input
	modes := modeCheck{want: pr.mode}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 16<<20), 16<<20)
	closed := false
	for sc.Scan() {
		line := sc.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		logMu.Lock()
		logf.Write(append(append([]byte(nil), line...), '\n'))
		logMu.Unlock()
		h.events.notifyRun(runID)
		var ev map[string]any
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		typ, _ := ev["type"].(string)
		sub, _ := ev["subtype"].(string)
		// The mode is checked on every event that reports one, not only at start-up (R-PNKX).
		mode, reported := modes.see(ev)
		isInit := typ == "system" && sub == "init"
		if reported || isInit {
			ver, _ := ev["claude_code_version"].(string)
			h.mu.Lock()
			if r := h.st.run(runID); r != nil && (reported && r.PermissionMode != mode || isInit && r.Version != ver) {
				if reported {
					r.PermissionMode = mode
				}
				if isInit {
					r.Version = ver
				}
				h.changed()
			}
			h.mu.Unlock()
		}
		if modes.stop() && pr.notAuto == "" && !pr.noMode {
			pr.notAuto, pr.noMode = modes.wrong, modes.never
			pr.kill()
		}
		switch {
		case typ == "assistant":
			for _, b := range contentBlocks(ev) {
				if b["type"] == "tool_use" {
					id, _ := b["id"].(string)
					name, _ := b["name"].(string)
					in, _ := json.Marshal(b["input"])
					tools[id] = [2]string{name, string(in)}
				}
			}
		case typ == "system" && sub == "permission_denied":
			id, _ := ev["tool_use_id"].(string)
			kind, _ := ev["decision_reason_type"].(string)
			reason, _ := ev["decision_reason"].(string)
			t := tools[id]
			refusals = append(refusals, Refusal{Tool: t[0], Input: t[1], Kind: refusalKind(kind), Reason: reason})
		case typ == "result":
			result = ev
			if !closed {
				stdin.Close()
				closed = true
			}
		}
	}
	if !closed {
		stdin.Close()
	}
	close(readDone)
	// The process should exit once its input is closed; don't wait forever.
	done := make(chan error, 1)
	go func() { <-errDone; done <- pr.cmd.Wait() }()
	var werr error
	select {
	case werr = <-done:
	case <-time.After(60 * time.Second):
		pr.kill()
		werr = <-done
	}
	timer.Stop()
	var leftovers []string
	if pr.job != nil {
		leftovers = pr.job.end()
	}
	if len(leftovers) > 0 {
		writeLog(map[string]any{"_hub": "ended", "processes": leftovers,
			"text": "When the run ended, the hub ended what it had started that was still running: " + strings.Join(leftovers, ", ")})
	}
	if result != nil {
		for _, d := range anyList(result["permission_denials"]) {
			m, _ := d.(map[string]any)
			id, _ := m["tool_use_id"].(string)
			if !hasRefusal(refusals, tools[id]) {
				name, _ := m["tool_name"].(string)
				in, _ := json.Marshal(m["tool_input"])
				refusals = append(refusals, Refusal{Tool: name, Input: string(in), Kind: "unknown"})
			}
		}
	}
	exit := 0
	if werr != nil {
		exit = -1
		if ee, ok := werr.(*exec.ExitError); ok {
			exit = ee.ExitCode()
		}
	}
	writeLog(map[string]any{"_hub": "exit", "code": exit, "stderr": errTail})
	logf.Close()

	h.mu.Lock()
	session, steward := "", ""
	if r := h.st.run(runID); r != nil {
		session = h.sessionOf(r.Worker)
		if h.st.stewardByName(r.Worker) != nil {
			steward = r.Worker
		}
	}
	h.mu.Unlock()
	if steward != "" {
		h.commitWaitingEntries(steward) // what it captured and didn't commit with commit-docs (R-B11Z)
	}
	sweep := h.sweepRecord(root, session)

	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.procs, runID)
	r := h.st.run(runID)
	r.EndedAt, r.Exit, r.Refusals, r.RecordSweep = now(), exit, refusals, sweep
	if result != nil {
		r.Result, _ = result["result"].(string)
		r.CostUSD, _ = result["total_cost_usd"].(float64)
	}
	if len(leftovers) > 0 {
		h.st.log(r.Item, fmt.Sprintf("%s: ended %d process(es) the run left running: %s", r.ID, len(leftovers), strings.Join(leftovers, ", ")))
	}
	finish(r, pr, result != nil, errTail)
	h.changed()
	h.poke()
}

// jsonQuote is how a string appears inside JSON, without the quotes.
func jsonQuote(s string) string {
	data, _ := json.Marshal(s)
	return string(data[1 : len(data)-1])
}

func hasRefusal(rs []Refusal, t [2]string) bool {
	for _, r := range rs {
		if r.Tool == t[0] && r.Input == t[1] {
			return true
		}
	}
	return false
}

func refusalKind(t string) string {
	switch t {
	case "classifier":
		return "auto mode classifier"
	case "safetyCheck":
		return "safety check"
	case "rule", "subcommandResults":
		return "rule"
	case "", "other", "asyncAgent":
		return "needed approval"
	}
	return t
}

// settle decides a run's outcome and moves its item on. Callers hold h.mu.
// A recorded question parks the item, whether or not a blocked report followed (E-S6F4),
// unless a guard block or a refusal holds it.
func (h *Hub) settle(r *Run, pr *proc, gotResult bool, errTail []string) {
	it := h.st.item(r.Item)
	w := h.st.worker(r.Worker)
	open := 0
	for _, q := range h.st.Questions {
		if q.Item == it.ID && q.Worker == w.Name && q.Waiting() {
			open++
		}
	}
	hold := func(outcome, why string) {
		r.Outcome, r.Detail = outcome, why
		it.Status, it.HoldReason = StHeld, why
		it.Waits = nil // a held item waits for the owner, not for files (R-G9EB)
		// nor to start; its expected files still count for others (R-TSNS)
		it.StartWaits, it.NeedsHold = nil, ""
		w.State = WHeld
		it.HoldFull, it.HoldOf = "", ""
		h.st.log(it.ID, r.ID+" "+outcome+": "+why)
	}
	// A hold reason that quotes the worker's report, its final message, a command or an error
	// is built twice: shortened, as the reason, and whole, kept beside it for the owner to
	// expand (R-8T7F, expand.go). The whole text is kept only when something was cut.
	holdCut := func(outcome string, build func(c cutter) string) {
		cut := false
		why := build(func(s string, n int, code bool) string {
			short := cutShort(s, n, code)
			cut = cut || len([]rune(strings.Join(strings.Fields(s), " "))) > n
			return short
		})
		hold(outcome, why)
		if full := tidyFull(build(cutFull)); cut && full != why {
			it.HoldFull, it.HoldOf = full, why
		}
	}
	for i, f := range r.Refusals {
		known := false
		for _, g := range r.GuardBlocks {
			if f.Tool == g.Tool && strings.Contains(f.Input, jsonQuote(g.Command)) {
				r.Refusals[i].Kind, r.Refusals[i].Reason = "command guard", g.Rule+": "+g.Reason
				known = true
			}
		}
		// A guard block whose report to the hub was lost shows up only as a refusal: one that
		// carries the guard's message, or one with no reason given (from the turn's
		// permission_denials). The guard is deterministic, so checking the command again
		// tells which it was. Auto mode's own refusals say so and are left alone. While the
		// guard is off (R-5YFH) it blocked nothing, so a refusal is never read as its block.
		hookLike := f.Kind == "unknown" || strings.Contains(f.Reason, "command guard")
		if !known && hookLike && h.st.Settings.GuardOn && (f.Tool == "Bash" || f.Tool == "PowerShell") {
			var in struct{ Command string }
			if json.Unmarshal([]byte(f.Input), &in) == nil && in.Command != "" {
				if v := guardCheck(in.Command, f.Tool); !v.Allow {
					r.GuardBlocks = append(r.GuardBlocks, GuardBlock{Tool: f.Tool, Command: in.Command, Rule: v.Rule, Reason: v.Reason, At: now()})
					r.Refusals[i].Kind, r.Refusals[i].Reason = "command guard", v.Rule+": "+v.Reason
				}
			}
		}
	}
	// What else the worker did, added to a hold reason so the owner sees all of it.
	also := func(c cutter) string {
		var b strings.Builder
		if open > 0 {
			fmt.Fprintf(&b, ". %d question(s) from the worker also wait for your answer", open)
		}
		if it.Report != "" {
			fmt.Fprintf(&b, ". The worker then reported %s: %s", it.ReportStatus, c(it.Report, 300, false))
		}
		return b.String()
	}
	stopping := false
	select {
	case <-h.quit:
		stopping = true
	default:
	}
	if r.ID == it.AuditFixRun && it.Report != "" {
		if a := h.st.audit(it.Audit); a != nil {
			a.FixReport = it.Report // kept beside the audit's findings
		}
	}
	switch {
	case pr.stopped:
		r.Outcome, r.Detail = "stopped", "stopped by the owner"
	case stopping && open == 0:
		hold("interrupted", "interrupted: the hub stopped while this item's worker was running. Reply to resume it.")
		w.State = WInterrupted
	case pr.notAuto != "":
		hold("not auto mode", fmt.Sprintf("the run reported permission mode %q, not auto, so it was stopped. "+
			"Workers only run in auto mode; check that the model (%s) supports it.", pr.notAuto, r.Model))
	case pr.noMode:
		hold("not auto mode", fmt.Sprintf("the run never reported which permission mode it was in, so it was stopped. "+
			"Workers only run in auto mode; check that the model (%s) and the Claude Code version support it.", r.Model))
	// A block or refusal holds the item whatever the worker did next: asked a question or
	// reported done (R-KVHS, R-SP1X). A question still waiting can be answered as usual.
	case len(r.GuardBlocks) > 0:
		g := r.GuardBlocks[0]
		holdCut("guard block", func(c cutter) string {
			return fmt.Sprintf("the command guard blocked %d command(s); the first, by rule %s: %s", len(r.GuardBlocks), g.Rule, c(g.Command, 200, true)) +
				also(c) + ". The hub doesn't retry; reply to say how to go on, or stop the item."
		})
	case len(r.Refusals) > 0:
		// Judged before the hold, which clears the waits it looks at.
		auto := h.autoContinuable(r, it, pr, gotResult, open)
		f := r.Refusals[0]
		holdCut("refused", func(c cutter) string {
			return fmt.Sprintf("%d tool call(s) were refused (%s: %s %s)", len(r.Refusals), f.Kind, f.Tool, c(f.Input, 160, true)) +
				also(c) + ". The hub doesn't retry; reply to say how to go on, or stop the item."
		})
		// The item's one automatic continue (R-QVRA, continue.go): held only because auto mode
		// refused, and the allowance unused, it goes on as if the owner had clicked Continue.
		if auto {
			h.autoContinue(r, it)
		}
	case open > 0:
		r.Outcome, r.Detail = "parked", fmt.Sprintf("%d question(s) wait for the owner", open)
		it.Status, w.State = StParked, WParked
		h.st.log(it.ID, r.ID+" parked: waiting for the owner's answer")
	case pr.timeout.Load():
		hold("timed out", fmt.Sprintf("the run went over the time limit (%s) and was ended", h.cfg.RunTimeout))
	// A file found outside the estimate whose wait would deadlock holds the item (R-TSNS, expect.go).
	case it.NeedsHold != "":
		needs := it.NeedsHold
		holdCut("needs a file", func(c cutter) string { return needs + also(c) })
	// An estimate that overlaps other work: the item waits to start (expect.go).
	case h.settleStartWait(r, it, w):
	// A commit task (commit.go, R-8HK1) has no review turn: its done is checked for the commit.
	case it.ReportStatus == "done" && it.isCommitTask():
		h.settleCommitTask(r, it, w, hold)
	// The first done gets the review turn (R-KA7S, review.go); the report after it settles the item.
	case it.ReportStatus == "done" && it.ReviewRun == "":
		h.sendReview(r, it, w)
	// Then the item's audit (R-H0WT, audit.go), once, before the commit; the done after its
	// fix turn, if it had one, goes on to the commit.
	case it.ReportStatus == "done" && it.CommitRun == "" && h.auditDue(it):
		h.sendAudit(r, it, w)
	// Then, where the project commits per item, the commit turn (R-766K, commit.go); the
	// done after it is checked for the commit before the item ends.
	case it.ReportStatus == "done" && it.CommitRun != "":
		h.settleCommit(r, it, w, hold)
	case it.ReportStatus == "done" && h.commitTurnDue(it):
		h.sendCommit(r, it, w)
	case it.ReportStatus == "done":
		h.endDone(r, it)
	case it.ReportStatus == "failed":
		r.Outcome, r.Detail = "failed", oneLine(it.Report, 200)
		h.endItem(it, StFailed)
		h.st.log(it.ID, r.ID+" failed")
	// A run that crashed is held for the owner even if it waited for files: nothing is
	// retried on its own (R-KVHS).
	case !gotResult:
		holdCut("crashed", func(c cutter) string {
			return "the run ended without finishing its turn (exit " + strconv.Itoa(r.Exit) + "): " + c(strings.Join(errTail, "\n"), 300, true)
		})
	// A worker waiting for files another worker holds is blocked, not held (R-G9EB, wait.go),
	// even if it also reported blocked: the wait is what blocks it. Only waits made in this
	// run count; settleWaiting drops older ones.
	case h.settleWaiting(r, it, w):
	case it.ReportStatus == "blocked":
		holdCut("blocked", func(c cutter) string { return "the worker reported it is blocked: " + c(it.Report, 400, false) })
	default:
		holdCut("no report", func(c cutter) string { return "the run ended without a report: " + c(r.Result, 300, false) })
	}
}

func contentBlocks(ev map[string]any) []map[string]any {
	msg, _ := ev["message"].(map[string]any)
	var out []map[string]any
	for _, b := range anyList(msg["content"]) {
		if m, ok := b.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func anyList(v any) []any {
	l, _ := v.([]any)
	return l
}

// LogLine is one readable line of a run, for the UI and `imgr run`.
type LogLine struct {
	Kind, Text string
}

// describe turns one stream-json event into readable lines.
func describe(line []byte) []LogLine {
	var ev map[string]any
	if json.Unmarshal(line, &ev) != nil {
		return nil
	}
	if hub, _ := ev["_hub"].(string); hub != "" {
		switch hub {
		case "sent":
			t, _ := ev["text"].(string)
			return []LogLine{{"hub", t}}
		case "exit":
			return []LogLine{{"exit", fmt.Sprint(ev["code"])}}
		}
		t, _ := ev["text"].(string)
		return []LogLine{{"hub", t}}
	}
	typ, _ := ev["type"].(string)
	sub, _ := ev["subtype"].(string)
	switch typ {
	case "system":
		switch sub {
		case "init":
			return []LogLine{{"start", fmt.Sprintf("model %v, permission mode %v, session %v", ev["model"], ev["permissionMode"], ev["session_id"])}}
		case "permission_denied":
			return []LogLine{{"refused", fmt.Sprintf("%v: %v", ev["decision_reason_type"], ev["decision_reason"])}}
		}
		return nil
	case "assistant":
		var out []LogLine
		sub := ""
		if ev["parent_tool_use_id"] != nil {
			sub = " (subagent)"
		}
		for _, b := range contentBlocks(ev) {
			switch b["type"] {
			case "text":
				if t, _ := b["text"].(string); strings.TrimSpace(t) != "" {
					out = append(out, LogLine{"said" + sub, t})
				}
			case "tool_use":
				in := b["input"]
				text := ""
				if m, ok := in.(map[string]any); ok {
					if c, ok := m["command"].(string); ok {
						text = c
					} else if f, ok := m["file_path"].(string); ok {
						text = f
					}
				}
				if text == "" {
					data, _ := json.Marshal(in)
					text = string(data)
				}
				out = append(out, LogLine{fmt.Sprintf("%v%s", b["name"], sub), text})
			}
		}
		return out
	case "user":
		var out []LogLine
		for _, b := range contentBlocks(ev) {
			if b["type"] == "tool_result" && b["is_error"] == true {
				out = append(out, LogLine{"error", toolResultText(b["content"])})
			}
		}
		return out
	case "result":
		t, _ := ev["result"].(string)
		return []LogLine{{"result", fmt.Sprintf("%v: %s", ev["subtype"], t)}}
	}
	return nil
}

func toolResultText(c any) string {
	if s, ok := c.(string); ok {
		return s
	}
	var b strings.Builder
	for _, x := range anyList(c) {
		if m, ok := x.(map[string]any); ok {
			if t, ok := m["text"].(string); ok {
				b.WriteString(t)
			}
		}
	}
	return b.String()
}

func readRunLog(path string) []LogLine {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []LogLine
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 16<<20), 16<<20)
	for sc.Scan() {
		out = append(out, describe(sc.Bytes())...)
	}
	return out
}

// modeCheck follows the permission mode a run reports (R-PNKX, E-E79Q). Every event that
// carries one (the start-up event of each turn and resume, status events) must report the
// mode the run needs, and the run must have reported it before it uses a tool.
type modeCheck struct {
	want     string // auto, or dontAsk for an audit
	reported bool   // some event has reported the mode the run needs
	wrong    string // the first other mode an event reported
	never    bool   // the run used a tool, or started up, without reporting a mode
}

// see checks one event. It returns the mode the event reported, and whether it reported one.
func (m *modeCheck) see(ev map[string]any) (string, bool) {
	typ, _ := ev["type"].(string)
	sub, _ := ev["subtype"].(string)
	v, has := ev["permissionMode"]
	mode, _ := v.(string)
	switch {
	case has && mode != "":
		if mode == m.want {
			m.reported = true
		} else if m.wrong == "" {
			m.wrong = mode
		}
		return mode, true
	case typ == "system" && sub == "init":
		m.never = true // a start-up event that doesn't say which mode the run is in
	case typ == "assistant" && !m.reported:
		for _, b := range contentBlocks(ev) {
			if b["type"] == "tool_use" {
				m.never = true
			}
		}
	}
	return "", false
}

// stop says whether the run must be stopped: it reported another mode, or acted (or
// started up) without reporting one.
func (m *modeCheck) stop() bool { return m.wrong != "" || m.never }
