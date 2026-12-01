package hub

import (
	"bytes"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"intent-mgr/internal/kit"
)

// The steward: one standing agent per project, the one the owner talks to (founding design
// 4.4). It runs as a headless claude session, resumed for each turn; the owner can start a
// fresh chat, which is a fresh session, or resume a past one (chats.go). A turn carries what
// has queued up since the last one: the owner's chat messages, and what workers sent up.
// The owner's words are kept by the hub exactly; when the steward judges a message to be
// intent, the hub writes the entry from those stored words (R-PMNJ).

const defaultStewardModel = "opus"

// stewardModel is the steward's model. Callers hold h.mu.
func (h *Hub) stewardModel() string {
	if h.st.Settings.StewardModel != "" {
		return h.st.Settings.StewardModel
	}
	return defaultStewardModel
}

// stewardFor returns the project's steward, creating it on first use, with its current chat.
// Callers hold h.mu.
func (h *Hub) stewardFor(p *Project) *Steward {
	if s := h.st.steward(p.ID); s != nil {
		h.ensureChat(s)
		return s
	}
	name := "steward-" + strings.ToLower(regexp.MustCompile(`[^A-Za-z0-9]+`).ReplaceAllString(p.Name, "-"))
	s := &Steward{Project: p.ID, Name: strings.TrimRight(name, "-"), Token: token(), SessionID: uuid(), State: "idle", CreatedAt: now()}
	h.st.Stewards = append(h.st.Stewards, s)
	h.ensureChat(s)
	return s
}

// notifySteward queues something for the project's steward. The owner's words (chat,
// answers, replies, overturns) always go; what workers send goes unless the owner turned
// that off (D-5PMA 3, R-PW58). Callers hold h.mu.
func (h *Hub) notifySteward(projectID, text string, fromOwner bool) {
	if !fromOwner && h.st.Settings.StewardOff {
		return
	}
	p := h.st.project(projectID)
	if p == nil {
		return
	}
	s := h.stewardFor(p)
	s.Inbox = append(s.Inbox, text)
	h.poke()
}

// ======================================================================================
// The owner's side of the chat.
// ======================================================================================

// Chat takes a message from the owner to a project's steward, with any images attached to it
// (R-A4XN). The text is kept exactly as typed; it may be empty when images are attached.
// Images that can't be sent (too many, too large, not a type the chat takes) refuse the
// whole message, saying why, so nothing is sent without them.
func (h *Hub) Chat(project, text string, images ...ImageUpload) (string, error) {
	if strings.TrimSpace(text) == "" && len(images) == 0 {
		return "", refuse(400, "the message is empty")
	}
	if err := checkImages(images); err != nil {
		return "", err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.st.project(project)
	if p == nil {
		return "", refuse(404, "no project %s", project)
	}
	id := h.st.next("M")
	imgs, err := h.saveChatImages(id, images)
	if err != nil {
		return "", fmt.Errorf("the images could not be kept, so nothing was sent: %v", err)
	}
	m := &ChatMessage{ID: id, Project: p.ID, Chat: h.stewardFor(p).Chat, From: "owner", Text: text, At: now(), Images: imgs}
	h.st.Chat = append(h.st.Chat, m)
	note := ""
	switch {
	case len(imgs) > 0 && strings.TrimSpace(text) == "":
		note = "[no text, only " + imagesNote(imgs) + ": they follow at the end of this turn]"
	case len(imgs) > 0:
		note = "\n[with " + imagesNote(imgs) + ": they follow at the end of this turn]"
	}
	h.notifySteward(p.ID, fmt.Sprintf("Message %s from the owner:\n%s%s", m.ID, text, note), true)
	h.changed()
	with := ""
	if len(imgs) > 0 {
		with = " with " + imagesNote(imgs)
	}
	return fmt.Sprintf("%s sent to the steward of %s%s.", m.ID, p.Name, with), nil
}

// ChatReply is the steward's reply to one of the owner's messages, or 202 while pending.
func (h *Hub) ChatReply(id string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.st.chat(id)
	if m == nil || m.From != "owner" {
		return "", notFound("message from the owner", id)
	}
	if m.Reply == "" {
		return "", refuse(202, "pending")
	}
	r := h.st.chat(m.Reply)
	who := "steward"
	if r.From != "steward" {
		who = r.From
	}
	return fmt.Sprintf("%s (%s):\n%s", r.ID, who, r.Text), nil
}

// ChatLog is the end of a project's current chat.
func (h *Hub) ChatLog(project string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.st.project(project)
	if p == nil {
		return "", refuse(404, "no project %s", project)
	}
	s := h.st.steward(p.ID)
	if s == nil {
		return "No messages yet. Talk to the steward with: imgr chat --project " + p.Name + " TEXT", nil
	}
	c := h.ensureChat(s)
	msgs := h.chatMessages(c.ID)
	var b strings.Builder
	fmt.Fprintf(&b, "%s, the current chat, started %s", c.ID, c.StartedAt)
	if past := len(h.chatSummaries(p)) - 1; past > 0 {
		fmt.Fprintf(&b, "; %s: imgr chats %s", plural(past, "past chat", "past chats"), p.Name)
	}
	b.WriteString(".\n\n")
	if len(msgs) == 0 {
		b.WriteString("No messages yet in this chat. Talk to the steward with: imgr chat --project " + p.Name + " TEXT\n")
	}
	if len(msgs) > 30 {
		fmt.Fprintf(&b, "(the last 30 of %d messages; all of them with: imgr chat-show %s)\n\n", len(msgs), c.ID)
		msgs = msgs[len(msgs)-30:]
	}
	b.WriteString(formatChat(msgs))
	if s.State == "running" {
		b.WriteString("(the steward is working)\n")
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// ======================================================================================
// The steward's runs.
// ======================================================================================

// scheduleStewards starts a turn for each idle steward with something queued. Steward runs
// don't take worker slots. Callers hold h.mu.
func (h *Hub) scheduleStewards() {
	for _, s := range h.st.Stewards {
		if s.State == "running" || len(s.Inbox) == 0 {
			continue
		}
		if err := h.launchSteward(s); err != nil {
			h.addChat(s.Project, "hub", "The steward could not start: "+err.Error(), "")
			s.Inbox = nil
		}
	}
}

func (h *Hub) launchSteward(s *Steward) error {
	p := h.st.project(s.Project)
	if p == nil {
		return fmt.Errorf("its project is gone")
	}
	// Items whose state changed since this chat's previous turn come first (R-WP0R); the
	// first turn of a chat carries none, and starts the count afresh.
	h.trackItemStates()
	c := h.ensureChat(s)
	parts := s.Inbox
	if s.Runs > 0 {
		if changes := h.itemChanges(p.ID, c.SeenSeq); changes != "" {
			parts = append([]string{changes}, s.Inbox...)
		}
	}
	body := wrapHub(strings.Join(parts, "\n\n---\n\n"))
	kind, message := "resume", body
	// Which instructions this session has: those for a project with no kit (which onboard it,
	// R-39RH) or the usual ones. Settled once the run has started.
	kitNow, noKitSession := hasKit(p.Path), containsStr(s.NoKitSessions, s.SessionID)
	switch {
	case s.Runs == 0:
		kind, message = "start", StewardPacket(p, s.Name)+"\n\n"+body
		noKitSession = !kitNow
	case kitNow && noKitSession:
		// The project was onboarded since this session started: from this turn the steward
		// works as it does for any project with a kit.
		message = "The project now has an intent-kit. From this turn on, these are your instructions, in place of the ones " +
			"for a project with no kit that this chat started with:\n\n" + StewardPacket(p, s.Name) + "\n\n" + body
		noKitSession = false
	}
	var batch []string
	var images []map[string]any // the images of the owner's messages in this turn, after its text
	for _, m := range h.st.Chat {
		if m.Project == p.ID && m.From == "owner" && containsMsg(s.Inbox, m.ID) {
			if m.Reply == "" {
				batch = append(batch, m.ID)
			}
			images = append(images, h.imageBlocks(m)...)
		}
	}
	run := &Run{ID: h.st.next("run"), Worker: s.Name, Project: p.ID, Kind: kind, Model: h.stewardModel(), StartedAt: now()}
	// IMGR_PROJECT names the steward's project folder: imgr init allows the steward to set up
	// only that folder, and only while it has no intent-kit (D-43CR).
	env := append(h.agentEnv(s.Token, s.Name, "steward"), "IMGR_PROJECT="+p.Path)
	if _, err := h.startProcess(p, run, s.SessionID, s.Runs > 0, env, message, images, "", h.stewardSettle); err != nil {
		return err
	}
	s.State, s.Inbox, s.Batch = "running", nil, batch
	s.NoKitSessions = withoutStr(s.NoKitSessions, s.SessionID)
	if noKitSession {
		s.NoKitSessions = append(s.NoKitSessions, s.SessionID)
	}
	s.Runs++
	c.SeenSeq = h.st.StateSeq
	h.changed()
	return nil
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func withoutStr(list []string, s string) []string {
	var out []string
	for _, x := range list {
		if x != s {
			out = append(out, x)
		}
	}
	return out
}

func containsMsg(inbox []string, id string) bool {
	for _, t := range inbox {
		if strings.HasPrefix(t, "Message "+id+" from the owner:") {
			return true
		}
	}
	return false
}

// stewardSettle turns the end of a steward run into its reply in the chat. Never retried.
func (h *Hub) stewardSettle(r *Run, pr *proc, gotResult bool, errTail []string) {
	s := h.st.stewardByName(r.Worker)
	if s == nil {
		return
	}
	s.State = "idle"
	if r.PermissionMode == "" {
		s.Runs-- // the session never started, so the next turn starts it afresh
		if s.Runs < 0 {
			s.Runs = 0
		}
	}
	var text, from string
	switch {
	case pr.notAuto != "":
		from, text = "hub", fmt.Sprintf("The steward's run reported permission mode %q, not auto, so it was stopped. "+
			"Check that its model (%s) supports auto mode: imgr settings --steward-model MODEL.", pr.notAuto, r.Model)
		r.Outcome = "not auto mode"
	case pr.noMode:
		from, text = "hub", fmt.Sprintf("The steward's run never reported which permission mode it was in, so it was stopped. "+
			"Check that its model (%s) supports auto mode: imgr settings --steward-model MODEL.", r.Model)
		r.Outcome = "not auto mode"
	case pr.timeout.Load():
		from, text = "hub", fmt.Sprintf("The steward's run went over the time limit (%s) and was ended.", h.cfg.RunTimeout)
		r.Outcome = "timed out"
	case !gotResult:
		from, text = "hub", "The steward's run ended without finishing its turn: "+oneLine(strings.Join(errTail, " "), 300)
		r.Outcome = "crashed"
	case strings.TrimSpace(r.Result) == "":
		from, text = "hub", "The steward finished its turn without a reply."
		r.Outcome = "no reply"
	default:
		from, text = "steward", strings.TrimSpace(r.Result)
		r.Outcome = "replied"
	}
	if len(r.GuardBlocks) > 0 {
		g := r.GuardBlocks[0]
		text += fmt.Sprintf("\n\n(Hub: the command guard blocked %d of the steward's commands this turn, first by rule %s: %s.)",
			len(r.GuardBlocks), g.Rule, oneLine(g.Command, 160))
	} else if len(r.Refusals) > 0 {
		f := r.Refusals[0]
		text += fmt.Sprintf("\n\n(Hub: %d of the steward's tool calls were refused this turn, first %s: %s %s.)",
			len(r.Refusals), f.Kind, f.Tool, oneLine(f.Input, 160))
	}
	r.Detail = oneLine(text, 200)
	m := h.addChat(s.Project, from, text, r.ID)
	for _, id := range s.Batch {
		if om := h.st.chat(id); om != nil {
			om.Reply = m.ID
		}
	}
	s.Batch = nil
}

func (h *Hub) addChat(project, from, text, run string) *ChatMessage {
	chat := ""
	if p := h.st.project(project); p != nil {
		chat = h.stewardFor(p).Chat
	}
	m := &ChatMessage{ID: h.st.next("M"), Project: project, Chat: chat, From: from, Text: text, At: now(), Run: run}
	h.st.Chat = append(h.st.Chat, m)
	return m
}

// ======================================================================================
// What the steward can do through the client.
// ======================================================================================

func (h *Hub) stewardCaller(name string) (*Steward, *Project, error) {
	s := h.st.stewardByName(name)
	if s == nil {
		return nil, nil, refuse(403, "unknown steward %s", name)
	}
	p := h.st.project(s.Project)
	if p == nil {
		return nil, nil, refuse(409, "the steward's project is gone")
	}
	return s, p, nil
}

// Capture records chat messages as one intent entry, from the owner's stored words. The
// questions must be quoted exactly from the steward's own messages in this chat.
func (h *Hub) Capture(steward string, ids, questions []string, slug string, tags []string) (string, error) {
	if len(ids) == 0 {
		return "", refuse(400, "name the message(s) to capture")
	}
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,60}$`).MatchString(slug) {
		return "", refuse(400, "--slug must be short, lower-case words joined by dashes")
	}
	h.mu.Lock()
	s, p, err := h.stewardCaller(steward)
	if err != nil {
		h.mu.Unlock()
		return "", err
	}
	session := s.SessionID
	var words, stamps []string
	var contexts []string // what messages from workers' questions or decisions respond to
	var msgs []*ChatMessage
	for _, id := range ids {
		m := h.st.chat(id)
		if m == nil || m.Project != p.ID || m.From != "owner" {
			h.mu.Unlock()
			return "", refuse(404, "%s is not a message from the owner in this chat", id)
		}
		// Words kept in the hub only, while the project had no kit, can become intent entries
		// once it has one (R-39RH).
		if m.IntentID != "" && !(m.IntentID == "hub-only" && hasKit(p.Path)) {
			h.mu.Unlock()
			return "", refuse(409, "%s is already recorded as %s", m.ID, m.IntentID)
		}
		if len(m.SetupFor) > 0 {
			h.mu.Unlock()
			return "", refuse(409, "%s is cited in the config as the owner's setup answer for %s, which isn't intent about the project",
				m.ID, strings.Join(m.SetupFor, ", "))
		}
		if strings.TrimSpace(m.Text) == "" {
			h.mu.Unlock()
			return "", refuse(400, "%s has no text, only images; an intent entry holds the owner's words, so there is nothing to capture", m.ID)
		}
		msgs = append(msgs, m)
		if m.Context != "" {
			contexts = append(contexts, m.Context)
		}
		words = append(words, m.Text)
		stamps = append(stamps, m.At)
	}
	chats := map[string]bool{} // the chats the messages are in: the questions must be the steward's words there
	for _, m := range msgs {
		chats[m.Chat] = true
	}
	for _, q := range questions {
		found := false
		for _, m := range h.st.Chat {
			if m.Project == p.ID && chats[m.Chat] && m.From == "steward" && strings.Contains(m.Text, q) {
				found = true
				break
			}
		}
		if !found || strings.TrimSpace(q) == "" {
			h.mu.Unlock()
			return "", refuse(400, "this isn't quoted exactly from your earlier replies in the chat the message is in: %q", oneLine(q, 120))
		}
	}
	root := p.Path
	var mids []string
	for _, m := range msgs {
		mids = append(mids, m.ID)
	}
	h.mu.Unlock()

	if len(tags) == 0 {
		tags = []string{"chat"}
	}
	// written and checked, but not committed: commit-docs commits it with the documents it
	// changes, in one commit, or the hub does when the turn ends (R-B11Z)
	intentID, path, cerr := h.writeIntent(root, session, slug, words, stamps,
		fmt.Sprintf("hub, chat with the steward of %s, message(s) %s", p.Name, strings.Join(mids, ", ")),
		"what these words respond to: the steward's words quoted from the same chat, a worker's question or a decision a worker made, as the hub has them.",
		strings.Join(append(append([]string{}, questions...), contexts...), "\n\n"), tags, true)
	if cerr != nil {
		return "", refuse(500, "not recorded: %v", cerr)
	}
	sum := "" // the entry as capture wrote it, so an edit before the commit is seen (R-5PVE)
	if path != "" {
		sum = fileSum(filepath.Join(root, filepath.FromSlash(path)))
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, id := range mids {
		if m := h.st.chat(id); m != nil {
			m.IntentID = intentID
		}
	}
	if path != "" {
		if s := h.st.stewardByName(steward); s != nil {
			s.Waiting = append(s.Waiting, path)
			if sum != "" {
				if s.WaitingSums == nil {
					s.WaitingSums = map[string]string{}
				}
				s.WaitingSums[path] = sum
			}
		}
	}
	h.changed()
	if intentID == "hub-only" {
		return "Kept in the hub only: this project has no intent-kit.", nil
	}
	if path == "" {
		return fmt.Sprintf("Recorded %s as %s, the owner's words exactly, and committed it. Now bring the vision and requirements up to date and commit them with imgr commit-docs.", strings.Join(mids, ", "), intentID), nil
	}
	return fmt.Sprintf("Recorded %s as %s, the owner's words exactly. Now bring the vision and requirements up to date and commit them with imgr commit-docs: "+
		"%s goes in the same commit. If you don't commit this turn, the hub commits %s on its own when your turn ends.", strings.Join(mids, ", "), intentID, intentID, intentID), nil
}

var intentEntryIDRe = regexp.MustCompile(`^I-[0-9A-Z]{4}$`)

// CiteSetup records, under "sources" in the project's intent-kit config, the owner's chat
// messages that set these settings while onboarding the project, by their hub message IDs
// (D-43CR), or an intent entry that did. A setup answer isn't intent: a message cited here
// can't then be captured, and a message already captured is cited by its entry instead.
// The config waits uncommitted; commit-docs commits it.
func (h *Hub) CiteSetup(steward string, ids, keys []string) (string, error) {
	if len(ids) == 0 {
		return "", refuse(400, "name the owner's message(s) (M-5) or intent entries (I-K7QM) that set the settings")
	}
	if len(keys) == 0 {
		return "", refuse(400, "name the config settings they set with --keys")
	}
	h.mu.Lock()
	s, p, err := h.stewardCaller(steward)
	if err != nil {
		h.mu.Unlock()
		return "", err
	}
	if !hasKit(p.Path) {
		h.mu.Unlock()
		return "", refuse(409, "this project has no intent-kit yet: set it up with imgr init first, then cite the answers")
	}
	var msgs []kit.HubMessage
	var entries, mids []string
	for _, id := range ids {
		if intentEntryIDRe.MatchString(id) {
			if !intentEntryExists(p.Path, id) {
				h.mu.Unlock()
				return "", refuse(404, "no intent entry %s in this project's intent log", id)
			}
			entries = append(entries, id)
			continue
		}
		m := h.st.chat(id)
		if m == nil || m.Project != p.ID || m.From != "owner" {
			h.mu.Unlock()
			return "", refuse(404, "%s is neither a message from the owner in this project's chats nor an intent entry (I-K7QM)", id)
		}
		if m.IntentID != "" && m.IntentID != "hub-only" {
			h.mu.Unlock()
			return "", refuse(409, "%s is recorded as intent, %s: cite the entry instead (imgr cite-setup %s --keys ...)", m.ID, m.IntentID, m.IntentID)
		}
		msgs = append(msgs, kit.HubMessage{ID: m.ID, At: m.At})
		mids = append(mids, m.ID)
	}
	session, root := s.SessionID, p.Path
	h.mu.Unlock()

	kitMu.Lock()
	k, oerr := kit.Open(filepath.Join(root, "intent-kit"), kitEnv(session))
	var out bytes.Buffer
	if oerr == nil {
		oerr = k.CiteHub(msgs, entries, keys, &out)
	}
	kitMu.Unlock()
	if oerr != nil {
		return "", refuse(400, "not cited: %v", oerr)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, id := range mids {
		if m := h.st.chat(id); m != nil {
			for _, key := range keys {
				if !containsStr(m.SetupFor, key) {
					m.SetupFor = append(m.SetupFor, key)
				}
			}
		}
	}
	h.changed()
	return fmt.Sprintf("Cited %s for %s in intent-kit/config.json, as setup answers and not intent. Commit it with imgr commit-docs.",
		strings.Join(ids, ", "), strings.Join(keys, ", ")), nil
}

// intentEntryExists says whether the project's intent log has an entry with this identifier,
// committed or waiting.
func intentEntryExists(root, id string) bool {
	m, _ := filepath.Glob(filepath.Join(root, "intent-kit", "intent", "log", id+"-*.md"))
	return len(m) > 0
}

// ProposeItem adds a work item the steward proposes; only the owner approves its checks.
func (h *Hub) ProposeItem(steward string, n NewItem, followup string) (string, error) {
	h.mu.Lock()
	_, p, err := h.stewardCaller(steward)
	if err != nil {
		h.mu.Unlock()
		return "", err
	}
	var fu *Followup
	if followup != "" {
		fu = h.st.followup(followup)
		if fu == nil {
			h.mu.Unlock()
			return "", notFound("follow-up", followup)
		}
		if h.st.followupProject(fu) != p.ID {
			h.mu.Unlock()
			return "", refuse(403, "%s belongs to another project", fu.ID)
		}
	}
	h.mu.Unlock()
	n.Project, n.Approve = p.Name, false
	msg, err := h.AddItem(n)
	if err != nil {
		return "", err
	}
	id := strings.Fields(msg)[2]
	h.mu.Lock()
	defer h.mu.Unlock()
	if it := h.st.item(id); it != nil {
		it.ProposedBy = "steward"
		h.st.log(id, "proposed by the steward"+fromFollowup(followup))
	}
	if fu != nil {
		fu.Status = "proposed as " + id
	}
	h.changed()
	return fmt.Sprintf("Work item %s proposed%s. The owner approves its acceptance checks before work starts.", id, fromFollowup(followup)), nil
}

func fromFollowup(id string) string {
	if id == "" {
		return ""
	}
	return " (from follow-up " + id + ")"
}

func (h *Hub) SetAside(steward, id, reason string) (string, error) {
	if strings.TrimSpace(reason) == "" {
		return "", refuse(400, "say why it is set aside")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	_, p, err := h.stewardCaller(steward)
	if err != nil {
		return "", err
	}
	fu := h.st.followup(id)
	if fu == nil {
		return "", notFound("follow-up", id)
	}
	if h.st.followupProject(fu) != p.ID {
		return "", refuse(403, "%s belongs to another project", fu.ID)
	}
	fu.Status = "set aside: " + reason
	h.changed()
	return fu.ID + " set aside.", nil
}

// MergeQuestion makes one question wait on another's answer: the owner answers once, and
// the answer reaches both workers.
func (h *Hub) MergeQuestion(steward, id, into string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, p, err := h.stewardCaller(steward)
	if err != nil {
		return "", err
	}
	q, t := h.st.question(id), h.st.question(into)
	if q == nil {
		return "", notFound("question", id)
	}
	if t == nil {
		return "", notFound("question", into)
	}
	for _, x := range []*Question{q, t} {
		if it := h.st.item(x.Item); it == nil || it.Project != p.ID {
			return "", refuse(403, "%s belongs to another project", x.ID)
		}
	}
	if q.ID == t.ID || t.MergedInto != "" || !q.Open() || !t.Open() {
		return "", refuse(409, "both questions must be open and %s must not itself be merged", t.ID)
	}
	q.MergedInto = t.ID
	for _, x := range h.st.Questions {
		if x.MergedInto == q.ID {
			x.MergedInto = t.ID
		}
	}
	h.st.log(q.Item, q.ID+" merged into "+t.ID+" by the steward")
	h.changed()
	return fmt.Sprintf("%s merged into %s: the owner's answer to %s reaches both workers.", q.ID, t.ID, t.ID), nil
}

func (h *Hub) Restate(steward, id, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", refuse(400, "the restatement is empty")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	_, p, err := h.stewardCaller(steward)
	if err != nil {
		return "", err
	}
	q := h.st.question(id)
	if q == nil {
		return "", notFound("question", id)
	}
	if it := h.st.item(q.Item); it == nil || it.Project != p.ID {
		return "", refuse(403, "%s belongs to another project", q.ID)
	}
	if !q.Open() {
		return "", refuse(409, "%s is no longer open", q.ID)
	}
	q.Restated = text
	h.changed()
	return "Restatement added to " + q.ID + "; the owner sees it beside the worker's own words.", nil
}

func (h *Hub) FlagItem(steward, id, reason string) (string, error) {
	if strings.TrimSpace(reason) == "" {
		return "", refuse(400, "say what new intent touches it")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	_, p, err := h.stewardCaller(steward)
	if err != nil {
		return "", err
	}
	it := h.st.item(id)
	if it == nil || it.Project != p.ID {
		return "", notFound("work item in this project", id)
	}
	it.Flags = append(it.Flags, reason)
	h.st.log(it.ID, "flagged by the steward: "+oneLine(reason, 200))
	h.changed()
	return it.ID + " flagged; the owner sees it on the item.", nil
}

// CommitDocs commits the current-view documents through the kit (imgr entry docs), with the
// intent entries the steward captured and hasn't committed yet, in one commit (R-B11Z). Only
// those entries go in, never other uncommitted files in the log.
func (h *Hub) CommitDocs(steward, message string) (string, error) {
	if strings.TrimSpace(message) == "" {
		return "", refuse(400, "give a commit message")
	}
	h.mu.Lock()
	_, p, err := h.stewardCaller(steward)
	h.mu.Unlock()
	if err != nil {
		return "", err
	}
	if !hasKit(p.Path) {
		return "", refuse(409, "this project has no intent-kit")
	}
	kitMu.Lock()
	defer kitMu.Unlock()
	h.mu.Lock()
	s, _, err := h.stewardCaller(steward)
	if err != nil {
		h.mu.Unlock()
		return "", err
	}
	session, waiting, sums := s.SessionID, append([]string(nil), s.Waiting...), s.waitingSums()
	h.mu.Unlock()
	// Nothing goes in while the intent log has a change no commit may carry (R-5PVE).
	problems, lerr := intentLogProblems(p.Path, waiting, sums)
	if lerr != nil {
		return "", refuse(500, "not committed: the hub couldn't check the intent log: %v", lerr)
	}
	if len(problems) > 0 {
		return "", refuse(409, "nothing was committed, not even the documents: %s", intentLogRefusal(problems))
	}
	args := []string{"docs", "-m", oneLine(message, 200)}
	for _, e := range waiting {
		args = append(args, "--entry", e)
	}
	if len(waiting) == 0 {
		args = append(args, "--no-entries") // not an entry someone else left uncommitted in the log
	}
	out, cerr := h.kitEntry(p.Path, session, args...)
	text := strings.TrimSpace(string(out))
	if cerr != nil {
		return "", refuse(500, "not committed: %s", lastLines(text+" "+cerr.Error(), 6))
	}
	if len(waiting) > 0 {
		h.mu.Lock()
		s.dropWaiting(waiting)
		h.changed()
		h.mu.Unlock()
	}
	return lastLines(text, 4), nil
}

// RecordBlock attaches a command-guard block to the caller's live run.
func (h *Hub) RecordBlock(name string, g GuardBlock) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.st.Runs) - 1; i >= 0; i-- {
		r := h.st.Runs[i]
		if r.Worker == name && r.EndedAt == "" {
			g.At = now()
			r.GuardBlocks = append(r.GuardBlocks, g)
			if r.Item != "" {
				h.st.log(r.Item, "the command guard blocked a command ("+g.Rule+")")
			}
			h.changed()
			return "recorded", nil
		}
	}
	return "", refuse(409, "no live run for %s", name)
}

// ======================================================================================
// What workers send up, as notes to the steward. Callers hold h.mu.
// ======================================================================================

func (h *Hub) tellStewardQuestion(it *Item, q *Question) {
	rec := ""
	if q.Recommendation != "" {
		rec = "\nIt recommends: " + q.Recommendation
	}
	h.notifySteward(it.Project, fmt.Sprintf("Worker %s on %s (%s) asked the owner %s:\n%s%s\n\n"+
		"It is in the owner's inbox. If it repeats another open question, merge it (imgr merge-question %s --into Q-n). "+
		"If the record already settles it, or it would read better in the owner's terms, add a restatement that says so (imgr restate %s). "+
		"Only the owner answers it.", q.Worker, it.ID, it.Title, q.ID, q.Text, rec, q.ID, q.ID), false)
}

func (h *Hub) tellStewardFollowup(it *Item, f *Followup) {
	h.notifySteward(it.Project, fmt.Sprintf("Worker %s on %s proposed follow-up %s: %s\n%s\n\n"+
		"Turn it into a proposed work item (imgr propose-item --from-followup %s ...) or set it aside with a reason (imgr set-aside %s).",
		f.Worker, it.ID, f.ID, f.Title, f.Body, f.ID, f.ID), false)
}

// tellStewardOwnerWords puts the owner's words to a worker (an answer, a reply, words
// overturning a decision) into the project's chat as a message from the owner, and tells the
// steward, which judges them like any chat message. what names what they respond to (a
// worker's question, a decision) and context is its text: both are kept with the message and
// quoted as not intent if the steward captures it. Nothing is written to the intent log here.
// Callers hold h.mu.
func (h *Hub) tellStewardOwnerWords(project, words, what, context, detail string) *ChatMessage {
	m := h.addChat(project, "owner", words, "")
	m.Context = what + ":\n" + strings.TrimRight(context, "\n")
	h.notifySteward(project, fmt.Sprintf("Message %s from the owner:\n%s\n\n(%s)\n\n"+
		"Judge them like any chat message: if, by what they say, they are intent about the product, capture them "+
		"(imgr capture %s --slug ...; the hub quotes what they respond to as not intent, so you don't retype it), "+
		"then bring the vision and requirements up to date. Many such answers are mundane and say nothing about the product; "+
		"then nothing more is needed. Flag work items they affect (imgr flag-item).",
		m.ID, words, detail, m.ID), true)
	return m
}
