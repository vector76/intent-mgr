---
id: I-PA82
author: Jamie
date: 2026-11-30
captured_from: hub, overturning decision PD-52 on work item W-5Z74
message_timestamps: [2026-11-30T12:42:34Z]
supersedes: []
tags: [overturn]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
All good except "Archive all ended" should not include hidden projects and the count should only be items shown.  This is a user convenience to not have to click the individual 'archive' buttons shown to clean up the current view and it should not be archiving items in hidden projects.  The user might use archived/not archived as a mechanism to keep things that still need additional human review for example, and it shouldn't be disrupted on a hidden project.

<!-- Not intent: the decision a worker made on the owner's behalf, which these words overturn. -->

> W-5Z74 (hiding projects, R-70NW): choices the work item left open.
>
> 1. **The "steward drop-down" is the "Other projects" line** at the top of the steward chat (links to the other projects' stewards; there is no select element). Hidden projects with nothing active are left out of it. With nothing chosen yet, the chat opens on the first shown project, not on a hidden one.
> 2. **What counts as active** for a hidden project: any work item that hasn't ended (proposed, waiting, running, held...), a done item waiting to be committed by hand, an ended item with a decision still to confirm or a question open, and a global audit queued or running. Those items stay on the work list and keep the project in the steward's list and the Project column count. A hidden project's ended global audits are left out of the list like its ended items.
> 3. **The command line follows the UI**: `imgr items` leaves out hidden projects' ended items, with a line saying how many; a steward's own list of its project is not filtered. `imgr project-settings NAME --visibility show|hide` (and the API's project settings, field `visibility`) changes the setting, as the Projects page does.
> 4. **"Archive all ended" still takes hidden projects' ended items too**, and its count includes them, since archiving is about the item, not the view; the "Show archived (N)" count counts only what would be listed.
> 5. **The row's control** is a show/hide select in a new "Shown" column that saves as soon as it is changed (a Save button without JavaScript).
