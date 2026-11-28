package hub

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The UI: server-rendered pages on the same operations the API calls, with small live
// updates over server-sent events. It does only what the command line does (I-G4SX).

//go:embed ui/*.html
var uiFiles embed.FS

var uiTmpl = template.Must(template.New("").Funcs(template.FuncMap{
	"short": func(s string, n int) string { return oneLine(s, n) },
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
	DefaultModel    string
	DigestCount     int
	ServeModel      string
	RetainDays      int
}

func (h *Hub) uiRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", h.uiPage("home"))
	mux.HandleFunc("GET /digest", h.uiPage("digest"))
	mux.HandleFunc("GET /projects", h.uiPage("projects"))
	mux.HandleFunc("GET /items/{id}", h.uiPage("item"))
	mux.HandleFunc("GET /runs/{id}", h.uiPage("run"))
	mux.HandleFunc("GET /events", h.uiEvents)
	mux.HandleFunc("GET /runs/{id}/stream", h.uiRunStream)

	post := func(path string, do func(r *http.Request) (string, error)) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			_ = r.ParseForm()
			msg, err := do(r)
			back := r.FormValue("back")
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
		return h.ChangeSettings(r.FormValue("model"), r.FormValue("retain_days"))
	})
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
	p := &page{Title: "Intent Manager", DefaultModel: h.model(), ServeModel: h.cfg.Model, RetainDays: h.retainDays()}
	for _, pr := range h.st.Projects {
		p.Projects = append(p.Projects, *pr)
	}
	mkItem := func(it *Item) uiItem {
		ui := uiItem{Item: *it, Unconfirmed: h.unconfirmed(it.ID)}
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

func sseStart(w http.ResponseWriter) (http.Flusher, bool) {
	fl, ok := w.(http.Flusher)
	if !ok {
		return nil, false
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	return fl, true
}

// uiEvents tells open pages that something changed, so they refresh.
func (h *Hub) uiEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := sseStart(w)
	if !ok {
		return
	}
	ch := h.events.subscribe("changed")
	defer h.events.unsubscribe(ch)
	fmt.Fprint(w, ": hello\n\n")
	fl.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			fmt.Fprint(w, "event: changed\ndata: {}\n\n")
			fl.Flush()
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

// uiRunStream sends a run's new lines as they arrive.
func (h *Hub) uiRunStream(w http.ResponseWriter, r *http.Request) {
	fl, ok := sseStart(w)
	if !ok {
		return
	}
	ch := h.events.subscribe("run:" + r.PathValue("id"))
	defer h.events.unsubscribe(ch)
	fmt.Fprint(w, ": hello\n\n")
	fl.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			lines := describe([]byte(ev[1]))
			if len(lines) == 0 {
				continue
			}
			data, _ := json.Marshal(lines)
			fmt.Fprintf(w, "event: lines\ndata: %s\n\n", data)
			fl.Flush()
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}
