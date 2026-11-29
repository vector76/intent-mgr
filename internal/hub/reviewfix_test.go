package hub

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// settleRun ends a run of item as settle does when its process ends.
func (h *Hub) settleRun(t *testing.T, item, started string, gotResult bool, edit func(r *Run)) *Run {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	it := h.st.item(item)
	r := &Run{ID: h.st.next("run"), Item: item, Worker: it.Worker, StartedAt: started}
	if edit != nil {
		edit(r)
	}
	h.st.Runs = append(h.st.Runs, r)
	h.settle(r, &proc{}, gotResult, []string{"boom"})
	return r
}

// startRun puts a held or ready item's worker back to running, as launch does.
// It gives the run's start time.
func (h *Hub) startRun(item string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	it := h.st.item(item)
	it.Status, it.Pending, it.HoldReason, it.ReportStatus, it.Report = StRunning, "", "", "", ""
	h.st.worker(it.Worker).State = WRunning
	return now()
}

func (h *Hub) wakeForTest() {
	h.mu.Lock()
	h.wakeWaiters()
	h.mu.Unlock()
}

// A worker waits for a file and is blocked by the guard in the same run: it is held, and the
// hold clears the wait. Released and continued, it reports blocked: held again, not requeued
// as if its wait had ended (R-G9EB, R-KVHS).
func TestHeldWaiterReportsBlockedIsHeld(t *testing.T) {
	h := waitHub(t, "W-AAAA", "W-BBBB")
	start := h.startRun("W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"a.go"}, ""))
	ok(t)(h.Wait("w-bbbb", []string{"a.go"}, ""))
	r := h.settleRun(t, "W-BBBB", start, true, func(r *Run) {
		r.GuardBlocks = []GuardBlock{{Tool: "Bash", Command: "rm -rf /", Rule: "core.filesystem:rm-rf-root", Reason: "deletes everything"}}
	})
	it := h.st.item("W-BBBB")
	if r.Outcome != "guard block" || it.Status != StHeld || len(it.Waits) != 0 {
		t.Fatalf("run %s, item %s, waits %v", r.Outcome, it.Status, it.Waits)
	}
	h.mu.Lock()
	show, inbox := h.waitText(it), h.waitInboxText()
	h.mu.Unlock()
	if show != "" || strings.Contains(inbox, "W-BBBB") {
		t.Errorf("a held item shows as blocked:\n%s\n%s", show, inbox)
	}

	// The file is released: a held item isn't woken.
	ok(t)(h.Unreserve("w-aaaa", []string{"a.go"}))
	h.wakeForTest()
	if it.Status != StHeld || it.Pending != "" {
		t.Fatalf("a release woke a held item: %s %q", it.Status, it.Pending)
	}

	ok(t)(h.Continue("W-BBBB"))
	start = h.startRun("W-BBBB")
	it.ReportStatus, it.Report = "blocked", "can't go on without the owner"
	r = h.settleRun(t, "W-BBBB", start, true, nil)
	if r.Outcome != "blocked" || it.Status != StHeld || h.st.worker("w-bbbb").State != WHeld {
		t.Fatalf("run %s, item %s (%s), worker %s", r.Outcome, it.Status, it.HoldReason, h.st.worker("w-bbbb").State)
	}
	if strings.Contains(it.Pending, "files you waited for") {
		t.Errorf("requeued as waited: %q", it.Pending)
	}
}

// A run that crashes after the file it waited for was released is held as crashed.
func TestCrashAfterWaitReleasedIsHeld(t *testing.T) {
	h := waitHub(t, "W-AAAA", "W-BBBB")
	start := h.startRun("W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"a.go"}, ""))
	ok(t)(h.Wait("w-bbbb", []string{"a.go"}, ""))
	ok(t)(h.Unreserve("w-aaaa", []string{"a.go"}))
	h.wakeForTest()
	r := h.settleRun(t, "W-BBBB", start, false, nil)
	it := h.st.item("W-BBBB")
	if r.Outcome != "crashed" || it.Status != StHeld || len(it.Waits) != 0 || it.Pending != "" {
		t.Fatalf("run %s, item %s, waits %v, pending %q", r.Outcome, it.Status, it.Waits, it.Pending)
	}
}

// A wait released during a run that ended well requeues the item, with its worker parked
// until a slot is free, not shown as running.
func TestWaitReleasedDuringRunParksWorker(t *testing.T) {
	h := waitHub(t, "W-AAAA", "W-BBBB")
	start := h.startRun("W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"a.go"}, ""))
	ok(t)(h.Wait("w-bbbb", []string{"a.go"}, ""))
	ok(t)(h.Unreserve("w-aaaa", []string{"a.go"}))
	r := h.settleRun(t, "W-BBBB", start, true, nil)
	if it, w := h.st.item("W-BBBB"), h.st.worker("w-bbbb"); r.Outcome != "waited" || it.Status != StReady || w.State != WParked {
		t.Fatalf("run %s, item %s, worker %s", r.Outcome, it.Status, w.State)
	}
}

// With the guard off, a refusal of unknown kind is auto mode's, never read as a guard block;
// with it on, a command the guard denies is (R-5YFH).
func TestRefusalWithGuardOffIsNotAGuardBlock(t *testing.T) {
	for _, off := range []bool{true, false} {
		h := waitHub(t, "W-AAAA")
		h.st.Settings.GuardOn = !off
		start := h.startRun("W-AAAA")
		r := h.settleRun(t, "W-AAAA", start, true, func(r *Run) {
			r.Refusals = []Refusal{{Tool: "Bash", Input: `{"command":"git reset --hard"}`, Kind: "unknown"}}
		})
		want := "guard block"
		if off {
			want = "refused"
		}
		if r.Outcome != want || (off && len(r.GuardBlocks) != 0) {
			t.Errorf("guard off %v: run %s, %d guard block(s)", off, r.Outcome, len(r.GuardBlocks))
		}
	}
}

// countingReader serves a prefix, then n filler bytes, then a suffix, counting what is read.
type countingReader struct {
	r    io.Reader
	read int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += int64(n)
	return n, err
}

type filler int64

func (f *filler) Read(p []byte) (int, error) {
	if *f <= 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > int64(*f) {
		n = int64(*f)
	}
	for i := range p[:n] {
		p[i] = 'x'
	}
	*f -= filler(n)
	return int(n), nil
}

func uiPost(h *Hub, path, ctype string, body io.Reader) string {
	mux := http.NewServeMux()
	h.uiRoutes(mux)
	req := httptest.NewRequest("POST", path, body)
	req.Header.Set("Content-Type", ctype)
	req.AddCookie(&http.Cookie{Name: ownerCookie, Value: h.ownerToken})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	loc, _ := url.QueryUnescape(rec.Header().Get("Location"))
	return loc
}

// A UI chat post with more than four images is refused at the fifth, without reading the
// rest; a body over the limit is refused (R-A4XN).
func TestUIChatImageLimits(t *testing.T) {
	h := waitHub(t)
	const bnd = "BOUNDARY"
	part := func(name, file string) string {
		if file == "" {
			return fmt.Sprintf("--%s\r\nContent-Disposition: form-data; name=%q\r\n\r\n", bnd, name)
		}
		return fmt.Sprintf("--%s\r\nContent-Disposition: form-data; name=%q; filename=%q\r\nContent-Type: image/png\r\n\r\n", bnd, name, file)
	}
	head := part("back", "") + "/chat/p\r\n" + part("project", "") + "p\r\n" + part("text", "") + "hi\r\n"
	for i := 0; i < 4; i++ {
		head += part("image", fmt.Sprintf("%d.png", i)) + "small\r\n"
	}
	head += part("image", "5.png")
	big := filler(30 << 20)
	body := &countingReader{r: io.MultiReader(strings.NewReader(head), &big, strings.NewReader("\r\n--"+bnd+"--\r\n"))}
	loc := uiPost(h, "/ui/chat", "multipart/form-data; boundary="+bnd, body)
	if !strings.Contains(loc, "at most 4 images") {
		t.Errorf("five images: %s", loc)
	}
	if body.read > 1<<20 {
		t.Errorf("read %d bytes of the fifth image before refusing", body.read)
	}

	// A body over the chat's limit, as a file the chat doesn't take.
	huge := filler(60 << 20)
	body = &countingReader{r: io.MultiReader(strings.NewReader(part("other", "x.bin")), &huge, strings.NewReader("\r\n--"+bnd+"--\r\n"))}
	if loc := uiPost(h, "/ui/chat", "multipart/form-data; boundary="+bnd, body); !strings.Contains(loc, "too large") {
		t.Errorf("oversized chat body: %s", loc)
	}

	// Any other form over its limit.
	form := "text=" + strings.Repeat("g", 2<<20)
	if loc := uiPost(h, "/ui/items/W-1/reply", "application/x-www-form-urlencoded", strings.NewReader(form)); !strings.Contains(loc, "too large") {
		t.Errorf("oversized form: %s", loc)
	}
}
