package hub

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The UI: server-rendered pages on the same operations the API calls, with small live
// updates by polling: a page asks every two seconds whether anything changed. A held-open
// stream per page would use up the browser's six connections per site after a few tabs. It does only what the command line does (I-G4SX).

//go:embed ui/*.html
var uiFiles embed.FS

var uiTmpl = template.Must(template.New("").Funcs(template.FuncMap{
	"short": func(s string, n int) string { return oneLine(s, n) },
	"md":    renderMarkdown,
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

type uiItem struct {
	Item
	ProjectName string
	Unconfirmed int
	CommitText  string // where its commit stands (commit.go)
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
	Active          string
	Questions       []uiQuestion
	Held, Proposed  []uiItem
	Items           []uiItem
	Uncommitted     []uncommittedGroup // per project: done items waiting to be committed by hand (commit.go)
	Projects        []Project
	Digest          []uiDecision
	Item            *uiItem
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
	StewardBusy     bool
	StewardQueued   int
	StewardModel    string
	StewardOn       bool
	DefaultModel    string
	DigestCount     int
	ServeModel      string
	RetainDays      int
}

func (h *Hub) uiRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", h.uiPage("home"))
	mux.HandleFunc("GET /digest", h.uiPage("digest"))
	mux.HandleFunc("GET /projects", h.uiPage("projects"))
	mux.HandleFunc("GET /chat", h.uiPage("chat"))
	mux.HandleFunc("GET /chat/{id}", h.uiPage("chat"))
	mux.HandleFunc("GET /items/{id}", h.uiPage("item"))
	mux.HandleFunc("GET /runs/{id}", h.uiPage("run"))
	mux.HandleFunc("GET /ui/version", h.uiVersion)
	mux.HandleFunc("GET /ui/runs/{id}/lines", h.uiRunLines)

	post := func(path string, do func(r *http.Request) (string, error)) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			_ = r.ParseForm()
			msg, err := do(r)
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
		return h.ChangeSettings(r.FormValue("model"), r.FormValue("retain_days"), r.FormValue("steward_model"), r.FormValue("steward"))
	})
	post("/ui/projects/{id}/commit-done", func(r *http.Request) (string, error) { return h.CommitDone(r.PathValue("id")) })
	post("/ui/projects/{id}/commit-per-item", func(r *http.Request) (string, error) {
		return h.SetCommitPerItem(r.PathValue("id"), r.FormValue("commit_per_item"))
	})
	post("/ui/chat", func(r *http.Request) (string, error) { return h.Chat(r.FormValue("project"), formText(r, "text")) })
	post("/ui/items", func(r *http.Request) (string, error) {
		var cites []string
		for _, c := range strings.FieldsFunc(r.FormValue("cites"), func(c rune) bool { return c == ',' || c == ' ' }) {
			cites = append(cites, c)
		}
		return h.AddItem(NewItem{Project: r.FormValue("project"), Title: r.FormValue("title"), Goal: formText(r, "goal"),
			Checks: formText(r, "checks"), Model: r.FormValue("model"), Cites: cites, Approve: r.FormValue("approve") == "on"})
	})
	post("/ui/items/{id}/approve", func(r *http.Request) (string, error) { return h.Approve(r.PathValue("id")) })
	post("/ui/items/{id}/stop", func(r *http.Request) (string, error) { return h.StopItem(r.PathValue("id")) })
	post("/ui/items/{id}/model", func(r *http.Request) (string, error) {
		return h.SetItemModel(r.PathValue("id"), r.FormValue("model"))
	})
	post("/ui/items/{id}/reply", func(r *http.Request) (string, error) { return h.Reply(r.PathValue("id"), formText(r, "text")) })
	post("/ui/questions/{id}/answer", func(r *http.Request) (string, error) {
		return h.Answer(r.PathValue("id"), formText(r, "answer"))
	})
	post("/ui/decisions/{id}/confirm", func(r *http.Request) (string, error) { return h.Confirm(r.PathValue("id")) })
	post("/ui/decisions/{id}/overturn", func(r *http.Request) (string, error) {
		return h.Overturn(r.PathValue("id"), formText(r, "text"))
	})
	post("/ui/workers/{id}/release", func(r *http.Request) (string, error) { return h.ReleaseWorker(r.PathValue("id")) })
}

// formText is a textarea's words as typed, with the browser's CRLF line endings made LF,
// the same as the client does, so both record the same text.
func formText(r *http.Request, k string) string {
	return strings.TrimRight(strings.ReplaceAll(r.FormValue(k), "\r\n", "\n"), "\n")
}

func (h *Hub) uiPage(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := h.buildPage(name, r.PathValue("id"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		p.Msg, p.Err, p.Active = r.URL.Query().Get("msg"), r.URL.Query().Get("err"), name
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := uiTmpl.ExecuteTemplate(w, name+".html", p); err != nil {
			fmt.Fprintf(w, "<pre>template error: %s</pre>", template.HTMLEscapeString(err.Error()))
		}
	}
}

func (h *Hub) buildPage(name, id string) (*page, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := &page{Title: "Intent Manager", DefaultModel: h.model(), ServeModel: h.cfg.Model, RetainDays: h.retainDays(),
		StewardModel: h.stewardModel(), StewardOn: !h.st.Settings.StewardOff}
	for _, pr := range h.st.Projects {
		p.Projects = append(p.Projects, *pr)
	}
	mkItem := func(it *Item) uiItem {
		ui := uiItem{Item: *it, Unconfirmed: h.unconfirmed(it.ID), CommitText: strings.TrimSpace(h.commitText(it))}
		if pr := h.st.project(it.Project); pr != nil {
			ui.ProjectName = pr.Name
		}
		return ui
	}
	for _, d := range h.st.Decisions {
		if d.Status == "unconfirmed" {
			p.DigestCount++
		}
	}
	for _, r := range h.st.Reservations {
		p.Reservations = append(p.Reservations, *r)
	}
	switch name {
	case "home":
		for _, q := range h.st.Questions {
			if it := h.st.item(q.Item); q.Open() && it != nil && !it.Ended() {
				p.Questions = append(p.Questions, uiQuestion{*q, it.Title})
			}
		}
		for i := len(h.st.Items) - 1; i >= 0; i-- {
			it := h.st.Items[i]
			switch it.Status {
			case StHeld:
				p.Held = append(p.Held, mkItem(it))
			case StProposed:
				p.Proposed = append(p.Proposed, mkItem(it))
			}
			p.Items = append(p.Items, mkItem(it))
		}
		for _, d := range h.st.Decisions {
			if d.Status == "unconfirmed" {
				p.Digest = append(p.Digest, uiDecision{D: *d})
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
			}
		}
	case "digest":
		p.Title = "Decided on your behalf"
		for _, d := range h.st.Decisions {
			if d.Status == "unconfirmed" {
				t := ""
				if it := h.st.item(d.Item); it != nil {
					t = it.Title
				}
				p.Digest = append(p.Digest, uiDecision{*d, t})
			}
		}
	case "projects":
		p.Title = "Projects"
	case "chat":
		p.Title = "Steward"
		var pr *Project
		if id != "" {
			pr = h.st.project(id)
			if pr == nil {
				return nil, false
			}
		} else if len(h.st.Projects) > 0 {
			pr = h.st.Projects[0]
		}
		if pr != nil {
			pc := *pr
			p.ChatProject, p.Title = &pc, "Steward of "+pr.Name
			for _, m := range h.st.Chat {
				if m.Project == pr.ID {
					p.ChatMsgs = append(p.ChatMsgs, *m)
				}
			}
			if len(p.ChatMsgs) > 200 {
				p.ChatMsgs = p.ChatMsgs[len(p.ChatMsgs)-200:]
			}
			if s := h.st.steward(pr.ID); s != nil {
				p.StewardBusy, p.StewardQueued = s.State == "running", len(s.Inbox)
			}
		}
	case "item":
		it := h.st.item(id)
		if it == nil {
			return nil, false
		}
		ui := mkItem(it)
		p.Item, p.Title = &ui, it.ID+": "+it.Title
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
		for _, e := range h.st.History {
			if e.Item == it.ID {
				p.History = append(p.History, *e)
			}
		}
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

// uiVersion tells a page whether anything changed since it last looked.
func (h *Hub) uiVersion(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	v := h.version
	h.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprintf(w, `{"version":%d}`, v)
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
