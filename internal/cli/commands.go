// Package cli is the hub's thin command-line client: one command, one REST call, plain text back.
//
// Everything the client knows about a command, its help text included, is in the Commands
// table. The hub generates the goal packet's tool section from this help text, and a test
// checks the table against the hub's routes, so neither can drift from the other.
package cli

// Flag is one --option of a command.
type Flag struct {
	Name, Arg, Desc string
	Key             string // JSON field it fills; Name if empty
	Required        bool
	Bool            bool // a switch with no value
	List            bool // comma-separated values sent as a list
	FromFile        bool // the value is a path; the file's text is sent
	Repeat          bool // may be given more than once; sent as a list
}

// JSONKey is the field a flag fills in the request body.
func (f Flag) JSONKey() string {
	if f.Key != "" {
		return f.Key
	}
	return f.Name
}

// Command is one imgr subcommand.
type Command struct {
	Name, Summary string
	Role          string // who may call it: "owner", "worker", "steward", or several, comma-separated
	Method, Path  string // the REST call; {id} is filled from the first positional argument
	Positional    string // shown in the usage line
	IDParam       bool   // the first positional argument fills {id}
	NoIDPath      string // with IDParam: the REST path when that argument is left out ("" if it can't be)
	TextField     string // JSON field that takes long text ("" if none)
	ListField     string // JSON field that takes the remaining positional arguments as a list
	OneField      string // JSON field that takes exactly one positional argument
	ListRequired  bool
	Flags         []Flag
	Notes         string
}

// BodyFields lists the JSON fields a command can send.
func (c Command) BodyFields() []string {
	var out []string
	for _, f := range c.Flags {
		out = append(out, f.JSONKey())
	}
	for _, f := range []string{c.TextField, c.ListField, c.OneField} {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// Commands is the whole client. Worker commands come first: they are what a goal packet shows.
var Commands = []Command{
	// --- for workers -------------------------------------------------------------------
	{Name: "ask", Role: "worker", Summary: "Put a blocking question to the owner.",
		Method: "POST", Path: "/v1/questions", Positional: "[QUESTION]", TextField: "question",
		Flags: []Flag{{Name: "recommend", Arg: "TEXT", Key: "recommendation", Desc: "what you would do if it were up to you"}},
		Notes: "Returns at once with the question's number; it does not wait for the answer.\n" +
			"The owner may take hours. After asking, stop: you will be started again with the answer."},
	{Name: "propose-decision", Role: "worker", Summary: "Record a decision you have made yourself, for the owner to confirm or overturn later.",
		Method: "POST", Path: "/v1/decisions", Positional: "[DECISION]", TextField: "decision",
		Notes: "Returns at once. The decision is listed for the owner as unconfirmed; you carry on."},
	{Name: "note", Role: "worker", Summary: "Leave a note for the record. Nobody has to act on it.",
		Method: "POST", Path: "/v1/notes", Positional: "[NOTE]", TextField: "note"},
	{Name: "report", Role: "worker", Summary: "Report the outcome of your work item.",
		Method: "POST", Path: "/v1/reports", Positional: "[SUMMARY]", TextField: "summary",
		Flags: []Flag{{Name: "status", Arg: "STATUS", Required: true, Desc: "done, blocked or failed"}},
		Notes: "done: the work item is finished. blocked: you can't go on (say what is done and what waits).\n" +
			"failed: you tried and it can't be done as asked (say why)."},
	{Name: "propose-followup", Role: "worker", Summary: "Propose a follow-up work item.",
		Method: "POST", Path: "/v1/followups", Positional: "[BODY]", TextField: "body",
		Flags: []Flag{{Name: "title", Arg: "TITLE", Required: true, Desc: "short title"}}},
	{Name: "reserve", Role: "worker", Summary: "Reserve files you are about to change, so other workers know.",
		Method: "POST", Path: "/v1/reservations", Positional: "PATH...", ListField: "paths", ListRequired: true,
		Flags: []Flag{{Name: "reason", Arg: "TEXT", Desc: "what you are changing them for"}},
		Notes: "Paths are relative to the project root. A reservation is advisory: if a file is already\n" +
			"held by someone else, you are told who holds it; leave it alone unless the work item says otherwise.\n" +
			"Your reservations are released when your work item ends."},
	{Name: "unreserve", Role: "worker", Summary: "Release files you reserved and no longer need.",
		Method: "POST", Path: "/v1/reservations/release", Positional: "PATH...", ListField: "paths", ListRequired: true},
	{Name: "reservations", Role: "owner,worker,steward", Summary: "List who holds which files.",
		Method: "GET", Path: "/v1/reservations"},
	{Name: "claim", Role: "worker", Summary: "Claim your work item (already done for you when you were started).",
		Method: "POST", Path: "/v1/claim"},
	{Name: "read-intent", Role: "worker", Summary: "Show the project's requirements by ID, or its vision if no ID is given.",
		Method: "POST", Path: "/v1/read-intent", Positional: "[ID...]", ListField: "ids"},
	{Name: "whoami", Role: "owner,worker,steward", Summary: "Show who the hub thinks you are.",
		Method: "GET", Path: "/v1/whoami"},

	// --- for the steward ---------------------------------------------------------------
	{Name: "capture", Role: "steward", Summary: "Record the owner's chat messages as one intent entry, from their exact words.",
		Method: "POST", Path: "/v1/capture", Positional: "MESSAGE...", ListField: "messages", ListRequired: true,
		Flags: []Flag{
			{Name: "slug", Arg: "NAME", Required: true, Desc: "short name for the entry, lower-case words joined by dashes"},
			{Name: "question", Arg: "TEXT", Key: "questions", Repeat: true, Desc: "your own earlier words these messages answer, quoted exactly; give it once per part they depend on, and only when they need it"},
			{Name: "tags", Arg: "TAGS", List: true, Desc: "tags, comma-separated"},
		},
		Notes: "The hub writes the entry from the owner's stored words; you never retype them.\n" +
			"Capture only messages that state, refine or change what is wanted."},
	{Name: "propose-item", Role: "steward", Summary: "Propose a work item; the owner approves its acceptance checks before work starts.",
		Method: "POST", Path: "/v1/items/propose", Positional: "[GOAL]", TextField: "goal",
		Flags: []Flag{
			{Name: "title", Arg: "TITLE", Required: true, Desc: "short title"},
			{Name: "cites", Arg: "IDS", List: true, Desc: "requirement IDs it cites, comma-separated"},
			{Name: "checks", Arg: "TEXT", Desc: "acceptance checks, as observable behavior"},
			{Name: "checks-file", Arg: "PATH", Key: "checks", FromFile: true, Desc: "acceptance checks from a file"},
			{Name: "model", Arg: "MODEL", Desc: "model for the worker (default: the hub's)"},
			{Name: "from-followup", Arg: "ID", Key: "followup", Desc: "the follow-up it comes from (FU-n)"},
		}},
	{Name: "set-aside", Role: "steward", Summary: "Set a proposed follow-up aside, saying why.",
		Method: "POST", Path: "/v1/followups/{id}/set-aside", Positional: "FOLLOWUP [REASON]", IDParam: true, TextField: "reason"},
	{Name: "merge-question", Role: "steward", Summary: "Merge a question into one it repeats; the owner's one answer reaches both workers.",
		Method: "POST", Path: "/v1/questions/{id}/merge", Positional: "QUESTION", IDParam: true,
		Flags: []Flag{{Name: "into", Arg: "QUESTION", Required: true, Desc: "the open question it repeats"}}},
	{Name: "restate", Role: "steward", Summary: "Add your restatement of a question in the owner's terms, shown beside the worker's words.",
		Method: "POST", Path: "/v1/questions/{id}/restate", Positional: "QUESTION [TEXT]", IDParam: true, TextField: "text"},
	{Name: "flag-item", Role: "steward", Summary: "Flag a work item that new intent touches, saying how.",
		Method: "POST", Path: "/v1/items/{id}/flag", Positional: "ITEM [REASON]", IDParam: true, TextField: "reason"},
	{Name: "commit-docs", Role: "steward", Summary: "Commit the vision, requirements and decisions you changed (through intent-kit).",
		Method: "POST", Path: "/v1/commit-docs", Positional: "[MESSAGE]", TextField: "message"},

	// --- for the owner -----------------------------------------------------------------
	{Name: "chat", Role: "owner", Summary: "Talk to a project's steward; waits for its reply.",
		Method: "POST", Path: "/v1/chat", Positional: "[TEXT]", TextField: "text",
		Flags: []Flag{{Name: "project", Arg: "NAME", Required: true, Desc: "the project whose steward you talk to"}},
		Notes: "Your words are kept exactly; the steward records the ones that are intent.\n" +
			"The reply also shows in 'imgr chat-log PROJECT' and in the UI."},
	{Name: "chat-log", Role: "owner", Summary: "Show the end of a project's chat with its steward.",
		Method: "GET", Path: "/v1/projects/{id}/chat", Positional: "PROJECT", IDParam: true},
	{Name: "chat-reply", Role: "owner", Summary: "Show the steward's reply to one of your messages, once it has come.",
		Method: "GET", Path: "/v1/chat/{id}/reply", Positional: "MESSAGE", IDParam: true},
	{Name: "add-project", Role: "owner", Summary: "Register a project folder with the hub.",
		Method: "POST", Path: "/v1/projects", Positional: "PATH", OneField: "path",
		Flags: []Flag{{Name: "name", Arg: "NAME", Desc: "short name (default: the folder's name)"}}},
	{Name: "settings", Role: "owner", Summary: "Show the hub's settings, or change them.",
		Method: "POST", Path: "/v1/settings",
		Flags: []Flag{
			{Name: "model", Arg: "MODEL", Desc: "the model new worker runs use (one that supports auto mode); 'default' for the one imgr serve was given"},
			{Name: "retain-days", Arg: "DAYS", Key: "retain_days", Desc: "how many days after it ends a work item is deleted from the hub"},
			{Name: "steward-model", Arg: "MODEL", Key: "steward_model", Desc: "the steward's model (one that supports auto mode); 'default' for opus"},
			{Name: "steward", Arg: "on|off", Desc: "whether workers' questions and follow-ups go to the steward (your chat messages always do)"},
		},
		Notes: "A work item's own --model overrides the hub's. Deleting ended items keeps the hub's state from\n" +
			"growing for good; what must last is in the project's record. Items with decisions still waiting to be\n" +
			"confirmed are kept until you confirm or overturn them."},
	{Name: "project-settings", Role: "owner", Summary: "Show one project's settings, or change them.",
		Method: "POST", Path: "/v1/projects/{id}/settings", Positional: "PROJECT", IDParam: true,
		Flags: []Flag{
			{Name: "commit-per-item", Arg: "on|off", Key: "commit_per_item", Desc: "whether each work item is committed when it is done (on by default)"},
		},
		Notes: "With commit per item off, done items wait as done but not committed; commit them together with\n" +
			"imgr commit-done PROJECT. Each project has its own setting."},
	{Name: "commit-done", Role: "owner", Summary: "Commit a project's done work items that aren't committed, together in one commit.",
		Method: "POST", Path: "/v1/projects/{id}/commit-done", Positional: "PROJECT", IDParam: true,
		Notes: "Starts a commit task: a worker that works out every session that contributed and lists them,\n" +
			"with every work item, in the commit's message. For projects with commit per item off."},
	{Name: "projects", Role: "owner", Summary: "List the projects.", Method: "GET", Path: "/v1/projects"},
	{Name: "add", Role: "owner", Summary: "Add a work item: a goal, its acceptance checks and the requirements it cites.",
		Method: "POST", Path: "/v1/items", Positional: "[GOAL]", TextField: "goal",
		Flags: []Flag{
			{Name: "project", Arg: "NAME", Required: true, Desc: "the project it belongs to"},
			{Name: "title", Arg: "TITLE", Required: true, Desc: "short title"},
			{Name: "cites", Arg: "IDS", List: true, Desc: "requirement IDs it cites, comma-separated"},
			{Name: "checks", Arg: "TEXT", Desc: "acceptance checks, as observable behavior"},
			{Name: "checks-file", Arg: "PATH", Key: "checks", FromFile: true, Desc: "acceptance checks from a file"},
			{Name: "model", Arg: "MODEL", Desc: "model for the worker (default: the hub's)"},
			{Name: "approve", Bool: true, Desc: "approve the acceptance checks now, so work can start"},
		}},
	{Name: "items", Role: "owner,steward", Summary: "List the work items.", Method: "GET", Path: "/v1/items"},
	{Name: "show", Role: "owner,steward", Summary: "Show one work item: its checks, runs, questions, decisions and report.",
		Method: "GET", Path: "/v1/items/{id}", Positional: "ITEM", IDParam: true},
	{Name: "approve", Role: "owner", Summary: "Approve a work item's acceptance checks; work starts when a slot is free.",
		Method: "POST", Path: "/v1/items/{id}/approve", Positional: "ITEM", IDParam: true},
	{Name: "set-model", Role: "owner", Summary: "Change the model a work item's runs use, from its next run on.",
		Method: "POST", Path: "/v1/items/{id}/model", Positional: "ITEM MODEL", IDParam: true, OneField: "model",
		Notes: "Use a model that supports auto mode; 'default' goes back to the hub's model."},
	{Name: "stop", Role: "owner", Summary: "Stop a work item for good; its worker ends and its reservations are released.",
		Method: "POST", Path: "/v1/items/{id}/stop", Positional: "ITEM", IDParam: true},
	{Name: "inbox", Role: "owner,steward", Summary: "Show what is waiting for you: questions and held work items.",
		Method: "GET", Path: "/v1/inbox"},
	{Name: "answer", Role: "owner", Summary: "Answer a worker's question. Your words are recorded as intent, then given to the worker.",
		Method: "POST", Path: "/v1/questions/{id}/answer", Positional: "QUESTION [ANSWER]", IDParam: true, TextField: "answer"},
	{Name: "reply", Role: "owner", Summary: "Reply to a held work item; your words are recorded as intent and the worker resumes.",
		Method: "POST", Path: "/v1/items/{id}/reply", Positional: "ITEM [TEXT]", IDParam: true, TextField: "text"},
	{Name: "digest", Role: "owner", Summary: "Show the decisions workers made on your behalf, not yet confirmed.",
		Method: "GET", Path: "/v1/digest"},
	{Name: "confirm", Role: "owner", Summary: "Confirm a decision a worker made on your behalf.",
		Method: "POST", Path: "/v1/decisions/{id}/confirm", Positional: "DECISION", IDParam: true},
	{Name: "overturn", Role: "owner", Summary: "Overturn a decision; your words are recorded as intent.",
		Method: "POST", Path: "/v1/decisions/{id}/overturn", Positional: "DECISION [TEXT]", IDParam: true, TextField: "text"},
	{Name: "run", Role: "owner", Summary: "Show one run of a worker: outcome, refusals and what it said.",
		Method: "GET", Path: "/v1/runs/{id}", Positional: "RUN", IDParam: true},
	{Name: "release", Role: "owner", Summary: "Release every reservation a worker holds.",
		Method: "POST", Path: "/v1/workers/{id}/release", Positional: "WORKER", IDParam: true},
}

// Find returns the command with this name, or nil.
func Find(name string) *Command {
	for i := range Commands {
		if Commands[i].Name == name {
			return &Commands[i]
		}
	}
	return nil
}
