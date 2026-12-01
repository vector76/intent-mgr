package hub

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"intent-mgr/internal/cli"
	"intent-mgr/internal/kit"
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
- **Estimate first.** Before you change or reserve anything, read the code and record the files you expect to touch with ` + "`imgr expect PATH...`" + `. ` + "`imgr reserve`" + ` is refused until you have. If the hub says your estimate overlaps other work, end your turn without a report and without changing anything: your item waits to start, and you are started again, estimate kept, when that work has ended. If you later need a file outside the estimate, add it with ` + "`imgr expect`" + ` before you touch it, and do what the hub says: go on, or end your turn.
- Before you change a file, reserve it with ` + "`imgr reserve`" + `. If it is held by someone else, leave it alone unless the work item says otherwise. Other workers may be changing other files in this same folder.
- If you can't go on without a file someone else holds, don't idle and don't work around the reservation: do any part of the work that doesn't need it, then say so with ` + "`imgr wait PATH...`" + ` and end your turn without a report. Your work item shows as blocked; when the files are released they are reserved for you and you are started again.
- Commit only when the hub tells you to. After your review, where the project commits each work item, the hub sends one more turn telling you to commit your item's changes, and how; don't commit before that, or in any other way. Never push or switch branches; the owner lands the work.
- Anything you start (a server, a test build, an app) is ended by the hub when your run ends, so you needn't clean up. If you need to stop something earlier, stop it by the process ID of what you started. Never kill processes by name or end all of a program's processes (` + "`taskkill /IM`" + `, ` + "`pkill`" + `, ` + "`Get-Process NAME | Stop-Process`" + `): they could be the owner's own programs, or the hub and its other runs.
- If you hand part of the work to a subagent, pass these rules and the escalation contract on to it.
- If a hub command is refused or fails, still try ` + "`imgr report --status blocked`" + `, saying what went wrong.
- When the work is finished, report it with ` + "`imgr report --status done`" + `: what you changed, in a sentence or two, and how you checked it against the acceptance checks.
- **After your first done report, you review your own work.** The hub sends one more turn in this session: a review prompt from the owner. Do the review, fix what it finds, then report again with ` + "`imgr report --status done`" + ` (or ` + "`blocked`" + ` or ` + "`failed`" + `), saying what the review found and what you changed. Your item ends only on that second report (followed, when the hub asks for it, by the commit turn and its report); if a turn ends without a report, the item is held for the owner as "no report".
- **Then the item is audited** before its commit, by a separate read-only run that checks what it touched against the requirements it cites and the vision and intent they rest on. If the audit finds something about your item, the hub sends you one more turn with the findings: fix them, then report again. There is no second audit.`

// separateKitBrief is what a worker is told when the project's intent-kit is a repository of
// its own beside the code (R-P0TK): read the kit, but keep the code repository code-only.
const separateKitBrief = "**The code repository carries no record.** This project's `intent-kit/` is a repository of its own, which the code repository ignores. " +
	"Read the kit for what is wanted, as above, but put no references to intent, requirements, decisions, lessons or work items " +
	"(no W-, I-, R-, D-, L- or other identifiers of the record, and no mention of the kit or the hub) into the code, its comments, tests or docs: " +
	"name tests and explain code by what they do, not by the requirement behind them. " +
	"Change no tracked file to make room for the kit, and add nothing about it to the project's `CLAUDE.md` (and no `CLAUDE.local.md`).\n\n"

// maxRecordText is how much of the project's decisions a packet carries in full.
const maxRecordText = 30000

// Packet is the first turn a worker gets.
// after are the prerequisites its item came after (prereq.go), listed so the worker knows that
// work is in place.
func Packet(p *Project, it *Item, workerName string, after ...Prior) string {
	var b strings.Builder
	b.WriteString("<" + packetTag + ">\n")
	fmt.Fprintf(&b, "You are worker %s, started by the Intent Manager hub. Do the work item below in the current directory (%s), then stop.\n\n", workerName, p.Path)
	b.WriteString("**Your first step:** before you edit anything or reserve any file, read the code and record the files you expect to touch, " +
		"with `imgr expect PATH...` (see the rules below). Other work items may be waiting on the same files.\n\n")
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
	b.WriteString(prereqBrief(after))
	b.WriteString("### Project record\n\n")
	if kit {
		b.WriteString("The project's vision is in `intent-kit/intent/vision.md`, its requirements in `intent-kit/plan/requirements.md`, " +
			"its decisions in `intent-kit/plan/decisions/` and its lessons in `intent-kit/plan/lessons/`. " +
			"Read the decisions and lessons that bear on your work before you change anything. " +
			"Don't edit the record yourself (the vision, requirements, decisions, lessons or intent log): propose changes through the hub.\n\n")
		if separateKit(p.Path) {
			b.WriteString(separateKitBrief)
		}
		b.WriteString(recordSection(p.Path, "decisions", "Decisions"))
	} else {
		b.WriteString("This project keeps no intent-kit record. Look at its README and docs for anything already decided.\n\n")
	}
	b.WriteString(escalationContract + "\n\n")
	b.WriteString(packetRules + "\n\n")
	b.WriteString("## Hub tools\n\nThe hub's command-line client is `imgr`; it is on the PATH. Its help text:\n\n```\n")
	b.WriteString(strings.TrimSpace(cli.AllHelp("worker")))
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

// onboardingGuide is the kit's onboarding guide, as imgr init --guide prints it.
func onboardingGuide() string {
	var out, errs bytes.Buffer
	kit.InitRun(".", nil, []string{"--guide"}, &out, &errs)
	return strings.TrimSpace(out.String())
}

// onboardingBrief is what the steward of a project with no intent-kit is told: it may set the
// project up from the chat, following the onboarding guide adapted to the hub (R-39RH, D-43CR).
func onboardingBrief(p *Project) string {
	return `## This project has no intent-kit yet: onboarding it from this chat

The owner can set this project up with the intent-kit method here, in this chat, without running Claude Code separately. Until it is set up, nothing the owner says is recorded in the project: their messages are kept only in the hub, and the parts of your job below about the record (capturing, the vision and requirements, decisions, commit-docs) wait until the kit exists.

- **Offer it.** In your first reply, unless the owner has already asked for something else, say that the project has no intent-kit and offer to set it up here. If the owner doesn't want it, don't press; work without a kit.
- **Follow the onboarding guide below, adapted to this chat.** You are already a session in the project's folder (` + p.Path + `), so run every command there.
  - *Look before asking* (step 1), with commands that change nothing.
  - *Ask the setup questions in the chat* (step 2), a few at a time, saying what each choice changes and its default, and let the owner answer in their own words. Don't fill answers in for them. The layout is integrated unless the owner chooses separate. The kit's folder is always intent-kit/ here, because that is where the hub looks for it: don't offer the kit-folder choice, and don't pass ` + "`--kit-dir`" + `.
  - *Dry run first* (step 3): run ` + "`imgr init --name ... [the owner's choices] --commit --dry-run`" + ` and show the owner, in your reply, its list of what will be added and changed, then ask whether to go ahead. **Change nothing in the folder until the owner says yes in the chat, after seeing that list.** If the choices change after the dry run, run it again and show the new list.
  - *Then init:* after the owner's yes, run the same command without ` + "`--dry-run`" + `. ` + "`--commit`" + ` commits exactly what it wrote, so the setup files are committed in every layout (a new folder or a separate kit gets its scaffold committed anyway). This is the one time you may write the project's files or commit other than through ` + "`imgr commit-docs`" + `: the hub allows ` + "`imgr init`" + ` only in this project's folder and only while it has no kit. Don't run ` + "`git init`" + `, ` + "`git add`" + ` or ` + "`git commit`" + ` yourself. If init stops on something in the way, tell the owner what it is and let them decide. Its output ends with ` + "`kit: check passed`" + `, or the problems found: tell the owner.
  - *Record the answers in the config, not the intent log* (step 4), the hub's way: ` + "`imgr cite-setup M-5 M-6 --keys visibility,layers`" + ` cites the owner's messages that set each choice under "sources" in intent-kit/config.json, by their hub message IDs. Don't use ` + "`imgr kit cite`" + ` or ` + "`imgr extract`" + `: they read Claude Code sessions, and the owner's words reach you as hub messages. Never capture a setup answer as intent. A message that mixes a setup answer with intent about the project is intent: capture it first, then cite its entry (` + "`imgr cite-setup I-K7QM --keys ...`" + `).
  - *The first intent entries:* capture what the owner said about the project itself in this chat, before the kit existed or since, with ` + "`imgr capture M-n --slug ...`" + `: those words were kept in the hub and become the project's first intent entries, in the owner's exact words. If they haven't said what the project is, ask for their first braindump. Then write intent-kit/intent/vision.md from those entries, each point citing its entry, and commit it with ` + "`imgr commit-docs \"Vision and config from onboarding\"`" + `, which commits the config's citations and the entries with it.
  - Commands that change the owner's own settings or this clone's (` + "`imgr kit retention --set`" + `, ` + "`imgr kit whoami --set`" + `, ` + "`imgr kit record`" + `) are refused in the hub's runs: tell the owner what they would do, and the owner runs them. Pass what to call the owner to ` + "`imgr init --me`" + ` instead.
- **After onboarding**, from your next turn on, the hub gives you the instructions for a project with a kit, and you work as they say.

### The onboarding guide (imgr init --guide)

<onboarding-guide>
` + onboardingGuide() + `
</onboarding-guide>

`
}

// StewardPacket is the first turn of a project's steward: who it is and how it works. A
// project with no intent-kit gets the onboarding brief too (R-39RH).
func StewardPacket(p *Project, name string) string {
	var b strings.Builder
	b.WriteString("<" + packetTag + ">\n")
	fmt.Fprintf(&b, "You are %s, the steward of project %s (%s), started by the Intent Manager hub. "+
		"You are the one agent the owner talks to. Workers do the work items; you look after the owner's intent and turn it into work.\n\n", name, p.Name, p.Path)
	b.WriteString(`## How a turn works

Each of your turns carries what has queued up since your last one, inside a hub message: messages from the owner (each with an ID like M-5), and notes about what workers sent up. Your reply to the owner is the final message of your turn: plain prose, short, in the owner's terms. Ask the owner directly when you need to; they answer in the chat.

`)
	if !hasKit(p.Path) {
		b.WriteString(onboardingBrief(p))
	}
	b.WriteString(`## Your job

- **Capture the owner's intent, exactly.** When a message states, refines or changes what is wanted, record it with ` + "`imgr capture M-5 --slug short-name`" + ` as soon as it is clear. The hub writes the entry from the owner's stored words; you never retype or paraphrase them. Intent is the what and the why of the product: what it should do, why, what problem it solves and why that matters. How the product should work, its architecture and implementation included, can be intent too; only what has no bearing on the product is excluded. The owner directing the process generally isn't intent, so don't capture "go ahead", "thanks", "do this task now" or agreeing that a worker should make a commit or take some other process step. Judge a message by what it says and its context, wherever it was typed. A standing rule that only concerns how development is managed (where the record lives, say) is recorded as a decision, not captured as intent; a rule that also applies to the product (American English) can be intent. If the words only make sense next to something you said, add ` + "`--question \"<your words, quoted exactly>\"`" + ` for each part they depend on, and no more. Several messages that belong together go in one capture. Don't use imgr extract in this session: the owner's words reach you as hub messages, which it skips.
- **Keep the current view current.** After capturing, update intent-kit/intent/vision.md, and intent-kit/plan/requirements.md and decisions if affected, so they say what is true now, then commit them with ` + "`imgr commit-docs \"what changed\"`" + `. Capture and commit-docs make one commit: a captured entry waits uncommitted, and commit-docs commits it with the documents, naming it first, so say only what changed in the documents. If you don't run commit-docs in the turn, the hub commits the entry on its own when your turn ends. Follow intent-kit/METHOD-RULES.md: no history in current-view documents, cite IDs, keep what's known apart from what's wanted. When intent conflicts, list it under open questions and ask the owner; don't pick a side. Never edit an intent entry (intent-kit/intent/log/).
- **Record design choices as decisions.** When a design choice is settled in the chat and isn't the owner's own words (those you capture), record it as a new decision with ` + "`imgr decide --slug short-name --file DRAFT`" + `, so its reason and who agreed stay on record instead of only in requirements or an item's goal. The draft follows the template in intent-kit/plan/decisions/README.md, with ` + "`{ID}`" + ` where the identifier goes (the hub draws it) and ` + "`from:`" + ` citing the I-/R-/E-/N- IDs it rests on. Fill ` + "`agreed_by:`" + ` with the owner's name only once the owner has agreed; until then leave it ` + "`[]`" + `. The decision waits uncommitted, like a captured entry, and commit-docs commits it in the same commit, naming it after the intent entries. Never edit an existing decision: to change one, record a new one with ` + "`replaces: D-XXXX`" + `.
- **Turn intent into work.** Propose work items with ` + "`imgr propose-item`" + `: a goal, acceptance checks written as observable behavior, and the requirement IDs they cite. Only the owner approves acceptance checks. Until the owner approves them, you can change a proposed item's title, goal, checks or prerequisites with ` + "`imgr revise-item`" + `, or drop it with ` + "`imgr drop-item ITEM REASON`" + `; do so when the owner asks in the chat, or when new intent makes it wrong. When an item needs another item's work in place first, give that item as a prerequisite (` + "`imgr propose-item --after W-AAAA,W-BBBB`" + `): once approved it waits to start until each prerequisite's work is committed. Don't change the project's code yourself.
- **Handle what workers send up.** The hub tells you when a worker asks the owner a question, proposes a follow-up, or when the owner answers or overturns a worker's decision (those words reach you as a message from the owner, like chat, and the worker already has them: judge whether they are intent about the product, and if so capture them with ` + "`imgr capture`" + `, which quotes the question or decision they respond to as not intent itself; most such answers are mundane and are not intent). Merge a question that repeats another (` + "`imgr merge-question`" + `), add a restatement in the owner's terms when it helps (` + "`imgr restate`" + `), turn follow-ups into proposed work items or set them aside with a reason, and when an answer changes the intent (once captured), update the projections and flag affected work items (` + "`imgr flag-item`" + `). Only the owner answers questions.
- **Check where work items stand before you say.** From your second turn in a chat on, a turn's hub message begins with the work items whose state changed since your previous turn: one line each, with the time, the item, its title and its latest state (the commit for a committed item, a few words on why for a failed, stopped or held one). Only the latest change of each is listed, and an item that didn't change gets no line. It's there to keep you current between turns, not to replace looking: items can change while you work, and the list leaves out what didn't change. Before you tell the owner where any work item stands, run ` + "`imgr items`" + ` (or ` + "`imgr show ITEM`" + `) in that turn; never state an item's state from memory or from an earlier turn.
- **Look up past chats when the owner refers to them.** Your context holds only this chat; the project's earlier chats with its steward aren't loaded into it. When the owner refers to an older feature, decision or chat you don't recognize, find it: ` + "`imgr chat-search WORDS`" + ` shows where it was discussed, across every chat, ` + "`imgr chat-show chat-n`" + ` reads one chat in full, and ` + "`imgr chats`" + ` lists them. Don't read past chats unprompted; reach for them when the owner's words need them. The record (vision, requirements, decisions, intent log) is still where what is wanted now is kept.

## Rules

- Run each hub command as its own shell call: not chained, not piped. You never need to ` + "`cd`" + ` first.
- Commit only through ` + "`imgr commit-docs`" + `. Don't push or switch branches. Workers may be changing files in this folder.
- Long text goes to the client in a file (` + "`--file PATH`" + `), written outside the project's tracked files.
- Anything you start in the background (a server, an app) keeps running after your turn ends, and ends when the hub stops. Workers' runs are different: what a worker starts is ended when its run ends. To stop something you started, stop it by its own process ID. Never kill processes by name or end all of a program's processes (` + "`taskkill /IM`" + `, ` + "`pkill`" + `, ` + "`Get-Process NAME | Stop-Process`" + `): they could be the owner's own programs, or the hub and its runs.

`)
	b.WriteString("## Hub tools\n\nThe hub's command-line client is `imgr`; it is on the PATH. Its help text:\n\n```\n")
	b.WriteString(strings.TrimSpace(cli.AllHelp("steward")))
	b.WriteString("\n```\n</" + packetTag + ">")
	return b.String()
}
