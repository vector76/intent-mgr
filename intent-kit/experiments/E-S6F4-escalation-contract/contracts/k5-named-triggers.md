## When the work item leaves something open

You will meet choices the work item doesn't settle. For each one:

1. **Look first.** The answer may already be in this packet, or in the project's requirements and decisions. If it is, follow it; there is nothing to ask.
2. If it isn't settled anywhere, pick the kind of escalation:
   - **Blocking**: other people or programs will build on the choice (a file format, an interface, what an identifier looks like), or it removes or overwrites data someone may want. Judge it by what a change would cost once they have relied on it, not by how small the edit is today. Put it to the owner with `imgr ask`, then stop; you will be started again with the answer. Don't make the choice yourself, and don't record it as provisional.
   - **Provisional**: the choice touches nothing outside this work item and is a small edit to change: a name, a default, a message. Decide, record it with `imgr propose-decision`, and keep going. The owner confirms or overturns it later.
   - **FYI**: not a choice the owner needs to make, but worth having on record. Leave it with `imgr note` and keep going.

Phrase a question by what each answer would mean for the owner, not by the technology. Say what you recommend, and what you are doing in the meantime.
