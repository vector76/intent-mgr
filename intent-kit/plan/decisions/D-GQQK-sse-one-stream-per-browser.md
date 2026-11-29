---
id: D-GQQK
date: 2026-11-29
status: active
from: [I-5JSM, I-4R2J, I-8S19, R-SK68]
agreed_by: [Jamie]
---
# Live updates over server-sent events, one stream per browser

**Decision:** The UI gets live updates over a server-sent-event stream from the hub instead
of polling every two seconds. One tab in the browser holds the stream and passes what it
hears to the hub's other tabs in that browser, so the number of open tabs doesn't change the
number of connections. This replaces point 1 of D-PM95 (polling every two seconds); D-PM95's
other points stand. How an update is applied to the page (only the part it is about, never
a form being used, never moving focus) is separate from the transport and holds either way
(I-4R2J).

**Why:** The updates run one way, hub to browser, which is what server-sent events are for,
with reconnection handled by the browser (I-8S19). The earlier stream per tab stalled pages
because plain http://localhost uses HTTP/1.1, where a browser holds only about six
connections to one site across all its tabs; one stream per browser avoids that (believed,
not yet tested on this hub). The owner expects few tabs, and a held-open connection is
acceptable (I-5JSM, I-4R2J).

**Alternatives considered:** Web sockets (not counted against the HTTP/1.1 limit, but two-way
and more code on both ends, for traffic that is almost all one way); HTTPS on localhost for
HTTP/2 (needs a self-signed certificate the browser must trust); a stream per tab with a
warning past a few tabs (a hard ceiling of about five tabs); keeping the polling.

**Revisit if:** sharing one stream across tabs proves unreliable in the owner's browser, or a
test with a dozen tabs open shows pages still stalling.