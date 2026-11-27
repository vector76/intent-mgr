---
id: I-F74Q
date: 2026-11-27
captured_from: session 620bdc15-f829-4767-978e-3bf8e16f82e0
author: Jamie
message_timestamps: [2026-11-27T19:22:57.575Z]
supersedes: []
tags: [architecture, api]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
Okay, I think I agree with what you said here, and we would move away from direct call of REST API from the client, and that a CLI thin client can do the translation between the agent and the OpenAPI REST API. And so, yeah, let's move forward with that plan. So we'll support the REST API from the hub side, and then CLI would be the mechanism by which the agent would interface with that.
