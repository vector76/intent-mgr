package hub

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// What the hub keeps in its data folder, and trimming it by hand (R-M5ZB, I-M0Y9). This adds to
// the automatic expiry of ended work items (R-25QW, retention.go); it doesn't replace it.
//
// Every byte of the data folder is counted once: in one entry of one kind, or in "other" (the
// hub's settings, projects and own history, and files it keeps for itself), which isn't
// purgeable. An entry's share of the state file is the size of its records written out the way
// the state file is; the state file's remainder is "other", so the total is the folder's size.
//
// Nothing in use is purged: a work item that hasn't ended, or has decisions waiting for the
// owner, or waits to be committed, or has a run going; the current steward chat and its images;
// a steward turn in progress; a global audit not yet done. The private record (the project's
// intent-kit/record) isn't in the data folder, and nothing here reaches outside it.

// The kinds, in the order they are shown. Each has its key for imgr and the UI.
const (
	KindChats  = "chats"
	KindTurns  = "turns"
	KindItems  = "items"
	KindLogs   = "logs"
	KindImages = "images"
)

var storageKinds = []struct{ Key, Label string }{
	{KindChats, "Steward chats"},
	{KindTurns, "Steward turns"},
	{KindItems, "Work items, with their runs"},
	{KindLogs, "Other run logs"},
	{KindImages, "Pasted chat images"},
}

// defaultStorageWarnMB is the size of the hub's data past which the header warns (I-M0Y9).
const defaultStorageWarnMB = 200

// StorageEntry is one thing the hub keeps that can be purged on its own.
type StorageEntry struct {
	Kind    string `json:"kind"`
	Key     string `json:"key"`  // what imgr purge and the UI name it by: W-K7QM, chat-3, run-12, AU-2, M-40, run-9.jsonl
	What    string `json:"what"` // a short description
	Project string `json:"project,omitempty"`
	Date    string `json:"date"`  // RFC 3339: when it ended or last changed; a purge by date compares it
	Size    int64  `json:"size"`  // its bytes on disk: its share of the state file and its files
	Frees   int64  `json:"frees"` // what purging it frees: its size and what goes with it (a chat's images)
	InUse   string `json:"in_use,omitempty"`
	Link    string `json:"link,omitempty"` // its page in the UI, if it has one
}

// StorageKind is one kind's entries and their total.
type StorageKind struct {
	Key, Label string
	Entries    []StorageEntry
	Size       int64
}

// StorageView is everything the hub keeps, by kind.
type StorageView struct {
	Kinds  []StorageKind
	Other  int64 // the hub's settings, projects, own history and files: not purgeable
	Total  int64 // the whole data folder
	WarnMB int
}

// StorageWarn is the header's size warning: shown while the data passes the threshold.
type StorageWarn struct {
	Over      bool   `json:"over"`
	Total     int64  `json:"total"`
	Threshold int64  `json:"threshold"`
	Title     string `json:"title"`
}

// storageWarnMB is the threshold in force. Callers hold h.mu.
func (h *Hub) storageWarnMB() int {
	if h.st.Settings.StorageWarnMB > 0 {
		return h.st.Settings.StorageWarnMB
	}
	return defaultStorageWarnMB
}

// parseStorageWarn reads the threshold setting: a whole number of MB, or "default" (given as
// -1). Empty is 0: unchanged.
func parseStorageWarn(v string) (int, error) {
	v = strings.TrimSpace(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(v)), "mb")) // "200 MB" is 200
	switch v {
	case "":
		return 0, nil
	case "default":
		return -1, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 10_000_000 {
		return 0, refuse(400, "the storage warning is a whole number of MB of 1 or more, or 'default' for %d, not %q", defaultStorageWarnMB, v)
	}
	return n, nil
}

// --- sizes of the data folder ------------------------------------------------------------

// The data folder's total is walked at most once every few seconds, since every page asks for
// it (the header's warning); a purge clears it. Keyed by the folder.
var dataSizes sync.Map // dir -> *dataSize

type dataSize struct {
	mu    sync.Mutex
	at    time.Time
	total int64
}

const dataSizeTTL = 5 * time.Second

// dirSize is the bytes of every file under dir.
func dirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// dataTotal is the data folder's size, walked again when the last walk is older than a few
// seconds. It needs no lock of the hub's.
func (h *Hub) dataTotal() int64 {
	v, _ := dataSizes.LoadOrStore(h.cfg.Dir, &dataSize{})
	ds := v.(*dataSize)
	ds.mu.Lock()
	defer ds.mu.Unlock()
	if ds.at.IsZero() || time.Since(ds.at) > dataSizeTTL {
		ds.total, ds.at = dirSize(h.cfg.Dir), time.Now()
	}
	return ds.total
}

// forgetDataTotal makes the next dataTotal walk the folder again.
func (h *Hub) forgetDataTotal() {
	if v, ok := dataSizes.Load(h.cfg.Dir); ok {
		ds := v.(*dataSize)
		ds.mu.Lock()
		ds.at = time.Time{}
		ds.mu.Unlock()
	}
}

// storageWarnFor is the header's warning for a total and a threshold in MB.
func storageWarnFor(total int64, warnMB int) StorageWarn {
	w := StorageWarn{Total: total, Threshold: int64(warnMB) << 20}
	w.Over = total > w.Threshold
	w.Title = fmt.Sprintf("The hub's data is %s, over the warning threshold of %d MB. Open the storage view to purge what isn't needed.", sizeLabel(total), warnMB)
	if !w.Over {
		w.Title = fmt.Sprintf("The hub's data is %s; the warning threshold is %d MB.", sizeLabel(total), warnMB)
	}
	return w
}

// sizeLabel is a size on disk, readable.
func sizeLabel(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", (n+1023)>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

func fileSize(path string) int64 {
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		return fi.Size()
	}
	return 0
}

// recSize is a record's share of the state file: its size written out as the state file
// writes it, nested in a list, with the separator after it.
func recSize(v any) int64 {
	data, err := json.MarshalIndent(v, "  ", " ")
	if err != nil {
		return 0
	}
	return int64(len(data)) + 4
}

// safeName is a file name the hub made itself, with no folder in it, so removing it stays in
// the data folder.
func safeName(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name && !strings.ContainsAny(name, `/\:`)
}

// --- the listing ---------------------------------------------------------------------------

// storageView lists what the hub keeps. Callers hold h.mu.
func (h *Hub) storageView() StorageView {
	v := StorageView{WarnMB: h.storageWarnMB()}
	projName := func(id string) string {
		if p := h.st.project(id); p != nil {
			return p.Name
		}
		return id
	}
	runDir := dataPath(h.cfg.Dir, "runs")
	logSize := func(r *Run) int64 {
		if !safeName(r.Log) {
			return 0
		}
		return fileSize(filepath.Join(runDir, r.Log))
	}
	listed := map[string]bool{} // run log files counted in some entry
	byKind := map[string][]StorageEntry{}
	add := func(e StorageEntry) {
		if e.Frees < e.Size {
			e.Frees = e.Size
		}
		byKind[e.Kind] = append(byKind[e.Kind], e)
	}

	// current chats, and which messages are in them
	current := map[string]bool{}
	for _, s := range h.st.Stewards {
		if s.Chat != "" {
			current[s.Chat] = true
		}
	}

	// Pasted images, per message; a chat's own images go with it when it is purged.
	imgDir := dataPath(h.cfg.Dir, "chat-images")
	chatImages := map[string]int64{} // chat -> bytes of its messages' images
	seenImg := map[string]bool{}
	for _, m := range h.st.Chat {
		if len(m.Images) == 0 || !safeName(m.ID) {
			continue
		}
		n := dirSize(filepath.Join(imgDir, m.ID))
		if n == 0 {
			continue
		}
		seenImg[strings.ToLower(m.ID)] = true
		chatImages[m.Chat] += n
		e := StorageEntry{Kind: KindImages, Key: m.ID, Project: projName(m.Project), Date: m.At, Size: n,
			What: fmt.Sprintf("%s pasted in %s", plural(len(m.Images), "image", "images"), m.ID)}
		if m.Chat != "" {
			e.What += " of " + m.Chat
		}
		if current[m.Chat] {
			e.InUse = "in the current chat"
		}
		add(e)
	}
	if des, err := os.ReadDir(imgDir); err == nil {
		for _, d := range des {
			if seenImg[strings.ToLower(d.Name())] || !safeName(d.Name()) {
				continue
			}
			n := dirSize(filepath.Join(imgDir, d.Name()))
			if !d.IsDir() {
				n = fileSize(filepath.Join(imgDir, d.Name()))
			}
			e := StorageEntry{Kind: KindImages, Key: d.Name(), Size: n, What: "images no message refers to any more"}
			if fi, err := d.Info(); err == nil {
				e.Date, e.InUse = fi.ModTime().UTC().Format(time.RFC3339), justWritten(fi.ModTime())
			}
			add(e)
		}
	}

	// Steward chats: the chat and its messages (their images are their own entries).
	msgSize := map[string]int64{}
	lastMsg := map[string]string{}
	msgCount := map[string]int{}
	for _, m := range h.st.Chat {
		if m.Chat == "" {
			continue
		}
		msgSize[m.Chat] += recSize(m)
		msgCount[m.Chat]++
		if m.At > lastMsg[m.Chat] {
			lastMsg[m.Chat] = m.At
		}
	}
	for _, c := range h.st.Chats {
		date := c.ClosedAt
		if date == "" {
			date = lastMsg[c.ID]
		}
		if date == "" {
			date = c.StartedAt
		}
		e := StorageEntry{Kind: KindChats, Key: c.ID, Project: projName(c.Project), Date: date,
			Size: recSize(c) + msgSize[c.ID], What: fmt.Sprintf("chat started %s, %s", shortDate(c.StartedAt), plural(msgCount[c.ID], "message", "messages")),
			Link: "/chat/" + projName(c.Project) + "/" + c.ID}
		e.Frees = e.Size + chatImages[c.ID]
		if chatImages[c.ID] > 0 {
			e.What += fmt.Sprintf(" (purging it takes its images too, %s)", sizeLabel(chatImages[c.ID]))
		}
		if current[c.ID] {
			e.InUse, e.Link = "the current chat", "/chat/"+projName(c.Project)
		}
		add(e)
	}

	// Work items, with everything kept about them.
	itemSize := map[string]int64{}
	for _, w := range h.st.Workers {
		itemSize[w.Item] += recSize(w)
	}
	itemRunGoing := map[string]bool{}
	for _, r := range h.st.Runs {
		if r.Item == "" || h.st.item(r.Item) == nil {
			continue
		}
		itemSize[r.Item] += recSize(r) + logSize(r)
		listed[strings.ToLower(r.Log)] = true
		if h.procs[r.ID] != nil || r.EndedAt == "" {
			itemRunGoing[r.Item] = true
		}
	}
	for _, q := range h.st.Questions {
		itemSize[q.Item] += recSize(q)
	}
	for _, d := range h.st.Decisions {
		itemSize[d.Item] += recSize(d)
	}
	for _, n := range h.st.Notes {
		itemSize[n.Item] += recSize(n)
	}
	for _, f := range h.st.Followups {
		if f.Item != "" {
			itemSize[f.Item] += recSize(f)
		}
	}
	for _, r := range h.st.Reservations {
		if r.Item != "" {
			itemSize[r.Item] += recSize(r)
		}
	}
	for _, e := range h.st.History {
		if e.Item != "" {
			itemSize[e.Item] += recSize(e)
		}
	}
	for _, a := range h.st.Audits {
		if a.Item != "" {
			itemSize[a.Item] += recSize(a)
		}
	}
	for _, it := range h.st.Items {
		date := it.EndedAt
		if date == "" {
			date = it.CreatedAt
		}
		e := StorageEntry{Kind: KindItems, Key: it.ID, Project: projName(it.Project), Date: date,
			Size: recSize(it) + itemSize[it.ID], What: statusLabel(it.Status) + ": " + oneLine(it.Title, 80), Link: "/items/" + it.ID}
		switch n := h.unconfirmed(it.ID); {
		case !it.Ended():
			e.InUse = "not ended (" + statusLabel(it.Status) + ")"
		case n > 0:
			e.InUse = plural(n, "decision waits", "decisions wait") + " for your confirmation"
		case it.Uncommitted:
			e.InUse = "done, waiting to be committed"
		case itemRunGoing[it.ID]:
			e.InUse = "a run of it is going"
		}
		add(e)
	}

	// Steward turns: a steward's runs and their logs.
	for _, r := range h.st.Runs {
		if r.Item != "" || r.Kind == "audit" {
			continue
		}
		listed[strings.ToLower(r.Log)] = true
		date := r.EndedAt
		if date == "" {
			date = r.StartedAt
		}
		e := StorageEntry{Kind: KindTurns, Key: r.ID, Project: projName(r.Project), Date: date, Size: recSize(r) + logSize(r),
			What: "turn of " + r.Worker, Link: "/runs/" + r.ID}
		if r.Outcome != "" {
			e.What += ", " + r.Outcome
		}
		if h.procs[r.ID] != nil || r.EndedAt == "" {
			e.InUse = "in progress"
		}
		add(e)
	}

	// Other run logs: global audits (their record, run and log), runs whose item is gone, and
	// log files no run refers to.
	for _, a := range h.st.Audits {
		if a.Item != "" {
			continue
		}
		e := StorageEntry{Kind: KindLogs, Key: a.ID, Project: projName(a.Project), Size: recSize(a),
			What: "global audit " + a.ID + " (" + a.State + "), its run and log"}
		e.Date = a.EndedAt
		if e.Date == "" {
			e.Date = a.StartedAt
		}
		for _, r := range h.st.Runs {
			if r.Kind == "audit" && r.Item == "" && a.ownsRun(r.Worker) {
				e.Size += recSize(r) + logSize(r)
				listed[strings.ToLower(r.Log)] = true
				e.Link = "/runs/" + r.ID
				if h.procs[r.ID] != nil {
					e.InUse = "in progress"
				}
			}
		}
		if a.State == AuQueued || a.State == AuRunning {
			e.InUse = "in progress"
		}
		add(e)
	}
	for _, r := range h.st.Runs {
		if listed[strings.ToLower(r.Log)] && r.Log != "" {
			continue
		}
		if r.Item == "" && r.Kind != "audit" {
			continue // a steward turn, listed above
		}
		if r.Item != "" && h.st.item(r.Item) != nil {
			continue
		}
		listed[strings.ToLower(r.Log)] = true
		e := StorageEntry{Kind: KindLogs, Key: r.ID, Project: projName(r.Project), Date: r.StartedAt, Size: recSize(r) + logSize(r),
			What: "run of " + r.Worker + ", whose work item is gone", Link: "/runs/" + r.ID}
		if h.procs[r.ID] != nil {
			e.InUse = "in progress"
		}
		add(e)
	}
	if des, err := os.ReadDir(runDir); err == nil {
		for _, d := range des {
			if d.IsDir() || listed[strings.ToLower(d.Name())] || !safeName(d.Name()) {
				continue
			}
			fi, err := d.Info()
			if err != nil {
				continue
			}
			add(StorageEntry{Kind: KindLogs, Key: d.Name(), Date: fi.ModTime().UTC().Format(time.RFC3339), Size: fi.Size(),
				What: "log file no run refers to any more", InUse: justWritten(fi.ModTime())})
		}
	}

	var sum int64
	for _, k := range storageKinds {
		sk := StorageKind{Key: k.Key, Label: k.Label, Entries: byKind[k.Key]}
		sort.SliceStable(sk.Entries, func(i, j int) bool { return sk.Entries[i].Date > sk.Entries[j].Date })
		for _, e := range sk.Entries {
			sk.Size += e.Size
		}
		sum += sk.Size
		v.Kinds = append(v.Kinds, sk)
	}
	v.Total = dirSize(h.cfg.Dir)
	if v.Other = v.Total - sum; v.Other < 0 {
		v.Other = 0
	}
	return v
}

// justWritten keeps a file no record refers to yet out of a purge while it may still be on its
// way to being one (a message's images are written before the message is).
func justWritten(t time.Time) string {
	if time.Since(t) < 10*time.Minute {
		return "written in the last few minutes"
	}
	return ""
}

func shortDate(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.Local().Format("Jan 2 15:04")
}

// kindKey reads a kind as imgr or the UI gives it.
func kindKey(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "chats", "chat":
		return KindChats, true
	case "turns", "turn", "steward-turns":
		return KindTurns, true
	case "items", "item", "work-items":
		return KindItems, true
	case "logs", "log", "run-logs":
		return KindLogs, true
	case "images", "image":
		return KindImages, true
	}
	return "", false
}

const kindNames = "chats, turns, items, logs or images"

// StorageText is the listing imgr storage prints: one kind, or all of them, by date or size.
func (h *Hub) StorageText(kind, by string) (string, error) {
	var want string
	if kind != "" {
		k, ok := kindKey(kind)
		if !ok {
			return "", refuse(400, "--kind is %s, not %q", kindNames, kind)
		}
		want = k
	}
	by = strings.ToLower(strings.TrimSpace(by))
	if by != "" && by != "date" && by != "size" {
		return "", refuse(400, "--sort is date or size, not %q", by)
	}
	h.mu.Lock()
	v := h.storageView()
	h.mu.Unlock()
	var b strings.Builder
	fmt.Fprintf(&b, "What the hub keeps: %s in all; the header warns while it is over %d MB.\n", sizeLabel(v.Total), v.WarnMB)
	for _, k := range v.Kinds {
		if want != "" && k.Key != want {
			continue
		}
		es := append([]StorageEntry(nil), k.Entries...)
		if by == "size" {
			sort.SliceStable(es, func(i, j int) bool { return es[i].Size > es[j].Size })
		}
		fmt.Fprintf(&b, "\n%s (%s): %s, %s\n", k.Label, k.Key, plural(len(es), "entry", "entries"), sizeLabel(k.Size))
		for _, e := range es {
			fmt.Fprintf(&b, "  %-14s %-10s %-12s %9s  %s", e.Key, oneLine(e.Project, 10), shortDate(e.Date), sizeLabel(e.Size), e.What)
			if e.InUse != "" {
				fmt.Fprintf(&b, "  [in use: %s]", e.InUse)
			}
			b.WriteString("\n")
		}
	}
	if want == "" {
		fmt.Fprintf(&b, "\nOther (settings, projects, the hub's own history and files): %s, not purgeable.\n", sizeLabel(v.Other))
	}
	b.WriteString("\nPurge with imgr purge ENTRY..., or imgr purge --kind KIND --before YYYY-MM-DD. Without --yes it shows what would go.")
	return b.String(), nil
}

// --- purging -------------------------------------------------------------------------------

// Purge removes entries by hand: the ones named, or every one of a kind dated before a day
// (YYYY-MM-DD, local time). Unless yes, it only says what would go and how much it frees.
// A named entry in use refuses the whole purge; by kind and date, entries in use are kept and
// said so.
func (h *Hub) Purge(keys []string, kind, before string, yes bool) (string, error) {
	kind, before = strings.TrimSpace(kind), strings.TrimSpace(before)
	var clean []string
	for _, k := range keys {
		for _, f := range strings.FieldsFunc(k, func(r rune) bool { return r == ',' || r == ' ' }) {
			clean = append(clean, f)
		}
	}
	var want string
	var cutoff time.Time
	switch {
	case len(clean) > 0 && (kind != "" || before != ""):
		return "", refuse(400, "name entries, or give a kind and a date, not both")
	case len(clean) == 0 && (kind == "" || before == ""):
		return "", refuse(400, "name the entries to purge, or give both a kind (%s) and a date (--before YYYY-MM-DD)", kindNames)
	case len(clean) == 0:
		k, ok := kindKey(kind)
		if !ok {
			return "", refuse(400, "the kind is %s, not %q", kindNames, kind)
		}
		t, err := time.ParseInLocation("2006-01-02", before, time.Local)
		if err != nil {
			return "", refuse(400, "the date is YYYY-MM-DD, not %q", before)
		}
		want, cutoff = k, t
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	v := h.storageView()
	var pick, kept []StorageEntry
	if want == "" {
		index := map[string]StorageEntry{}
		for _, k := range v.Kinds {
			for _, e := range k.Entries {
				index[strings.ToLower(e.Key)] = e
			}
		}
		var missing, busy []string
		seen := map[string]bool{}
		for _, key := range clean {
			e, ok := index[strings.ToLower(key)]
			switch {
			case !ok:
				missing = append(missing, key)
			case seen[strings.ToLower(key)]: // named twice
			case e.InUse != "":
				seen[strings.ToLower(key)] = true
				busy = append(busy, e.Key+" ("+e.InUse+")")
			default:
				seen[strings.ToLower(key)] = true
				pick = append(pick, e)
			}
		}
		if len(missing) > 0 {
			return "", refuse(404, "nothing the hub keeps is called %s; imgr storage lists what it keeps", strings.Join(missing, ", "))
		}
		if len(busy) > 0 {
			return "", refuse(409, "in use, so not purged: %s. Nothing was purged", strings.Join(busy, "; "))
		}
	} else {
		for _, k := range v.Kinds {
			if k.Key != want {
				continue
			}
			for _, e := range k.Entries {
				t, err := time.Parse(time.RFC3339, e.Date)
				if err != nil || !t.Before(cutoff) {
					continue
				}
				if e.InUse != "" {
					kept = append(kept, e)
				} else {
					pick = append(pick, e)
				}
			}
		}
	}
	var frees int64
	for _, e := range pick {
		frees += e.Frees
	}
	var b strings.Builder
	list := func(es []StorageEntry, why bool) {
		for _, e := range es {
			fmt.Fprintf(&b, "\n  %s  %s, %s, %s", e.Key, e.What, shortDate(e.Date), sizeLabel(e.Frees))
			if why {
				fmt.Fprintf(&b, " (%s)", e.InUse)
			}
		}
	}
	if len(pick) == 0 {
		b.WriteString("Nothing to purge.")
	} else if !yes {
		fmt.Fprintf(&b, "This would purge %s and free %s:", plural(len(pick), "entry", "entries"), sizeLabel(frees))
		list(pick, false)
	} else {
		for _, e := range pick {
			h.purgeEntry(e)
		}
		h.st.log("", fmt.Sprintf("the owner purged %s by hand, freeing %s: %s", plural(len(pick), "entry", "entries"), sizeLabel(frees), keysOf(pick)))
		h.changed()
		h.forgetDataTotal()
		fmt.Fprintf(&b, "Purged %s, freeing %s:", plural(len(pick), "entry", "entries"), sizeLabel(frees))
		list(pick, false)
	}
	if len(kept) > 0 {
		fmt.Fprintf(&b, "\nKept, because in use:")
		list(kept, true)
	}
	if !yes && len(pick) > 0 {
		b.WriteString("\nNothing is purged yet: run it again with --yes to purge them.")
	}
	return b.String(), nil
}

// keysOf names the entries for the hub's history: the first twenty, then how many more, so a
// large purge by date doesn't make one very long line.
func keysOf(es []StorageEntry) string {
	var ks []string
	for i, e := range es {
		if i == 20 {
			ks = append(ks, fmt.Sprintf("and %d more", len(es)-20))
			break
		}
		ks = append(ks, e.Key)
	}
	return strings.Join(ks, ", ")
}

// purgeEntry removes one entry and its files. The entry comes from storageView in the same
// hold of the lock, and isn't in use. Callers hold h.mu and call h.changed.
func (h *Hub) purgeEntry(e StorageEntry) {
	runDir := dataPath(h.cfg.Dir, "runs")
	dropRun := func(match func(r *Run) bool) map[string]bool {
		gone := map[string]bool{}
		h.st.Runs = filter(h.st.Runs, func(r *Run) bool {
			if !match(r) {
				return true
			}
			if safeName(r.Log) {
				_ = os.Remove(filepath.Join(runDir, r.Log))
			}
			gone[r.ID] = true
			return false
		})
		for _, m := range h.st.Chat { // a steward's reply names its turn; the turn's page is gone
			if gone[m.Run] {
				m.Run = ""
			}
		}
		return gone
	}
	switch e.Kind {
	case KindItems:
		h.st.Items = filter(h.st.Items, func(it *Item) bool { return !strings.EqualFold(it.ID, e.Key) })
		h.dropItems(map[string]bool{e.Key: true})
	case KindChats:
		gone := map[string]bool{}
		h.st.Chat = filter(h.st.Chat, func(m *ChatMessage) bool {
			if m.Chat == e.Key {
				gone[m.ID] = true
				if safeName(m.ID) {
					h.removeChatImages(m.ID)
				}
				return false
			}
			return true
		})
		h.st.Chats = filter(h.st.Chats, func(c *StewardChat) bool { return c.ID != e.Key })
		for _, m := range h.st.Chat {
			if gone[m.Reply] {
				m.Reply = ""
			}
		}
	case KindTurns:
		dropRun(func(r *Run) bool { return r.ID == e.Key })
	case KindLogs:
		if a := h.st.audit(e.Key); a != nil && a.Item == "" {
			dropRun(func(r *Run) bool { return r.Kind == "audit" && r.Item == "" && a.ownsRun(r.Worker) })
			h.st.Audits = filter(h.st.Audits, func(x *Audit) bool { return x != a })
			return
		}
		if r := h.st.run(e.Key); r != nil {
			dropRun(func(x *Run) bool { return x == r })
			return
		}
		if safeName(e.Key) {
			_ = os.Remove(filepath.Join(runDir, e.Key))
		}
	case KindImages:
		if !safeName(e.Key) {
			return
		}
		_ = os.RemoveAll(h.chatImageDir(e.Key))
		if m := h.st.chat(e.Key); m != nil {
			m.Images = nil
		}
	}
}
