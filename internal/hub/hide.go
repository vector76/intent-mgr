package hub

import (
	"fmt"
	"strings"
)

// Hiding a project (R-70NW, I-54Q1, I-FGJM): the owner hides projects they aren't working on,
// so the steward's list of projects and the work item lists don't fill up as projects are
// added. The setting is the project's own, kept in the hub's state (Project.Hidden), so it
// survives a restart and is the same in every browser. Hiding is about the view only, and it
// never hides anything still active: a hidden project's active items and inbox items still
// show, and while it has any, the project counts as shown (in the steward's list and for the
// Project column, R-X38C). Only its ended items are left out of the lists, archived or not.

// SetProjectHidden hides or shows one project: v is "hide" or "show" (also "hidden",
// "shown", "on" for hidden and "off" for shown); empty only says which it is.
func (h *Hub) SetProjectHidden(project, v string) (string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.st.project(project)
	if p == nil {
		return "", notFound("project", project)
	}
	var hide bool
	switch v {
	case "":
		hide = p.Hidden
	case "hide", "hidden", "on":
		hide = true
	case "show", "shown", "off":
		hide = false
	default:
		return "", refuse(400, "a project is hidden or shown (hide or show), not %q", v)
	}
	if hide != p.Hidden {
		p.Hidden = hide
		word := "showed"
		if hide {
			word = "hid"
		}
		h.st.log("", fmt.Sprintf("the owner %s project %s", word, p.Name))
		h.changed()
	}
	if !p.Hidden {
		return fmt.Sprintf("Project %s is shown.", p.Name), nil
	}
	msg := fmt.Sprintf("Project %s is hidden: its ended work items are left out of the work item lists, and it is left out of the steward's list of projects", p.Name)
	if h.projectActive(p.ID) {
		return msg + ". It has active work items or inbox items now, so they still show and so does the project, until they end.", nil
	}
	return msg + ". Its active work items and inbox items would still show.", nil
}

// ProjectSettings shows or changes one project's settings (the API's and imgr
// project-settings'): commit per item and whether it is shown.
func (h *Hub) ProjectSettings(project, commitPerItem, visibility string) (string, error) {
	out, err := h.SetCommitPerItem(project, commitPerItem)
	if err != nil {
		return out, err
	}
	vis, err := h.SetProjectHidden(project, visibility)
	if err != nil {
		return "", err
	}
	return out + "\n" + vis, nil
}

// projectShown says whether a project counts as shown: it isn't hidden, or it is but has
// something active. Callers hold h.mu.
func (h *Hub) projectShown(p *Project) bool {
	return !p.Hidden || h.projectActive(p.ID)
}

// projectActive says whether a project has an active work item or an inbox item, or a
// global audit going. Callers hold h.mu.
func (h *Hub) projectActive(project string) bool {
	for _, it := range h.st.Items {
		if it.Project == project && h.itemLive(it) {
			return true
		}
	}
	for _, a := range h.st.Audits {
		if a.Project == project && !a.ended() {
			return true
		}
	}
	return false
}

// itemLive says whether a work item is active or has something in the inbox: it hasn't ended
// (proposed, waiting, running, held, ...), or it is done and waits to be committed, or it has
// a decision waiting to be confirmed. Such an item is never hidden. Callers hold h.mu.
func (h *Hub) itemLive(it *Item) bool {
	if !it.Ended() || it.Uncommitted {
		return true
	}
	for _, d := range h.st.Decisions {
		if d.Item == it.ID && d.Status == "unconfirmed" {
			return true
		}
	}
	for _, q := range h.st.Questions {
		if q.Item == it.ID && q.Open() {
			return true
		}
	}
	return false
}

// itemHidden says whether the work item lists leave an item out: its project is hidden and
// the item isn't live. Callers hold h.mu.
func (h *Hub) itemHidden(it *Item) bool {
	p := h.st.project(it.Project)
	return p != nil && p.Hidden && !h.itemLive(it)
}

// auditHidden says whether the work item lists leave a global audit out: its project is
// hidden and the audit has ended. Callers hold h.mu.
func (h *Hub) auditHidden(a *Audit) bool {
	p := h.st.project(a.Project)
	return p != nil && p.Hidden && a.ended()
}

// shownProjects are the projects that count as shown, in order. Callers hold h.mu.
func (h *Hub) shownProjects() []Project {
	var out []Project
	for _, p := range h.st.Projects {
		if h.projectShown(p) {
			out = append(out, *p)
		}
	}
	return out
}
