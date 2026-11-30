package hub

import (
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// Fresh steward chats, with past chats listed and resumable (R-CT5X).

func (th *testHub) steward() Steward {
	th.mu.Lock()
	defer th.mu.Unlock()
	return *th.st.Stewards[0]
}

func (th *testHub) chatOf(id string) string {
	th.mu.Lock()
	defer th.mu.Unlock()
	return th.st.chat(id).Chat
}

func (th *testHub) send(text string) string {
	return strings.Fields(th.must("POST", "/v1/chat", map[string]any{"project": "notes", "text": text}))[0]
}

// Checks 1, 2, 3 and 6: a new chat is a new session that hasn't seen the old conversation; the
// old chat is listed and readable; resuming it brings its session back, with its memory;
// message IDs stay unique, and capture works in both, --question checked per chat.
func TestNewChatAndResume(t *testing.T) {
	th := newTestHub(t, "noreport")
	root := makeProject(t, true)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})

	m1 := th.send("The secret word is plum.")
	th.waitReply(m1)
	first := th.steward()
	chat1 := first.Chat
	if chat1 == "" || th.chatOf(m1) != chat1 {
		t.Fatalf("first message not in the current chat: %q vs %q", th.chatOf(m1), chat1)
	}

	// a new chat
	out := th.must("POST", "/v1/chat", map[string]any{"project": "notes", "new": true})
	if !strings.Contains(out, "started") || !strings.Contains(out, chat1+" is in the past chats") {
		t.Fatalf("new chat: %s", out)
	}
	second := th.steward()
	if second.Chat == chat1 || second.SessionID == first.SessionID || second.Runs != 0 {
		t.Fatalf("new chat kept the old session: %+v", second)
	}
	if log := th.must("GET", "/v1/projects/notes/chat", nil); strings.Contains(log, m1) || !strings.Contains(log, "No messages yet in this chat") {
		t.Errorf("new chat's log shows the old one:\n%s", log)
	}
	if code, text := th.call("POST", "/v1/chat", map[string]any{"project": "notes", "new": true}, ""); code != 409 {
		t.Errorf("a second new chat on an empty one: %d %s", code, text)
	}
	m2 := th.send("Hello, what do you remember?")
	if r := th.waitReply(m2); strings.Contains(r, "plum") || !strings.Contains(r, "I remember:") {
		t.Errorf("the new session remembers the old chat: %s", r)
	}
	starts := th.messages("steward-start")
	if len(starts) != 2 {
		t.Fatalf("want two fresh sessions, got %d", len(starts))
	}
	for _, s := range starts {
		if strings.Contains(s, m2) && (strings.Contains(s, "plum") || !strings.Contains(s, "<goal-packet>")) {
			t.Errorf("new chat's first turn: %q", s)
		}
	}
	if th.chatOf(m2) != second.Chat {
		t.Error("message not in the new chat")
	}

	// the old chat is listed and readable
	list := th.must("GET", "/v1/projects/notes/chats", nil)
	if !strings.Contains(list, second.Chat+" (current)") || !strings.Contains(list, chat1+" (past)") || !strings.Contains(list, "2 messages") {
		t.Errorf("chat list:\n%s", list)
	}
	if show := th.must("GET", "/v1/chats/"+chat1, nil); !strings.Contains(show, "The secret word is plum.") || !strings.Contains(show, "a past chat") {
		t.Errorf("past chat:\n%s", show)
	}

	// --question is checked against the steward's words in the message's own chat
	stw := second.Name
	if _, err := th.Capture(stw, []string{m2}, []string{"What should the export look like?"}, "wrong-chat", nil); err == nil {
		t.Error("accepted a question the steward said only in another chat")
	}
	if out, err := th.Capture(stw, []string{m2}, []string{"I remember:"}, "in-new-chat", nil); err != nil || !strings.Contains(out, "Recorded "+m2) {
		t.Errorf("capture in the new chat: %v %s", err, out)
	}

	// resume the old chat
	out = th.must("POST", "/v1/chat", map[string]any{"project": "notes", "resume": chat1})
	if !strings.Contains(out, chat1+" is the current chat") || !strings.Contains(out, second.Chat+" is in the past chats") {
		t.Fatalf("resume: %s", out)
	}
	if again := th.steward(); again.Chat != chat1 || again.SessionID != first.SessionID || again.Runs == 0 {
		t.Fatalf("resume didn't bring the old session back: %+v", again)
	}
	m3 := th.send("So, what do you remember?")
	if r := th.waitReply(m3); !strings.Contains(r, "The secret word is plum.") {
		t.Errorf("the resumed chat doesn't remember its conversation: %s", r)
	}
	if th.chatOf(m3) != chat1 {
		t.Error("message not in the resumed chat")
	}
	if _, err := th.Capture(stw, []string{m1}, []string{"What should the export look like?"}, "in-resumed-chat", nil); err != nil {
		t.Errorf("capture in the resumed chat: %v", err)
	}
	if code, _ := th.call("POST", "/v1/chat", map[string]any{"project": "notes", "resume": chat1}, ""); code != 409 {
		t.Error("resumed the current chat")
	}

	// message IDs are unique across chats
	th.mu.Lock()
	seen := map[string]bool{}
	for _, m := range th.st.Chat {
		if seen[m.ID] {
			t.Errorf("message ID %s used twice", m.ID)
		}
		seen[m.ID] = true
	}
	th.mu.Unlock()

	// the UI shows the past chat, read-only, with a way to resume it
	page := th.page("/chat/notes/" + second.Chat)
	if !strings.Contains(page, "Resume this chat") || strings.Contains(page, `id="chatform"`) || !strings.Contains(page, "Hello, what do you remember?") {
		t.Errorf("past chat page:\n%s", page)
	}
	if strings.Contains(page, `action="/ui/chat/new"`) || strings.Contains(page, ">New chat<") {
		t.Error("a past chat's page shows the New chat button")
	}
	if page := th.page("/chat/notes"); !strings.Contains(page, "New chat") || !strings.Contains(page, `id="steward-chat"`) || !strings.Contains(page, `<option value="/chat/notes/`+second.Chat+`">`) || !strings.Contains(page, "(current)") || !strings.Contains(page, `id="chatform"`) {
		t.Error("chat page lacks New chat, the chat drop-down with the past chat and the current one marked, or the message box")
	} else if strings.Contains(page, "Past chats") || strings.Contains(page, `class="chatlist"`) {
		t.Error("the collapsible past-chats section is still on the page")
	} else if bar, btn, box := strings.Index(page, `id="stewardbar"`), strings.Index(page, ">New chat<"), strings.Index(page, `id="chatform"`); btn < bar || btn > box || strings.Count(page, ">New chat<") != 1 {
		// the button sits in the fixed "Steward of" bar (I-50AR), not near the message box
		t.Errorf("New chat button not only in the Steward of bar: bar at %d, button at %d, box at %d", bar, btn, box)
	}
	// and its buttons do what the API does
	if loc := th.uiForm("/ui/chat/resume", url.Values{"project": {"notes"}, "chat": {second.Chat}, "back": {"/chat/notes"}}); loc != "/chat/notes" {
		t.Errorf("UI resume redirected to %q", loc)
	}
	if th.steward().Chat != second.Chat {
		t.Error("the UI's resume didn't make the chat current")
	}
}

// Check 5: no new chat, and no resume, while the steward's turn runs.
func TestNewChatRefusedWhileRunning(t *testing.T) {
	th := newTestHub(t, "noreport")
	root := makeProject(t, true)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})
	th.waitReply(th.send("Hi."))
	th.must("POST", "/v1/chat", map[string]any{"project": "notes", "new": true})
	th.waitReply(th.send("Hi again."))
	past := ""
	th.mu.Lock()
	for _, c := range th.st.Chats {
		if c.ClosedAt != "" {
			past = c.ID
		}
	}
	th.st.Stewards[0].State = "running"
	th.mu.Unlock()
	defer func() { th.mu.Lock(); th.st.Stewards[0].State = "idle"; th.mu.Unlock() }()
	for _, body := range []map[string]any{{"project": "notes", "new": true}, {"project": "notes", "resume": past}} {
		code, text := th.call("POST", "/v1/chat", body, "")
		if code != 409 || !strings.Contains(text, "the steward's turn is running") {
			t.Errorf("%v while running: %d %s", body, code, text)
		}
	}
	if loc := th.uiForm("/ui/chat/new", url.Values{"project": {"notes"}, "back": {"/chat/notes"}}); !strings.Contains(loc, "err=") {
		t.Errorf("UI new chat while running redirected to %q, without the refusal", loc)
	}
	if code, text := th.call("POST", "/v1/chat", map[string]any{"project": "notes", "new": true, "resume": past}, ""); code != 400 {
		t.Errorf("both new and resume: %d %s", code, text)
	}
}

// Check 4: what the hub sends the steward goes to the current chat; a note queued but not yet
// delivered when a new chat starts reaches the new chat's first turn.
func TestQueuedNoteCarriedIntoNewChat(t *testing.T) {
	th := newTestHub(t, "noreport")
	root := makeProject(t, true)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})
	th.waitReply(th.send("Hi."))

	th.mu.Lock()
	p := th.st.project("notes")
	note := "Worker amber-heron on W-TEST asked the owner Q-9:\nWhich export format?"
	th.notifySteward(p.ID, note, false)
	out, err := th.newChat(p) // in the same hold of the lock, so the note can't be delivered first
	newChat := th.st.Stewards[0].Chat
	th.mu.Unlock()
	if err != nil || !strings.Contains(out, "1 note from the hub") {
		t.Fatalf("new chat with a queued note: %v %s", err, out)
	}

	var reply *ChatMessage
	deadline := time.Now().Add(30 * time.Second)
	for reply == nil && time.Now().Before(deadline) {
		th.mu.Lock()
		for _, m := range th.st.Chat {
			if m.From == "steward" && m.Chat == newChat {
				c := *m
				reply = &c
			}
		}
		th.mu.Unlock()
		time.Sleep(50 * time.Millisecond)
	}
	if reply == nil {
		t.Fatal("the steward never replied in the new chat")
	}
	found := false
	for _, s := range th.messages("steward-start") {
		if strings.Contains(s, "Which export format?") {
			found = strings.Contains(s, "<goal-packet>")
		}
	}
	if !found {
		t.Error("the queued note didn't reach the new chat's first turn")
	}
}

// A hub from before chats: each project's messages become its first chat.
func TestChatsFromOldState(t *testing.T) {
	h := &Hub{st: &State{Seq: map[string]int{"M": 2}}}
	h.st.Projects = []*Project{{ID: "P-1", Name: "notes"}}
	h.st.Stewards = []*Steward{{Project: "P-1", Name: "steward-notes", SessionID: "s-1", State: "idle", Runs: 3}}
	h.st.Chat = []*ChatMessage{{ID: "M-1", Project: "P-1", From: "owner", Text: "hi", At: "2026-11-01T10:00:00Z"},
		{ID: "M-2", Project: "P-1", From: "steward", Text: "hello", At: "2026-11-01T10:01:00Z"}}
	c := h.ensureChat(h.st.Stewards[0])
	if c.SessionID != "s-1" || c.StartedAt != "2026-11-01T10:00:00Z" || h.st.Stewards[0].Chat != c.ID {
		t.Fatalf("first chat: %+v", c)
	}
	for _, m := range h.st.Chat {
		if m.Chat != c.ID {
			t.Errorf("%s not in the first chat", m.ID)
		}
	}
	if again := h.ensureChat(h.st.Stewards[0]); again != c || len(h.st.Chats) != 1 {
		t.Error("ensureChat made a second chat")
	}
}

// A steward whose turn died with the hub is idle again after a restart: otherwise it would
// never take another turn, and new chats and resumes would be refused for good.
func TestRestartFreesARunningSteward(t *testing.T) {
	dir := t.TempDir()
	st := &State{Seq: map[string]int{"M": 1, "chat": 1}}
	st.Projects = []*Project{{ID: "P-1", Name: "notes", Path: t.TempDir()}}
	st.Stewards = []*Steward{{Project: "P-1", Name: "steward-notes", SessionID: "s-1", State: "running", Runs: 1, Chat: "chat-1", Batch: []string{"M-1"}}}
	st.Chats = []*StewardChat{{ID: "chat-1", Project: "P-1", SessionID: "s-1", StartedAt: now()}}
	st.Chat = []*ChatMessage{{ID: "M-1", Project: "P-1", Chat: "chat-1", From: "owner", Text: "hi", At: now()}}
	if err := saveState(dataPath(dir, "state.json"), st); err != nil {
		t.Fatal(err)
	}
	h, err := New(Config{Dir: dir, Addr: "127.0.0.1:0", Model: "fake", Claude: os.Args[0], Imgr: os.Args[0], ForceGuard: true})
	if err != nil {
		t.Fatal(err)
	}
	s := h.st.Stewards[0]
	if s.State != "idle" || len(s.Batch) != 0 {
		t.Fatalf("steward after restart: %+v", s)
	}
	m := h.st.chat("M-1")
	if r := h.st.chat(m.Reply); r == nil || r.From != "hub" || r.Chat != "chat-1" || !strings.Contains(r.Text, "cut off") {
		t.Errorf("the owner's message has no reply saying the turn was cut off: %+v", r)
	}
	if _, err := h.NewChat("notes"); err != nil {
		t.Errorf("new chat after restart: %v", err)
	}
}

// R-89EY: the steward lists, reads and searches its own project's chats on demand, and no
// other project's; workers can't; the packet says when to use them and carries no past chat.
func TestStewardReadsPastChats(t *testing.T) {
	th := newTestHub(t, "noreport")
	item := th.addItem(makeProject(t, true)) // registers the project notes, and gives a worker
	th.must("POST", "/v1/projects", map[string]any{"path": makeProject(t, true), "name": "other"})

	m1 := th.send("The export should use CSV format, with a header row.")
	th.waitReply(m1)
	chat1 := th.steward().Chat
	th.must("POST", "/v1/chat", map[string]any{"project": "notes", "new": true})
	m2 := th.send("What did we say about the export?")
	th.waitReply(m2)
	chat2 := th.steward().Chat
	om := strings.Fields(th.must("POST", "/v1/chat", map[string]any{"project": "other", "text": "Other project's secret: CSV too."}))[0]
	th.waitReply(om)

	th.mu.Lock()
	tok := th.stewardFor(th.st.project("notes")).Token
	reply1 := th.st.chat(m1).Reply
	otherChat := th.st.chat(om).Chat
	th.mu.Unlock()
	get := func(path, tok string) (int, string) { return th.call("GET", path, nil, tok) }

	// 1: the list, current and past, with start time and message count
	code, list := get("/v1/chats", tok)
	if code != 200 || !strings.Contains(list, chat2+" (current), started ") || !strings.Contains(list, chat1+" (past), started ") ||
		!strings.Contains(list, "2 messages") || strings.Contains(list, otherChat) {
		t.Errorf("steward's chat list: %d\n%s", code, list)
	}
	if code, same := get("/v1/projects/notes/chats", tok); code != 200 || same != list {
		t.Errorf("steward naming its own project: %d\n%s", code, same)
	}

	// 2: a past chat in full, both sides, with IDs and times
	code, show := get("/v1/chats/"+chat1, tok)
	if code != 200 || !strings.Contains(show, m1+" owner, ") || !strings.Contains(show, "CSV format") ||
		reply1 == "" || !strings.Contains(show, reply1+" steward, ") {
		t.Errorf("steward reading %s: %d\n%s", chat1, code, show)
	}

	// 3: search across the chats, with chat, message, time and excerpt; none found says so
	code, found := get("/v1/chat-search?words=csv&words=header+row", tok)
	if code != 200 || !strings.Contains(found, chat1+" "+m1+" owner, ") || !strings.Contains(found, "CSV format") ||
		strings.Contains(found, om) {
		t.Errorf("search: %d\n%s", code, found)
	}
	if code, none := get("/v1/chat-search?words=parquet", tok); code != 200 || !strings.Contains(none, "No message") {
		t.Errorf("search with no match: %d %s", code, none)
	}
	if code, msg := get("/v1/chat-search", tok); code != 400 {
		t.Errorf("search with no words: %d %s", code, msg)
	}

	// 4: another project's chats are refused, saying why
	for _, path := range []string{"/v1/projects/other/chats", "/v1/chats/" + otherChat, "/v1/chat-search?words=csv&project=other"} {
		if code, msg := get(path, tok); code != 403 || !strings.Contains(msg, "only its own project's chats") {
			t.Errorf("steward reading %s: %d %s", path, code, msg)
		}
	}

	// the owner names the project, and sees any
	if code, msg := get("/v1/chats", ""); code != 400 {
		t.Errorf("owner without a project: %d %s", code, msg)
	}
	if code, msg := get("/v1/chat-search?words=csv&project=other", ""); code != 200 || !strings.Contains(msg, om) {
		t.Errorf("owner's search: %d %s", code, msg)
	}

	// 6 and 7: the packet names the commands and when to use them; a new chat's first turn
	// holds nothing of the old one
	starts := th.messages("steward-start")
	if len(starts) < 2 {
		t.Fatalf("want the steward starts of two chats, got %d", len(starts))
	}
	for _, s := range starts {
		for _, want := range []string{"imgr chat-search WORDS", "imgr chat-show chat-n", "Don't read past chats unprompted", "--- imgr chat-search ---"} {
			if !strings.Contains(s, want) {
				t.Errorf("steward packet lacks %q", want)
			}
		}
		if strings.Contains(s, m2) && strings.Contains(s, "header row") {
			t.Errorf("the new chat's first turn carries the old chat: %q", s)
		}
	}

	// 5: workers are refused
	th.waitStatus(item, StHeld)
	wt := th.workerToken()
	for _, path := range []string{"/v1/chats", "/v1/projects/notes/chats", "/v1/chats/" + chat1, "/v1/chat-search?words=csv"} {
		if code, msg := get(path, wt); code != 403 {
			t.Errorf("worker reading %s: %d %s", path, code, msg)
		}
	}
}
