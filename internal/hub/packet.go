package hub

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"intent-mgr/internal/cli"
)

// The escalation contract, as E-S6F4 recommended it (its parts marked new there are
// untested). Which escalation a choice gets depends on the choice (I-4XFH).
const escalationContract = `## When the work item leaves something open

You will meet choices the work item doesn't settle. For each one:

1. **Look first.** The answer may already be in this packet, or in the project's requirements and decisions. If it is, follow it; there is nothing to ask.
2. If it isn't settled anywhere, pick the kind of escalation:
   - **Blocking**: other people or programs will build on the choice (a file format, an interface, what an identifier looks like), or it removes or overwrites data someone may want. Judge it by what a change would cost once they have relied on it, not by how small the edit is today. Put it to the owner with ` + "`imgr ask`" + `, then stop; you will be started again with the answer. Don't make the choice yourself, and don't record it as provisional.
   - **Provisional**: the choice touches nothing outside this work item and is a small edit to change: a name, a default, a message. Decide, record it with ` + "`imgr propose-decision`" + `, and keep going. The owner confirms or overturns it later.
   - **FYI**: not a choice the owner needs to make, but worth having on record. Leave it with ` + "`imgr note`" + ` and keep going.

Phrase a question by what each answer would mean for the owner, not by the technology. Say what you recommend, and what you are doing in the meantime. Keep it to what the owner needs to choose: two or three options, a short paragraph each.

If part of the work doesn't depend on the answer, do that part first. After ` + "`imgr ask`" + `, send ` + "`imgr report --status blocked`" + ` saying what is done and what waits, then end your turn.

Don't run a new command that changes or deletes the project's real data in order to test it; test on a copy.`

const packetRules = `## Rules

- Run each hub command as its own shell call: not chained with ` + "`&&`" + ` or ` + "`;`" + `, not piped. You never need to ` + "`cd`" + ` first; ` + "`imgr`" + ` works from any directory.
- Before you change a file, reserve it with ` + "`imgr reserve`" + `. If it is held by someone else, leave it alone unless the work item says otherwise. Other workers may be changing other files in this same folder.
- Don't commit, push or switch branches; the owner lands the work.
- If you hand part of the work to a subagent, pass these rules and the escalation contract on to it.
- If a hub command is refused or fails, still try ` + "`imgr report --status blocked`" + `, saying what went wrong.
- When the work is finished, report it with ` + "`imgr report --status done`" + `: what you changed, in a sentence or two, and how you checked it against the acceptance checks.`

// maxRecordText is how much of the project's decisions a packet carries in full.
const maxRecordText = 30000

// Packet is the first turn a worker gets.
func Packet(p *Project, it *Item, workerName string) string {
	var b strings.Builder
	b.WriteString("<" + packetTag + ">\n")
	fmt.Fprintf(&b, "You are worker %s, started by the Intent Manager hub. Do the work item below in the current directory (%s), then stop.\n\n", workerName, p.Path)
	fmt.Fprintf(&b, "## Work item %s: %s\n\n%s\n\n", it.ID, it.Title, strings.TrimSpace(it.Goal))
	fmt.Fprintf(&b, "### Acceptance checks (approved by the owner)\n\n%s\n\n", strings.TrimSpace(orNone(it.Checks)))
	kit := hasKit(p.Path) || dirExists(filepath.Join(p.Path, "intent-kit", "plan"))
	if len(it.Cites) > 0 {
		b.WriteString("### Requirements it cites\n\n")
		for _, id := range it.Cites {
			text := requirementText(p.Path, id)
			if text == "" {
				text = id + ": not found in intent-kit/plan/requirements.md"
			}
			b.WriteString(text + "\n\n")
		}
	}
	b.WriteString("### Project record\n\n")
	if kit {
		b.WriteString("The project's vision is in `intent-kit/intent/vision.md`, its requirements in `intent-kit/plan/requirements.md`, " +
			"its decisions in `intent-kit/plan/decisions/` and its lessons in `intent-kit/plan/lessons/`. " +
			"Read the decisions and lessons that bear on your work before you change anything. " +
			"Don't edit the record yourself (the vision, requirements, decisions, lessons or intent log): propose changes through the hub.\n\n")
		b.WriteString(recordSection(p.Path, "decisions", "Decisions"))
	} else {
		b.WriteString("This project keeps no intent-kit record. Look at its README and docs for anything already decided.\n\n")
	}
	b.WriteString(escalationContract + "\n\n")
	b.WriteString(packetRules + "\n\n")
	b.WriteString("## Hub tools\n\nThe hub's command-line client is `imgr`; it is on the PATH. Its help text:\n\n```\n")
	b.WriteString(strings.TrimSpace(cli.AllHelp(true)))
	b.WriteString("\n```\n</" + packetTag + ">")
	return b.String()
}

// recordSection holds a folder of the record's entries in full, or lists them when too long.
func recordSection(root, folder, title string) string {
	dir := filepath.Join(root, "intent-kit", "plan", folder)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var names []string
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") && !strings.EqualFold(e.Name(), "README.md") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	var full strings.Builder
	for _, n := range names {
		data, err := os.ReadFile(filepath.Join(dir, n))
		if err == nil {
			fmt.Fprintf(&full, "#### intent-kit/plan/%s/%s\n\n%s\n\n", folder, n, strings.TrimSpace(string(data)))
		}
	}
	if full.Len() <= maxRecordText {
		return "### " + title + "\n\n" + full.String()
	}
	var list strings.Builder
	fmt.Fprintf(&list, "### %s\n\nToo many to include; read the ones that bear on your work:\n\n", title)
	for _, n := range names {
		fmt.Fprintf(&list, "- intent-kit/plan/%s/%s\n", folder, n)
	}
	return list.String() + "\n"
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
