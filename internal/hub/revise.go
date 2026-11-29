package hub

import (
	"fmt"
	"strings"
)

// Revising or dropping a proposed work item before the owner approves its checks (R-YHG0).
// The steward revises; the steward (with a reason) or the owner drops. Only the owner
// approves checks (R-T91M).

// Revision is what the steward changes in a proposed item; nil leaves a part as it is.
type Revision struct {
	Title, Goal, Checks *string
	Prereqs             *[]string // its prerequisites, all of them (prereq.go); an empty list removes them
}

// ReviseItem changes a proposed item's title, goal or checks, and records in its history
// what changed. Refused once the checks are approved, or for an item that isn't proposed.
func (h *Hub) ReviseItem(steward, id string, rev Revision) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	it, err := h.stewardsProposed(steward, id, "revised")
	if err != nil {
		return "", err
	}
	if rev.Title == nil && rev.Goal == nil && rev.Checks == nil && rev.Prereqs == nil {
		return "", refuse(400, "nothing to revise: give --title, --checks or --checks-file, --after, or the goal (as the argument, with --file, or on standard input)")
	}
	for name, v := range map[string]*string{"title": rev.Title, "goal": rev.Goal, "checks": rev.Checks} {
		if v != nil && strings.TrimSpace(*v) == "" {
			return "", refuse(400, "the new %s is empty; to drop the item, use imgr drop-item", name)
		}
	}
	var changed []string
	if rev.Prereqs != nil {
		was := strings.Join(it.Prereqs, ", ")
		ch, err := h.setPrereqs(it, *rev.Prereqs) // checked before anything changes; a refusal changes nothing
		if err != nil {
			return "", err
		}
		if ch {
			changed = append(changed, fmt.Sprintf("prerequisites (were %s; now %s)", orNone(was), orNone(strings.Join(it.Prereqs, ", "))))
		}
	}
	if rev.Title != nil && strings.TrimSpace(*rev.Title) != it.Title {
		changed = append(changed, fmt.Sprintf("title (was %q)", it.Title))
		it.Title = strings.TrimSpace(*rev.Title)
	}
	if rev.Goal != nil && *rev.Goal != it.Goal {
		changed = append(changed, "goal")
		it.Goal = *rev.Goal
	}
	if rev.Checks != nil && *rev.Checks != it.Checks {
		changed = append(changed, "acceptance checks")
		it.Checks = *rev.Checks
	}
	if len(changed) == 0 {
		return "", refuse(409, "%s already says that; nothing changed", it.ID)
	}
	what := joinAnd(changed)
	h.st.log(it.ID, "revised by the steward: changed the "+what)
	h.changed()
	return fmt.Sprintf("%s revised: changed the %s. It is still proposed; the owner approves its acceptance checks before work starts.", it.ID, what), nil
}

// DropItem ends a proposed item at the steward's request, with the reason in its history.
func (h *Hub) DropItem(steward, id, reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return "", refuse(400, "say why it is dropped")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	it, err := h.stewardsProposed(steward, id, "dropped")
	if err != nil {
		return "", err
	}
	h.dropItem(it, "dropped by the steward: "+reason)
	return fmt.Sprintf("%s dropped. No worker starts for it.", it.ID), nil
}

// stewardsProposed finds an item of the steward's own project that is still proposed.
// Callers hold h.mu.
func (h *Hub) stewardsProposed(steward, id, verb string) (*Item, error) {
	_, p, err := h.stewardCaller(steward)
	if err != nil {
		return nil, err
	}
	it := h.st.item(id)
	if it == nil {
		return nil, notFound("work item", id)
	}
	if it.Project != p.ID {
		return nil, refuse(403, "%s belongs to another project", it.ID)
	}
	if it.Status != StProposed || it.ApprovedAt != "" {
		if it.ApprovedAt != "" {
			return nil, refuse(409, "%s can't be %s: the owner has approved its acceptance checks (it is %s). Only a proposed item, not yet approved, can be", it.ID, verb, statusLabel(it.Status))
		}
		return nil, refuse(409, "%s can't be %s: it is %s, not proposed. Only a proposed item, not yet approved, can be", it.ID, verb, statusLabel(it.Status))
	}
	return it, nil
}

// dropItem ends a proposed item as dropped: no worker ever starts for it, and it can be
// archived like any ended item. Callers hold h.mu.
func (h *Hub) dropItem(it *Item, why string) {
	h.endItem(it, StDropped)
	h.st.log(it.ID, why)
	h.changed()
}

// joinAnd joins words as "a", "a and b", "a, b and c".
func joinAnd(ws []string) string {
	if len(ws) <= 1 {
		return strings.Join(ws, "")
	}
	return strings.Join(ws[:len(ws)-1], ", ") + " and " + ws[len(ws)-1]
}
