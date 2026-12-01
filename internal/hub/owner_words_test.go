package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Answers and overturns are kept in the hub and given to the worker, write nothing to the intent
// log, and reach the steward as a message from the owner with the question or decision, which
// imgr capture then quotes as not intent (R-XHF6).
func TestAnswerAndOverturnJudgedLikeChat(t *testing.T) {
	th := newTestHub(t, "noreport")
	root := makeProject(t, true)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "p"})
	th.mu.Lock()
	p := th.st.Projects[0]
	s := th.stewardFor(p)
	s.State = "running" // keep the turn from starting, so the inbox can be read
	it := &Item{ID: "W-PARK", Project: p.ID, Title: "parked", Status: StParked, Worker: "amber-heron"}
	th.st.Items = append(th.st.Items, it)
	th.st.Questions = append(th.st.Questions, &Question{ID: "Q-9", Item: it.ID, Worker: "amber-heron", Text: "Which format?"})
	th.st.Decisions = append(th.st.Decisions, &Decision{ID: "PD-9", Item: it.ID, Worker: "amber-heron",
		Text: "Used tabs for the export.", Status: "unconfirmed"})
	stw := s.Name
	th.mu.Unlock()

	out, err := th.Answer("Q-9", "JSON Lines, five fields.")
	if err != nil || strings.Contains(out, "I-T") {
		t.Fatalf("answer: %v %s", err, out)
	}
	out, err = th.Overturn("PD-9", "No tabs: commas.")
	if err != nil || strings.Contains(out, "I-T") {
		t.Fatalf("overturn: %v %s", err, out)
	}
	if intentFiles(t, root) != 0 {
		t.Fatal("the hub wrote to the intent log")
	}

	th.mu.Lock()
	q, d := th.st.question("Q-9"), th.st.decision("PD-9")
	if q.Answer != "JSON Lines, five fields." || q.IntentID != "" || !q.Delivered || it.Status == StParked {
		t.Errorf("answer not kept and queued for the worker: %+v status=%s", q, it.Status)
	}
	if d.Status != "overturned" || d.OwnerText != "No tabs: commas." || d.IntentID != "" {
		t.Errorf("overturn not kept: %+v", d)
	}
	if len(s.Inbox) != 2 || !strings.Contains(s.Inbox[0], "Message "+q.MessageID+" from the owner:\nJSON Lines, five fields.") ||
		!strings.Contains(s.Inbox[0], "Which format?") || !strings.Contains(s.Inbox[0], "imgr capture "+q.MessageID) ||
		!strings.Contains(s.Inbox[1], "Message "+d.MessageID+" from the owner:\nNo tabs: commas.") || !strings.Contains(s.Inbox[1], "Used tabs for the export.") {
		t.Errorf("steward's inbox: %q", s.Inbox)
	}
	am, dm := q.MessageID, d.MessageID
	th.mu.Unlock()

	if _, err := th.Capture(stw, []string{am}, nil, "format", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := th.Capture(stw, []string{dm}, nil, "commas", nil); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]string{
		"I-T001-format.md": {"-->\nJSON Lines, five fields.\n", "<!-- Not intent:", "> The worker's question Q-9 on W-PARK, from amber-heron, which these words answer:", "> Which format?"},
		"I-T002-commas.md": {"-->\nNo tabs: commas.\n", "<!-- Not intent:", "> Decision PD-9 on W-PARK", "> Used tabs for the export."},
	} {
		e, err := os.ReadFile(filepath.Join(root, "intent-kit/intent/log", name))
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(string(e), w) {
				t.Errorf("%s lacks %q:\n%s", name, w, e)
			}
		}
	}
}
