package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A worker's token is cleared when its work item ends, and the hub refuses it (R-G0KR).

func (th *testHub) tokenOf(name string) string {
	th.mu.Lock()
	defer th.mu.Unlock()
	return th.st.worker(name).Token
}

// refused says whether the hub refuses a request made with tok as an unknown token.
func (th *testHub) refused(tok string) bool {
	th.t.Helper()
	if tok == "" {
		th.t.Fatal("no token to try") // an empty token would be sent as the owner's
	}
	code, msg := th.call("GET", "/v1/whoami", nil, tok)
	return code == 401 && strings.Contains(msg, "unknown token")
}

func TestWorkerTokenClearedWhenDone(t *testing.T) {
	th := newTestHub(t, "ask")
	id := th.addItem(makeProject(t, true))
	it := th.waitStatus(id, StParked)
	tok := th.tokenOf(it.Worker)
	// parked: the token still works, and the worker resumes its item with it (check 3)
	if th.refused(tok) {
		t.Fatal("a parked worker's token is refused")
	}
	th.must("POST", "/v1/questions/Q-1/answer", map[string]any{"answer": "JSON."})
	th.waitStatus(id, StDone)
	if th.tokenOf(it.Worker) != "" {
		t.Error("the done item's worker keeps its token")
	}
	if !th.refused(tok) {
		t.Error("the done item's worker's token is still accepted")
	}
}

func TestWorkerTokenClearedWhenStopped(t *testing.T) {
	th := newTestHub(t, "ask")
	root := makeProject(t, true)
	id := th.addItem(root)
	it := th.waitStatus(id, StParked)
	tok := th.tokenOf(it.Worker)
	th.must("POST", "/v1/items/"+id+"/stop", nil)
	if th.tokenOf(it.Worker) != "" || !th.refused(tok) {
		t.Error("the stopped item's worker's token is still accepted")
	}

	// a new attempt at the stopped work is a new worker with a token that works, while the
	// earlier one stays refused (check 5)
	id2 := th.newItem(NewItem{Project: "notes", Title: "Add export, again", Goal: "Add `export [PATH]`.",
		Checks: "export writes every note", Cites: []string{"R-AB12"}, Approve: true})
	it2 := th.waitStatus(id2, StParked)
	tok2 := th.tokenOf(it2.Worker)
	if it2.Worker == it.Worker || tok2 == tok || th.refused(tok2) {
		t.Errorf("the new attempt's worker %s (token refused: %v)", it2.Worker, th.refused(tok2))
	}
	if !th.refused(tok) {
		t.Error("the earlier worker's token came back")
	}
}

func TestWorkerTokenClearedWhenFailed(t *testing.T) {
	th := newTestHub(t, "reviewfailed")
	id := th.addItem(makeProject(t, true))
	var tok, name string
	deadline := time.Now().Add(30 * time.Second)
	for tok == "" && time.Now().Before(deadline) {
		th.mu.Lock()
		if w := th.st.worker(th.st.item(id).Worker); w != nil {
			tok, name = w.Token, w.Name
		}
		th.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	th.waitStatus(id, StFailed)
	if tok == "" || th.tokenOf(name) != "" || !th.refused(tok) {
		t.Error("the failed item's worker's token is still accepted")
	}
}

// Check 4, and the interrupted half of check 3: a hub started on a state file that holds an
// ended item's worker with a token clears it; an interrupted worker keeps its own.
func TestRestartClearsEndedWorkersTokens(t *testing.T) {
	dir := t.TempDir()
	st := &State{Seq: map[string]int{}}
	st.Projects = []*Project{{ID: "P-1", Name: "p", Path: dir}}
	st.Items = []*Item{
		{ID: "W-DONE", Project: "P-1", Status: StDone, Worker: "old-heron", EndedAt: now()},
		{ID: "W-LIVE", Project: "P-1", Status: StRunning, Worker: "live-heron"},
	}
	ended, live := "endedtoken0123456789", "livetoken0123456789"
	st.Workers = []*Worker{
		{Name: "old-heron", Item: "W-DONE", State: WEnded, Token: ended},
		{Name: "live-heron", Item: "W-LIVE", State: WRunning, Token: live},
	}
	if err := saveState(filepath.Join(dir, "state.json"), st); err != nil {
		t.Fatal(err)
	}
	h, err := New(Config{Dir: dir, Addr: "127.0.0.1:0", MaxWorkers: 0})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if strings.Contains(string(data), ended) {
		t.Error("the state file still holds the ended worker's token")
	}
	if !strings.Contains(string(data), live) {
		t.Error("the interrupted worker lost its token")
	}
	srv, err := h.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close(); h.Stop() })
	th := &testHub{h, t, ""}
	if !th.refused(ended) {
		t.Error("the ended worker's token is accepted after the restart")
	}
	if th.refused(live) {
		t.Error("the interrupted worker's token is refused after the restart")
	}
}
