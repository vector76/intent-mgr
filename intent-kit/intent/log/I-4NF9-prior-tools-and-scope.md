---
id: I-4NF9
date: 2026-11-27
captured_from: docs/founding-design.md, Appendix A, message A5
author: Jamie
said: November 2026, in a claude.ai design conversation (no Claude Code transcript)
supersedes: []
tags: [founding, lineage, scope]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
Some of this is already covered.  My "raymond" project https://github.com/vector76/raymond invokes `claude -p` from a tool that manages prompts in a finite state machine of prompts.  I also have a quota-monitoring tool https://github.com/vector76/cc_usage_dashboard that polls the quota percentage as well as tracking token usage from scraping the sessions and it provides a function where a process can throttle itself if it runs ahead of pace (so a person using the same subscription doesn't get starved).  I also wrote my own beads server https://github.com/vector76/beads_server because I don't like how beads normally uses git as the backing, especially if a single project is spanning multiple machines.  In my view, beads should be a server like github or ADO and not data within the project because git is not built to work that way.

This tool is for me.  Maybe it would be a product but as with Jeffrey's Flywheel, I think it requires users to adopt (or already have) a very specific view on how agentic development should happen.  I am not interested in convincing, except perhaps by example.

I am willing to run in a linux container if necessary.  If the UI operates remotely into another server then this is okay.  I'm not fully up to speed on how Jeffrey's workflows expect to work but maybe this is already the pattern.  I have a cheap VPS but it is only for hosting low-CPU or static sites for showing to others, not for development.

I am thinking I would start fresh.  T3Code in particular has some history that I don't like and I would not want to fork it.  But I am not above stealing ideas from anywhere, regardless of where they might come from.

Claude only for now is okay because I only have a subscription to Claude.  It might not have OpenAI or Google backends but the architecture should allow expanding this in the future.  It would be premature to add them now.

I was thinking this is for all kinds of projects but if it helps to narrow scope I am open to that.

For now we can limit to one owner through the UI.  In the future there might be a connector to a slack chatroom or something that multiple people can be connected to.  Or DMs to individuals.

I would want to know, how bad is it to allow use of Claude Code outside the GUI.  If it breaks everything then it might be okay to limit the project work to the tool, or I guess the question would be would we need workarounds or degrade the behavior within the tool if external agents can contribute.  This gets back to my concept where a PR should really span intent, spec, and code, and submissions of pure code might be rejected if a project is using the intent discipline.  So that points to external development in Claude Code is not permitted.
