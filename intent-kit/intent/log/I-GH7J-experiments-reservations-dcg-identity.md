---
id: I-GH7J
date: 2026-11-27
captured_from: session 620bdc15-f829-4767-978e-3bf8e16f82e0
author: Jamie
message_timestamps: [2026-11-27T19:45:16.600Z]
supersedes: []
tags: [experiments, coordination, safety, identity, sessions]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
I don't think we need an experiment for resuming parked sessions because we can just assume that it works just as well immediately and after a few days or after many days, provided the sessions are kept around long enough. I guess let's proceed with the capture from headless transcripts experiment. We can launch that in a sub session. The terminal escape hatch, I think we can defer for quite some time. I don't know exactly what that's useful for or when it would come to using that. And then usage from a VM, I think we can defer until the system is already up and working locally. File reservations, I'll go ahead and confirm. Let's make that advisory and operate through the cooperation of the agent and not through a mechanical mechanism like a hook or something. Let's, as far as destructive command guard, let's go ahead and take as much of Jeffrey's DCG as we can and re-implement it. I don't think I want to have a hybrid Rust and external, as far as dependencies. I think it's a lot nicer if we re-implement the whole thing and integrate it. Identity, name session forks of agents. How does identity work? That's something. Maybe let's start a sub session and elaborate that concept in that sub session, because there might be a lot of back and forth and different discussion about that. As far as retention sweep, whether it's really machine-wide, I think let's assume that this is the case. It's, I think, a current bug, and so even if it's, I don't think we need an experiment to settle this. We're just going to have retention set at the user level and not at the project level, and that's going to be the posture for this tool. So let's move forward based on that.
