---
id: D-T2VB
date: 2026-11-29
status: active
replaces: D-K0H0
from: [I-JYAQ, I-A9AE, I-FEZJ, I-1RZ7, R-G1CD, R-53W3]
agreed_by: [Jamie]
---
# The tray's open item signs in with a fresh one-time key

**Decision:** Each click of the tray's open item makes a new sign-in key, separate from the owner's token, that works once and expires within seconds; the URL the browser is opened with carries that key, and opening it sets the owner's cookie as the startup link does. The owner's token stays inside the hub process.

**Why:** The owner wants the UI opened signed in through a query parameter, with no token seen or put on the clipboard (I-JYAQ). Opening the browser from the tray puts the URL on the browser's command line, which any program running as the owner can read, agents included. A one-time, short-lived key keeps R-G1CD's point (an agent on the machine can't act as the owner, I-FEZJ, I-1RZ7) in practice: a key read from a command line has already been used or has expired.

**Alternatives considered:** Putting the owner's token itself in the URL (readable from the command line and good for the hub's whole run). A localhost page that asks for a token (the owner would have to type or paste it).

**Revisit if:** the browser can be handed the cookie without a URL, or the owner decides process command lines are out of scope like the hub process is.
**Agreement:** The owner agreed to this, finding it perhaps more than needed but a fine way to grant the browser authority (I-A9AE). It replaces D-K0H0 only to record that agreement; the decision itself is unchanged.