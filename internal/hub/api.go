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
	role    string // "owner", "worker", "steward" or "auditor"
	worker  string // the worker's, steward's or auditor's name; "" for the owner
	project string // the steward's project
	id      string
	body    map[string]any
}

func (c *call) str(k string) string { s, _ := c.body[k].(string); return s }
func (c *call) flag(k string) bool  { b, _ := c.body[k].(bool); return b }
func (c *call) has(k string) bool   { _, ok := c.body[k]; return ok }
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
	{"POST", "/v1/expected", "Record files the worker expects to touch: its estimate, checked for overlap with other work, or a file found outside it.", "worker",
		[]Field{f("paths", "array", "paths relative to the project root", true)},
		func(h *Hub, c *call) (string, error) { return h.Expect(c.worker, c.list("paths")) }},
	{"POST", "/v1/reservations", "Reserve files (advisory).", "worker",
		[]Field{f("paths", "array", "paths relative to the project root", true), f("reason", "string", "what for", false)},
		func(h *Hub, c *call) (string, error) { return h.Reserve(c.worker, c.list("paths"), c.str("reason")) }},
	{"POST", "/v1/reservations/release", "Release reserved files.", "worker",
		[]Field{f("paths", "array", "paths relative to the project root", true)},
		func(h *Hub, c *call) (string, error) { return h.Unreserve(c.worker, c.list("paths")) }},
	{"POST", "/v1/waits", "Say the worker can't go on without files another worker holds; the item is blocked until they are released.", "worker",
		[]Field{f("paths", "array", "paths relative to the project root", true), f("reason", "string", "what for", false)},
		func(h *Hub, c *call) (string, error) { return h.Wait(c.worker, c.list("paths"), c.str("reason")) }},
	{"GET", "/v1/reservations", "List reserved and expected files.", "owner,worker,steward", nil,
		func(h *Hub, c *call) (string, error) { return h.ReservationsText(), nil }},
	{"POST", "/v1/claim", "Claim the worker's item (already claimed at start).", "worker", nil,
		func(h *Hub, c *call) (string, error) { return h.Claim(c.worker) }},
	{"POST", "/v1/read-intent", "Show requirements by ID, or the vision.", "worker",
		[]Field{f("ids", "array", "requirement IDs; empty for the vision", false)},
		func(h *Hub, c *call) (string, error) { return h.ReadIntent(c.worker, c.list("ids")) }},
	{"GET", "/v1/whoami", "Who the caller is.", "owner,worker,steward,auditor", nil,
		func(h *Hub, c *call) (string, error) { return h.Whoami(c.worker) }},

	{"POST", "/v1/blocks", "The command guard reports a command it refused (called by imgr guard, not the client).", "worker,steward",
		[]Field{f("tool", "string", "Bash or PowerShell", true), f("command", "string", "the command", true),
			f("rule", "string", "the rule that fired", true), f("reason", "string", "why", false)},
		func(h *Hub, c *call) (string, error) {
			return h.RecordBlock(c.worker, GuardBlock{Tool: c.str("tool"), Command: c.str("command"), Rule: c.str("rule"), Reason: c.str("reason")})
		}},
	{"GET", "/v1/guard", "Whether the command guard is on or off (asked by imgr guard before each command, not the client).", "owner,worker,steward,auditor", nil,
		func(h *Hub, c *call) (string, error) { return h.GuardState(), nil }},
	{"POST", "/v1/audit/findings", "Record one of the audit's findings: about the work item in scope, or about the project.", "auditor",
		[]Field{f("about", "string", "item or project", true), f("text", "string", "the finding", true)},
		func(h *Hub, c *call) (string, error) { return h.AuditFinding(c.worker, c.str("about"), c.str("text")) }},
	{"POST", "/v1/audit/verdicts", "Give the verdict, with its reason, on one item of the global audit part's list.", "auditor",
		[]Field{f("kind", "string", "requirement, intent or citation", true), f("id", "string", "the item's identifier", true),
			f("verdict", "string", "the verdict, from the set the kind allows", true), f("reason", "string", "why", true)},
		func(h *Hub, c *call) (string, error) {
			return h.AuditVerdict(c.worker, c.str("kind"), c.str("id"), c.str("verdict"), c.str("reason"))
		}},
	{"GET", "/v1/code", "List the project's code notes: each finished work item's code commit, noted in its separate intent-kit.", "owner,steward,auditor", nil,
		func(h *Hub, c *call) (string, error) { return h.CodeText(c.project, "") }},
	{"GET", "/v1/code/{id}", "Show a work item's code commit, found through its note in the separate intent-kit, with its changes.", "owner,steward,auditor", nil,
		func(h *Hub, c *call) (string, error) { return h.CodeText(c.project, c.id) }},
	{"POST", "/v1/audit/report", "The auditor's closing report; the hub acts on the findings when the run ends.", "auditor",
		[]Field{f("summary", "string", "what was checked and found", true)},
		func(h *Hub, c *call) (string, error) { return h.AuditDone(c.worker, c.str("summary")) }},

	{"POST", "/v1/capture", "Record the owner's chat messages as one intent entry, from their stored words.", "steward",
		[]Field{f("messages", "array", "message IDs", true), f("slug", "string", "short name for the entry", true),
			f("questions", "array", "the steward's words they answer, quoted exactly", false), f("tags", "array", "tags", false)},
		func(h *Hub, c *call) (string, error) {
			return h.Capture(c.worker, c.list("messages"), c.list("questions"), c.str("slug"), c.list("tags"))
		}},
	{"POST", "/v1/cite-setup", "Cite the owner's setup answers in the project's intent-kit config by their hub message IDs, as setup answers and not intent.", "steward",
		[]Field{f("ids", "array", "the owner's message IDs (M-5), or intent entries (I-K7QM)", true),
			f("keys", "array", "the config settings they set", true)},
		func(h *Hub, c *call) (string, error) { return h.CiteSetup(c.worker, c.list("ids"), c.list("keys")) }},
	{"POST", "/v1/items/propose", "Propose a work item; the owner approves its checks.", "steward",
		[]Field{f("title", "string", "short title", true), f("goal", "string", "the goal", true),
			f("cites", "array", "requirement IDs", false), f("checks", "string", "acceptance checks", false),
			f("model", "string", "worker model", false), f("followup", "string", "the follow-up it comes from", false),
			f("after", "array", "its prerequisites: work items of the same project (W-XXXX) whose work must be committed before it starts", false)},
		func(h *Hub, c *call) (string, error) {
			return h.ProposeItem(c.worker, NewItem{Title: c.str("title"), Goal: c.str("goal"), Checks: c.str("checks"),
				Model: c.str("model"), Cites: c.list("cites"), Prereqs: c.list("after")}, c.str("followup"))
		}},
	{"POST", "/v1/items/{id}/revise", "Change a proposed item's title, goal, checks or prerequisites, before the owner approves them.", "steward",
		[]Field{f("title", "string", "the new title", false), f("goal", "string", "the new goal (empty or left out: unchanged)", false),
			f("checks", "string", "the new acceptance checks", false),
			f("after", "array", "all its prerequisites, replacing the ones it has (an empty list removes them; left out: unchanged)", false)},
		func(h *Hub, c *call) (string, error) {
			var rev Revision
			if c.has("title") {
				v := c.str("title")
				rev.Title = &v
			}
			if v := c.str("goal"); v != "" {
				rev.Goal = &v
			}
			if c.has("checks") {
				v := c.str("checks")
				rev.Checks = &v
			}
			if c.has("after") {
				v := c.list("after")
				rev.Prereqs = &v
			}
			return h.ReviseItem(c.worker, c.id, rev)
		}},
	{"POST", "/v1/items/{id}/drop", "Drop a proposed item, with a reason; no worker starts for it.", "steward",
		[]Field{f("reason", "string", "why it is dropped", true)},
		func(h *Hub, c *call) (string, error) { return h.DropItem(c.worker, c.id, c.str("reason")) }},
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
	{"POST", "/v1/decide", "Record a new decision from a draft in the kit's template, uncommitted until commit-docs.", "steward",
		[]Field{f("slug", "string", "short name for the decision", true), f("draft", "string", "the decision, with {ID} where its identifier goes", true)},
		func(h *Hub, c *call) (string, error) { return h.Decide(c.worker, c.str("slug"), c.str("draft")) }},

	{"POST", "/v1/chat", "Send the owner's message to a project's steward, in its current chat; or start a new chat, or resume a past one, first.", "owner",
		[]Field{f("project", "string", "project name", true), f("text", "string", "the owner's words (may be left out when images are attached, or when starting or resuming a chat)", false),
			f("images", "array", "images attached, each a base64 data URL (PNG, JPEG, GIF or WebP)", false),
			f("new", "boolean", "start a new chat first: the steward in a new session, the current chat moved to the past chats", false),
			f("resume", "string", "make this past chat (chat-n) current again first, resuming its session", false)},
		func(h *Hub, c *call) (string, error) {
			ups, err := parseImageList(c.list("images"))
			if err != nil {
				return "", err
			}
			return h.ChatCommand(c.str("project"), c.str("text"), c.flag("new"), c.str("resume"), ups...)
		}},
	{"GET", "/v1/projects/{id}/chats", "A project's chats with its steward: the current one and the past ones.", "owner,steward", nil,
		func(h *Hub, c *call) (string, error) { return h.ChatList(c.project, c.id) }},
	{"GET", "/v1/chats", "The steward's own project's chats: the current one and the past ones.", "owner,steward", nil,
		func(h *Hub, c *call) (string, error) { return h.ChatList(c.project, "") }},
	{"GET", "/v1/chats/{id}", "Every message of one chat, current or past.", "owner,steward", nil,
		func(h *Hub, c *call) (string, error) { return h.ChatShow(c.project, c.id) }},
	{"GET", "/v1/chat-search", "Messages in a project's chats, current and past, that have every one of the words.", "owner,steward",
		[]Field{f("words", "array", "the words to find; each may be a phrase (a query parameter, given once per word)", true),
			f("project", "string", "project name (the owner must give it; a steward searches its own)", false)},
		func(h *Hub, c *call) (string, error) {
			return h.ChatSearch(c.project, c.str("project"), c.list("words"))
		}},
	{"GET", "/v1/chat/{id}/reply", "The steward's reply to a message; 202 while it is pending.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.ChatReply(c.id) }},
	{"GET", "/v1/projects/{id}/chat", "The end of a project's current chat.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.ChatLog(c.id) }},

	{"POST", "/v1/projects", "Register a project folder.", "owner",
		[]Field{f("path", "string", "the project folder", true), f("name", "string", "short name", false)},
		func(h *Hub, c *call) (string, error) { return h.AddProject(c.str("path"), c.str("name")) }},
	{"POST", "/v1/settings", "Show the hub's settings, or change them.", "owner",
		[]Field{f("model", "string", "worker model; 'default' for the one imgr serve was given", false),
			f("max_workers", "string", "how many worker runs may go at once (1 or more); 'default' for the number imgr serve was given", false),
			f("retain_days", "string", "days after it ends that a work item is deleted from the hub", false),
			f("steward_model", "string", "the steward's model; 'default' for opus", false),
			f("steward", "string", "on or off: whether workers' questions and follow-ups go to the steward", false),
			f("guard", "string", "on or off: the command guard, for every project and running agent", false),
			f("storage_warn_mb", "string", "MB of hub data past which the header warns; 'default' for 200", false),
			f("chat_enter", "string", "send or newline: what Enter does in the steward chat's box (Shift+Enter adds a line, Ctrl+Enter always sends)", false),
			f("close_when_minimized", "string", "on or off: a minimized app window leaves the task bar and shows only in the tray (off by default)", false)},
		func(h *Hub, c *call) (string, error) {
			return h.changeSettingsWith(settingsChange{model: c.str("model"), retain: c.str("retain_days"), stewardModel: c.str("steward_model"),
				steward: c.str("steward"), guard: c.str("guard"), maxWorkers: c.str("max_workers"), storageWarn: c.str("storage_warn_mb"),
				chatEnter: c.str("chat_enter"), closeWhenMinimized: c.str("close_when_minimized")})
		}},
	{"GET", "/v1/storage", "List what the hub keeps in its data folder, by kind, with each entry's date and size and the totals.", "owner",
		[]Field{f("kind", "string", "only this kind: chats, turns, items, logs or images (a query parameter)", false),
			f("sort", "string", "date (newest first, the default) or size (largest first) (a query parameter)", false)},
		func(h *Hub, c *call) (string, error) { return h.StorageText(c.str("kind"), c.str("sort")) }},
	{"POST", "/v1/storage/purge", "Purge entries the hub keeps: the ones named, or every one of a kind dated before a day. Without yes, only says what would go.", "owner",
		[]Field{f("entries", "array", "the entries to purge, by key (W-K7QM, chat-3, run-12, AU-2, M-40, ...)", false),
			f("kind", "string", "with before: purge every entry of this kind (chats, turns, items, logs or images) dated before it", false),
			f("before", "string", "with kind: the day, YYYY-MM-DD; entries dated before it go", false),
			f("yes", "boolean", "purge them; without it, nothing is purged and the answer says what would go and what it frees", false)},
		func(h *Hub, c *call) (string, error) {
			return h.Purge(c.list("entries"), c.str("kind"), c.str("before"), c.flag("yes"))
		}},
	{"POST", "/v1/projects/{id}/settings", "Show a project's settings, or change them.", "owner",
		[]Field{f("commit_per_item", "string", "on or off: whether each work item is committed when it is done (on by default)", false),
			f("visibility", "string", "show or hide: a hidden project's ended work items are left out of the lists, and it isn't offered in the steward's list while it has nothing active (shown by default)", false)},
		func(h *Hub, c *call) (string, error) {
			return h.ProjectSettings(c.id, c.str("commit_per_item"), c.str("visibility"))
		}},
	{"POST", "/v1/projects/{id}/commit-done", "Start a commit task for everything uncommitted in a project's folder (done items waiting, and changes nobody committed), in one commit.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.CommitDone(c.id) }},
	{"POST", "/v1/projects/{id}/audit", "Start a global audit of a project: a read-only run in a fresh session; its findings go to the steward as follow-ups.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.StartAudit(c.id) }},
	{"GET", "/v1/projects", "List projects.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.ProjectsText(), nil }},
	{"GET", "/v1/items", "List work items; archived ones only when asked for.", "owner,steward",
		[]Field{f("archived", "boolean", "list archived items too, marked as archived (a query parameter: ?archived=true)", false)},
		func(h *Hub, c *call) (string, error) { return h.ItemsListText(c.project, c.flag("archived")), nil }},
	{"GET", "/v1/items/{id}", "Show a work item.", "owner,steward", nil,
		func(h *Hub, c *call) (string, error) { return h.ItemText(c.id) }},
	{"POST", "/v1/items/{id}/approve", "Approve a work item's acceptance checks.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.Approve(c.id) }},
	{"POST", "/v1/items/{id}/prereqs", "Show a work item's prerequisites and the items that wait on it, or add and remove prerequisites (on a proposed item, or one that hasn't started).", "owner",
		[]Field{f("add", "array", "work items of the same project to add as prerequisites", false),
			f("remove", "array", "prerequisites to remove", false)},
		func(h *Hub, c *call) (string, error) { return h.ChangePrereqs(c.id, c.list("add"), c.list("remove")) }},
	{"POST", "/v1/items/{id}/model", "Change the model a work item's runs use, from the next run on.", "owner",
		[]Field{f("model", "string", "the model; 'default' for the hub's", true)},
		func(h *Hub, c *call) (string, error) { return h.SetItemModel(c.id, c.str("model")) }},
	{"POST", "/v1/archive", "Archive ended work items or global audits (AU-n), so the lists leave them out; nothing else about them changes.", "owner",
		[]Field{f("items", "array", "the ended work items or global audits to archive", false),
			f("all_ended", "boolean", "archive every ended work item and global audit the work list shows instead (never a hidden project's)", false)},
		func(h *Hub, c *call) (string, error) {
			items := c.list("items")
			switch {
			case c.flag("all_ended") && len(items) > 0:
				return "", refuse(400, "name work items or global audits, or ask for all ended ones, not both")
			case c.flag("all_ended"):
				return h.ArchiveAllEnded()
			}
			return h.Archive(items)
		}},
	{"POST", "/v1/items/{id}/unarchive", "Unarchive a work item or global audit (AU-n), so the lists show it again.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.Unarchive(c.id) }},
	{"POST", "/v1/items/{id}/stop", "Stop a work item for good.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.StopItem(c.id) }},
	{"POST", "/v1/items/{id}/reply", "Let a held work item go on, with the owner's words if any; empty text is the same as continue. The words go to the worker and to the steward as a chat message, and are not recorded as intent.", "owner",
		[]Field{f("text", "string", "the owner's words; may be empty", false)},
		func(h *Hub, c *call) (string, error) { return h.Reply(c.id, c.str("text")) }},
	{"POST", "/v1/items/{id}/continue", "Let a held work item's worker carry on with no new instructions.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.Continue(c.id) }},
	{"POST", "/v1/stop", "Show the stop toggle, or turn it on or off: while on, no new run starts but the steward's turns; runs going finish.", "owner",
		[]Field{f("state", "array", "on or off; leave it out to only show how the stop stands", false)},
		func(h *Hub, c *call) (string, error) {
			args := c.list("state")
			if len(args) > 1 {
				return "", refuse(400, "give on or off, not %d words", len(args))
			}
			sw := ""
			if len(args) == 1 {
				sw = args[0]
			}
			return h.SetStopped(sw)
		}},
	{"GET", "/v1/status", "Whether any Claude run is going on, which, and whether the hub is safe to restart.", "owner,steward", nil,
		func(h *Hub, c *call) (string, error) { return h.StatusText(), nil }},
	{"GET", "/v1/inbox", "What waits for the owner.", "owner,steward", nil,
		func(h *Hub, c *call) (string, error) { return h.InboxText(), nil }},
	{"POST", "/v1/questions/{id}/answer", "Answer a question. The answer is given to the worker and, as a message from the owner with the question, to the steward, which judges whether it is intent; the hub records nothing as intent.", "owner",
		[]Field{f("answer", "string", "the owner's words", true)},
		func(h *Hub, c *call) (string, error) { return h.Answer(c.id, c.str("answer")) }},
	{"GET", "/v1/digest", "Decisions made on the owner's behalf, not yet confirmed, and the automatic continues the hub used after a refusal by auto mode.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.DigestText(), nil }},
	{"POST", "/v1/decisions/{id}/confirm", "Confirm a provisional decision.", "owner", nil,
		func(h *Hub, c *call) (string, error) { return h.Confirm(c.id) }},
	{"POST", "/v1/decisions/{id}/overturn", "Overturn a provisional decision. The words are given to the worker when it next resumes and, as a message from the owner with the decision, to the steward, which judges whether they are intent; the hub records nothing as intent.", "owner",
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
	// The live-update stream (events.go): held open, so it isn't one of the routes above.
	mux.HandleFunc("GET /v1/events", h.serveEvents)
	mux.HandleFunc("GET /v1/openapi.json", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(OpenAPI(h.url))
	})
	h.uiRoutes(mux)
	return localOnly(h.ownerLink(mux))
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
	case h.isOwnerToken(tok):
		c.role = "owner"
	default:
		h.mu.Lock()
		if wk := h.st.workerByToken(tok); tok != "" && wk != nil {
			c.role, c.worker = "worker", wk.Name
		} else if s := h.st.stewardByToken(tok); tok != "" && s != nil {
			c.role, c.worker, c.project = "steward", s.Name, s.Project
		} else if a := h.st.auditByToken(tok); tok != "" && a != nil {
			c.role, c.worker, c.project = "auditor", a.ID, a.Project
		}
		h.mu.Unlock()
		if c.role == "" {
			reply(w, 401, "error", "unknown token (the owner's token changes each time the hub starts; it is in the hub's startup output)")
			return
		}
	}
	if !cli.Allows(r.Role, c.role) {
		reply(w, 403, "error", "that command isn't for the "+c.role)
		return
	}
	if req.Method == http.MethodGet && len(r.Fields) > 0 {
		// A GET's fields come as query parameters: the route's booleans, strings and lists
		// (a list's parameter given once per value).
		q := req.URL.Query()
		for _, fd := range r.Fields {
			if !q.Has(fd.Name) {
				continue
			}
			v := q.Get(fd.Name)
			switch fd.Type {
			case "boolean":
				switch strings.ToLower(v) {
				case "", "1", "true", "yes", "on":
					c.body[fd.Name] = true
				case "0", "false", "no", "off":
					c.body[fd.Name] = false
				default:
					reply(w, 400, "error", fmt.Sprintf("query parameter %q must be true or false", fd.Name))
					return
				}
			case "string":
				c.body[fd.Name] = v
			case "array":
				var l []any
				for _, x := range q[fd.Name] {
					l = append(l, x)
				}
				c.body[fd.Name] = l
			}
		}
		if err := checkBody(r, c.body); err != nil {
			reply(w, 400, "error", err.Error())
			return
		}
	}
	if req.Method == http.MethodPost {
		limit := int64(4 << 20)
		if r.Path == "/v1/chat" { // room for the images, base64-encoded
			limit += int64(maxChatImages) * (maxChatImageBytes/3 + 1) * 4
		}
		data, err := io.ReadAll(io.LimitReader(req.Body, limit))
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
		var params []any
		if strings.Contains(r.Path, "{id}") {
			params = append(params, map[string]any{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
		}
		if r.Method == "GET" {
			for _, fd := range r.Fields {
				params = append(params, map[string]any{"name": fd.Name, "in": "query", "required": fd.Required,
					"description": fd.Desc, "schema": map[string]any{"type": fd.Type}})
			}
		}
		if len(params) > 0 {
			op["parameters"] = params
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
	paths["/v1/events"] = map[string]any{"get": map[string]any{
		"summary": "A server-sent-event stream that says when the hub's state changed (events.go). Each event, named change, " +
			"carries boot (this start of the hub), version (goes up on every change), header (what the UI's header shows) and runs " +
			"(the runs whose logs grew). The first event on every connection is the state as it is then. Needs no token: it says only that something changed.",
		"operationId": "getEvents",
		"tags":        []string{"owner"},
		"security":    []any{},
		"responses":   map[string]any{"200": map[string]any{"description": "the stream", "content": map[string]any{"text/event-stream": map[string]any{"schema": map[string]any{"type": "string"}}}}},
	}}
	return map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{"title": "Intent Manager hub", "version": "1",
			"description": "Generated from the hub's route table. Every call needs a bearer token: the owner's (printed by imgr serve when it starts; written to no file) or a worker's (IMGR_TOKEN)."},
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
