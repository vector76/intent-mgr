package hub

import (
	"fmt"
	"strings"
)

// Archiving (R-QQZ1, I-XCM4): the owner hides an ended work item from the lists. It sets
// ArchivedAt and nothing else: the item's report, history, runs and decisions stay as they
// are, and retention deletes it on the same schedule as any ended item (R-25QW). Archiving
// is about the view, not about keeping things longer.

// Archive archives the given ended work items. An item that hasn't ended is refused, saying
// why, and then nothing is archived.
func (h *Hub) Archive(ids []string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(ids) == 0 {
		return "", refuse(400, "name the work items to archive, or give --all-ended")
	}
	var items []*Item
	seen := map[string]bool{}
	for _, id := range ids {
		it := h.st.item(strings.TrimSpace(id))
		if it == nil {
			return "", notFound("work item", id)
		}
		if !it.Ended() {
			return "", refuse(409, "%s can't be archived: it hasn't ended (it is %s). Only a done, stopped or failed item can be archived; stop it first if it shouldn't go on", it.ID, statusLabel(it.Status))
		}
		if it.ArchivedAt != "" {
			return "", refuse(409, "%s is already archived (since %s)", it.ID, it.ArchivedAt)
		}
		if !seen[it.ID] {
			seen[it.ID] = true
			items = append(items, it)
		}
	}
	var done []string
	for _, it := range items {
		h.archive(it)
		done = append(done, it.ID)
	}
	h.changed()
	return fmt.Sprintf("Archived %s. %s", strings.Join(done, ", "), archiveNote), nil
}

// ArchiveAllEnded archives every ended item not yet archived, and leaves the others.
func (h *Hub) ArchiveAllEnded() (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var done []string
	for _, it := range h.st.Items {
		if it.Ended() && it.ArchivedAt == "" {
			h.archive(it)
			done = append(done, it.ID)
		}
	}
	if len(done) == 0 {
		return "No ended work items wait to be archived.", nil
	}
	h.changed()
	return fmt.Sprintf("Archived %d ended work item(s): %s. %s", len(done), strings.Join(done, ", "), archiveNote), nil
}

// Unarchive shows an archived item in the lists again.
func (h *Hub) Unarchive(id string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	it := h.st.item(id)
	if it == nil {
		return "", notFound("work item", id)
	}
	if it.ArchivedAt == "" {
		return "", refuse(409, "%s isn't archived", it.ID)
	}
	it.ArchivedAt = ""
	h.changed()
	return it.ID + " unarchived; it is listed again.", nil
}

// archive marks one item; callers hold h.mu and have checked it ended.
func (h *Hub) archive(it *Item) {
	it.ArchivedAt = now() // no history line: the item's history stays as it was (R-QQZ1)
}

const archiveNote = "Archived items are left out of the lists unless you ask for them; they are still deleted from the hub when the retention time after they ended has passed."
