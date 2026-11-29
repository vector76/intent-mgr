package hub

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// storageHub is a hub with one of everything the storage view lists, in use and not.
func storageHub(t *testing.T) (*Hub, string) {
	t.Helper()
	dir := t.TempDir()
	h, err := New(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	ago := func(days int) string {
		return time.Now().Add(-time.Duration(days) * 24 * time.Hour).UTC().Format(time.RFC3339)
	}
	write := func(rel string, n int) {
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, bytes.Repeat([]byte("x"), n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-60 * 24 * time.Hour)
	h.st.Projects = []*Project{{ID: "P-1", Name: "notes", Path: t.TempDir()}}
	h.st.Items = []*Item{
		{ID: "W-OLD1", Project: "P-1", Title: "old done", Status: StDone, CreatedAt: ago(40), EndedAt: ago(30)},
		{ID: "W-NEW1", Project: "P-1", Title: "new done", Status: StDone, CreatedAt: ago(3), EndedAt: ago(2)},
		{ID: "W-HELD", Project: "P-1", Title: "held", Status: StHeld, CreatedAt: ago(50)},
		{ID: "W-DECI", Project: "P-1", Title: "decision waits", Status: StDone, CreatedAt: ago(50), EndedAt: ago(45)},
		{ID: "W-UNCO", Project: "P-1", Title: "uncommitted", Status: StDone, CreatedAt: ago(50), EndedAt: ago(45), Uncommitted: true},
	}
	h.st.Workers = []*Worker{{Name: "a", Item: "W-OLD1"}}
	h.st.Runs = []*Run{
		{ID: "run-1", Item: "W-OLD1", Project: "P-1", Worker: "a", StartedAt: ago(31), EndedAt: ago(30), Log: "run-1.jsonl"},
		{ID: "run-2", Project: "P-1", Worker: "steward-notes", Kind: "resume", StartedAt: ago(20), EndedAt: ago(20), Log: "run-2.jsonl"},
		{ID: "run-3", Project: "P-1", Worker: "steward-notes", Kind: "resume", StartedAt: ago(0), Log: "run-3.jsonl"}, // in progress
		{ID: "run-4", Project: "P-1", Worker: "AU-1", Kind: "audit", StartedAt: ago(25), EndedAt: ago(25), Log: "run-4.jsonl"},
		{ID: "run-5", Item: "W-HELD", Project: "P-1", Worker: "b", StartedAt: ago(49), EndedAt: ago(49), Log: "run-5.jsonl"},
	}
	write("runs/run-1.jsonl", 3000)
	write("runs/run-2.jsonl", 2000)
	write("runs/run-3.jsonl", 100)
	write("runs/run-4.jsonl", 4000)
	write("runs/run-5.jsonl", 500)
	write("runs/stray.jsonl", 700)
	os.Chtimes(filepath.Join(dir, "runs/stray.jsonl"), old, old)
	h.st.Decisions = []*Decision{{ID: "PD-1", Item: "W-DECI", Status: "unconfirmed"}, {ID: "PD-2", Item: "W-OLD1", Status: "confirmed"}}
	h.st.Questions = []*Question{{ID: "Q-1", Item: "W-OLD1", Text: "which?"}}
	h.st.History = []*Event{{Item: "W-OLD1", Text: "started"}, {Text: "the hub's own"}}
	h.st.Audits = []*Audit{{ID: "AU-1", Project: "P-1", State: AuDone, StartedAt: ago(25), EndedAt: ago(25), Run: "run-4"}}
	h.st.Stewards = []*Steward{{Project: "P-1", Name: "steward-notes", Chat: "chat-2"}}
	h.st.Chats = []*StewardChat{
		{ID: "chat-1", Project: "P-1", StartedAt: ago(40), ClosedAt: ago(35)},
		{ID: "chat-2", Project: "P-1", StartedAt: ago(35)},
	}
	h.st.Chat = []*ChatMessage{
		{ID: "M-1", Project: "P-1", Chat: "chat-1", From: "owner", Text: "hello", At: ago(40), Images: []ChatImage{{File: "1.png", Size: 5000}}},
		{ID: "M-2", Project: "P-1", Chat: "chat-1", From: "steward", Text: "hi", At: ago(40), Run: "run-2"},
		{ID: "M-3", Project: "P-1", Chat: "chat-2", From: "owner", Text: "now", At: ago(1), Images: []ChatImage{{File: "1.png", Size: 6000}}},
		{ID: "M-4", Project: "P-1", Chat: "chat-2", From: "steward", Text: "ok", At: ago(1), Run: "run-2"},
	}
	write("chat-images/M-1/1.png", 5000)
	write("chat-images/M-3/1.png", 6000)
	h.mu.Lock()
	h.changed()
	h.mu.Unlock()
	return h, dir
}

func entryOf(v StorageView, key string) *StorageEntry {
	for _, k := range v.Kinds {
		for i := range k.Entries {
			if k.Entries[i].Key == key {
				return &k.Entries[i]
			}
		}
	}
	return nil
}

func TestStorageViewListsEverythingAndAddsUp(t *testing.T) {
	h, dir := storageHub(t)
	h.mu.Lock()
	v := h.storageView()
	h.mu.Unlock()
	want := map[string]string{ // key -> kind
		"chat-1": KindChats, "chat-2": KindChats, "run-2": KindTurns, "run-3": KindTurns,
		"W-OLD1": KindItems, "W-NEW1": KindItems, "W-HELD": KindItems, "W-DECI": KindItems, "W-UNCO": KindItems,
		"AU-1": KindLogs, "stray.jsonl": KindLogs, "M-1": KindImages, "M-3": KindImages,
	}
	n := 0
	for _, k := range v.Kinds {
		var sum int64
		for _, e := range k.Entries {
			n++
			if want[e.Key] != k.Key {
				t.Errorf("%s listed as %s", e.Key, k.Key)
			}
			if e.Date == "" || e.Size <= 0 {
				t.Errorf("%s has no date or size: %+v", e.Key, e)
			}
			sum += e.Size
		}
		if sum != k.Size {
			t.Errorf("%s: total %d, entries add to %d", k.Key, k.Size, sum)
		}
	}
	if n != len(want) {
		t.Errorf("%d entries listed, want %d", n, len(want))
	}
	var sum int64
	for _, k := range v.Kinds {
		sum += k.Size
	}
	if v.Total != dirSize(dir) || sum+v.Other != v.Total || v.Other <= 0 {
		t.Errorf("total %d, folder %d, kinds %d + other %d", v.Total, dirSize(dir), sum, v.Other)
	}
	// a work item's size includes its runs' logs
	if e := entryOf(v, "W-OLD1"); e.Size < 3000 {
		t.Errorf("W-OLD1's size leaves out its log: %d", e.Size)
	}
	// a chat frees its images too
	if e := entryOf(v, "chat-1"); e.Frees < e.Size+5000 {
		t.Errorf("chat-1 frees %d, size %d", e.Frees, e.Size)
	}
	for key, why := range map[string]string{"W-HELD": "not ended", "W-DECI": "decision", "W-UNCO": "committed",
		"chat-2": "current chat", "run-3": "in progress", "M-3": "current chat"} {
		if e := entryOf(v, key); e == nil || !strings.Contains(e.InUse, why) {
			t.Errorf("%s should be in use (%s): %+v", key, why, e)
		}
	}
	for _, key := range []string{"W-OLD1", "W-NEW1", "chat-1", "run-2", "AU-1", "stray.jsonl", "M-1"} {
		if e := entryOf(v, key); e.InUse != "" {
			t.Errorf("%s shouldn't be in use: %s", key, e.InUse)
		}
	}
	out, err := h.StorageText("", "size")
	if err != nil || !strings.Contains(out, "W-HELD") || !strings.Contains(out, "[in use: not ended") || !strings.Contains(out, "Other (") {
		t.Errorf("listing: %v\n%s", err, out)
	}
	if _, err := h.StorageText("nonsense", ""); err == nil {
		t.Error("an unknown kind was accepted")
	}
}

func TestPurgeByHand(t *testing.T) {
	h, dir := storageHub(t)
	record := filepath.Join(h.st.Projects[0].Path, "intent-kit", "record", "sessions", "s.jsonl")
	os.MkdirAll(filepath.Dir(record), 0o700)
	os.WriteFile(record, []byte("private"), 0o600)
	before := dirSize(dir)

	// Without yes, nothing goes; the answer says what would, and what it frees.
	out, err := h.Purge([]string{"W-OLD1", "chat-1", "run-2"}, "", "", false)
	if err != nil || !strings.Contains(out, "would purge 3 entries and free") || !strings.Contains(out, "--yes") {
		t.Fatalf("preview: %v\n%s", err, out)
	}
	if dirSize(dir) != before || h.st.item("W-OLD1") == nil {
		t.Fatal("the preview purged something")
	}
	// An entry in use refuses the whole purge.
	for _, busy := range []string{"W-HELD", "W-DECI", "W-UNCO", "chat-2", "run-3", "M-3"} {
		if _, err := h.Purge([]string{"W-OLD1", busy}, "", "", true); err == nil || !strings.Contains(err.Error(), "in use") {
			t.Errorf("%s: %v", busy, err)
		}
	}
	if _, err := h.Purge([]string{"W-NOPE"}, "", "", true); err == nil {
		t.Error("an unknown entry was accepted")
	}
	if h.st.item("W-OLD1") == nil {
		t.Fatal("a refused purge purged something")
	}

	if _, err := h.Purge([]string{"W-OLD1", "chat-1", "run-2", "AU-1", "M-3x"}, "", "", true); err == nil {
		t.Fatal("M-3x doesn't exist; the purge should be refused")
	}
	out, err = h.Purge([]string{"W-OLD1", "chat-1", "run-2", "AU-1"}, "", "", true)
	if err != nil || !strings.HasPrefix(out, "Purged 4 entries, freeing") {
		t.Fatalf("purge: %v\n%s", err, out)
	}
	if h.st.item("W-OLD1") != nil || h.st.run("run-1") != nil || h.st.question("Q-1") != nil || h.st.decision("PD-2") != nil ||
		h.st.worker("a") != nil || h.st.stewardChat("chat-1") != nil || h.st.chat("M-1") != nil || h.st.chat("M-2") != nil ||
		h.st.run("run-2") != nil || h.st.audit("AU-1") != nil || h.st.run("run-4") != nil {
		t.Error("a purged entry is still in the hub's state")
	}
	for _, e := range h.st.History {
		if e.Item == "W-OLD1" {
			t.Error("the purged item's history is still there")
		}
	}
	if m := h.st.chat("M-4"); m == nil || m.Run != "" {
		t.Errorf("the current chat's message should stay, without the purged turn: %+v", m)
	}
	for _, rel := range []string{"runs/run-1.jsonl", "runs/run-2.jsonl", "runs/run-4.jsonl", "chat-images/M-1"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); !os.IsNotExist(err) {
			t.Errorf("%s is still in the data folder", rel)
		}
	}
	for _, rel := range []string{"runs/run-3.jsonl", "runs/run-5.jsonl", "chat-images/M-3/1.png"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("%s should still be there: %v", rel, err)
		}
	}
	// the state on disk says the same
	st, err := loadState(h.statePath)
	if err != nil || st.item("W-OLD1") != nil || st.stewardChat("chat-1") != nil {
		t.Errorf("the saved state still has a purged entry (%v)", err)
	}
	if data, err := os.ReadFile(record); err != nil || string(data) != "private" {
		t.Error("the private record was touched")
	}
}

func TestPurgeKindByDate(t *testing.T) {
	h, dir := storageHub(t)
	cut := time.Now().Add(-10 * 24 * time.Hour).Format("2006-01-02")
	out, err := h.Purge(nil, "items", cut, true)
	if err != nil {
		t.Fatal(err)
	}
	// W-OLD1 is older and goes; W-NEW1 is newer and stays; the three in use are kept and said so.
	if h.st.item("W-OLD1") != nil || h.st.item("W-NEW1") == nil {
		t.Errorf("by date: %s", out)
	}
	for _, id := range []string{"W-HELD", "W-DECI", "W-UNCO"} {
		if h.st.item(id) == nil || !strings.Contains(out, id) {
			t.Errorf("%s should be kept and named: %s", id, out)
		}
	}
	if !strings.Contains(out, "Kept, because in use") {
		t.Errorf("no note of what was kept: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "runs/run-5.jsonl")); err != nil {
		t.Error("the held item's log went")
	}
	// The turns: the old one goes, the one in progress stays even with a date after it.
	if _, err := h.Purge(nil, "turns", time.Now().Add(48*time.Hour).Format("2006-01-02"), true); err != nil {
		t.Fatal(err)
	}
	if h.st.run("run-2") != nil || h.st.run("run-3") == nil {
		t.Error("turns by date: wrong ones went")
	}
	// The chats: the current one stays.
	if _, err := h.Purge(nil, "chats", time.Now().Add(48*time.Hour).Format("2006-01-02"), true); err != nil {
		t.Fatal(err)
	}
	if h.st.stewardChat("chat-1") != nil || h.st.stewardChat("chat-2") == nil {
		t.Error("chats by date: wrong ones went")
	}
	for _, bad := range [][3]string{{"", "items", ""}, {"W-NEW1", "items", cut}, {"", "nonsense", cut}, {"", "items", "yesterday"}} {
		var keys []string
		if bad[0] != "" {
			keys = []string{bad[0]}
		}
		if _, err := h.Purge(keys, bad[1], bad[2], true); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

func TestStorageWarning(t *testing.T) {
	h, dir := storageHub(t)
	h.mu.Lock()
	mb := h.storageWarnMB()
	h.mu.Unlock()
	if mb != 200 {
		t.Errorf("default threshold %d", mb)
	}
	if w := storageWarnFor(h.dataTotal(), mb); w.Over {
		t.Errorf("over at %d bytes", w.Total)
	}
	os.WriteFile(filepath.Join(dir, "big.bin"), bytes.Repeat([]byte("x"), 2<<20), 0o600)
	if _, err := h.changeSettingsWith(settingsChange{storageWarn: "1"}); err != nil {
		t.Fatal(err)
	}
	h.forgetDataTotal()
	// The page's poll says so at once, without a restart.
	rec := httptest.NewRecorder()
	h.uiVersion(rec, httptest.NewRequest("GET", "/ui/version", nil))
	if !strings.Contains(rec.Body.String(), `"over":true`) || !strings.Contains(rec.Body.String(), "1 MB") {
		t.Errorf("version: %s", rec.Body.String())
	}
	// Every page carries the icon, shown; the storage page renders.
	for _, name := range []string{"home", "projects", "storage"} {
		rec := httptest.NewRecorder()
		h.uiPage(name)(rec, httptest.NewRequest("GET", "/"+name, nil))
		body := rec.Body.String()
		if rec.Code != http.StatusOK || strings.Contains(body, "template error") {
			t.Fatalf("%s: %d %s", name, rec.Code, body)
		}
		if !strings.Contains(body, `id="storage-icon" href="/storage" title="The hub&#39;s data is`) {
			t.Errorf("%s: no shown icon", name)
		}
		if name == "storage" && (!strings.Contains(body, "W-OLD1") || !strings.Contains(body, `name="entry" value="W-OLD1"`) ||
			strings.Contains(body, `name="entry" value="W-HELD"`)) {
			t.Errorf("storage page: in-use entries must not be selectable\n%s", body)
		}
	}
	if _, err := h.changeSettingsWith(settingsChange{storageWarn: "default"}); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	h.uiPage("home")(rec, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(rec.Body.String(), `id="storage-icon" href="/storage" hidden`) {
		t.Error("under the threshold, the icon should be hidden")
	}
	if _, err := h.changeSettingsWith(settingsChange{storageWarn: "lots"}); err == nil {
		t.Error("a bad threshold was accepted")
	}
	if out, _ := h.ChangeSettings("", "", "", "", ""); !strings.Contains(out, "over 200 MB") {
		t.Errorf("settings don't show the threshold: %s", out)
	}
}
