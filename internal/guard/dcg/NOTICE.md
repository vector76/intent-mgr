# DCG's rules

`packs.json` and `testdata/cases.json` are extracted from Jeffrey Emanuel's Destructive
Command Guard (<https://github.com/Dicklesworthstone/destructive_command_guard>) by the
scripts in `scripts/dcg/`. The Go code in `internal/guard` (not `internal/guard/rx`, a
general regular-expression engine) re-implements DCG's evaluation pipeline. All of these
are a derivative work of DCG and are under DCG's licence, **including its
OpenAI/Anthropic rider**, which is in `LICENSE` here and must travel with them
unmodified. The rest of this repository is not under that licence.

`docs/founding-design.md` says what the port covers and what it doesn't.
