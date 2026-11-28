package hub

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"intent-mgr/internal/cli"
)

// Field is one field of a request body.
type Field struct {
	Name, Type, Desc string // Type: string, boolean or array (of strings)
	Required         bool
}

// Route is one REST endpoint. The OpenAPI description is generated from these, and the
// client's command table is checked against them, so the three can't drift apart.
type Route struct {
	Method, Path, Summary string
	Role                  string // who may call it: "owner", "worker", "steward", or several, comma-separated
	Fields                []Field
	handle                func(h *Hub, c *call) (string, error)
}

type call struct {
	role    string // "owner", "worker" or "steward"
	worker  string // the worker's or steward's name; "" for the owner
	project string // the steward's project
	id      string
	body    map[string]any
}

func (c *call) str(k string) string { s, _ := c.body[k].(string); return s }
func (c *call) flag(k string) bool  { b, _ := c.body[k].(bool); return b }
func (c *call) list(k string) []string {
	var out []string
	for _, v := range anyList(c.body[k]) {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func f(name, typ, desc string, req bool) Field { return Field{name, typ, desc, req} }

// Routes is the whole API.
var Routes = []Route{
	{"POST", "/v1/questions", "Record a blocking question for the owner; returns at once.", "worker",
		[]Field{f("question", "string", "the question", true), f("recommendation", "string", "what the worker would do", false)},
		func(h *Hub, c *call) (string, error) {
			return h.Ask(c.worker, c.str("question"), c.str("recommendation"))
		}},
	{"POST", "/v1/decisions", "Record a provisional decision for the owner to confirm or overturn.", "worker",
		[]Field{f("decision", "string", "the decision and why", true)},
		func(h *Hub, c *call) (string, error) { return h.ProposeDecision(c.worker, c.str("decision")) }},
	{"POST", "/v1/notes", "Leave a note for the record.", "worker",
		[]Field{f("note", "string", "the note", true)},
		func(h *Hub, c *call) (string, error) { return h.AddNote(c.worker, c.str("note")) }},
	{"POST", "/v1/reports", "Report the outcome of the worker's item.", "worker",
		[]Field{f("status", "string", "done, blocked or failed", true), f("summary", "string", "what happened", true)},
		func(h *Hub, c *call) (string, error) { return h.Report(c.worker, c.str("status"), c.str("summary")) }},
	{"POST", "/v1/followups", "Propose a follow-up work item.", "worker",
		[]Field{f("title", "string", "short title", true), f("body", "string", "what and why", true)},
		func(h *Hub, c *call) (string, error) { return h.Followup(c.worker, c.str("title"), c.str("body")) }},
	{"POST", "/v1/reservations", "Reserve files (advisory).", "worker",
		[]Field{f("paths", "array", "paths relative to the project root", true), f("reason", "string", "what for", false)},
		func(h *Hub, c *call) (string, error) { return h.Reserve(c.worker, c.list("paths"), c.str("reason")) }},
	{"POST", "/v1/reservations/release", "Release reserved files.", "worker",
		[]Field{f("paths", "array", "paths relative to the project root", true)},
		func(h *Hub, c *call) (string, error) { return h.Unreserve(c.worker, c.list("paths")) }},
	{"GET", "/v1/reservations", "List reservations.", "owner,worker,steward", nil,
		func(h *Hub, c *call) (string, error) { return h.ReservationsText(), nil }},
	{"POST", "/v1/claim", "Claim the worker's item (already claimed at start).", "worker", nil,
		func(h *Hub, c *call) (string, error) { return h.Claim(c.worker) }},
	{"POST", "/v1/read-intent", "Show requirements by ID, or the vision.", "worker",
		[]Field{f("ids", "array", "requirement IDs; empty for the vision", false)},
		func(h *Hub, c *call) (string, error) { return h.ReadIntent(c.worker, c.list("ids")) }},
	{"GET", "/v1/whoami", "Who the caller is.", "owner,worker,steward", nil,
		func(h *Hub, c *call) (string, error) { return h.Whoami(c.worker) }},

	{"POST", "/v1/blocks", "The command guard reports a command it refused (called by imgr guard, not the client).", "worker,steward",
		[]Field{f("tool", "string", "Bash or PowerShell", true), f("command", "string", "the command", true),
			f("rule", "string", "the rule that fired", true), f("reason", "string", "why", false)},
		func(h *Hub, c *call) (string, error) {
			return h.RecordBlock(c.worker, GuardBlock{Tool: c.str("tool"), Command: c.str("command"), Rule: c.str("rule"), Reason: c.str("reason")})
		}},
	{"POST", "/v1/capture", "Record the owner's chat messages as one intent entry, from their stored words.", "steward",
		[]Field{f("messages", "array", "message IDs", true), f("slug", "string", "short name for the entry", true),
			f("questions", "array", "the steward's words they answer, quoted exactly", false), f("tags", "array", "tags", false)},
		func(h *Hub, c *call) (string, error) {
			return h.Capture(c.worker, c.list("messages"), c.list("questions"), c.str("slug"), c.list("tags"))
		}},
	{"POST", "/v1/items/propose", "Propose a work item; the owner approves its checks.", "steward",
		[]Field{f("title", "string", "short title", true), f("goal", "string", "the goal", true),
			f("cites", "array", "requirement IDs", false), f("checks", "string", "acceptance checks", false),
			f("model", "string", "worker model", false), f("followup", "string", "the follow-up it comes from", false)},
		func(h *Hub, c *call) (string, error) {
			return h.ProposeItem(c.worker, NewItem{Title: c.str("title"), Goal: c.str("goal"), Checks: c.str("checks"),
				Model: c.str("model"), Cites: c.list("cites")}, c.str("followup"))
		}},
	{"POST", "/v1/followups/{id}/set-aside", "Set a proposed follow-up aside, with a reason.", "steward",
		[]Field{f("reason", "string", "why", true)},
		func(h *Hub, c *call) (string, error) { return h.SetAside(c.worker, c.id, c.str("reason")) }},
	{"POST", "/v1/questions/{id}/merge", "Merge a question into another, so one answer reaches both workers.", "steward",
		[]Field{f("into", "string", "the question it repeats", true)},
		func(h *Hub, c *call) (string, error) { return h.MergeQuestion(c.worker, c.id, c.str("into")) }},
	{"POST", "/v1/questions/{id}/restate", "Add the steward's restatement of a question, in the owner's terms.", "steward",
		[]Field{f("text", "string", "the restatement", true)},
		func(h *Hub, c *call) (string, error) { return h.Restate(c.worker, c.id, c.str("text")) }},
	{"POST", "/v1/items/{id}/flag", "Flag a work item that new intent touches.", "steward",
		[]Field{f("reason", "string", "what touches it", true)},
		func(h *Hub, c *call) (string, error) { return h.FlagItem(c.worker, c.id, c.str("reason")) }},
	{"POST", "/v1/commit-docs", "Commit the current-view documents through the kit.", "steward",
		[]Field{f("message", "string", "commit message", true)},
		func(h *Hub, c *call) (string, error) { return h.CommitDocs(c.worker, c.str("message")) }},

	{"POST", "/v1/chat", "Send the owner's message to a project's steward.", "owner",
		[]Field{f("project", "string", "project name", true), f("text", "string", "the owner's words", true)},
		func(h *Hub, c *call) (string, error) { return h.Chat(c.str("project"), c.str("text")) }},
	{"GET", "/v1/chat/{id}/reply", "The steward's reply to a message; 202 while it is pending.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.ChatReply(c.id) }},
	{"GET", "/v1/projects/{id}/chat", "The end of a project's chat.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.ChatLog(c.id) }},

	{"POST", "/v1/projects", "Register a project folder.", "owner",
		[]Field{f("path", "string", "the project folder", true), f("name", "string", "short name", false)},
		func(h *Hub, c *call) (string, error) { return h.AddProject(c.str("path"), c.str("name")) }},
	{"POST", "/v1/settings", "Show the hub's settings, or change them.", "owner",
		[]Field{f("model", "string", "worker model; 'default' for the one imgr serve was given", false),
			f("retain_days", "string", "days after it ends that a work item is deleted from the hub", false),
			f("steward_model", "string", "the steward's model; 'default' for opus", false),
			f("steward", "string", "on or off: whether workers' questions and follow-ups go to the steward", false)},
		func(h *Hub, c *call) (string, error) {
			return h.ChangeSettings(c.str("model"), c.str("retain_days"), c.str("steward_model"), c.str("steward"))
		}},
	{"POST", "/v1/projects/{id}/settings", "Show a project's settings, or change them.", "owner",
		[]Field{f("commit_per_item", "string", "on or off: whether each work item is committed when it is done (on by default)", false)},
		func(h *Hub, c *call) (string, error) { return h.SetCommitPerItem(c.id, c.str("commit_per_item")) }},
	{"POST", "/v1/projects/{id}/commit-done", "Start a commit task for a project's done work items that aren't committed, in one commit.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.CommitDone(c.id) }},
	{"GET", "/v1/projects", "List projects.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.ProjectsText(), nil }},
	{"POST", "/v1/items", "Add a work item.", "owner",
		[]Field{f("project", "string", "project name", true), f("title", "string", "short title", true),
			f("goal", "string", "the goal", true), f("cites", "array", "requirement IDs", false),
			f("checks", "string", "acceptance checks", false), f("model", "string", "worker model", false),
			f("approve", "boolean", "approve the checks now", false)},
		func(h *Hub, c *call) (string, error) {
			return h.AddItem(NewItem{Project: c.str("project"), Title: c.str("title"), Goal: c.str("goal"),
				Checks: c.str("checks"), Model: c.str("model"), Cites: c.list("cites"), Approve: c.flag("approve")})
		}},
	{"GET", "/v1/items", "List work items.", "owner,steward", nil,
		func(h *Hub, c *call) (string, error) { return h.ItemsText(c.project), nil }},
	{"GET", "/v1/items/{id}", "Show a work item.", "owner,steward", nil,
		func(h *Hub, c *call) (string, error) { return h.ItemText(c.id) }},
	{"POST", "/v1/items/{id}/approve", "Approve a work item's acceptance checks.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.Approve(c.id) }},
	{"POST", "/v1/items/{id}/model", "Change the model a work item's runs use, from the next run on.", "owner",
		[]Field{f("model", "string", "the model; 'default' for the hub's", true)},
		func(h *Hub, c *call) (string, error) { return h.SetItemModel(c.id, c.str("model")) }},
	{"POST", "/v1/items/{id}/stop", "Stop a work item for good.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.StopItem(c.id) }},
	{"POST", "/v1/items/{id}/reply", "Reply to a held work item; recorded as intent, then the worker resumes.", "owner",
		[]Field{f("text", "string", "the owner's words", true)},
		func(h *Hub, c *call) (string, error) { return h.Reply(c.id, c.str("text")) }},
	{"GET", "/v1/inbox", "What waits for the owner.", "owner,steward", nil,
		func(h *Hub, c *call) (string, error) { return h.InboxText(), nil }},
	{"POST", "/v1/questions/{id}/answer", "Answer a question; recorded as intent, then given to the worker.", "owner",
		[]Field{f("answer", "string", "the owner's words", true)},
		func(h *Hub, c *call) (string, error) { return h.Answer(c.id, c.str("answer")) }},
	{"GET", "/v1/digest", "Decisions made on the owner's behalf, not yet confirmed.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.DigestText(), nil }},
	{"POST", "/v1/decisions/{id}/confirm", "Confirm a provisional decision.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.Confirm(c.id) }},
	{"POST", "/v1/decisions/{id}/overturn", "Overturn a provisional decision; recorded as intent.", "owner",
		[]Field{f("text", "string", "what the owner wants instead", true)},
		func(h *Hub, c *call) (string, error) { return h.Overturn(c.id, c.str("text")) }},
	{"GET", "/v1/runs/{id}", "Show a run.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.RunText(c.id) }},
	{"POST", "/v1/workers/{id}/release", "Release a worker's reservations.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.ReleaseWorker(c.id) }},
}

// Handler serves the API, the OpenAPI description and the UI.
func (h *Hub) Handler() http.Handler {
	mux := http.NewServeMux()
	for i := range Routes {
		r := &Routes[i]
		mux.HandleFunc(r.Method+" "+r.Path, func(w http.ResponseWriter, req *http.Request) { h.serveRoute(r, w, req) })
	}
	mux.HandleFunc("GET /v1/openapi.json", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(OpenAPI(h.url))
	})
	h.uiRoutes(mux)
	return localOnly(mux)
}

var loopbackHost = regexp.MustCompile(`^(localhost|127\.0\.0\.1|\[::1\])(:\d+)?$`)

// localOnly refuses requests whose Host isn't loopback (against DNS rebinding) and form
// posts from another site.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopbackHost.MatchString(r.Host) {
			http.Error(w, "the hub only answers on localhost", http.StatusForbidden)
			return
		}
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			if ip := net.ParseIP(host); ip != nil && !ip.IsLoopback() {
				http.Error(w, "the hub only answers on localhost", http.StatusForbidden)
				return
			}
		}
		if r.Method == http.MethodPost {
			if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "same-site" {
				http.Error(w, "cross-site request refused", http.StatusForbidden)
				return
			}
			if o := r.Header.Get("Origin"); o != "" && o != "null" && strings.TrimPrefix(strings.TrimPrefix(o, "http://"), "https://") != r.Host {
				http.Error(w, "cross-origin request refused", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, code int, key, text string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{key: text})
}

func (h *Hub) serveRoute(r *Route, w http.ResponseWriter, req *http.Request) {
	tok := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
	c := &call{id: req.PathValue("id"), body: map[string]any{}}
	switch {
	case tok != "" && tok == h.ownerToken:
		c.role = "owner"
	default:
		h.mu.Lock()
		if wk := h.st.workerByToken(tok); tok != "" && wk != nil {
			c.role, c.worker = "worker", wk.Name
		} else if s := h.st.stewardByToken(tok); tok != "" && s != nil {
			c.role, c.worker, c.project = "steward", s.Name, s.Project
		}
		h.mu.Unlock()
		if c.role == "" {
			reply(w, 401, "error", "unknown token")
			return
		}
	}
	if !cli.Allows(r.Role, c.role) {
		reply(w, 403, "error", "that command isn't for the "+c.role)
		return
	}
	if req.Method == http.MethodPost {
		data, err := io.ReadAll(io.LimitReader(req.Body, 4<<20))
		if err != nil {
			reply(w, 400, "error", "unreadable body")
			return
		}
		if len(strings.TrimSpace(string(data))) > 0 {
			if err := json.Unmarshal(data, &c.body); err != nil {
				reply(w, 400, "error", "the body is not a JSON object")
				return
			}
		}
		if err := checkBody(r, c.body); err != nil {
			reply(w, 400, "error", err.Error())
			return
		}
	}
	out, err := r.handle(h, c)
	if err != nil {
		code := 500
		var he *hubError
		if errors.As(err, &he) {
			code = he.code
		}
		if code == http.StatusAccepted {
			reply(w, code, "result", err.Error())
			return
		}
		reply(w, code, "error", err.Error())
		return
	}
	reply(w, 200, "result", out)
}

func checkBody(r *Route, body map[string]any) error {
	known := map[string]Field{}
	for _, f := range r.Fields {
		known[f.Name] = f
	}
	for k, v := range body {
		fd, ok := known[k]
		if !ok {
			return fmt.Errorf("unknown field %q", k)
		}
		switch fd.Type {
		case "string":
			if _, ok := v.(string); !ok {
				return fmt.Errorf("field %q must be a string", k)
			}
		case "boolean":
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("field %q must be true or false", k)
			}
		case "array":
			for _, x := range anyList(v) {
				if _, ok := x.(string); !ok {
					return fmt.Errorf("field %q must be a list of strings", k)
				}
			}
			if _, ok := v.([]any); !ok {
				return fmt.Errorf("field %q must be a list of strings", k)
			}
		}
	}
	for _, fd := range r.Fields {
		if !fd.Required {
			continue
		}
		v, ok := body[fd.Name]
		empty := !ok
		if s, isStr := v.(string); isStr && strings.TrimSpace(s) == "" {
			empty = true
		}
		if l, isList := v.([]any); isList && len(l) == 0 {
			empty = true
		}
		if empty {
			return fmt.Errorf("missing %q", fd.Name)
		}
	}
	return nil
}

// OpenAPI is the API's description, generated from Routes.
func OpenAPI(server string) map[string]any {
	paths := map[string]any{}
	result := map[string]any{"$ref": "#/components/schemas/Result"}
	errRef := map[string]any{"$ref": "#/components/schemas/Error"}
	for _, r := range Routes {
		op := map[string]any{
			"summary":     r.Summary,
			"operationId": operationID(r),
			"tags":        []string{r.Role},
			"responses": map[string]any{
				"200":     map[string]any{"description": "accepted; a plain-text result", "content": map[string]any{"application/json": map[string]any{"schema": result}}},
				"default": map[string]any{"description": "refused", "content": map[string]any{"application/json": map[string]any{"schema": errRef}}},
			},
		}
		if strings.Contains(r.Path, "{id}") {
			op["parameters"] = []any{map[string]any{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}}}
		}
		if r.Method == "POST" && len(r.Fields) > 0 {
			props := map[string]any{}
			var req []string
			for _, fd := range r.Fields {
				s := map[string]any{"type": fd.Type, "description": fd.Desc}
				if fd.Type == "array" {
					s["items"] = map[string]any{"type": "string"}
				}
				props[fd.Name] = s
				if fd.Required {
					req = append(req, fd.Name)
				}
			}
			schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
			if len(req) > 0 {
				schema["required"] = req
			}
			op["requestBody"] = map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": schema}}}
		}
		pi, _ := paths[r.Path].(map[string]any)
		if pi == nil {
			pi = map[string]any{}
			paths[r.Path] = pi
		}
		pi[strings.ToLower(r.Method)] = op
	}
	return map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{"title": "Intent Manager hub", "version": "1",
			"description": "Generated from the hub's route table. Every call needs a bearer token: the owner's (hub.json) or a worker's (IMGR_TOKEN)."},
		"servers":  []any{map[string]any{"url": server}},
		"security": []any{map[string]any{"bearer": []string{}}},
		"paths":    paths,
		"components": map[string]any{
			"securitySchemes": map[string]any{"bearer": map[string]any{"type": "http", "scheme": "bearer"}},
			"schemas": map[string]any{
				"Result": map[string]any{"type": "object", "required": []string{"result"}, "properties": map[string]any{"result": map[string]any{"type": "string"}}},
				"Error":  map[string]any{"type": "object", "required": []string{"error"}, "properties": map[string]any{"error": map[string]any{"type": "string"}}},
			},
		},
	}
}

func operationID(r Route) string {
	parts := strings.FieldsFunc(r.Path, func(c rune) bool { return c == '/' || c == '{' || c == '}' || c == '-' })
	var b strings.Builder
	b.WriteString(strings.ToLower(r.Method))
	for _, p := range parts {
		if p == "v1" {
			continue
		}
		b.WriteString(strings.ToUpper(p[:1]) + p[1:])
	}
	return b.String()
}

// routeKeys lists "METHOD path" for every route, sorted (used by tests).
func routeKeys() []string {
	var out []string
	for _, r := range Routes {
		out = append(out, r.Method+" "+r.Path)
	}
	sort.Strings(out)
	return out
}
