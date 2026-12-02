package hub

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Work item states.
const (
	StProposed = "proposed" // acceptance checks not yet approved
	StReady    = "ready"    // waiting for a slot (a fresh start, or a resume with Pending)
	StRunning  = "running"
	StParked   = "parked"  // a blocking question is open
	StHeld     = "held"    // stopped for the owner: a refusal, a blocked report, no report, ...
	StBlocked  = "blocked" // its worker waits for files another worker has reserved (wait.go)
	StWaiting  = "waiting" // waiting to start: its expected files overlap other work (expect.go), or a prerequisite isn't committed (prereq.go)
	StDone     = "done"
	StFailed   = "failed"
	StStopped  = "stopped" // the owner stopped it
	StDropped  = "dropped" // dropped while proposed, before its checks were approved (revise.go)
)

// Worker states.
const (
	WRunning     = "running"
	WParked      = "parked"
	WHeld        = "held"
	WInterrupted = "interrupted"
	WBlocked     = "blocked" // waiting for files another worker holds; resumed when they are released
	WEnded       = "ended"
)

type Project struct {
	ID, Name, Path, AddedAt string
	// Commit per item (R-8HK1, commit.go) is on unless the owner turned it off for this
	// project; stored inverted so projects from before the setting have it on.
	CommitByHand bool `json:",omitempty"`
	// Hidden by the owner to cut clutter (hide.go, R-70NW): its ended items are left out of
	// the lists, and it is left out of the steward's list while it has nothing active.
	Hidden bool `json:",omitempty"`
}

type Item struct {
	ID, Project, Title, Goal, Checks, Model string
	Cites                                   []string
	Status                                  string
	HoldReason                              string `json:",omitempty"`
	Pending                                 string `json:",omitempty"` // the message the next resume sends
	Worker                                  string `json:",omitempty"` // current worker's name
	CreatedAt, ApprovedAt, EndedAt          string
	ReportStatus, Report                    string   `json:",omitempty"`
	ProposedBy                              string   `json:",omitempty"` // "steward" when the steward proposed it
	Flags                                   []string `json:",omitempty"` // the steward's notes that new intent touches it
	Waits                                   []*Wait  `json:",omitempty"` // files its worker waits for (wait.go)
	// The files it expects to touch, its estimate (expect.go, R-TSNS), and whether the
	// estimate was checked and cleared, so it may reserve and change files.
	Expected   []*Expected  `json:",omitempty"`
	GoAhead    bool         `json:",omitempty"`
	StartWaits []*StartWait `json:",omitempty"` // what it waits for before it may start
	// Its prerequisites (prereq.go, R-HFT2, R-CETB): work items of its project whose work must
	// be committed before it starts, in the order they were given.
	Prereqs   []string `json:",omitempty"`
	NeedsHold string   `json:",omitempty"` // a file outside the estimate would deadlock: held when the run ends
	// The self-review turn (review.go, R-KA7S): due once the worker first reports done,
	// then the run that sent it. The report before the review is kept beside the later one.
	ReviewDue                      bool   `json:",omitempty"`
	ReviewRun                      string `json:",omitempty"`
	FirstReportStatus, FirstReport string `json:",omitempty"`
	// The next run carries the owner's words, the answers to the worker's questions or a reply
	// to the held item, so the quota throttle lets it through (quota.go, R-S53C). Cleared when
	// the run starts.
	AnswerDue bool `json:",omitempty"`
	// When the owner archived it (archive.go, R-QQZ1): only an ended item, and only the
	// lists change; empty when it isn't archived.
	ArchivedAt string `json:",omitempty"`
	// The full text of a hold reason that was shortened (expand.go, R-8T7F): the worker's whole
	// report or final message, the whole command, and so on. HoldOf is the reason it belongs
	// to; once the item is held for another reason, or no longer held, it isn't shown.
	HoldFull string `json:",omitempty"`
	HoldOf   string `json:",omitempty"`
	// Committing it (commit.go, R-766K, R-8HK1). CommitDue: the commit turn is queued;
	// CommitRun: the run that carried it; CommitBase: HEAD when it was sent (for a commit
	// task, when its run started), so the hub finds the commit made after it. Commit is
	// the commit that holds its changes (its own, or a commit task's); Uncommitted marks a
	// done item waiting for the owner to commit it with others. Files and Sessions are what
	// the hub knew of its work when it ended: its files and its workers' sessions.
	// ReviewStatus and ReviewReport keep the report after the review while the commit
	// turn's own report is taken; CommitReport is that report.
	CommitDue                  bool     `json:",omitempty"`
	CommitRun                  string   `json:",omitempty"`
	CommitBase                 string   `json:",omitempty"`
	Commit                     string   `json:",omitempty"`
	CommitNote                 string   `json:",omitempty"`
	Uncommitted                bool     `json:",omitempty"`
	Files                      []string `json:",omitempty"`
	Sessions                   []string `json:",omitempty"`
	ReviewStatus, ReviewReport string   `json:",omitempty"`
	CommitReport               string   `json:",omitempty"`
	// With a separate intent-kit, the note of its code commit in the kit's repository
	// (codenote.go, R-9JK7): CodeBranch is the code repository's branch the commit was made
	// on; CodeNote is "pending" until the note is committed, then what became of it.
	CodeBranch string `json:",omitempty"`
	CodeNote   string `json:",omitempty"`
	// A commit task (commit.go, R-8HK1): the done items it commits together. CommitTask marks
	// one, since a task started by hand may have no done items to commit, only changes nobody
	// committed; CommitFiles are the uncommitted files it was started for.
	CommitFor   []string `json:",omitempty"`
	CommitTask  bool     `json:",omitempty"`
	CommitFiles []string `json:",omitempty"`
	// The item's audit (audit.go, R-H0WT), after its review and before its commit. AuditDue:
	// the audit run waits to start; Audit: the audit it got (AU-n), so it gets only one;
	// AuditFixDue and AuditFixRun: the one fix turn its worker gets for the audit's findings
	// about the item, queued, then the run that carried it.
	AuditDue    bool   `json:",omitempty"`
	Audit       string `json:",omitempty"`
	AuditFixDue bool   `json:",omitempty"`
	AuditFixRun string `json:",omitempty"`
	// Its one automatic continue for a refusal by Claude's auto mode (R-QVRA, continue.go):
	// empty until it is used, then which run's refusals it continued, for the item's whole
	// life, so the next refusal holds it for the owner.
	AutoContinue *AutoContinue `json:",omitempty"`
}

// AutoContinue is the automatic continue a work item used (R-QVRA): the run whose refused
// tool calls it continued past, when, and those calls with the reason auto mode gave.
type AutoContinue struct {
	Run, At  string
	Refusals []Refusal
}

// isCommitTask says whether the item is a commit task (an older one has only CommitFor).
func (it *Item) isCommitTask() bool { return it.CommitTask || len(it.CommitFor) > 0 }

func (it *Item) Ended() bool {
	return it.Status == StDone || it.Status == StFailed || it.Status == StStopped || it.Status == StDropped
}

type Worker struct {
	Name, Item, Token, SessionID, State string
	CreatedAt, EndedAt                  string
	Runs                                int
}

type Refusal struct {
	Tool, Kind, Input, Reason string
}

// GuardBlock is a command the command guard refused during a run.
type GuardBlock struct {
	Tool, Command, Rule, Reason, At string
}

type Run struct {
	ID, Worker, Item, Kind, Model string
	Project                       string `json:",omitempty"`
	StartedAt, EndedAt            string
	PermissionMode, Version       string `json:",omitempty"`
	Outcome, Detail               string
	Exit                          int
	Refusals                      []Refusal `json:",omitempty"`
	Result                        string    `json:",omitempty"`
	CostUSD                       float64   `json:",omitempty"`
	Log                           string
	RecordSweep                   string       `json:",omitempty"`
	GuardBlocks                   []GuardBlock `json:",omitempty"`
}

type Question struct {
	ID, Item, Worker, Run, Text, Recommendation, AskedAt string
	Answer, AnsweredAt, MessageID                        string `json:",omitempty"` // MessageID: the chat message that carries the answer to the steward
	IntentID, CaptureError                               string `json:",omitempty"` // no longer set: answers aren't recorded as intent by the hub; kept to read older state
	Delivered                                            bool   `json:",omitempty"`
	MergedInto                                           string `json:",omitempty"` // the steward merged it into this question
	Restated                                             string `json:",omitempty"` // the steward's restatement in the owner's terms
}

// Waiting reports whether the question still waits for the owner's answer. An answer an older
// hub saved but refused to send (CaptureError) never reached the worker, so it still waits.
func (q *Question) Waiting() bool {
	return (q.Answer == "" || q.CaptureError != "") && q.IntentID == "" && !q.Delivered
}

// Open reports whether the owner answers it: waiting, and not merged into another question.
func (q *Question) Open() bool { return q.Waiting() && q.MergedInto == "" }

// Decision is a provisional decision a worker made on the owner's behalf.
type Decision struct {
	ID, Item, Worker, Run, Text, At, Status   string
	OwnerText, IntentID, DecidedAt, MessageID string `json:",omitempty"` // MessageID: the chat message that carries the overturn to the steward
	Delivered                                 bool   `json:",omitempty"`
}

type Note struct {
	ID, Item, Worker, Run, Text, At string
}

type Followup struct {
	ID, Item, Worker, Title, Body, At string
	Status                            string `json:",omitempty"` // empty while open; what the steward did with it
	// Project is set for a follow-up a global audit raised, which has no item (audit.go).
	Project string `json:",omitempty"`
}

// projectOf is the project a follow-up belongs to: its item's, or its own. Callers hold the lock.
func (st *State) followupProject(f *Followup) string {
	if it := st.item(f.Item); it != nil {
		return it.Project
	}
	return f.Project
}

type Reservation struct {
	Key, Path, Holder, Item, Reason, At string
}

// Wait is a file a worker can't go on without, held by another worker when it said so.
// Holder and HolderItem are who held it then; who holds it now is read from the
// reservations. Released is when it was freed and reserved for the waiting worker.
type Wait struct {
	Key, Path, Holder, HolderItem, Since string
	Released                             string `json:",omitempty"`
}

// Expected is a file a work item expects to touch: part of its estimate (expect.go).
type Expected struct {
	Key, Path, At string
}

// StartWait is what an item waiting to start waits for: another work item to end, or, for
// a file reserved outside any work item, its holder to release it. Paths are the files
// they share.
type StartWait struct {
	Item        string `json:",omitempty"`
	Holder      string `json:",omitempty"`
	Keys, Paths []string
}

// Event is one line of the hub's history: a work item's, or the hub's own when Item is empty
// (the command guard turned on or off).
type Event struct {
	At, Item, Text string
}

// Steward is a project's standing steward: the one agent the owner talks to.
type Steward struct {
	Project, Name, Token, SessionID, State, CreatedAt string
	Runs                                              int
	Chat                                              string            `json:",omitempty"` // the current chat (chats.go); SessionID and Runs are its session's
	Inbox                                             []string          `json:",omitempty"` // what its next turn carries
	Batch                                             []string          `json:",omitempty"` // the owner's messages its running turn answers
	Waiting                                           []string          `json:",omitempty"` // intent entries it captured, not yet committed (repo-relative paths, R-B11Z)
	WaitingSums                                       map[string]string `json:",omitempty"` // SHA-256 of each waiting intent entry as capture wrote it (intentlog.go, R-5PVE)
	NoKitSessions                                     []string          `json:",omitempty"` // its sessions (chats) started with the instructions for a project with no intent-kit, which onboard it (R-39RH)
}

// dropWaiting forgets the waiting entries in paths, once they are committed.
func (s *Steward) dropWaiting(paths []string) {
	s.Waiting = withoutPaths(s.Waiting, paths)
	for _, p := range paths {
		delete(s.WaitingSums, p)
	}
	if len(s.WaitingSums) == 0 {
		s.WaitingSums = nil
	}
}

// waitingSums copies WaitingSums, for use without h.mu.
func (s *Steward) waitingSums() map[string]string {
	out := map[string]string{}
	for k, v := range s.WaitingSums {
		out[k] = v
	}
	return out
}

// ChatMessage is one message in a project's chat: from the owner, the steward or the hub.
type ChatMessage struct {
	ID, Project, From, Text, At string
	Chat                        string      `json:",omitempty"` // the chat it is in (chats.go)
	IntentID                    string      `json:",omitempty"` // the entry it was captured in
	Reply                       string      `json:",omitempty"` // for an owner's message: the message that answered it
	Run                         string      `json:",omitempty"`
	Images                      []ChatImage `json:",omitempty"` // attached by the owner, kept in the hub's data folder (chatimages.go)
	Context                     string      `json:",omitempty"` // what the words respond to (a worker's question, a decision), quoted as not intent if captured
	SetupFor                    []string    `json:",omitempty"` // the config settings it is cited for, as a setup answer and not intent (R-39RH)
}

// Audit is one read-only audit run (audit.go): an item's (R-H0WT), scoped to what it touched,
// or a global one of a whole project (R-7RQ2), when Item is empty. Its auditor is the audit
// itself: Name is its ID, and Token is what its imgr calls carry.
type Audit struct {
	ID, Project, Item, Token, SessionID, Run, State string
	StartedAt, EndedAt                              string          `json:",omitempty"`
	Summary                                         string          `json:",omitempty"` // the auditor's closing report
	Findings                                        []*AuditFinding `json:",omitempty"`
	// FixReport is what the item's worker reported after its fix turn.
	FixReport string `json:",omitempty"`
	// CreatedAt is when it was asked for, so Inbox & work lists it among the work items
	// (R-HGS2); ArchivedAt is when the owner archived an ended global audit (archive.go),
	// empty when it isn't archived. An item's audit is listed and archived with its item.
	CreatedAt  string `json:",omitempty"`
	ArchivedAt string `json:",omitempty"`
	// A global audit is systematic (auditcover.go, R-7RQ2): the hub draws up Manifest from the
	// files, splits it into Parts (each a read-only run of its own, a part being an Audit whose
	// Parent is the global audit), and the audit is complete only when every manifest item has a
	// verdict. The global audit's own State is the whole's; Verdicts and Assigned belong to a part.
	Manifest []*CoverItem    `json:",omitempty"`
	NoEntry  []*CoverItem    `json:",omitempty"` // ID-shaped text that names no entry (placeholders, examples): not audited, listed in the report
	Parts    []*Audit        `json:",omitempty"`
	Parent   string          `json:",omitempty"`
	Label    string          `json:",omitempty"` // a part's: what it covers, for the page
	Assigned []string        `json:",omitempty"` // a part's: the manifest items it must give a verdict on (CoverItem.Key)
	Verdicts []*AuditVerdict `json:",omitempty"` // a part's
}

// ended says whether the audit's run is over, however it ended.
func (a *Audit) ended() bool { return a.State != AuQueued && a.State != AuRunning }

// AuditFinding is one finding: about the item (fixed in the item, before its commit) or about
// the project (a follow-up for the steward, Followup).
type AuditFinding struct {
	ID, About, Text, At string
	Followup            string `json:",omitempty"`
}

// Audit states.
const (
	AuQueued      = "queued"  // waiting to start (an item's audit waits for a slot, and the quota throttle)
	AuRunning     = "running" // its run is going
	AuDone        = "done"    // it reported
	AuFailed      = "failed"  // its run ended without a report, or couldn't start
	AuStopped     = "stopped" // the owner stopped its item
	AuInterrupted = "interrupted"
	AuNotRun      = "not run"    // a part of a global audit that was never started
	AuIncomplete  = "incomplete" // a global audit whose parts ended but left something uncovered (auditcover.go)
)

// Settings are the owner's choices for this hub, changed with `imgr settings` or the UI.
type Settings struct {
	Model        string `json:",omitempty"` // worker model; empty for the one imgr serve was given
	RetainDays   int    `json:",omitempty"` // ended items are deleted this long after they end; 0 for the default
	StewardModel string `json:",omitempty"` // the steward's model; empty for the default
	StewardOff   bool   `json:",omitempty"` // workers' questions and follow-ups aren't sent to the steward
	// GuardOn: the owner has turned the command guard on (R-5YFH). It is off unless they have
	// (I-6PKP). Always written, so a state file without it is from before the guard was off by
	// default; loadState carries such a file's setting over (guardCarryOver).
	GuardOn bool `json:"GuardOn"`
	// GuardOff is the old form of the setting, kept only to read state files written before
	// GuardOn; loadState clears it.
	GuardOff   bool `json:",omitempty"`
	MaxWorkers int  `json:",omitempty"` // worker runs at once (R-Y3DA); 0 for the one imgr serve was given
	// ChatEnterNewline makes Enter add a line in the steward chat's box, and only Ctrl+Enter
	// send (R-MV1P); off by default, when Enter sends and Shift+Enter adds a line.
	ChatEnterNewline bool `json:",omitempty"`
	// CloseWhenMinimized makes a minimized app window leave the task bar and show only in the
	// tray (R-TKJG); off by default. Stored and shown only, until the window exists.
	CloseWhenMinimized bool `json:",omitempty"`
	// The quota-pace throttle (quota.go, R-S53C): off by default; QuotaURL is the usage
	// dashboard's address, empty for DefaultQuotaURL.
	QuotaThrottle bool   `json:",omitempty"`
	QuotaURL      string `json:",omitempty"`
	// StorageWarnMB is the size of the hub's data past which the header warns (storage.go,
	// R-M5ZB); 0 for the default.
	StorageWarnMB int `json:",omitempty"`
	// Stopped is the stop toggle (stop.go, R-99RZ): no new run starts but the stewards' turns.
	// Kept here so a hub stopped when it ended comes back up stopped.
	Stopped bool `json:",omitempty"`
}

// State is everything the hub keeps. It is local and private, and losing it is acceptable
// (founding design 4.3): what must last goes into the project's git record.
type State struct {
	Seq          map[string]int
	Settings     Settings
	Projects     []*Project
	Items        []*Item
	Workers      []*Worker
	Runs         []*Run
	Questions    []*Question
	Decisions    []*Decision
	Notes        []*Note
	Followups    []*Followup
	Reservations []*Reservation
	History      []*Event
	Stewards     []*Steward
	Chat         []*ChatMessage
	Chats        []*StewardChat // each project's chats with its steward, current and past (chats.go)
	Audits       []*Audit       // items' and global audits (audit.go)
	// Items' state changes (itemchanges.go, R-WP0R): each item's latest, by item ID; how many
	// the hub has counted; and whether it has taken the items' states as they were when it
	// began counting.
	ItemStates    map[string]*ItemState `json:",omitempty"`
	StateSeq      int                   `json:",omitempty"`
	StatesTracked bool                  `json:",omitempty"`
}

func loadState(path string) (*State, error) {
	st := &State{Seq: map[string]int{}}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, st); err != nil {
		return nil, fmt.Errorf("%s is unreadable: %v", path, err)
	}
	if st.Seq == nil {
		st.Seq = map[string]int{}
	}
	var probe struct{ Settings struct{ GuardOn *bool } }
	if json.Unmarshal(data, &probe) == nil && probe.Settings.GuardOn == nil {
		st.Settings.GuardOn = guardCarryOver(st)
	}
	st.Settings.GuardOff = false
	return st, nil
}

// guardCarryOver is the command guard's setting for a state file written while the guard was
// on by default, when the hub stored only the exception "guard off" (I-6PKP). A hub that had it
// off stays off. One that didn't is on only if the owner had turned it on with the switch: the
// last change of the switch in the hub's history says so (global events are never deleted).
// A hub whose switch was never touched becomes off, the new default.
func guardCarryOver(st *State) bool {
	if st.Settings.GuardOff {
		return false
	}
	for i := len(st.History) - 1; i >= 0; i-- {
		if e := st.History[i]; e != nil && e.Item == "" && strings.Contains(e.Text, "turned the command guard ") {
			return strings.Contains(e.Text, "turned the command guard on")
		}
	}
	return false
}

func saveState(path string, st *State) error {
	data, err := json.MarshalIndent(st, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (st *State) next(prefix string) string {
	st.Seq[prefix]++
	return fmt.Sprintf("%s-%d", prefix, st.Seq[prefix])
}

// --- identifiers ----------------------------------------------------------------------

const idAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

func randomID(prefix string, taken func(string) bool) string {
	for {
		var b strings.Builder
		b.WriteString(prefix + "-")
		for i := 0; i < 4; i++ {
			n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(idAlphabet))))
			b.WriteByte(idAlphabet[n.Int64()])
		}
		if id := b.String(); !taken(id) {
			return id
		}
	}
}

func token() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func uuid() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

var adjectives = strings.Fields("amber brisk calm deft eager fair gentle hardy keen lively mellow nimble plucky quiet rapid steady sunny tidy vivid witty bold clever daring frank merry noble proud sage swift true")
var nouns = strings.Fields("heron otter falcon badger lynx wren marten osprey finch hare kestrel newt plover raven stoat swift teal vole beaver crane egret gecko ibis jay koala lark mole puffin robin")

func workerName(taken func(string) bool) string {
	for i := 0; ; i++ {
		a, _ := rand.Int(rand.Reader, big.NewInt(int64(len(adjectives))))
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(nouns))))
		name := adjectives[a.Int64()] + "-" + nouns[n.Int64()]
		if i > 50 {
			name += fmt.Sprintf("-%d", i)
		}
		if !taken(name) {
			return name
		}
	}
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// --- lookups (callers hold the hub's lock) ---------------------------------------------

func (st *State) project(key string) *Project {
	for _, p := range st.Projects {
		if strings.EqualFold(p.ID, key) || strings.EqualFold(p.Name, key) {
			return p
		}
	}
	return nil
}

func (st *State) item(id string) *Item {
	for _, it := range st.Items {
		if strings.EqualFold(it.ID, id) {
			return it
		}
	}
	return nil
}

func (st *State) worker(name string) *Worker {
	for _, w := range st.Workers {
		if strings.EqualFold(w.Name, name) {
			return w
		}
	}
	return nil
}

func (st *State) steward(project string) *Steward {
	for _, s := range st.Stewards {
		if s.Project == project {
			return s
		}
	}
	return nil
}

func (st *State) stewardByToken(tok string) *Steward {
	for _, s := range st.Stewards {
		if s.Token != "" && s.Token == tok {
			return s
		}
	}
	return nil
}

func (st *State) stewardByName(name string) *Steward {
	for _, s := range st.Stewards {
		if s.Name == name {
			return s
		}
	}
	return nil
}

// audit is the audit id names; a global audit's part (AU-n.k) is found through its parent.
func (st *State) audit(id string) *Audit {
	for _, a := range st.Audits {
		if strings.EqualFold(a.ID, id) {
			return a
		}
		for _, p := range a.Parts {
			if strings.EqualFold(p.ID, id) {
				return p
			}
		}
	}
	return nil
}

func (st *State) auditByToken(tok string) *Audit {
	for _, a := range st.Audits {
		if a.Token != "" && a.Token == tok {
			return a
		}
		for _, p := range a.Parts {
			if p.Token != "" && p.Token == tok {
				return p
			}
		}
	}
	return nil
}

func (st *State) chat(id string) *ChatMessage {
	for _, m := range st.Chat {
		if strings.EqualFold(m.ID, id) {
			return m
		}
	}
	return nil
}

func (st *State) followup(id string) *Followup {
	for _, f := range st.Followups {
		if strings.EqualFold(f.ID, id) {
			return f
		}
	}
	return nil
}

func (st *State) workerByToken(tok string) *Worker {
	for _, w := range st.Workers {
		if w.Token != "" && w.Token == tok {
			return w
		}
	}
	return nil
}

func (st *State) run(id string) *Run {
	for _, r := range st.Runs {
		if strings.EqualFold(r.ID, id) {
			return r
		}
	}
	return nil
}

func (st *State) question(id string) *Question {
	for _, q := range st.Questions {
		if strings.EqualFold(q.ID, id) {
			return q
		}
	}
	return nil
}

func (st *State) decision(id string) *Decision {
	for _, d := range st.Decisions {
		if strings.EqualFold(d.ID, id) {
			return d
		}
	}
	return nil
}

func (st *State) log(item, text string) {
	st.History = append(st.History, &Event{At: now(), Item: item, Text: text})
}

// normPath is how reservations compare paths: relative to the project root, separators
// unified, case folded (founding design 4.8).
func normPath(root, p string) (key, display string) {
	p = strings.TrimSpace(p)
	if filepath.IsAbs(p) {
		if rel, err := filepath.Rel(root, p); err == nil {
			p = rel
		}
	}
	p = filepath.ToSlash(filepath.Clean(p))
	p = strings.TrimPrefix(p, "./")
	return strings.ToLower(p), p
}

func dataPath(dir string, parts ...string) string {
	return filepath.Join(append([]string{dir}, parts...)...)
}
