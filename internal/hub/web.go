package hub

import (
	"bytes"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The UI: server-rendered pages on the same operations the API calls, with live updates over
// the API's event stream (events.go), one per browser shared by its tabs, each update changing
// only the part of the page it is about (layout.html, R-SK68). It does only what the command
// line does (I-G4SX).

//go:embed ui/*.html
var uiFiles embed.FS

var uiTmpl = template.Must(template.New("").Funcs(template.FuncMap{
	"short": func(s string, n int) string { return oneLine(s, n) },
	"md":    renderMarkdown,
	// Long text shortened behind "Show all", and an item's hold reason with its full text (expand.go, R-8T7F).
	"expand":   func(key, full string) template.HTML { return expandable(key, full, "") },
	"holdText": holdText,
	"size":     sizeLabel,
	"label":    statusLabel,
	"when": func(s string) string {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return s
		}
		return t.Local().Format("Jan 2 15:04")
	},
}).ParseFS(uiFiles, "ui/*.html"))

type uiQuestion struct {
	Q     Question
	Title string
}

// boardRow is one row of Inbox & work's list: a work item, or a global audit (R-HGS2). Every
// run the hub starts shows in it but the stewards' turns: a worker's runs, its review, commit
// and fix turns and its item's audit on the item's row, a commit task as an item of its own,
// and a global audit on a row of its own.
type boardRow struct {
	Item  *uiItem
	Audit *uiAudit
}

// uiAudit is a global audit on Inbox & work.
type uiAudit struct {
	*Audit                 // a snapshot (Audit.snapshot)
	ProjectName     string // its project's name
	ProjectFindings int    // its findings about the project, each a follow-up for the steward
	StopWait        string // why it waits to start, while the hub is stopped (stop.go)
}

// StateClass is the status badge's style for the audit's state.
func (a uiAudit) StateClass() string {
	switch a.State {
	case AuQueued:
		return "waiting"
	case AuFailed, AuInterrupted, AuIncomplete, AuNotRun:
		return "failed"
	}
	return a.State
}

// IsEnded says whether its run is over: it can be archived.
func (a uiAudit) IsEnded() bool { return a.ended() }

type uiItem struct {
	Item
	AuditGoing  *Audit // the item's audit, while it is queued or running: its row says so (R-HGS2)
	ProjectName string
	Unconfirmed int
	WaitsFor    []WaitView    // the files it waits for, with who holds each (wait.go)
	Deadlock    string        // the cycle of waits it is in, if any
	NeedsOwner  bool          // a file it waits for is held by an item that waits for the owner
	Reserved    []Reservation // the files its worker has reserved
	StartWait   string        // what it waits for before it starts, when it is waiting to start (expect.go)
	NotBlocking string        // that its expected files block no one while it waits to start (I-F97Q)
	IsEnded     bool          // done, stopped, failed or otherwise ended: it can be archived (R-QQZ1)
	CommitText  string        // where its commit stands (commit.go)
	QuotaWait   string        // why it waits to start while quota use is ahead of pace (quota.go)
	StopWait    string        // why it waits to start while the hub is stopped (stop.go)
	// Its prerequisites and the items that wait on it (prereq.go, R-HFT2, R-CETB); whether the
	// owner may change its prerequisites now; and, when one will never be committed, what to do.
	PrereqList     []prereqView
	Dependents     []prereqView
	PrereqEditable bool
	PrereqStuck    string
	StuckPrereqs   []string
	StartStuck     string // when waiting to start, the file waits that won't end without the owner (expect.go, R-R7KW)
}

// uncommittedGroup is one project's done items that aren't committed, and the commit task
// going for it, if one is.
type uncommittedGroup struct {
	Project string
	Items   []string
	Task    string
}

type uiDecision struct {
	D     Decision
	Title string
}

type page struct {
	Title, Msg, Err string
	Version         string // "boot:version" of the hub's state the page shows, for its live updates (events.go)
	Active          string
	Questions       []uiQuestion
	Held, Proposed  []uiItem
	Blocked         []uiItem // blocked on a file that won't be released without the owner (wait.go)
	Waiting         []uiItem // waiting to start on something that won't end without the owner: a stuck prerequisite or stuck files (R-R7KW)
	Deadlocks       []string // cycles of waits, named (wait.go)
	Items           []uiItem
	Board           []boardRow         // Inbox & work's list: the work items and global audits, newest first (R-HGS2)
	Uncommitted     []uncommittedGroup // per project: done items waiting to be committed by hand (commit.go)
	EndedUnarchived int                // ended items and global audits not yet archived that the list shows: what "Archive all ended" would take (R-QQZ1, R-70NW)
	ArchivedCount   int                // archived items and global audits, listed only when "Show archived" is ticked
	Projects        []Project
	ShownProjects   []Project    // the projects that count as shown (hide.go, R-70NW): the steward's list of projects
	AuditPage       *uiAuditPage // a global audit's page (audit.html)
	ProjectCol      bool         // the work table has a Project column: two or more projects count as shown (R-X38C, R-70NW)
	Digest          []uiDecision // decisions made on the owner's behalf: the inbox's Decided for you (R-ZYGD)
	BlockedCount    int          // the inbox's Blocked or waiting section: deadlocks, blocked and stuck waiting items
	CommitCount     int          // the inbox's Waiting to be committed section: done items and commit tasks listed
	Item            *uiItem
	Progress        *Progress // the item page's progress line (progress.go, R-SP29); nil on every other page
	ItemQuestions   []Question
	ItemDecisions   []Decision
	ItemNotes       []Note
	ItemFollowups   []Followup
	ItemRuns        []Run
	History         []Event
	Run             *Run
	RunLines        []LogLine
	Reservations    []Reservation
	ChatProject     *Project
	ChatMsgs        []ChatMessage
	ChatCur         *StewardChat  // the chat shown: the current one, or a past one opened read-only
	ChatPast        bool          // the chat shown is a past one
	ChatShown       int           // how many of the shown chat's messages are on the page
	ChatTotal       int           // how many it has
	ChatList        []chatSummary // the project's chats, newest first
	StewardBusy     bool
	StewardQueued   int
	StewardModel    string
	StewardOn       bool
	DefaultModel    string
	ServeModel      string
	MaxWorkers      int // worker runs at once now (R-Y3DA)
	ServeMaxWorkers int // the limit imgr serve was given
	RetainDays      int
	GuardOn         bool                        // every page's padlock shows it (R-5YFH); off by default
	GuardSince      string                      // when it was last switched
	GuardMissing    string                      // why the guard can't be installed, if it can't
	GuardHistory    []Event                     // each change of the switch
	CommitTasks     map[string]uncommittedGroup // per project name: its commit task going and done items waiting (commit.go, R-8HK1)
	CommitBlocked   string                      // why a hand commit can't start now: runs are working (handcommit.go, I-Y0ZD); "" when it can
	Stop            StopView                    // the stop toggle's state: the header's 🛑 (stop.go)
	Quota           QuotaView                   // the quota-pace throttle's state: the header's icon, the notes (quota.go)
	QuotaURL        string                      // the usage dashboard's address in force
	QuotaDefaultURL string
	ItemAudit       *Audit            // the item's audit, after its review (audit.go, R-H0WT)
	ProjectAudits   map[string]*Audit // per project name: its latest global audit (R-7RQ2)
	ProjectAuditOK  map[string]bool   // per project name: it keeps a record to audit against
	ProjectKits     map[string]string // per project name: how it keeps its intent-kit (kitLayout)
	StorageWarn     StorageWarn       // the header's size warning, on every page (storage.go, R-M5ZB)
	StorageWarnMB   int               // the threshold in force, for the settings form
	EnterNewline    bool              // in the chat's box, Enter adds a line and Ctrl+Enter sends (R-MV1P)
	Storage         *StorageView      // the storage view: what the hub keeps, by kind
	CloseWhenMinimized bool            // a minimized app window leaves the task bar (R-TKJG); off by default
}

func (h *Hub) uiRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", h.uiPage("home"))
	// Decided for you is a section of the inbox now (R-ZYGD); an old /digest link shows the inbox.
	mux.HandleFunc("GET /digest", h.uiPage("home"))
	mux.HandleFunc("GET /projects", h.uiPage("projects"))
	mux.HandleFunc("GET /storage", h.uiPage("storage"))
	mux.HandleFunc("GET /chat", h.uiPage("chat"))
	mux.HandleFunc("GET /chat/{id}", h.uiPage("chat"))
	mux.HandleFunc("GET /chat/{id}/{chat}", h.uiPage("chat")) // a past chat, read-only
	mux.HandleFunc("GET /items/{id}", h.uiPage("item"))
	mux.HandleFunc("GET /runs/{id}", h.uiPage("run"))
	mux.HandleFunc("GET /audits/{id}", h.uiPage("audit")) // a global audit's coverage and every verdict (auditcover.go)
	mux.HandleFunc("GET /ui/version", h.uiVersion)
	mux.HandleFunc("GET /ui/runs/{id}/lines", h.uiRunLines)

	post := func(path string, do func(r *http.Request) (string, error)) {
		limit := int64(uiFormMax)
		if path == "/ui/chat" {
			limit += int64(maxChatImages) * (maxChatImageBytes + 64<<10)
		}
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			msg, err := "", r.ParseForm()
			if err != nil {
				err = bodyRefusal(err)
			} else if err = h.uiOwner(r); err == nil { // every form is the owner's (R-G1CD)
				msg, err = do(r)
			}
			back := r.FormValue("back")
			if strings.HasPrefix(back, "/chat") && err == nil {
				http.Redirect(w, r, back, http.StatusSeeOther) // the message itself shows; no banner
				return
			}
			if back == "" || !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") {
				back = "/"
			}
			q := url.Values{}
			if err != nil {
				q.Set("err", err.Error())
			} else {
				q.Set("msg", msg)
			}
			http.Redirect(w, r, back+"?"+q.Encode(), http.StatusSeeOther)
		})
	}
	post("/ui/projects", func(r *http.Request) (string, error) {
		return h.AddProject(r.FormValue("path"), r.FormValue("name"))
	})
	post("/ui/settings", func(r *http.Request) (string, error) {
		return h.changeSettingsWith(settingsChange{model: r.FormValue("model"), retain: r.FormValue("retain_days"), stewardModel: r.FormValue("steward_model"),
			steward: r.FormValue("steward"), maxWorkers: r.FormValue("max_workers"), storageWarn: r.FormValue("storage_warn_mb"),
			chatEnter: r.FormValue("chat_enter"), closeWhenMinimized: r.FormValue("close_when_minimized")})
	})
	// Purging by hand (storage.go): the page's confirmation says what goes and what it frees
	// before it sends yes; without yes the hub only says what would go.
	post("/ui/storage/purge", func(r *http.Request) (string, error) {
		return h.Purge(r.Form["entry"], r.FormValue("kind"), r.FormValue("before"), r.FormValue("yes") == "yes")
	})
	post("/ui/projects/{id}/commit-per-item", func(r *http.Request) (string, error) {
		return h.SetCommitPerItem(r.PathValue("id"), r.FormValue("commit_per_item"))
	})
	post("/ui/projects/{id}/visibility", func(r *http.Request) (string, error) {
		return h.SetProjectHidden(r.PathValue("id"), r.FormValue("visibility"))
	})
	post("/ui/projects/{id}/commit-done", func(r *http.Request) (string, error) { return h.CommitDone(r.PathValue("id")) })
	post("/ui/projects/{id}/audit", func(r *http.Request) (string, error) { return h.StartAudit(r.PathValue("id")) })
	post("/ui/guard", func(r *http.Request) (string, error) {
		return h.ChangeSettings("", "", "", "", r.FormValue("guard"))
	})
	// The stop toggle in every page's header (stop.go, R-99RZ).
	post("/ui/stop", func(r *http.Request) (string, error) { return h.SetStopped(r.FormValue("stop")) })
	post("/ui/quota", func(r *http.Request) (string, error) {
		return h.ChangeQuota(r.FormValue("quota_throttle"), r.FormValue("quota_url"))
	})
	mux.HandleFunc("GET /chat-images/{id}/{file}", h.serveChatImage)
	post("/ui/chat/new", func(r *http.Request) (string, error) { return h.NewChat(r.FormValue("project")) })
	post("/ui/chat/resume", func(r *http.Request) (string, error) {
		return h.ResumeChat(r.FormValue("project"), r.FormValue("chat"))
	})
	post("/ui/chat", func(r *http.Request) (string, error) {
		ups, err := formImages(r)
		if err != nil {
			return "", err
		}
		return h.Chat(r.FormValue("project"), formText(r, "text"), ups...)
	})
	post("/ui/items/{id}/approve", func(r *http.Request) (string, error) { return h.Approve(r.PathValue("id")) })
	post("/ui/items/{id}/stop", func(r *http.Request) (string, error) { return h.StopItem(r.PathValue("id")) })
	post("/ui/items/{id}/archive", func(r *http.Request) (string, error) { return h.Archive([]string{r.PathValue("id")}) })
	post("/ui/items/{id}/unarchive", func(r *http.Request) (string, error) { return h.Unarchive(r.PathValue("id")) })
	post("/ui/audits/{id}/archive", func(r *http.Request) (string, error) { return h.Archive([]string{r.PathValue("id")}) })
	post("/ui/audits/{id}/unarchive", func(r *http.Request) (string, error) { return h.Unarchive(r.PathValue("id")) })
	post("/ui/archive-ended", func(r *http.Request) (string, error) { return h.ArchiveAllEnded() })
	post("/ui/items/{id}/prereqs", func(r *http.Request) (string, error) {
		split := func(k string) []string {
			return strings.FieldsFunc(r.FormValue(k), func(c rune) bool { return c == ',' || c == ' ' })
		}
		add, remove := split("add"), split("remove")
		if len(add) == 0 && len(remove) == 0 {
			return "", refuse(400, "type a work item's identifier (W-XXXX) to add it as a prerequisite")
		}
		return h.ChangePrereqs(r.PathValue("id"), add, remove)
	})
	post("/ui/items/{id}/model", func(r *http.Request) (string, error) {
		return h.SetItemModel(r.PathValue("id"), r.FormValue("model"))
	})
	post("/ui/items/{id}/reply", func(r *http.Request) (string, error) { return h.Reply(r.PathValue("id"), formText(r, "text")) })
	post("/ui/items/{id}/continue", func(r *http.Request) (string, error) {
		return h.Continue(r.PathValue("id"))
	})
	post("/ui/questions/{id}/answer", func(r *http.Request) (string, error) {
		return h.Answer(r.PathValue("id"), formText(r, "answer"))
	})
	post("/ui/decisions/{id}/confirm", func(r *http.Request) (string, error) { return h.Confirm(r.PathValue("id")) })
	post("/ui/decisions/{id}/overturn", func(r *http.Request) (string, error) {
		return h.Overturn(r.PathValue("id"), formText(r, "text"))
	})
	post("/ui/workers/{id}/release", func(r *http.Request) (string, error) { return h.ReleaseWorker(r.PathValue("id")) })
}

// ownerCookie is the cookie that carries the owner's authority in the browser. Its value is
// the owner's token for this run of the hub, so a restart ends it (R-G1CD).
const ownerCookie = "imgr_owner"

// ownerRefusal is what a form without the owner's cookie is told.
const ownerRefusal = "only the owner can do that: open the hub through the link 'imgr serve' printed when it started " +
	"(it gives this browser the owner's cookie; the link changes each time the hub starts), " +
	"or, in tray mode, through the tray's Open Intent Manager"

// uiOwner checks that a form comes from the owner's browser: the UI's forms run in the hub
// without the API's token check, and an agent on this machine can post them too (R-T91M,
// R-PMNJ). The cookie is set only by the startup link (ownerLink).
func (h *Hub) uiOwner(r *http.Request) error {
	if c, err := r.Cookie(ownerCookie); err == nil && h.isOwnerToken(c.Value) {
		return nil
	}
	return refuse(403, "%s", ownerRefusal)
}

// isOwnerToken compares in constant time.
func (h *Hub) isOwnerToken(tok string) bool {
	return tok != "" && h.ownerToken != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(h.ownerToken)) == 1
}

// ownerLink takes the startup link's key: a GET with ?key= the owner's token (or a one-time
// sign-in key from the tray, signin.go) sets the
// owner's cookie, HttpOnly and SameSite=Strict, and redirects to the same page without the
// key, so it leaves the address bar and the history. A wrong or old key sets nothing.
func (h *Hub) ownerLink(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || !q.Has("key") {
			next.ServeHTTP(w, r)
			return
		}
		key := q.Get("key")
		q.Del("key")
		// The key is the owner's token (the startup link) or a one-time sign-in key from the
		// tray (signin.go, D-T2VB); either way the cookie carries the owner's token.
		if h.isOwnerToken(key) || h.takeSignInKey(key) {
			http.SetCookie(w, &http.Cookie{Name: ownerCookie, Value: h.ownerToken, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		} else {
			q.Set("err", "that link isn't from this start of the hub, or was already used, so it gives no owner authority: "+
				"use the link 'imgr serve' printed when it last started, or the tray's Open Intent Manager")
		}
		to := r.URL.Path
		if !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.Contains(to, `\`) {
			to = "/" // never another site's address (a path like //example.com)
		}
		if len(q) > 0 {
			to += "?" + q.Encode()
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.Redirect(w, r, to, http.StatusSeeOther)
	})
}

// uiFormMax is the most a UI form's body may carry, besides the chat's images.
const uiFormMax = 1 << 20

// bodyRefusal is the refusal for a form body that couldn't be read.
func bodyRefusal(err error) error {
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return refuse(413, "the form is too large (at most %d MB)", tooBig.Limit>>20)
	}
	return refuse(400, "the form could not be read: %v", err)
}

// formImages are the images and .txt or .md files the chat form posts as files ("image"), in a multipart request.
// It reads the form part by part, so a message with too many images is refused at the first
// one over the limit, without the rest read into memory; the form's other fields are put in
// r.Form for FormValue. The sizes and types are checked by Chat.
func formImages(r *http.Request) ([]ImageUpload, error) {
	mr, err := r.MultipartReader()
	if err == http.ErrNotMultipart {
		return nil, nil
	}
	if err != nil {
		return nil, refuse(400, "the images could not be read: %v", err)
	}
	if r.Form == nil {
		r.Form = url.Values{}
	}
	if r.PostForm == nil {
		r.PostForm = url.Values{}
	}
	var ups []ImageUpload
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, bodyRefusal(err)
		}
		name := part.FormName()
		switch {
		case part.FileName() == "":
			data, err := io.ReadAll(io.LimitReader(part, uiFormMax+1))
			if err != nil {
				return nil, bodyRefusal(err)
			}
			if len(data) > uiFormMax {
				return nil, refuse(413, "the form's %s is too large (at most %d MB)", name, uiFormMax>>20)
			}
			r.Form.Add(name, string(data))
			r.PostForm.Add(name, string(data))
		case name != "image":
			// not a field the chat takes; the reader skips it
		case len(ups) == maxChatImages:
			return nil, refuse(400, "a message can carry at most %d images or files; this one has more", maxChatImages)
		default:
			data, err := io.ReadAll(io.LimitReader(part, maxChatImageBytes+1))
			if err != nil {
				return nil, bodyRefusal(err)
			}
			ups = append(ups, ImageUpload{Name: part.FileName(), Data: data})
		}
		part.Close()
	}
	r.MultipartForm = &multipart.Form{Value: r.PostForm}
	return ups, nil
}

// formText is a textarea's words as typed, with the browser's CRLF line endings made LF,
// the same as the client does, so both record the same text.
func formText(r *http.Request, k string) string {
	return strings.TrimRight(strings.ReplaceAll(r.FormValue(k), "\r\n", "\n"), "\n")
}

// The page is in two halves (R-3B5K): the steward chat on the left, always there, and on the
// right the page the address names (Inbox & work, Projects & settings, a work
// item or a run). Every page carries both, so a reload or a bookmark brings back the same right
// panel; the page's script swaps only the right half when the owner follows a link in it, and
// only the left half when the owner moves between chats (layout.html).
//
// Which chat the left half shows: the address, on /chat/... (with Inbox & work on the right);
// otherwise the X-Imgr-Chat header, which the page's own refreshes send so each browser tab
// keeps its chat; otherwise the chatCookie, the last chat chosen in this browser; otherwise the
// first project's current chat. Each names a project, or a project and a past chat
// ("notes/C-3"), URI-encoded.
const chatCookie = "imgr_chat"

func (h *Hub) uiPage(route string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name, id := route, r.PathValue("id")
		chatSel, strict := "", false
		if name == "chat" {
			chatSel, strict, name, id = id, true, "home", ""
			if c := r.PathValue("chat"); c != "" {
				chatSel += "/" + c
			}
		} else if v := r.Header.Get("X-Imgr-Chat"); v != "" {
			chatSel, _ = url.PathUnescape(v)
		} else if c, err := r.Cookie(chatCookie); err == nil {
			chatSel, _ = url.PathUnescape(c.Value)
		}
		p, ok := h.buildSplitPage(name, id, chatSel, strict)
		if !ok {
			http.NotFound(w, r)
			return
		}
		p.Msg, p.Err, p.Active = r.URL.Query().Get("msg"), r.URL.Query().Get("err"), name
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		var buf bytes.Buffer
		err := uiTmpl.ExecuteTemplate(&buf, name+".html", p)
		w.Write(buf.Bytes())
		if err != nil {
			fmt.Fprintf(w, "<pre>template error: %s</pre>", template.HTMLEscapeString(err.Error()))
		}
	}
}

// buildPage is the page name names, with the first project's current chat on the left.
func (h *Hub) buildPage(name, id string) (*page, bool) {
	if name == "chat" {
		return h.buildSplitPage("home", "", id, true)
	}
	return h.buildSplitPage(name, id, "", false)
}

// buildSplitPage is the page name names on the right, with the chat chatSel names on the left
// (see chatCookie). When strict, a chatSel naming nothing that exists is not found; otherwise
// the left falls back to the first project's current chat.
func (h *Hub) buildSplitPage(name, id, chatSel string, strict bool) (*page, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := &page{Title: "Intent Manager", Version: fmt.Sprintf("%s:%d", h.boot, h.version), DefaultModel: h.model(), ServeModel: h.cfg.Model, RetainDays: h.retainDays(),
		MaxWorkers: h.maxWorkers(), ServeMaxWorkers: h.cfg.MaxWorkers,
		StewardModel: h.stewardModel(), StewardOn: !h.st.Settings.StewardOff,
		GuardOn: h.st.Settings.GuardOn, GuardSince: h.guardChanged(), GuardMissing: h.guardMissing,
		Stop: h.stopView(), Quota: h.quotaView(), QuotaURL: h.quotaURL(), QuotaDefaultURL: DefaultQuotaURL,
		StorageWarn: storageWarnFor(h.dataTotal(), h.storageWarnMB()), StorageWarnMB: h.storageWarnMB(),
		EnterNewline: h.st.Settings.ChatEnterNewline, CloseWhenMinimized: h.st.Settings.CloseWhenMinimized}
	for _, pr := range h.st.Projects {
		p.Projects = append(p.Projects, *pr)
	}
	p.ShownProjects = h.shownProjects()
	p.ProjectCol = len(p.ShownProjects) > 1
	mkItem := h.uiItemOf
	for _, r := range h.st.Reservations {
		p.Reservations = append(p.Reservations, *r)
	}
	for _, c := range h.deadlocks() {
		p.Deadlocks = append(p.Deadlocks, h.cycleText(c))
	}
	if !h.fillChat(p, chatSel) {
		if strict {
			return nil, false
		}
		// A remembered chat that is gone: its project's current chat, else the first project's.
		if proj, _, past := strings.Cut(chatSel, "/"); !past || !h.fillChat(p, proj) {
			h.fillChat(p, "")
		}
	}
	switch name {
	case "home":
		p.CommitBlocked = h.handCommitBlocked()
		h.fillInbox(p)
		for i := len(h.st.Items) - 1; i >= 0; i-- {
			it := h.st.Items[i]
			if h.archiveAllTakes(it) {
				p.EndedUnarchived++ // what "Archive all ended" takes: shown items only (R-70NW)
			}
			if h.itemHidden(it) {
				continue // a hidden project's ended item, archived or not (R-70NW)
			}
			p.Items = append(p.Items, mkItem(it))
			if it.ArchivedAt != "" {
				p.ArchivedCount++
			}
		}
		h.fillBoard(p)
	case "projects":
		p.Title = "Projects"
		p.CommitBlocked = h.handCommitBlocked()
		p.GuardHistory = h.guardHistory()
		p.CommitTasks = map[string]uncommittedGroup{}
		p.ProjectAudits, p.ProjectAuditOK, p.ProjectKits = map[string]*Audit{}, map[string]bool{}, map[string]string{}
		for _, pr := range h.st.Projects {
			p.ProjectKits[pr.Name] = kitLayout(pr.Path)
			if a := h.lastGlobalAudit(pr.ID); a != nil {
				p.ProjectAudits[pr.Name] = a.snapshot()
			}
			p.ProjectAuditOK[pr.Name] = auditable(pr)
		}
		for _, pr := range h.st.Projects {
			g := uncommittedGroup{Project: pr.Name}
			for _, it := range h.uncommitted(pr.ID) {
				g.Items = append(g.Items, it.ID)
			}
			if t := h.commitTaskOf(pr.ID); t != nil {
				g.Task = t.ID
			}
			p.CommitTasks[pr.Name] = g
		}
	case "storage":
		p.Title = "Storage"
		v := h.storageView()
		p.Storage = &v
	case "item":
		it := h.st.item(id)
		if it == nil {
			return nil, false
		}
		ui := mkItem(it)
		p.Item, p.Title = &ui, it.ID+": "+it.Title
		p.Progress = h.progressOf(&ui)
		for _, q := range h.st.Questions {
			if q.Item == it.ID {
				p.ItemQuestions = append(p.ItemQuestions, *q)
			}
		}
		for _, d := range h.st.Decisions {
			if d.Item == it.ID {
				p.ItemDecisions = append(p.ItemDecisions, *d)
			}
		}
		for _, n := range h.st.Notes {
			if n.Item == it.ID {
				p.ItemNotes = append(p.ItemNotes, *n)
			}
		}
		for _, fu := range h.st.Followups {
			if fu.Item == it.ID {
				p.ItemFollowups = append(p.ItemFollowups, *fu)
			}
		}
		for _, r := range h.runsOf(it.ID) {
			p.ItemRuns = append(p.ItemRuns, *r)
		}
		if a := h.st.audit(it.Audit); a != nil {
			p.ItemAudit = a.snapshot()
		}
		for _, e := range h.st.History {
			if e.Item == it.ID {
				p.History = append(p.History, *e)
			}
		}
	case "audit":
		a := h.st.audit(id)
		if a == nil || a.Item != "" || a.Parent != "" {
			return nil, false
		}
		p.AuditPage = h.uiAuditPageOf(a)
		p.Title = "Audit " + a.ID
	case "run":
		r := h.st.run(id)
		if r == nil {
			return nil, false
		}
		rc := *r
		p.Run, p.Title = &rc, rc.ID+" of "+rc.Worker
		p.RunLines = readRunLog(dataPath(h.cfg.Dir, "runs", rc.Log))
	}
	return p, true
}

// fillBoard makes Inbox & work's list from p.Items (newest first) and the global audits, each
// audit placed by when it was asked for (R-HGS2). The order of the items is left as it is.
// Callers hold h.mu.
func (h *Hub) fillBoard(p *page) {
	var audits []*uiAudit
	for i := len(h.st.Audits) - 1; i >= 0; i-- {
		a := h.st.Audits[i]
		if a.Item != "" {
			continue // an item's audit shows on its item's row
		}
		if h.archiveAllTakesAudit(a) {
			p.EndedUnarchived++
		}
		if h.auditHidden(a) {
			continue // a hidden project's ended audit (R-70NW)
		}
		ua := &uiAudit{Audit: a.snapshot()}
		if pr := h.st.project(a.Project); pr != nil {
			ua.ProjectName = pr.Name
		} else {
			ua.ProjectName = a.Project
		}
		_, ua.ProjectFindings = a.counts()
		if a.State == AuQueued && h.stopped() {
			ua.StopWait = stopWaitReason
		}
		if a.ArchivedAt != "" {
			p.ArchivedCount++
		}
		audits = append(audits, ua)
	}
	at := func(a *Audit) string {
		for _, t := range []string{a.CreatedAt, a.StartedAt, a.EndedAt} {
			if t != "" {
				return t
			}
		}
		return ""
	}
	j := 0
	for i := range p.Items {
		for j < len(audits) && at(audits[j].Audit) >= p.Items[i].CreatedAt {
			p.Board = append(p.Board, boardRow{Audit: audits[j]})
			j++
		}
		p.Board = append(p.Board, boardRow{Item: &p.Items[i]})
	}
	for ; j < len(audits); j++ {
		p.Board = append(p.Board, boardRow{Audit: audits[j]})
	}
}

// fillChat fills the left half: the steward chat sel names (see chatCookie), or the first shown
// project's current chat when sel is empty. It is false when sel names a project or a chat
// that isn't there. The caller holds h.mu.
func (h *Hub) fillChat(p *page, sel string) bool {
	p.ChatProject, p.ChatCur, p.ChatPast, p.ChatMsgs, p.ChatList = nil, nil, false, nil, nil
	p.StewardBusy, p.StewardQueued, p.ChatShown, p.ChatTotal = false, 0, 0, 0
	var pr *Project
	id, chatID, _ := strings.Cut(sel, "/")
	if id != "" {
		pr = h.st.project(id)
		if pr == nil {
			return false
		}
	} else if len(h.st.Projects) > 0 {
		pr = h.st.Projects[0]
		for _, q := range h.st.Projects { // the first project shown, if any is (R-70NW)
			if h.projectShown(q) {
				pr = q
				break
			}
		}
	}
	if pr != nil {
		pc := *pr
		p.ChatProject = &pc
		var cur *StewardChat
		if s := h.st.steward(pr.ID); s != nil {
			p.StewardBusy, p.StewardQueued = s.State == "running", len(s.Inbox)
			cur = h.st.stewardChat(s.Chat)
		}
		shown := cur
		if chatID != "" {
			c := h.st.stewardChat(chatID)
			if c == nil || c.Project != pr.ID {
				return false
			}
			shown, p.ChatPast = c, cur == nil || c.ID != cur.ID
		}
		if shown != nil {
			sc := *shown
			p.ChatCur = &sc
			for _, m := range h.chatMessages(shown.ID) {
				p.ChatMsgs = append(p.ChatMsgs, *m)
			}
		}
		p.ChatTotal = len(p.ChatMsgs)
		if !p.ChatPast && len(p.ChatMsgs) > 200 { // a past chat opened shows all of it
			p.ChatMsgs = p.ChatMsgs[len(p.ChatMsgs)-200:]
		}
		p.ChatShown = len(p.ChatMsgs)
		p.ChatList = h.chatSummaries(pr)
	}
	return true
}

// uiVersion is the hub's state version and what every page's header shows, once: what the
// event stream's events carry (events.go), with how many streams are open (one per browser,
// D-GQQK). The pages don't ask for it; they hear it on the stream.
func (h *Hub) uiVersion(w http.ResponseWriter, r *http.Request) {
	v, hdr := h.headerState()
	hdr["version"] = v
	hdr["boot"] = h.boot
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(hdr)
}

// uiRunLines sends a run's readable lines from the index the page already has, and whether
// the run has ended.
func (h *Hub) uiRunLines(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	run := h.st.run(r.PathValue("id"))
	var log string
	ended := true
	if run != nil {
		log, ended = run.Log, run.EndedAt != ""
	}
	h.mu.Unlock()
	if run == nil {
		http.NotFound(w, r)
		return
	}
	from, _ := strconv.Atoi(r.URL.Query().Get("from"))
	lines := readRunLog(dataPath(h.cfg.Dir, "runs", log))
	if from < 0 || from > len(lines) {
		from = len(lines)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"lines": lines[from:], "next": len(lines), "ended": ended})
}

// uiItemOf is a work item as the pages show it. Callers hold h.mu.
func (h *Hub) uiItemOf(it *Item) uiItem {
	ui := uiItem{Item: *it, Unconfirmed: h.unconfirmed(it.ID), WaitsFor: h.waitViews(it), Reserved: h.reservedOf(it), IsEnded: it.Ended(),
		CommitText: strings.TrimSpace(h.commitText(it))}
	if it.Status == StWaiting {
		ui.StartWait = h.startWaitText(it)
	}
	if it.waitsToStart() && len(it.Expected) > 0 {
		ui.NotBlocking = notBlockingText
	}
	ui.QuotaWait = h.quotaWaitText(it)
	ui.StopWait = h.stopWaitText(it)
	ui.PrereqList, ui.Dependents, ui.PrereqEditable = h.prereqViews(it.Prereqs), h.dependentViews(it.ID), it.notStarted()
	if it.Status == StWaiting {
		ui.PrereqStuck, ui.StuckPrereqs = h.prereqStuckText(it), h.prereqsStuck(it)
		ui.StartStuck = h.startStuckText(it)
	}
	if c := h.deadlockOf(it.ID); c != nil {
		ui.Deadlock = h.cycleText(c)
	}
	for _, v := range ui.WaitsFor {
		ui.NeedsOwner = ui.NeedsOwner || v.NeedsOwner
	}
	if pr := h.st.project(it.Project); pr != nil {
		ui.ProjectName = pr.Name
	}
	if a := h.st.audit(it.Audit); a != nil && !a.ended() && !it.Ended() {
		ui.AuditGoing = a.snapshot()
	}
	return ui
}

// fillInbox fills the inbox's sections on Inbox & work (R-ZYGD): Questions, Held items,
// Proposals to approve, Decided for you, Blocked or waiting (p.Deadlocks, filled first, and
// the items blocked or stuck waiting) and Waiting to be committed. The tray's top layer reads
// the same sections (traylayers). Callers hold h.mu.
func (h *Hub) fillInbox(p *page) {
	for _, q := range h.st.Questions {
		if it := h.st.item(q.Item); q.Open() && it != nil && !it.Ended() {
			p.Questions = append(p.Questions, uiQuestion{*q, it.Title})
		}
	}
	for i := len(h.st.Items) - 1; i >= 0; i-- {
		it := h.st.Items[i]
		switch it.Status {
		case StHeld:
			p.Held = append(p.Held, h.uiItemOf(it))
		case StProposed:
			p.Proposed = append(p.Proposed, h.uiItemOf(it))
		case StWaiting:
			// Only when what it waits for won't end without the owner (R-R7KW); an item
			// waiting on work still on its way, or held back by the stop or the quota
			// throttle, shows on the work list alone.
			if ui := h.uiItemOf(it); (ui.PrereqStuck != "" || ui.StartStuck != "") && ui.Deadlock == "" && !ui.NeedsOwner {
				p.Waiting = append(p.Waiting, ui)
			}
		}
		if it.Ended() { // an ended item waits for nothing; skipping it keeps the tray's poll cheap
			continue
		}
		if ui := h.uiItemOf(it); ui.NeedsOwner && ui.Deadlock == "" {
			p.Blocked = append(p.Blocked, ui)
		}
	}
	for _, d := range h.st.Decisions {
		if d.Status == "unconfirmed" {
			t := ""
			if it := h.st.item(d.Item); it != nil {
				t = it.Title
			}
			p.Digest = append(p.Digest, uiDecision{*d, t})
		}
	}
	for _, pr := range h.st.Projects {
		g := uncommittedGroup{Project: pr.Name}
		for _, it := range h.uncommitted(pr.ID) {
			g.Items = append(g.Items, it.ID)
		}
		if t := h.commitTaskOf(pr.ID); t != nil {
			g.Task = t.ID
		}
		if len(g.Items) > 0 || g.Task != "" {
			p.Uncommitted = append(p.Uncommitted, g)
			p.CommitCount += len(g.Items)
			if g.Task != "" {
				p.CommitCount++
			}
		}
	}
	p.BlockedCount = len(p.Deadlocks) + len(p.Blocked) + len(p.Waiting)
}

// uiAuditPage is a global audit's page: its coverage, its parts, and every verdict.
type uiAuditPage struct {
	*Audit      // a snapshot, its findings gathered from the parts
	ProjectName string
	Counts      []CoverCount
	Groups      []uiVerdictGroup
	Uncovered   []*CoverItem
	PartsDone   int
	PartsTotal  int
	Complete    bool
}

func (a uiAuditPage) IsEnded() bool { return a.ended() }

func (a uiAuditPage) StateClass() string { return uiAudit{Audit: a.Audit}.StateClass() }

// PartClass is the badge style for a part's state.
func (uiAuditPage) PartClass(state string) string { return uiAudit{Audit: &Audit{State: state}}.StateClass() }

// uiVerdictGroup is one kind's items with their verdicts.
type uiVerdictGroup struct {
	Kind, Name string
	Checked    int
	Rows       []uiVerdictRow
}

type uiVerdictRow struct {
	ID, Title, Verdict, Reason, Part string
	Where                            []string
	Problem                          bool // the verdict is one that carries a finding
}

// uiAuditPageOf builds the page of a global audit. Callers hold h.mu.
func (h *Hub) uiAuditPageOf(a *Audit) *uiAuditPage {
	snap := a.snapshot()
	snap.gather()
	u := &uiAuditPage{Audit: snap, ProjectName: a.Project, Counts: snap.Coverage(), Uncovered: snap.Uncovered()}
	if pr := h.st.project(a.Project); pr != nil {
		u.ProjectName = pr.Name
	}
	u.PartsDone, u.PartsTotal = snap.PartsDone()
	u.Complete = snap.State == AuDone
	type given struct {
		v    *AuditVerdict
		part string
	}
	have := map[string]given{}
	for _, p := range snap.Parts {
		for _, v := range p.Verdicts {
			have[v.Kind+":"+v.ID] = given{v, p.ID}
		}
	}
	for _, k := range coverKinds {
		g := uiVerdictGroup{Kind: k, Name: coverNames[k]}
		for _, c := range snap.Manifest {
			if c.Kind != k {
				continue
			}
			row := uiVerdictRow{ID: c.ID, Title: c.Title, Where: c.Where, Verdict: "no verdict"}
			if gv, ok := have[c.Key()]; ok {
				row.Verdict, row.Reason, row.Part, row.Problem = gv.v.Verdict, gv.v.Reason, gv.part, verdictSets[k][gv.v.Verdict]
				g.Checked++
			}
			g.Rows = append(g.Rows, row)
		}
		if len(g.Rows) > 0 {
			u.Groups = append(u.Groups, g)
		}
	}
	return u
}
