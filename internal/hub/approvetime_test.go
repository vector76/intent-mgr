package hub

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Approving from the page answers promptly (R-4M8D, W-0SBP): the click's POST, which the browser
// follows to the page it redirects to, takes well under half a second even though the approval
// starts a worker.
func TestApproveFromPageIsQuick(t *testing.T) {
	th := newTestHub(t, "auditnone")
	root := makeProject(t, true)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})
	id := th.newItem(NewItem{Project: "notes", Title: "Add export", Goal: "Add it.", Checks: "it exports", Cites: []string{"R-AB12"}})
	req, _ := http.NewRequest("POST", th.URL()+"/ui/items/"+id+"/approve", strings.NewReader(url.Values{"back": {"/"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: ownerCookie, Value: th.OwnerToken()})
	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	took := time.Since(start)
	t.Logf("approve + redirected page: %v (status %d)", took, resp.StatusCode)
	if took > 300*time.Millisecond {
		t.Errorf("approve took %v", took)
	}
	th.waitStatus(id, StRunning, StDone, StReady)
}
