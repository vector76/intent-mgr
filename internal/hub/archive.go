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
		return "", refuse(400, "name the work items or global audits to archive, or give --all-ended")
	}
	var items []*Item
	var audits []*Audit
	seen := map[string]bool{}
	for _, id := range ids {
		it := h.st.item(strings.TrimSpace(id))
		if it == nil {
			// An ended global audit is listed on Inbox & work beside the items, and archived the
			// same way (R-HGS2). An item's audit goes with its item.
			a, err := h.archivableAudit(strings.TrimSpace(id))
			if err != nil {
				return "", err
			}
			if a.ArchivedAt != "" {
				return "", refuse(409, "%s is already archived (since %s)", a.ID, a.ArchivedAt)
			}
			if !seen[a.ID] {
				seen[a.ID] = true
				audits = append(audits, a)
			}
			continue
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
	for _, a := range audits {
		a.ArchivedAt = now()
		done = append(done, a.ID)
	}
	h.changed()
	return fmt.Sprintf("Archived %s. %s", strings.Join(done, ", "), archiveNote), nil
}

// ArchiveAllEnded archives every ended item and global audit not yet archived that the work
// item list shows, and leaves the others. A hidden project's ended items and audits are never
// taken (R-70NW, I-PA82): whether one is archived may mark something the owner still has to
// review, and hiding a project mustn't disturb that. The UI's button, the API and imgr archive
// --all-ended all come here, and the button's count is of the same things (archiveAllTakes).
func (h *Hub) ArchiveAllEnded() (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var done []string
	left := 0
	for _, it := range h.st.Items {
		switch {
		case h.archiveAllTakes(it):
			h.archive(it)
			done = append(done, it.ID)
		case it.Ended() && it.ArchivedAt == "":
			left++ // a hidden project's
		}
	}
	items := len(done)
	for _, a := range h.st.Audits {
		switch {
		case h.archiveAllTakesAudit(a):
			a.ArchivedAt = now()
			done = append(done, a.ID)
		case a.Item == "" && a.ended() && a.ArchivedAt == "":
			left++
		}
	}
	var note string
	if left > 0 {
		note = fmt.Sprintf(" %d ended work item(s) or global audit(s) of hidden projects were left as they are; show the project to archive them.", left)
	}
	if len(done) == 0 {
		return "No ended work items or global audits on the list wait to be archived." + note, nil
	}
	h.changed()
	what := fmt.Sprintf("%d ended work item(s)", items)
	if n := len(done) - items; n > 0 {
		what += fmt.Sprintf(" and %d ended global audit(s)", n)
	}
	return fmt.Sprintf("Archived %s: %s. %s%s", what, strings.Join(done, ", "), archiveNote, note), nil
}

// archiveAllTakes says whether "Archive all ended" takes a work item: it has ended, isn't
// archived, and the work item list shows it (not a hidden project's, R-70NW). Callers hold h.mu.
func (h *Hub) archiveAllTakes(it *Item) bool {
	return it.Ended() && it.ArchivedAt == "" && !h.itemHidden(it)
}

// archiveAllTakesAudit is archiveAllTakes for a global audit; an item's audit goes with its
// item. Callers hold h.mu.
func (h *Hub) archiveAllTakesAudit(a *Audit) bool {
	return a.Item == "" && a.ended() && a.ArchivedAt == "" && !h.auditHidden(a)
}

// Unarchive shows an archived item in the lists again.
func (h *Hub) Unarchive(id string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	it := h.st.item(id)
	if it == nil {
		a, err := h.archivableAudit(id)
		if err != nil {
			return "", err
		}
		if a.ArchivedAt == "" {
			return "", refuse(409, "%s isn't archived", a.ID)
		}
		a.ArchivedAt = ""
		h.changed()
		return a.ID + " unarchived; it is listed again.", nil
	}
	if it.ArchivedAt == "" {
		return "", refuse(409, "%s isn't archived", it.ID)
	}
	it.ArchivedAt = ""
	h.changed()
	return it.ID + " unarchived; it is listed again.", nil
}

// archivableAudit is the global audit id names, if it has ended; an item's audit, or one still
// going, is refused, saying why. Callers hold h.mu.
func (h *Hub) archivableAudit(id string) (*Audit, error) {
	a := h.st.audit(id)
	switch {
	case a == nil:
		return nil, notFound("work item or global audit", id)
	case a.Item != "":
		return nil, refuse(409, "%s is %s's audit: it is archived with its item, not on its own", a.ID, a.Item)
	case !a.ended():
		return nil, refuse(409, "%s can't be archived: it is still %s. Only an ended audit can be archived", a.ID, a.State)
	}
	return a, nil
}

// archive marks one item; callers hold h.mu and have checked it ended.
func (h *Hub) archive(it *Item) {
	it.ArchivedAt = now() // no history line: the item's history stays as it was (R-QQZ1)
}

const archiveNote = "Archived items are left out of the lists unless you ask for them; they are still deleted from the hub when the retention time after they ended has passed."
