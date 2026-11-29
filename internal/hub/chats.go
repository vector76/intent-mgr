package hub

import (
	"fmt"
	"strings"
	"unicode"
)

// A project's chats with its steward (R-CT5X). Each chat is its own Claude Code session, so
// the owner can start a fresh one to keep the steward's context from only growing. One chat
// per project is current (R-V2RN): the owner's messages and the hub's notes go there. Past
// chats stay in a list, readable and resumable. Message IDs (M-n) are numbered across all
// chats, so a message is found by its ID alone wherever it is.

// StewardChat is one of a project's chats with its steward.
type StewardChat struct {
	ID, Project, SessionID, StartedAt string
	ClosedAt                          string `json:",omitempty"` // empty while it is current
	Runs                              int    `json:",omitempty"` // the session's turns, kept while it is closed
	SeenSeq                           int    `json:",omitempty"` // the hub's item change count at its last turn (itemchanges.go)
}

func (st *State) stewardChat(id string) *StewardChat {
	for _, c := range st.Chats {
		if strings.EqualFold(c.ID, id) {
			return c
		}
	}
	return nil
}

// ensureChat gives a steward its current chat if it has none: a hub from before chats had
// one chat per project, which becomes the project's first. Callers hold h.mu.
func (h *Hub) ensureChat(s *Steward) *StewardChat {
	if c := h.st.stewardChat(s.Chat); c != nil {
		return c
	}
	started := s.CreatedAt
	for _, m := range h.st.Chat {
		if m.Project == s.Project && m.Chat == "" {
			if started == "" || m.At < started {
				started = m.At
			}
		}
	}
	if started == "" {
		started = now()
	}
	c := &StewardChat{ID: h.st.next("chat"), Project: s.Project, SessionID: s.SessionID, StartedAt: started}
	h.st.Chats = append(h.st.Chats, c)
	s.Chat = c.ID
	for _, m := range h.st.Chat {
		if m.Project == s.Project && m.Chat == "" {
			m.Chat = c.ID
		}
	}
	return c
}

// chatMessages are a chat's messages, oldest first. Callers hold h.mu.
func (h *Hub) chatMessages(chatID string) []*ChatMessage {
	var out []*ChatMessage
	for _, m := range h.st.Chat {
		if m.Chat == chatID {
			out = append(out, m)
		}
	}
	return out
}

// closeChat moves the steward's current chat to the past chats, keeping its session so it
// can be resumed. A chat with no messages whose session never started is dropped instead:
// there is nothing in it to read or resume. Callers hold h.mu.
func (h *Hub) closeChat(s *Steward) (closed *StewardChat) {
	c := h.st.stewardChat(s.Chat)
	if c == nil {
		return nil
	}
	if s.Runs == 0 && len(h.chatMessages(c.ID)) == 0 {
		for i, x := range h.st.Chats {
			if x == c {
				h.st.Chats = append(h.st.Chats[:i], h.st.Chats[i+1:]...)
				break
			}
		}
		return nil
	}
	c.ClosedAt, c.SessionID, c.Runs = now(), s.SessionID, s.Runs
	return c
}

// switchChecks refuses a chat switch while the steward's turn runs: the turn's reply belongs
// to the chat it started in. Callers hold h.mu.
func (h *Hub) switchChecks(s *Steward, what string) error {
	if s.State == "running" {
		return refuse(409, "the steward's turn is running, so %s now would cut it off from its reply; "+
			"wait for the steward to reply, then try again", what)
	}
	return nil
}

// carryQueued moves the owner's messages still waiting in the steward's inbox (not yet
// delivered) to the chat that is now current, so their reply lands beside them. The
// inbox itself, the hub's notes included, stays queued for the new chat's first turn.
// Callers hold h.mu.
func (h *Hub) carryQueued(s *Steward) (owner, notes int) {
	for _, m := range h.st.Chat {
		if m.Project == s.Project && m.From == "owner" && containsMsg(s.Inbox, m.ID) {
			m.Chat = s.Chat
			owner++
		}
	}
	return owner, len(s.Inbox) - owner
}

func carriedText(owner, notes int) string {
	if owner+notes == 0 {
		return ""
	}
	var parts []string
	if owner > 0 {
		parts = append(parts, plural(owner, "message of yours", "messages of yours"))
	}
	if notes > 0 {
		parts = append(parts, plural(notes, "note from the hub", "notes from the hub"))
	}
	return " Not yet delivered, and carried into this chat's first turn: " + strings.Join(parts, " and ") + "."
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// NewChat starts a fresh chat with a project's steward: a new Claude Code session, which
// begins with the steward's goal packet (reading the vision and the hub's state is the
// handover). Nothing of the old conversation is copied in; the old chat goes to the past
// chats. The new session starts with the chat's first message, or at once if notes are
// queued for the steward.
func (h *Hub) NewChat(project string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.st.project(project)
	if p == nil {
		return "", refuse(404, "no project %s", project)
	}
	return h.newChat(p)
}

// newChat is NewChat for callers that hold h.mu.
func (h *Hub) newChat(p *Project) (string, error) {
	s := h.stewardFor(p)
	if err := h.switchChecks(s, "starting a new chat"); err != nil {
		return "", err
	}
	if s.Runs == 0 && len(h.chatMessages(s.Chat)) == 0 {
		return "", refuse(409, "%s, the current chat with the steward of %s, is new already: it has no messages yet", s.Chat, p.Name)
	}
	old := h.closeChat(s)
	c := &StewardChat{ID: h.st.next("chat"), Project: p.ID, SessionID: uuid(), StartedAt: now()}
	h.st.Chats = append(h.st.Chats, c)
	s.Chat, s.SessionID, s.Runs = c.ID, c.SessionID, 0
	owner, notes := h.carryQueued(s)
	if len(s.Inbox) > 0 {
		h.poke()
	}
	h.changed()
	msg := fmt.Sprintf("%s started with the steward of %s, in a new session: it begins by reading the vision and the hub's state, "+
		"and hasn't seen the old conversation.", c.ID, p.Name)
	if old != nil {
		msg += fmt.Sprintf(" %s is in the past chats (imgr chats %s).", old.ID, p.Name)
	}
	return msg + carriedText(owner, notes), nil
}

// ResumeChat makes a past chat current again, resuming its own Claude Code session, and
// closes the current one into the past chats. project, when given, must be the chat's.
func (h *Hub) ResumeChat(project, id string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.st.stewardChat(id)
	if c == nil {
		return "", notFound("chat", id)
	}
	p := h.st.project(c.Project)
	if p == nil {
		return "", refuse(409, "%s's project is gone", c.ID)
	}
	if project != "" {
		if q := h.st.project(project); q == nil || q.ID != p.ID {
			return "", refuse(400, "%s is a chat with the steward of %s, not of %s", c.ID, p.Name, project)
		}
	}
	s := h.stewardFor(p)
	if s.Chat == c.ID {
		return "", refuse(409, "%s is the current chat already", c.ID)
	}
	if err := h.switchChecks(s, "resuming a chat"); err != nil {
		return "", err
	}
	old := h.closeChat(s)
	s.Chat, s.SessionID, s.Runs = c.ID, c.SessionID, c.Runs
	c.ClosedAt, c.Runs = "", 0
	owner, notes := h.carryQueued(s)
	if len(s.Inbox) > 0 {
		h.poke()
	}
	h.changed()
	msg := fmt.Sprintf("%s is the current chat with the steward of %s again; the steward resumes its session, with that conversation.", c.ID, p.Name)
	if old != nil {
		msg += fmt.Sprintf(" %s is in the past chats.", old.ID)
	}
	return msg + carriedText(owner, notes), nil
}

// ChatCommand is what POST /v1/chat does: start a new chat or resume one if asked, then send
// the owner's message, if there is one, to the chat that is current.
func (h *Hub) ChatCommand(project, text string, fresh bool, resume string, images ...ImageUpload) (string, error) {
	if fresh && resume != "" {
		return "", refuse(400, "start a new chat or resume one, not both")
	}
	hasMsg := strings.TrimSpace(text) != "" || len(images) > 0
	if !fresh && resume == "" {
		return h.Chat(project, text, images...)
	}
	if hasMsg {
		if err := checkImages(images); err != nil {
			return "", err // nothing switched, nothing sent
		}
	}
	var head string
	var err error
	if fresh {
		head, err = h.NewChat(project)
	} else {
		head, err = h.ResumeChat(project, resume)
	}
	if err != nil || !hasMsg {
		return head, err
	}
	sent, err := h.Chat(project, text, images...)
	if err != nil {
		return "", fmt.Errorf("%s But the message was not sent: %w", head, err) // %w keeps the refusal's status
	}
	return sent + "\n" + head, nil
}

// chatSummary is one line about a chat: when it started, how many messages, the last one.
type chatSummary struct {
	StewardChat
	Current          bool
	Count            int
	LastFrom, LastAt string
	Last             string
}

// chatSummaries are a project's chats, newest first. Callers hold h.mu.
func (h *Hub) chatSummaries(p *Project) []chatSummary {
	cur := ""
	if s := h.st.steward(p.ID); s != nil {
		cur = s.Chat
	}
	var out []chatSummary
	for i := len(h.st.Chats) - 1; i >= 0; i-- {
		c := h.st.Chats[i]
		if c.Project != p.ID {
			continue
		}
		cs := chatSummary{StewardChat: *c, Current: c.ID == cur}
		msgs := h.chatMessages(c.ID)
		cs.Count = len(msgs)
		if n := len(msgs); n > 0 {
			m := msgs[n-1]
			cs.LastFrom, cs.LastAt, cs.Last = m.From, m.At, oneLine(m.Text, 120)
			if cs.Last == "" {
				cs.Last = "[" + imagesNote(m.Images) + "]"
			}
		}
		out = append(out, cs)
	}
	return out
}

// chatProject is the project a chat command reads (R-89EY). The owner names it; a steward
// (steward is its project's ID, "" for the owner) reads its own project's chats, and is
// refused another's. Callers hold h.mu.
func (h *Hub) chatProject(steward, name string) (*Project, error) {
	if name == "" {
		if steward == "" {
			return nil, refuse(400, "name the project whose chats you mean (imgr projects lists them)")
		}
		name = steward
	}
	p := h.st.project(name)
	if p == nil {
		return nil, refuse(404, "no project %s", name)
	}
	if steward != "" && p.ID != steward {
		return nil, refuse(403, "%s", h.stewardOnlyOwn(steward, "the chats of "+p.Name))
	}
	return p, nil
}

// stewardOnlyOwn says why a steward is refused another project's chats. Callers hold h.mu.
func (h *Hub) stewardOnlyOwn(steward, what string) string {
	own := steward
	if p := h.st.project(steward); p != nil {
		own = p.Name
	}
	return fmt.Sprintf("you are the steward of %s, and a steward can read only its own project's chats, so %s are not open to you", own, what)
}

// ChatList lists a project's chats with its steward, the current one first. steward is the
// calling steward's project ID, "" for the owner.
func (h *Hub) ChatList(steward, project string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, err := h.chatProject(steward, project)
	if err != nil {
		return "", err
	}
	if s := h.st.steward(p.ID); s != nil {
		h.ensureChat(s)
	}
	list := h.chatSummaries(p)
	if len(list) == 0 {
		if steward != "" {
			return "No chats yet.", nil
		}
		return "No chats yet. Talk to the steward with: imgr chat --project " + p.Name + " TEXT", nil
	}
	var b strings.Builder
	for _, cur := range []bool{true, false} {
		for _, c := range list {
			if c.Current != cur {
				continue
			}
			tag := "past"
			if c.Current {
				tag = "current"
			}
			fmt.Fprintf(&b, "%s (%s), started %s, %s", c.ID, tag, c.StartedAt, plural(c.Count, "message", "messages"))
			if c.Count > 0 {
				fmt.Fprintf(&b, "; last, from %s at %s: %s", c.LastFrom, c.LastAt, c.Last)
			}
			b.WriteString("\n")
		}
	}
	if steward != "" {
		b.WriteString("\nRead one with: imgr chat-show CHAT. Search them with: imgr chat-search WORDS")
	} else {
		b.WriteString("\nRead one with: imgr chat-show CHAT. Resume one with: imgr chat --project " + p.Name + " --resume CHAT")
	}
	return b.String(), nil
}

// ChatShow shows every message of one chat, current or past. steward is the calling
// steward's project ID, "" for the owner.
func (h *Hub) ChatShow(steward, id string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.st.stewardChat(id)
	if c == nil {
		return "", notFound("chat", id)
	}
	name := c.Project
	if p := h.st.project(c.Project); p != nil {
		name = p.Name
	}
	if steward != "" && c.Project != steward {
		return "", refuse(403, "%s", h.stewardOnlyOwn(steward, c.ID+", a chat with the steward of "+name+","))
	}
	tag := "a past chat"
	if s := h.st.steward(c.Project); s != nil && s.Chat == c.ID {
		tag = "the current chat"
	}
	msgs := h.chatMessages(c.ID)
	head := fmt.Sprintf("%s, %s with the steward of %s, started %s, %s.\n\n", c.ID, tag, name, c.StartedAt, plural(len(msgs), "message", "messages"))
	return strings.TrimRight(head+formatChat(msgs), "\n"), nil
}

// maxSearchHits is how many matches chat-search lists; past that it says how many more.
const maxSearchHits = 50

// ChatSearch lists the messages in a project's chats, current and past, that have every one
// of the words (each may be a phrase), in any case, oldest first: each with its chat, ID,
// time and an excerpt around the first word found (R-89EY). steward is the calling
// steward's project ID, "" for the owner.
func (h *Hub) ChatSearch(steward, project string, words []string) (string, error) {
	var terms [][]rune
	for _, w := range words {
		if w = strings.TrimSpace(w); w != "" {
			terms = append(terms, lowerRunes(w))
		}
	}
	if len(terms) == 0 {
		return "", refuse(400, "give the words to search for")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	p, err := h.chatProject(steward, project)
	if err != nil {
		return "", err
	}
	if s := h.st.steward(p.ID); s != nil {
		h.ensureChat(s)
	}
	var b strings.Builder
	hits := 0
	for _, m := range h.st.Chat {
		if m.Project != p.ID {
			continue
		}
		text := []rune(m.Text)
		low := lowerRunes(m.Text)
		first := -1
		for _, t := range terms {
			i := runeIndex(low, t)
			if i < 0 {
				first = -1
				break
			}
			if first < 0 || i < first {
				first = i
			}
		}
		if first < 0 {
			continue
		}
		hits++
		if hits > maxSearchHits {
			continue
		}
		fmt.Fprintf(&b, "%s %s %s, %s: %s\n", m.Chat, m.ID, m.From, m.At, excerpt(text, first, 160))
	}
	var quoted []string // as given, so a phrase shows as one
	for _, w := range words {
		if w = strings.TrimSpace(w); w != "" {
			quoted = append(quoted, fmt.Sprintf("%q", w))
		}
	}
	q := strings.Join(quoted, ", ")
	if hits == 0 {
		return fmt.Sprintf("No message in the chats of %s has all of: %s", p.Name, q), nil
	}
	head := fmt.Sprintf("%s in the chats of %s with all of: %s\n\n", plural(hits, "message", "messages"), p.Name, q)
	if hits > maxSearchHits {
		fmt.Fprintf(&b, "(and %d more; add words to narrow the search)\n", hits-maxSearchHits)
	}
	b.WriteString("\nRead a whole chat with: imgr chat-show CHAT")
	return head + b.String(), nil
}

// lowerRunes lowercases rune by rune, so indexes into it are indexes into the original's runes.
func lowerRunes(s string) []rune {
	r := []rune(s)
	for i, c := range r {
		r[i] = unicode.ToLower(c)
	}
	return r
}

func runeIndex(s, sub []rune) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		j := 0
		for j < len(sub) && s[i+j] == sub[j] {
			j++
		}
		if j == len(sub) {
			return i
		}
	}
	return -1
}

// excerpt is about n runes of text around position at, on one line, with "..." where it is cut.
func excerpt(text []rune, at, n int) string {
	start := at - n/3
	if start < 0 {
		start = 0
	}
	end := start + n
	if end > len(text) {
		end = len(text)
		if start = end - n; start < 0 {
			start = 0
		}
	}
	out := strings.Join(strings.Fields(string(text[start:end])), " ")
	if start > 0 {
		out = "..." + out
	}
	if end < len(text) {
		out += "..."
	}
	return out
}

func formatChat(msgs []*ChatMessage) string {
	var b strings.Builder
	for _, m := range msgs {
		tag := ""
		if n := imagesNote(m.Images); n != "" {
			tag = " [" + n + ", shown in the UI]"
		}
		if m.IntentID != "" {
			tag += " [recorded as " + m.IntentID + "]"
		}
		fmt.Fprintf(&b, "%s %s, %s%s:\n%s\n\n", m.ID, m.From, m.At, tag, indent(m.Text))
	}
	return b.String()
}
