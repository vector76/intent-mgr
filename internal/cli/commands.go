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
	Image           bool // with Repeat: each value is an image file, sent as a data URL
	NoText          bool // when given, the command's text may be left out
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
	Role          string // who may call it: "owner", "worker", "steward", "auditor", or several, comma-separated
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
	{Name: "expect", Role: "worker", Summary: "Record the files you expect to touch: your first step, before you change or reserve anything.",
		Method: "POST", Path: "/v1/expected", Positional: "PATH...", ListField: "paths", ListRequired: true,
		Notes: "Paths are relative to the project root. The first time, read the code and list every file you expect\n" +
			"to change: that is your estimate, and imgr reserve is refused until you have one. If another work item\n" +
			"expects or holds one of them, or someone has reserved it, you are told to end your turn: your item waits\n" +
			"to start, and you are started again in this session, estimate kept, when that work has ended.\n" +
			"Later, run it again for a file outside your estimate. If no one else expects or holds it, it is added and\n" +
			"you go on; otherwise you are told to end your turn, and your item waits for it as blocked, or is held\n" +
			"for the owner if waiting would deadlock."},
	{Name: "reserve", Role: "worker", Summary: "Reserve files you are about to change, so other workers know.",
		Method: "POST", Path: "/v1/reservations", Positional: "PATH...", ListField: "paths", ListRequired: true,
		Flags: []Flag{{Name: "reason", Arg: "TEXT", Desc: "what you are changing them for"}},
		Notes: "Paths are relative to the project root, and must be in your estimate (imgr expect) first.\n" +
			"A reservation is advisory: if a file is already held by someone else, you are told who holds it;\n" +
			"leave it alone unless the work item says otherwise.\n" +
			"Your reservations and expected files are released when your work item ends."},
	{Name: "unreserve", Role: "worker", Summary: "Release files you reserved and no longer need.",
		Method: "POST", Path: "/v1/reservations/release", Positional: "PATH...", ListField: "paths", ListRequired: true},
	{Name: "wait", Role: "worker", Summary: "Say you can't go on without files another worker holds; you are resumed when they are released.",
		Method: "POST", Path: "/v1/waits", Positional: "PATH...", ListField: "paths", ListRequired: true,
		Flags: []Flag{{Name: "reason", Arg: "TEXT", Desc: "what you need them for"}},
		Notes: "Use it when imgr reserve says a file you need is held by someone else and your work can't go on\n" +
			"without it. Your work item shows as blocked, naming who holds each file. Then end your turn, without\n" +
			"a report: when every file is released, it is reserved for you and you are started again.\n" +
			"A file nobody holds is simply reserved for you."},
	{Name: "reservations", Role: "owner,worker,steward", Summary: "List who holds which files, and which files work items expect.",
		Method: "GET", Path: "/v1/reservations"},
	{Name: "claim", Role: "worker", Summary: "Claim your work item (already done for you when you were started).",
		Method: "POST", Path: "/v1/claim"},
	{Name: "read-intent", Role: "worker", Summary: "Show the project's requirements by ID, or its vision if no ID is given.",
		Method: "POST", Path: "/v1/read-intent", Positional: "[ID...]", ListField: "ids"},
	{Name: "whoami", Role: "owner,worker,steward,auditor", Summary: "Show who the hub thinks you are.",
		Method: "GET", Path: "/v1/whoami"},

	// --- for the auditor (an audit run, which only reads) -------------------------------
	{Name: "finding", Role: "auditor", Summary: "Record one finding of your audit, about the work item in scope or about the project.",
		Method: "POST", Path: "/v1/audit/findings", Positional: "[TEXT]", TextField: "text",
		Flags: []Flag{{Name: "about", Arg: "item|project", Required: true,
			Desc: "item: the work item should fix it before its commit; project: its implications are for the project, and it goes to the steward"}},
		Notes: "One finding per call, understandable on its own: what disagrees with what, with IDs and paths.\n" +
			"A global audit has no work item in scope: all its findings are --about project."},
	{Name: "verdict", Role: "auditor", Summary: "Give your verdict, with its reason, on one item of your part of a global audit.",
		Method: "POST", Path: "/v1/audit/verdicts", Positional: "[REASON]", TextField: "reason",
		Flags: []Flag{{Name: "kind", Arg: "requirement|intent|citation", Required: true, Desc: "what the item is"},
			{Name: "id", Arg: "ID", Required: true, Desc: "the item's identifier (R-xxxx for a requirement, I-xxxx for an intent entry or a cited intent ID)"},
			{Name: "verdict", Arg: "VERDICT", Required: true, Desc: "requirement: ok or finding. intent entry: reflected, superseded, process or not-reflected. cited ID: intent, not-intent, unsupported or unknown-id"}},
		Notes: "Only in a global audit, whose parts each have a list of items to give a verdict on: every item, no sampling.\n" +
			"The reason is the argument, in quotes: what you found. A verdict that is a problem (finding, not-reflected, not-intent,\n" +
			"unsupported, unknown-id) is refused until you have recorded a finding naming the item's ID with imgr finding.\n" +
			"imgr audit-done is refused while an item of your part has no verdict. Giving a verdict again replaces the earlier one."},
	{Name: "audit-done", Role: "auditor", Summary: "Report that your audit is finished: what you checked and what you found.",
		Method: "POST", Path: "/v1/audit/report", Positional: "[SUMMARY]", TextField: "summary",
		Notes: "Report once, after your last finding, then end your turn. A run that ends without it counts as failed."},

	{Name: "code", Role: "owner,steward,auditor", Summary: "Show a work item's code commit, found through its note in a separate intent-kit, with its changes.",
		Method: "GET", Path: "/v1/code/{id}", Positional: "[ITEM]", IDParam: true, NoIDPath: "/v1/code",
		Notes: "With a separate intent-kit, the code repository carries no references to the record, so the kit notes\n" +
			"each finished item's code commit and branch in intent-kit/code/ITEM.md. This shows that commit's message,\n" +
			"the files it changes and its diff, read from the code repository. Without ITEM, it lists the notes.\n" +
			"A project whose kit its repository tracks has no notes: an item's code is the commit that names it."},

	// --- for the steward ---------------------------------------------------------------
	{Name: "capture", Role: "steward", Summary: "Record the owner's chat messages as one intent entry, from their exact words.",
		Method: "POST", Path: "/v1/capture", Positional: "MESSAGE...", ListField: "messages", ListRequired: true,
		Flags: []Flag{
			{Name: "slug", Arg: "NAME", Required: true, Desc: "short name for the entry, lower-case words joined by dashes"},
			{Name: "question", Arg: "TEXT", Key: "questions", Repeat: true, Desc: "your own earlier words these messages answer, quoted exactly; give it once per part they depend on, and only when they need it"},
			{Name: "tags", Arg: "TAGS", List: true, Desc: "tags, comma-separated"},
		},
		Notes: "The hub writes the entry from the owner's stored words; you never retype them.\n" +
			"Capture only messages that state, refine or change what is wanted.\n" +
			"The entry isn't committed yet: your next commit-docs commits it with the documents, in one commit.\n" +
			"If you don't run commit-docs this turn, the hub commits the entry on its own when your turn ends."},
	{Name: "cite-setup", Role: "steward", Summary: "Cite the owner's setup answers in the new intent-kit's config, by their message IDs: not as intent.",
		Method: "POST", Path: "/v1/cite-setup", Positional: "MESSAGE...", ListField: "ids", ListRequired: true,
		Flags: []Flag{
			{Name: "keys", Arg: "SETTINGS", List: true, Required: true, Desc: "the config settings they set, comma-separated (visibility,layers,...)"},
		},
		Notes: "For onboarding a project from the chat. Each message (M-5) is cited under \"sources\" in\n" +
			"intent-kit/config.json by its hub ID and when it was sent, so the owner's words stay in the hub's record\n" +
			"and don't become intent entries. A message you cited can't then be captured. A message that also says\n" +
			"what the project is for is intent: capture it first, then cite its entry (imgr cite-setup I-K7QM --keys ...).\n" +
			"The config waits uncommitted; commit it with imgr commit-docs."},
	{Name: "propose-item", Role: "steward", Summary: "Propose a work item; the owner approves its acceptance checks before work starts.",
		Method: "POST", Path: "/v1/items/propose", Positional: "[GOAL]", TextField: "goal",
		Flags: []Flag{
			{Name: "title", Arg: "TITLE", Required: true, Desc: "short title"},
			{Name: "cites", Arg: "IDS", List: true, Desc: "requirement IDs it cites, comma-separated"},
			{Name: "checks", Arg: "TEXT", Desc: "acceptance checks, as observable behavior"},
			{Name: "checks-file", Arg: "PATH", Key: "checks", FromFile: true, Desc: "acceptance checks from a file"},
			{Name: "model", Arg: "MODEL", Desc: "model for the worker (default: the hub's)"},
			{Name: "from-followup", Arg: "ID", Key: "followup", Desc: "the follow-up it comes from (FU-n)"},
			{Name: "after", Arg: "ITEMS", List: true, Desc: "its prerequisites, comma-separated (W-AAAA,W-BBBB): work items of this project whose work must be committed before it starts"},
		},
		Notes: "With --after, the item waits to start, once approved, until every prerequisite's work is committed.\n" +
			"The owner sees its prerequisites on the proposal before approving. A prerequisite on the item\n" +
			"itself, an unknown item, one of another project, or one that would make a loop is refused."},
	{Name: "revise-item", Role: "steward", Summary: "Change a proposed work item's title, goal, checks or prerequisites, before the owner approves them.",
		Method: "POST", Path: "/v1/items/{id}/revise", Positional: "ITEM [GOAL]", IDParam: true, TextField: "goal",
		Flags: []Flag{
			{Name: "title", Arg: "TITLE", NoText: true, Desc: "the new short title"},
			{Name: "checks", Arg: "TEXT", NoText: true, Desc: "the new acceptance checks, as observable behavior"},
			{Name: "checks-file", Arg: "PATH", Key: "checks", FromFile: true, NoText: true, Desc: "the new acceptance checks from a file"},
			{Name: "after", Arg: "ITEMS", List: true, NoText: true, Desc: "all its prerequisites, comma-separated, replacing the ones it has; --after none removes them"},
		},
		Notes: "The new goal is given as propose-item takes it: as the argument, with --file PATH, or on\n" +
			"standard input (imgr revise-item ITEM -). Leave it out to keep the goal; what you leave out stays\n" +
			"as it is. The item's history records each revision and what changed. Refused once the owner\n" +
			"has approved the checks, or for an item that isn't proposed."},
	{Name: "drop-item", Role: "steward", Summary: "Drop a proposed work item, saying why; no worker ever starts for it.",
		Method: "POST", Path: "/v1/items/{id}/drop", Positional: "ITEM [REASON]", IDParam: true, TextField: "reason",
		Notes: "The reason goes in the item's history. Only an item that is still proposed can be dropped;\n" +
			"a dropped item has ended, and the owner can archive it."},
	{Name: "set-aside", Role: "steward", Summary: "Set a proposed follow-up aside, saying why.",
		Method: "POST", Path: "/v1/followups/{id}/set-aside", Positional: "FOLLOWUP [REASON]", IDParam: true, TextField: "reason"},
	{Name: "merge-question", Role: "steward", Summary: "Merge a question into one it repeats; the owner's one answer reaches both workers.",
		Method: "POST", Path: "/v1/questions/{id}/merge", Positional: "QUESTION", IDParam: true,
		Flags: []Flag{{Name: "into", Arg: "QUESTION", Required: true, Desc: "the open question it repeats"}}},
	{Name: "restate", Role: "steward", Summary: "Add your restatement of a question in the owner's terms, shown beside the worker's words.",
		Method: "POST", Path: "/v1/questions/{id}/restate", Positional: "QUESTION [TEXT]", IDParam: true, TextField: "text"},
	{Name: "flag-item", Role: "steward", Summary: "Flag a work item that new intent touches, saying how.",
		Method: "POST", Path: "/v1/items/{id}/flag", Positional: "ITEM [REASON]", IDParam: true, TextField: "reason"},
	{Name: "decide", Role: "steward", Summary: "Record a new decision (D-) from a draft in the kit's template; commit-docs commits it.",
		Method: "POST", Path: "/v1/decide", Positional: "[DRAFT]", TextField: "draft",
		Flags: []Flag{{Name: "slug", Arg: "NAME", Required: true, Desc: "short name for the decision, lower-case words joined by dashes"}},
		Notes: "For a design choice settled in the chat that isn't the owner's own words (those you capture).\n" +
			"The draft follows intent-kit/plan/decisions/README.md: front matter with id: {ID}, date, status,\n" +
			"from (the IDs it rests on), agreed_by, and replaces: D-XXXX if it replaces a decision. The hub draws\n" +
			"the identifier in place of {ID}. agreed_by is [] until the owner has agreed; name them once they have.\n" +
			"The decision isn't committed yet: your next commit-docs commits it with the documents and any intent\n" +
			"entries you captured, in one commit. If you don't run commit-docs this turn, the hub commits it when\n" +
			"your turn ends. It never changes an existing decision: to change one, record a new one that replaces it."},
	{Name: "commit-docs", Role: "steward", Summary: "Commit the vision, requirements and decisions you changed (through intent-kit).",
		Method: "POST", Path: "/v1/commit-docs", Positional: "[MESSAGE]", TextField: "message",
		Notes: "The intent entries you captured and the decisions you recorded with decide, not yet committed,\n" +
			"go in the same commit, named first (\"Add I-K7QM, D-P3XA; Vision and R-...: ...\").\n" +
			"Say only what changed in the documents."},

	// --- for the owner -----------------------------------------------------------------
	{Name: "chat", Role: "owner", Summary: "Talk to a project's steward; waits for its reply.",
		Method: "POST", Path: "/v1/chat", Positional: "[TEXT]", TextField: "text",
		Flags: []Flag{{Name: "project", Arg: "NAME", Required: true, Desc: "the project whose steward you talk to"},
			{Name: "image", Arg: "FILE", Key: "images", Repeat: true, Image: true,
				Desc: "attach an image (PNG, JPEG, GIF or WebP, up to 10 MB each, 4 per message); give it again for more"},
			{Name: "new", Bool: true, NoText: true,
				Desc: "start a new chat first: the steward starts in a new session, and the current chat moves to the past chats"},
			{Name: "resume", Arg: "CHAT", NoText: true,
				Desc: "make a past chat (chat-n, from 'imgr chats PROJECT') current again first, resuming its session"}},
		Notes: "Your words are kept exactly; the steward records the ones that are intent.\n" +
			"The reply also shows in 'imgr chat-log PROJECT' and in the UI.\n" +
			"With --new or --resume the text may be left out: the chat is switched and nothing is sent.\n" +
			"Neither is possible while the steward's turn is running."},
	{Name: "chat-log", Role: "owner", Summary: "Show the end of a project's current chat with its steward.",
		Method: "GET", Path: "/v1/projects/{id}/chat", Positional: "PROJECT", IDParam: true},
	{Name: "chats", Role: "owner,steward", Summary: "List a project's chats with its steward: the current one and the past ones.",
		Method: "GET", Path: "/v1/projects/{id}/chats", NoIDPath: "/v1/chats", Positional: "[PROJECT]", IDParam: true,
		Notes: "Each chat with when it started and how many messages it has. The owner names the project;\n" +
			"the steward leaves it out and gets its own project's chats (it can't read another project's)."},
	{Name: "chat-show", Role: "owner,steward", Summary: "Show every message of one chat, current or past.",
		Method: "GET", Path: "/v1/chats/{id}", Positional: "CHAT", IDParam: true,
		Notes: "Both sides of the chat, each message with its ID and time. The steward can read only its own project's chats."},
	{Name: "chat-search", Role: "owner,steward", Summary: "Search a project's chats, current and past, for messages with these words.",
		Method: "GET", Path: "/v1/chat-search", Positional: "WORDS...", ListField: "words", ListRequired: true,
		Flags: []Flag{{Name: "project", Arg: "NAME", Desc: "the project whose chats to search (the owner must give it; the steward searches its own)"}},
		Notes: "A message matches when it has every word, in any case; quote words to search for them as one phrase.\n" +
			"Each match is listed with its chat, message ID, time and a short excerpt; read the whole chat with\n" +
			"imgr chat-show CHAT. The steward can search only its own project's chats."},
	{Name: "chat-reply", Role: "owner", Summary: "Show the steward's reply to one of your messages, once it has come.",
		Method: "GET", Path: "/v1/chat/{id}/reply", Positional: "MESSAGE", IDParam: true},
	{Name: "add-project", Role: "owner", Summary: "Register a project folder with the hub.",
		Method: "POST", Path: "/v1/projects", Positional: "PATH", OneField: "path",
		Flags: []Flag{{Name: "name", Arg: "NAME", Desc: "short name (default: the folder's name)"}}},
	{Name: "settings", Role: "owner", Summary: "Show the hub's settings, or change them.",
		Method: "POST", Path: "/v1/settings",
		Flags: []Flag{
			{Name: "model", Arg: "MODEL", Desc: "the model new worker runs use (one that supports auto mode); 'default' for the one imgr serve was given"},
			{Name: "max-workers", Arg: "N", Key: "max_workers", Desc: "how many worker runs may go at once (1 or more); 'default' for the number imgr serve was given. Raising it starts waiting items at once; lowering it stops no run already going"},
			{Name: "retain-days", Arg: "DAYS", Key: "retain_days", Desc: "how many days after it ends a work item is deleted from the hub"},
			{Name: "steward-model", Arg: "MODEL", Key: "steward_model", Desc: "the steward's model (one that supports auto mode); 'default' for opus"},
			{Name: "steward", Arg: "on|off", Desc: "whether workers' questions and follow-ups go to the steward (your chat messages always do)"},
			{Name: "guard", Arg: "on|off", Desc: "the command guard, for every project and every agent, running ones from their next command"},
			{Name: "storage-warn-mb", Arg: "MB", Key: "storage_warn_mb", Desc: "the size of the hub's data, in MB, past which the header shows a warning; 'default' for 200"},
			{Name: "chat-enter", Arg: "send|newline", Key: "chat_enter", Desc: "what Enter does in the steward chat's box: send (the default; Shift+Enter adds a line) or newline (Ctrl+Enter sends). Ctrl+Enter sends either way"},
			{Name: "close-when-minimized", Arg: "on|off", Key: "close_when_minimized", Desc: "whether a minimized app window leaves the task bar and shows only in the tray (off by default)"},
		},
		Notes: "A work item's own --model overrides the hub's. Deleting ended items keeps the hub's state from\n" +
			"growing for good; what must last is in the project's record. Items with decisions still waiting to be\n" +
			"confirmed are kept until you confirm or overturn them.\n" +
			"The guard is off unless you turn it on; agents' shell commands are then left to auto mode. It is a\n" +
			"backstop for harnesses or models without auto mode; while it is on, no run starts without it.\n" +
			"Each change is kept in the hub's history. Only the owner can change it."},
	{Name: "storage", Role: "owner", Summary: "List what the hub keeps: chats, steward turns, work items, run logs and pasted images, with sizes and dates.",
		Method: "GET", Path: "/v1/storage",
		Flags: []Flag{
			{Name: "kind", Arg: "KIND", Desc: "only this kind: chats, turns, items, logs or images"},
			{Name: "sort", Arg: "date|size", Desc: "newest first (date, the default) or largest first (size)"},
		},
		Notes: "Each entry is listed with its key (what imgr purge takes), project, date and size on disk, with a total\n" +
			"per kind and for the whole data folder. Entries in use are marked and can't be purged: a work item that\n" +
			"hasn't ended, has decisions waiting for you or waits to be committed; the current chat and its images; a\n" +
			"steward turn or a global audit in progress. Ended work items are also deleted on their own (imgr settings --retain-days)."},
	{Name: "purge", Role: "owner", Summary: "Purge what the hub keeps: entries by key, or every entry of a kind dated before a day.",
		Method: "POST", Path: "/v1/storage/purge", Positional: "[ENTRY...]", ListField: "entries",
		Flags: []Flag{
			{Name: "kind", Arg: "KIND", Desc: "with --before: every entry of this kind (chats, turns, items, logs or images)"},
			{Name: "before", Arg: "YYYY-MM-DD", Desc: "with --kind: entries dated before this day go, nothing newer"},
			{Name: "yes", Bool: true, Desc: "purge them; without it, nothing is purged and you see what would go and the space it frees"},
		},
		Notes: "Purging an entry removes it and its files from the hub's data folder: a work item with its runs, logs,\n" +
			"questions, decisions and history; a chat with its messages and their images. A named entry in use refuses\n" +
			"the purge; by kind and date, entries in use are kept and listed. The project's private record\n" +
			"(intent-kit/record) is never touched."},
	{Name: "project-settings", Role: "owner", Summary: "Show one project's settings, or change them.",
		Method: "POST", Path: "/v1/projects/{id}/settings", Positional: "PROJECT", IDParam: true,
		Flags: []Flag{
			{Name: "commit-per-item", Arg: "on|off", Key: "commit_per_item", Desc: "whether each work item is committed when it is done (on by default)"},
			{Name: "visibility", Arg: "show|hide", Desc: "hide the project to cut clutter: its ended items leave the lists; anything active still shows (shown by default)"},
		},
		Notes: "With commit per item off, done items wait as done but not committed; commit them together with\n" +
			"imgr commit-done PROJECT, which also commits by hand at any time. Each project has its own setting."},
	{Name: "commit-done", Role: "owner", Summary: "Commit everything uncommitted in a project's folder in one commit: done items waiting, and changes nobody committed.",
		Method: "POST", Path: "/v1/projects/{id}/commit-done", Positional: "PROJECT", IDParam: true,
		Notes: "Starts a commit task: a worker that commits every uncommitted change in the project's folder, leaving out\n" +
			"files work items still going hold and the parts of files they changed, and lists every work item and every\n" +
			"session that contributed in the commit's message. Works whether commit per item is on or off, and when no\n" +
			"done items are waiting. With nothing to commit, it says so and starts no task."},
	{Name: "audit", Role: "owner", Summary: "Start a global audit of a project: implementation, requirements, vision and intent checked against each other.",
		Method: "POST", Path: "/v1/projects/{id}/audit", Positional: "PROJECT", IDParam: true,
		Notes: "The audit is systematic, not a spot check: the hub lists every requirement, every intent entry and every cited intent ID,\n" +
			"and read-only runs in fresh sessions (parts, one after another) give a verdict on each; none changes a file or makes a commit.\n" +
			"The audit's page (/audits/ID in the UI) shows its coverage and every verdict, and its report names anything left uncovered.\n" +
			"It checks the implementation against the requirements (each one's status line included), the requirements against the vision,\n" +
			"and the vision against the intent log. Its findings go to the steward as follow-ups. One at a time per project."},
	{Name: "projects", Role: "owner", Summary: "List the projects.", Method: "GET", Path: "/v1/projects"},
	{Name: "items", Role: "owner,steward", Summary: "List the work items; archived ones only with --archived.", Method: "GET", Path: "/v1/items",
		Flags: []Flag{{Name: "archived", Bool: true, Desc: "list archived items too, marked as archived"}}},
	{Name: "show", Role: "owner,steward", Summary: "Show one work item: its checks, runs, questions, decisions and report.",
		Method: "GET", Path: "/v1/items/{id}", Positional: "ITEM", IDParam: true},
	{Name: "approve", Role: "owner", Summary: "Approve a work item's acceptance checks; work starts when a slot is free.",
		Method: "POST", Path: "/v1/items/{id}/approve", Positional: "ITEM", IDParam: true},
	{Name: "prereqs", Role: "owner", Summary: "Show a work item's prerequisites and the items that wait on it, or add and remove prerequisites.",
		Method: "POST", Path: "/v1/items/{id}/prereqs", Positional: "ITEM", IDParam: true,
		Flags: []Flag{
			{Name: "add", Arg: "ITEMS", List: true, Desc: "work items to add as prerequisites, comma-separated"},
			{Name: "remove", Arg: "ITEMS", List: true, Desc: "prerequisites to remove, comma-separated"},
		},
		Notes: "Prerequisites can be changed on a proposed item and on an approved one that hasn't started yet\n" +
			"(ready, or waiting to start). An item waits to start until every prerequisite's work is committed."},
	{Name: "set-model", Role: "owner", Summary: "Change the model a work item's runs use, from its next run on.",
		Method: "POST", Path: "/v1/items/{id}/model", Positional: "ITEM MODEL", IDParam: true, OneField: "model",
		Notes: "Use a model that supports auto mode; 'default' goes back to the hub's model."},
	{Name: "stop", Role: "owner", Summary: "Stop a work item for good; its worker ends and its reservations are released.",
		Method: "POST", Path: "/v1/items/{id}/stop", Positional: "ITEM", IDParam: true,
		Notes: "An item that is still proposed (its checks not yet approved) is dropped instead: it ends as\n" +
			"dropped, and no worker ever starts for it."},
	{Name: "archive", Role: "owner", Summary: "Archive ended work items or global audits, so the lists leave them out.",
		Method: "POST", Path: "/v1/archive", Positional: "[ITEM|AUDIT...]", ListField: "items",
		Flags: []Flag{{Name: "all-ended", Key: "all_ended", Bool: true, Desc: "archive every ended work item (done, stopped, failed or dropped) and every ended global audit the work list shows; a hidden project's are left as they are"}},
		Notes: "Only an item that has ended can be archived. Nothing else about it changes: its report, history,\n" +
			"runs and decisions stay, and 'imgr show ITEM' still shows it. 'imgr items --archived' lists archived\n" +
			"items; 'imgr unarchive ITEM' lists one again. Archived items are still deleted from the hub when the\n" +
			"retention time after they ended has passed (imgr settings --retain-days).\n" +
			"A global audit (AU-n) that has ended is archived the same way, shown on Inbox & work only with\n" +
			"\"Show archived\", and listed again with 'imgr unarchive AU-n'. An item's own audit goes with its item."},
	{Name: "unarchive", Role: "owner", Summary: "Unarchive a work item or global audit, so the lists show it again.",
		Method: "POST", Path: "/v1/items/{id}/unarchive", Positional: "ITEM|AUDIT", IDParam: true},
	{Name: "status", Role: "owner,steward", Summary: "Show whether any Claude run is going on, which, and whether the hub is safe to restart.",
		Method: "GET", Path: "/v1/status",
		Notes: "Counts every live claude process the hub started: workers' runs and the steward's turns.\n" +
			"Also lists what is about to start (a ready item with a free slot, a queued steward turn)."},
	{Name: "stop-runs", Role: "owner", Summary: "Stop the hub starting new runs (runs going now finish), or let it start them again; or show how it stands.",
		Method: "POST", Path: "/v1/stop", Positional: "[on|off]", ListField: "state",
		Notes: "The same as the 🛑 toggle at the top right of every page. While it is on, no new Claude run starts in any\n" +
			"project except the steward's turns: no worker run, review turn, audit, commit turn, commit task, or resume\n" +
			"after your answer or reply. Runs already going are left to finish; none is interrupted. Items that would\n" +
			"start wait, saying the hub is stopped. Turning it off lets them start as usual, within the limit on runs\n" +
			"at once, the quota throttle and file claims. It is kept across a restart: a hub stopped when it ended\n" +
			"comes back up stopped. With no argument it shows how it stands and how many runs are still going;\n" +
			"imgr status shows which."},
	{Name: "inbox", Role: "owner,steward", Summary: "Show what is waiting for you: questions and held work items.",
		Method: "GET", Path: "/v1/inbox"},
	{Name: "answer", Role: "owner", Summary: "Answer a worker's question. Your words go to the worker and, as a message from you with the question, to the steward; nothing is recorded as intent.",
		Method: "POST", Path: "/v1/questions/{id}/answer", Positional: "QUESTION [ANSWER]", IDParam: true, TextField: "answer"},
	{Name: "reply", Role: "owner", Summary: "Let a held work item go on with your words. They go to the worker and, as a message from you, to the steward; nothing is recorded as intent.",
		Method: "POST", Path: "/v1/items/{id}/reply", Positional: "ITEM [TEXT]", IDParam: true, TextField: "text"},
	{Name: "continue", Role: "owner", Summary: "Let a held work item go on with no new instructions (what an empty reply box does in the UI).",
		Method: "POST", Path: "/v1/items/{id}/continue", Positional: "ITEM", IDParam: true,
		Notes: "The worker resumes in the same session, told that you let it carry on and why it was held.\n" +
			"Nothing is committed, and the steward isn't told; the item's history says you let it continue.\n" +
			"After a guard block or a refusal, the block still stands. A held item with a question waiting is\n" +
			"refused: answer the question instead (imgr answer). To say how to go on, use imgr reply."},
	{Name: "digest", Role: "owner", Summary: "Show the decisions workers made on your behalf, not yet confirmed, and the items continued automatically.",
		Method: "GET", Path: "/v1/digest"},
	{Name: "confirm", Role: "owner", Summary: "Confirm a decision a worker made on your behalf.",
		Method: "POST", Path: "/v1/decisions/{id}/confirm", Positional: "DECISION", IDParam: true},
	{Name: "overturn", Role: "owner", Summary: "Overturn a decision. Your words go to the worker and, as a message from you with the decision, to the steward; nothing is recorded as intent.",
		Method: "POST", Path: "/v1/decisions/{id}/overturn", Positional: "DECISION [TEXT]", IDParam: true, TextField: "text"},
	{Name: "run", Role: "owner", Summary: "Show one run of a worker: outcome, refusals and what it said.",
		Method: "GET", Path: "/v1/runs/{id}", Positional: "RUN", IDParam: true},
	{Name: "release", Role: "owner", Summary: "Release every reservation a worker holds, and drop its work item's expected files.",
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
