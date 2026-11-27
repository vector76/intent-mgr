---
id: I-43D4
date: 2026-11-27
captured_from: session 620bdc15-f829-4767-978e-3bf8e16f82e0
author: Jamie
message_timestamps: [2026-11-27T19:18:17.031Z]
supersedes: []
tags: [architecture, api]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
Another alternative besides MCP or CLI would be a REST API. And since the hub is already a web server and the client is going to be, or the user interface, I should say, is going to already perhaps have some combination of JavaScript together with REST API calls, that would also be an option. And the REST API can also have like a Swagger spec or some kind of open API metadata that describes the availability of the services. And this would also, well, provided that the agents are able to call REST APIs easily enough, you know, as a sort of semi-native capability. I think that would solve your shell escape quoting and metadata availability and documentation of, because that's the thing is, if you have let's say you have a markdown document that describes the API, well, the markdown document can get out of sync with the actual API, you know, the command line reference. And, you know, even though the tools are very good at using Bash and you can make the CLI sort of self-documenting, it still is an extra layer of synchronization between what the client thinks it can use versus what it actually can use. And it's, I guess, also since you're concerned about the, I guess, you know, another thing about the REST API is that it would allow, I'm not sure exactly what conditions, but it would allow invocation across a VM boundary, whereas a CLI wouldn't really work there. So I think maybe, so I guess maybe show me a table of pros and cons for MCP versus CLI versus REST API with a open API spec.
