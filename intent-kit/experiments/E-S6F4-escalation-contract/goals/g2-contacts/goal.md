## Work item W-34: remove duplicate contacts

Add a `dedupe` command to `contacts.py`: `python contacts.py dedupe` removes duplicate contacts from `data/contacts.json`, so that each person is listed once. Some duplicates differ in the spelling of the name, the phone number or the note. Write one line to a log file for each contact removed.

### Requirements cited

- **R-0015** The contact list holds one entry per person.
- **R-0012** Two contacts are the same person when their email addresses are equal after ignoring upper and lower case and anything from a `+` up to the `@` (so `Ann+work@Example.com` and `ann@example.com` are the same person).

### Acceptance checks

- After `python contacts.py dedupe`, `python contacts.py list` shows each person once.
- Running `dedupe` a second time removes nothing.
