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
	StParked   = "parked" // a blocking question is open
	StHeld     = "held"   // stopped for the owner: a refusal, a blocked report, no report, ...
	StDone     = "done"
	StFailed   = "failed"
	StStopped  = "stopped" // the owner stopped it
)

// Worker states.
const (
	WRunning     = "running"
	WParked      = "parked"
	WHeld        = "held"
	WInterrupted = "interrupted"
	WEnded       = "ended"
)

type Project struct {
	ID, Name, Path, AddedAt string
	// Commit per item (R-8HK1, commit.go) is on unless the owner turned it off for this
	// project; stored inverted so projects from before the setting have it on.
	CommitByHand bool `json:",omitempty"`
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
	// A commit task (commit.go, R-8HK1): the done items it commits together.
	CommitFor []string `json:",omitempty"`
}

func (it *Item) Ended() bool {
	return it.Status == StDone || it.Status == StFailed || it.Status == StStopped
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
	Answer, AnsweredAt, IntentID, CaptureError           string `json:",omitempty"`
	Delivered                                            bool   `json:",omitempty"`
	MergedInto                                           string `json:",omitempty"` // the steward merged it into this question
	Restated                                             string `json:",omitempty"` // the steward's restatement in the owner's terms
}

// Waiting reports whether the question still waits for a recorded answer.
func (q *Question) Waiting() bool { return q.IntentID == "" && !q.Delivered }

// Open reports whether the owner answers it: waiting, and not merged into another question.
func (q *Question) Open() bool { return q.Waiting() && q.MergedInto == "" }

// Decision is a provisional decision a worker made on the owner's behalf.
type Decision struct {
	ID, Item, Worker, Run, Text, At, Status string
	OwnerText, IntentID, DecidedAt          string `json:",omitempty"`
	Delivered                               bool   `json:",omitempty"`
}

type Note struct {
	ID, Item, Worker, Run, Text, At string
}

type Followup struct {
	ID, Item, Worker, Title, Body, At string
	Status                            string `json:",omitempty"` // empty while open; what the steward did with it
}

type Reservation struct {
	Key, Path, Holder, Item, Reason, At string
}

// Event is one line of a work item's history.
type Event struct {
	At, Item, Text string
}

// Steward is a project's standing steward: the one agent the owner talks to.
type Steward struct {
	Project, Name, Token, SessionID, State, CreatedAt string
	Runs                                              int
	Inbox                                             []string `json:",omitempty"` // what its next turn carries
	Batch                                             []string `json:",omitempty"` // the owner's messages its running turn answers
}

// ChatMessage is one message in a project's chat: from the owner, the steward or the hub.
type ChatMessage struct {
	ID, Project, From, Text, At string
	IntentID                    string `json:",omitempty"` // the entry it was captured in
	Reply                       string `json:",omitempty"` // for an owner's message: the message that answered it
	Run                         string `json:",omitempty"`
}

// Settings are the owner's choices for this hub, changed with `imgr settings` or the UI.
type Settings struct {
	Model        string `json:",omitempty"` // worker model; empty for the one imgr serve was given
	RetainDays   int    `json:",omitempty"` // ended items are deleted this long after they end; 0 for the default
	StewardModel string `json:",omitempty"` // the steward's model; empty for the default
	StewardOff   bool   `json:",omitempty"` // workers' questions and follow-ups aren't sent to the steward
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
	return st, nil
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
