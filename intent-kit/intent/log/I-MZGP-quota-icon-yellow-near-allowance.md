---
id: I-MZGP
author: Jamie
date: 2026-11-29
captured_from: hub, chat with the steward of Intent Manager, message(s) M-327, M-329
message_timestamps: [2026-11-29T07:29:39Z, 2026-11-29T07:33:03Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
ok.  I'm thinking about another feature, and that is where the quota icon changes from green to yellow when the quota is nearly depleted.  Nearly depleted means that the weekly usage vs. allowance is within 2% (meaning 2% difference or less) or the 5-hour quota is within 8% (8% difference or less).  The icon would stay the same and just the background color would change when the quota is nearly depleted.  Does this make sense?

---

1. within 8 points of allowed pace, like weekly but a different number
2. yes, difference
3. yes, fable within 2% also triggers yellow background
4. when throttled, red is a good choice
5. tooltip unchanged, that level of detail is not really useful

<!-- Not intent: the steward's words that these words answer, quoted from the same chat. -->

> So yellow means the allowed pace minus the used share is 2 percentage points or less.
>
> For the 5-hour window, do you mean the same thing, used within 8 points of its allowed pace? Or within 8 points of being fully used up, i.e. 92% or more used?
>
> I take "2% difference" as points, e.g. 48% used against a 50% allowance. The other reading would be relative, 2% of the allowance. Is points what you mean?
>
> The dashboard also reports a Fable weekly window. Does the 2% weekly margin apply to it as well?
>
> Should that stay as it is, so the steps run green 🔋, then yellow 🔋, then orange 🪫? Or should throttled become red, so yellow and orange aren't too close to tell apart?
>
> Should the tooltip say which window is close, e.g. "weekly: within 2% of allowance"?
