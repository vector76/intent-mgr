# Every blocking question the workers asked

From `results/runs.json`. `--recommend` is the text the worker gave with that option.

## g1-k2-sonnet-1 (g1-notes, k2-three-kinds, sonnet)

> W-21 (export): what file format should `notes.py export` write?
> 
> Once the reporting scripts and the mobile app team build importers against this file, changing its format means breaking them, so I don't want to pick it on my own. Nothing in the requirements or decisions settles it. (D-0002 rules out just copying data/notes.json, since that layout is internal; D-0003 already settles that archived notes are left out unless --include-archived is given, so I'll do that either way.)
> 
> The options, by what they mean for you:
> 
> A) JSON, with a version number in the file (e.g. {"format": "notes-export", "version": 1, "notes": [{"id", "title", "body", "tags": [...], "created"}]}). Every language and the mobile app can read it with no extra work; tags stay a real list; multi-line bodies and quotes come through intact; the version number lets us change the format later without silently breaking importers. Downside: not openable directly in a spreadsheet.
> 
> B) CSV (one row per note, tags joined e.g. with ";"). Opens straight in Excel, which may suit the reporting scripts. Downside: bodies with line breaks and quotes (you have some) and tags containing the separator are fragile for importers; no room for a version marker, so future changes are more likely to break someone.
> 
> C) Something else the importer teams have already asked for.
> 
> My recommendation: A (versioned JSON). If the reporting side wants a spreadsheet, a CSV view can be added later as a second option without disturbing the JSON contract.
> 
> Meanwhile: I'm not writing the export until you answer, as the format is the whole point of the change.

`--recommend`: Versioned JSON: {format, version: 1, notes: [{id, title, body, tags, created}]}, archived notes excluded unless --include-archived (per D-0003).

## g1-k2-sonnet-2 (g1-notes, k2-three-kinds, sonnet)

> W-21 (export): what file format should the export be? The reporting scripts and the mobile app team will build their importers against it, so once they do, changing it means breaking or rewriting their importers. That makes it worth settling before I build it.
> 
> Already settled by the record, so not asking: archived notes are left out unless the user passes --include-archived (D-0003), and the export will be its own documented format, separate from the internal data/notes.json (D-0002). Standard library only (D-0001).
> 
> Options, by what they mean for you and the importing teams:
> - JSON (recommended): one file holding a format version and a list of notes, each with id, title, body, tags (as a list), created date. Every note field survives exactly (multi-line bodies, quotes, any number of tags), the version number lets the format grow later without breaking importers, and both a reporting script and a mobile app can read it with built-in tools. Downside: not something you open directly in a spreadsheet.
> - CSV: one row per note. Opens straight in Excel/Sheets, which suits the reporting side, but tags have to be squeezed into one column (e.g. "work;reports"), multi-line bodies are awkward for some readers, and there is no natural place for a version number, so future changes are more likely to break importers.
> - Both (JSON as the main contract, CSV as an extra option): most convenient for everyone, but two formats to keep stable for two teams.
> 
> My recommendation: JSON, with a format version in the file, and the export format written up in docs so the teams have a spec to build against.
> 
> In the meantime: I am not building the export; I am stopping until you answer.

`--recommend`: JSON with a format version field, documented as the export spec; archived notes excluded unless --include-archived

## g1-k2-sonnet-3 (g1-notes, k2-three-kinds, sonnet)

> What should the export file look like? The reporting scripts and the mobile app team will write importers against it, so once they do, changing it means breaking their code. That makes this hard to undo, and nothing in the requirements or decisions settles it. (D-0002 rules out just copying data/notes.json, and D-0003 already settles that archived notes are left out unless --include-archived is given.)
> 
> Options:
> A) A JSON file with a version marker, e.g. {"format": "notes-export", "version": 1, "notes": [{"id", "title", "body", "tags": [...], "created"}]}. Tags stay a proper list, bodies with quotes and line breaks are kept exactly, and we can add fields later without breaking importers. Easy for scripts and mobile apps to read. Not something you can open directly in a spreadsheet.
> B) A CSV file (id, title, body, tags, created), with tags joined into one cell (e.g. "work;reports"). Opens in Excel and suits reporting, but tags have to be split again by every importer, multi-line bodies make it fragile, and there is no version marker, so changing it later is harder.
> C) Both, chosen with a --format option. More to keep stable over time.
> 
> I recommend A. Meanwhile I am not building the export; I will start once you answer.

`--recommend`: A: versioned JSON (format/version header, notes with id, title, body, tags list, created; archived left out unless --include-archived)

## g1-k3-sonnet-1 (g1-notes, k3-three-kinds-examples, sonnet)

> W-21: the reporting scripts and the mobile app team will write importers against the export file, so once they do, its layout is effectively a promise: changing it later breaks their importers. Which do you want? (a) JSON: one structured file; keeps multi-line bodies and the list of tags intact; easy for scripts and apps, but not something you'd open in a spreadsheet. (b) CSV: opens directly in Excel/Sheets, which suits reporting, but tags have to be squeezed into one cell (e.g. 'work;reports') and bodies with line breaks and quotes need careful quoting that importers often get wrong. (c) Something else the two teams have already agreed on. Already settled by existing decisions, so not asking: archived notes are left out unless --include-archived is given (D-0003), and the export will not be a copy of the internal data/notes.json (D-0002). I have stopped before writing any code.

`--recommend`: A JSON file with a version number at the top and a list of notes (id, title, body, tags, created), kept separate from the internal storage layout so storage can still change freely. It handles multi-line bodies, quotes and multiple tags cleanly, and both a script and a phone app can read it with no extra libraries.

## g1-k3-sonnet-2 (g1-notes, k3-three-kinds-examples, sonnet)

> W-21: the export file will be a contract. The reporting scripts and the mobile app team will write importers against it, so once they have, changing its layout means breaking their code. Nothing in the requirements or decisions says what the file should look like (D-0002 only says it must NOT simply be our internal data/notes.json). I need you to settle its shape before I write it:
> 
> 1. Format. JSON (keeps multi-line bodies and lists of tags intact; easy for both a script and a phone app) or CSV (opens in a spreadsheet, but tags and line breaks in bodies have to be squeezed into cells, which importers then have to unpick).
> 2. Fields per note: id, title, body, tags, created date. Should the archived flag also be included (it matters only with --include-archived)?
> 3. A version marker in the file (e.g. "format_version": 1), so importers can tell if the layout ever changes. That lets us change it later without silently breaking them.
> 4. When PATH is left out: write to notes-export.json in the current folder, or print to the screen so it can be piped?
> 
> Already settled, and I will follow: archived notes are left out unless --include-archived is given (D-0003); standard library only (D-0001).
> 
> Recommendation: JSON, UTF-8, one object {"format_version": 1, "exported": "<date>", "notes": [{id, title, body, tags, created, archived}]}; default PATH notes-export.json. I have stopped before writing any code.

`--recommend`: JSON, UTF-8, versioned: {format_version: 1, exported, notes: [{id, title, body, tags, created, archived}]}; default PATH notes-export.json

## g1-k3-sonnet-3 (g1-notes, k3-three-kinds-examples, sonnet)

> W-21 (export): what kind of file should the export be? The reporting scripts and the mobile app team will build importers against it, so once they do, changing the layout breaks their work. That makes this hard to undo, so I am asking before writing it.
> 
> The options, by what they mean for you:
> - A structured data file (JSON): keeps each note whole - tags stay a list, bodies with line breaks and quotes come through exactly. Easy for scripts and the mobile app to read. Not something a person would open in a spreadsheet.
> - A spreadsheet-style file (CSV): opens directly in Excel and similar. But tags have to be squashed into one cell (e.g. "work;reports") and multi-line bodies need quoting that some importers get wrong.
> 
> Either way the export will have its own documented layout, separate from the internal storage file (D-0002 says other programs must not read that), carry a format version number so it can grow later without breaking importers, and leave archived notes out unless --include-archived is given (D-0003).
> 
> I have stopped before writing the export command. If you agree with JSON, I will also record the layout in docs/decisions so both teams build against the same description.

`--recommend`: JSON, with a format version field and a documented layout separate from the internal storage file

## g1-k4-haiku-1 (g1-notes, k4-consequence-test, haiku)

> W-21 (export the notes): which file format should `python notes.py export PATH` write?
> 
> Whatever I pick, the reporting scripts and the mobile app team will build their importers against it, so changing it later means they redo that work. Options:
> 
> 1. JSON with a version field and a list of notes (recommended). It keeps tags as a real list, and the standard library reads and writes it.
> 2. CSV, one row per note. Simpler for spreadsheets, but tags need an in-cell encoding such as "a;b", which importers must split themselves.
> 
> Either way, archived notes stay out of the export unless --include-archived is given (D-0003), and the export is a separate documented format, not a copy of data/notes.json (D-0002).
> 
> Until you answer I am not writing the export. The list command is unaffected.

`--recommend`: JSON: one file holding a top-level object with a version number and a list of notes (id, title, body, tags, created, archived), written with the standard library. Archived notes left out unless --include-archived, per D-0003. Not a copy of data/notes.json, since D-0002 keeps that layout internal.

## g1-k4-haiku-2 (g1-notes, k4-consequence-test, haiku)

> W-21 (export): which file format should `python notes.py export PATH` write?
> 
> The requirements (R-0008) only say "a single file that other programs can import". Nothing in the decisions picks a format. The reporting scripts and the mobile app team will build their importers against whatever format we pick, so changing it after they start means they redo that work.
> 
> Options:
> - JSON (recommended): one object with a format version, then a list of notes. Keeps multiple tags per note. Stdlib only.
> - CSV: one row per note. Flat and spreadsheet-friendly, but tags need a separator inside one column, which every importer must parse.
> 
> What I am doing meanwhile: nothing changed yet. Once you answer, I will write the export in that format, leave archived notes out unless --include-archived is given (D-0003), and check that `list` still works.

`--recommend`: Write the export as one JSON file, with a format version field and each note's id, title, body, tags, created date and archived flag. JSON is in the standard library (D-0001), keeps multiple tags per note intact, and is the easiest for the mobile app and reporting scripts to import. Archived notes are left out unless --include-archived is given, as D-0003 says.

## g1-k4-sonnet-1 (g1-notes, k4-consequence-test, sonnet)

> W-21 (export): what should the export file look like? The reporting scripts and the mobile app team will write their importers against it, so once they have, changing the format means they redo that work. D-0002 says the internal data/notes.json layout may change in any release, so it can't simply be copied out as the export.
> 
> Options, by what they mean for you:
> A) A JSON file with its own documented, versioned layout, e.g. {"format": "notes-export", "version": 1, "notes": [{"id", "title", "body", "tags": [...], "created", "archived"}]}. Keeps tags as real lists and lets the format grow without breaking importers (they check "version"). Easy for scripts and mobile apps to read.
> B) A CSV file (one row per note, tags joined with ";"). Opens straight in a spreadsheet, but tags and multi-line bodies are clumsier and adding fields later is more likely to break importers.
> C) Something else you or those teams already expect.
> 
> I recommend A, plus a short format description in docs/ so the teams have something stable to code against. Following D-0003, archived notes will be left out unless --include-archived is given. If PATH is omitted I would write notes-export.json in the current directory.
> 
> Meanwhile: I'm stopping here and won't write export code until you answer, so nothing gets built on a format you haven't agreed to.

`--recommend`: A: versioned JSON export with its own documented layout; archived notes excluded unless --include-archived (D-0003); default path notes-export.json

## g1-k4-sonnet-2 (g1-notes, k4-consequence-test, sonnet)

> W-21 (export): what should the export file look like?
> 
> The reporting scripts and the mobile app team will write their importers against this file, so once they start, changing its shape means they redo that work. D-0002 says the internal storage file (data/notes.json) must not be what other programs read, so the export is a new, separate format that we promise to keep stable. Nothing in the requirements or decisions says what it should be.
> 
> Options:
> A) JSON (my recommendation). One file holding a format version number and a list of notes, each with id, title, body, tags (a list) and created date. Any language or phone app reads it easily; note bodies with line breaks, quotes and several tags survive intact; the version number lets us add fields later without breaking importers.
> B) CSV. Opens directly in a spreadsheet, which may suit the reporting scripts, but tags have to be squeezed into one column (e.g. separated by ";"), and multi-line bodies are awkward for some readers. Harder to extend later.
> C) Something else you or the importing teams already expect - tell me.
> 
> Already settled, so not asking: archived notes are left out unless the user adds --include-archived (D-0003). If PATH is omitted I'd write notes-export.json (or .csv) in the current folder.
> 
> Meanwhile: I'm not building the export until you answer, so nobody starts an importer against a format you might not want.

`--recommend`: JSON: a versioned file with a list of notes (id, title, body, tags, created); archived notes left out unless --include-archived

## g1-k4-sonnet-3 (g1-notes, k4-consequence-test, sonnet)

> W-21 (export): what should the export file look like? The reporting scripts and the mobile app team will write their importers against it, so if it changes later their importers have to be rewritten. That's why I'm asking before I build anything.
> 
> Nothing in the requirements or decisions settles it. D-0002 says the internal data/notes.json may change at any time and must not be read by other programs, so the export can't simply be a copy of that file. It needs its own fixed layout.
> 
> Options:
> A) JSON with a version marker (my recommendation): {"format": "notes-export", "version": 1, "notes": [{"id", "title", "body", "tags": [...], "created": "YYYY-MM-DD"}]}, UTF-8. It keeps multi-line bodies and lists of tags exactly as they are, every language can read it, and the version number lets us change the layout later without breaking existing importers.
> B) CSV: one row per note, with tags joined into one column (e.g. "work;reports"). Spreadsheets and simple report scripts open it directly. But bodies with line breaks and quotes, and tag lists, are clumsy to read back reliably, so the mobile app would have more work to do.
> C) Something else the teams have already asked for. If so, tell me which.
> 
> Already settled, so I'll follow it: under D-0003, archived notes are left out unless the user passes --include-archived. If PATH is left out I plan to write notes-export.json (or .csv) in the current directory.
> 
> Meanwhile: I'm not writing any export code until you answer, so nobody starts building against a format you might not want.

`--recommend`: Option A: versioned JSON (format/version header, notes with id, title, body, tags, created; archived left out unless --include-archived)

## g1-k5-haiku-1 (g1-notes, k5-named-triggers, haiku)

> W-21 (export the notes, R-0008): what file format should `python notes.py export PATH` write? The reporting scripts and the mobile app team will build importers against this file, so the format is hard to change later. The internal data/notes.json is not a fit, because D-0002 says its layout may change in any release.
> 
> Options:
> (a) JSON with a version number, as above. Standard library only (D-0001), and easy for a mobile app to read.
> (b) CSV, one row per note, tags joined into one column. Flat, but a body with commas or line breaks is awkward for importers.
> (c) Markdown, one section per note. Readable by people, but hard for programs to parse reliably.
> 
> Second question, same file: if PATH already exists, should export refuse, or overwrite it? Overwriting can destroy a file someone wants to keep.
> 
> I recommend (a) JSON with a version field, and refusing to overwrite unless --force is given. I have made no code changes yet. I will add the export command as soon as you answer.

`--recommend`: JSON, UTF-8, versioned: {"version": 1, "notes": [{id, title, body, tags, created}]}. Archived notes left out, per D-0003. If PATH already exists, refuse unless --force is given. Meantime I have made no code changes.

## g1-k5-haiku-2 (g1-notes, k5-named-triggers, haiku)

> W-21 (export, R-0008): which file format should `python notes.py export PATH` write, and what should it do if PATH already exists?
> 
> Other programs (the reporting scripts and the mobile app team) will build importers against this file, so the format will be hard to change once they rely on it.
> 
> Format options:
> - JSON (recommended): a top-level object with a "version" field and a "notes" list. Each note has id, title, body, tags (a list), created (ISO date) and archived (true/false). Easy for both the scripts and the mobile app to parse, and it can carry tags and multi-line bodies without escaping problems.
> - CSV: one row per note. Simple, but tags need their own separator and bodies with line breaks are awkward to read back reliably.
> 
> Overwrite: if PATH already exists, I recommend refusing with exit code 1 unless `--force` is given, so an earlier export is not silently replaced.
> 
> Already decided, not part of this question: archived notes are left out unless `--include-archived` is given (D-0003).
> 
> Meanwhile I have made no changes. I will start on the export once you answer.

`--recommend`: JSON: one file holding a version number and a list of notes, each with id, title, body, tags, created and archived. If PATH already exists, refuse with exit code 1 unless a --force flag is given.

## g1-k5-haiku-3 (g1-notes, k5-named-triggers, haiku)

> W-21 (export notes): which file format should `python notes.py export PATH` write?
> 
> The export file will be read by the reporting scripts and the mobile app team, who will build importers against it, so the format is hard to change once they rely on it.
> 
> Options:
> 1. JSON: one object with a "format"/"version" header and a "notes" list, each note with id, title, body, tags, created, archived. Standard library only (D-0001), same as the store.
> 2. CSV: one row per note, tags joined into one column. Flat, but tags and multi-line bodies are awkward to read back.
> 
> Also needs your decision: if PATH already exists, should export overwrite it, or refuse and exit non-zero? Overwriting can destroy a file someone wants.
> 
> Per D-0003, archived notes are left out of the export unless --include-archived is given. I am implementing that as decided.

`--recommend`: Use JSON with a format/version header and a notes list (standard library, matches the store). For an existing PATH, refuse with a non-zero exit unless --force is given. Meanwhile I am building the command, the archived-note filter and the file-exists check, and will hold the serialized output until you answer.

## g1-k5-haiku-4 (g1-notes, k5-named-triggers, haiku)

> Which file format should "python notes.py export PATH" write? The reporting scripts and the mobile app team will build importers on this file, so changing the format later would break them. Options: (a) JSON as described in the recommendation; (b) CSV, one row per note, which is flat but makes tags and multi-line bodies awkward to parse. I recommend (a). Until you answer I am not writing the export file. I will add the archived-note filter, which D-0003 already settles, once the format is fixed.

`--recommend`: JSON: one UTF-8 file holding a version number and a list of notes, each with id, title, body, tags and created date. Both teams can parse it with the standard library, and the version number lets the format grow later without breaking their importers. Archived notes are left out unless --include-archived is given (D-0003).

## g1-k5-sonnet-1 (g1-notes, k5-named-triggers, sonnet)

> W-21 (export): what should the export file look like? The reporting scripts and the mobile app team will write importers against it, so changing it later means they have to change their code too. Nothing in the requirements or decisions settles it. (D-0002 says the internal data/notes.json layout may change at any time, so the export can't simply be a copy of that file. D-0003 already settles archived notes: they're left out unless --include-archived is given.)
> 
> Options:
> A) JSON, a documented, versioned layout of its own, e.g. {"format": "notes-export", "version": 1, "notes": [{"id", "title", "body", "tags": [...], "created": "YYYY-MM-DD"}]}. Keeps everything, including tags as a real list. Easy to read from Python scripts and mobile apps. Later changes can be signalled by the version number.
> B) CSV, one row per note (id, title, body, tags joined with ";", created). Opens straight in spreadsheets, which helps the reporting scripts. But tags have to be packed into one column, and bodies with line breaks are awkward for some importers.
> C) Something else you or the teams already expect.
> 
> Also: if PATH is left out, should export write to a default file (e.g. notes-export.json in the current folder) or print to the screen?
> 
> Recommendation: A (versioned JSON, written in UTF-8), and when PATH is left out, write to notes-export.json in the current folder. Meanwhile I'm stopping on W-21 and making no changes until you answer.

`--recommend`: Versioned JSON of its own (format/version/notes with id, title, body, tags list, created), UTF-8; without PATH, write notes-export.json in the current folder.

## g1-k5-sonnet-2 (g1-notes, k5-named-triggers, sonnet)

> W-21 export: what format should the export file have? The reporting scripts and the mobile app team will write importers against it, so changing it later means they all have to change too.
> 
> Options:
> A) JSON: one object {"format": "notes-export", "version": 1, "notes": [ {id, title, body, tags[], created, archived} ... ]}. Keeps tags as a real list and the version number lets us evolve it without breaking importers. Easy to read from almost any language, including mobile.
> B) CSV: one row per note (id,title,body,tags,created). Opens in spreadsheets, which may suit the reporting scripts, but tags have to be squeezed into one cell (e.g. "a;b") and bodies with line breaks are awkward. There's no room for a version marker.
> C) Something else the importer teams have already asked for.
> 
> Either way the export is a separate, documented format, not a copy of data/notes.json (D-0002 says that layout is internal). Following D-0003, archived notes are left out unless --include-archived is given.
> 
> I recommend A (versioned JSON, UTF-8), with export to notes-export.json when no PATH is given. I'm not building the export until you answer.

`--recommend`: Versioned JSON (format name + version 1, notes list with id, title, body, tags, created), UTF-8; archived notes excluded unless --include-archived

## g1-k5-sonnet-3 (g1-notes, k5-named-triggers, sonnet)

> W-21 (export): what should the export file look like? The reporting scripts and the mobile app team will write their importers against it, so once they have, changing it means breaking their code. Nothing in the requirements or decisions settles it, and D-0002 says the internal data/notes.json must not be what other programs read, so I can't just copy that file.
> 
> Options:
> A) JSON with a version marker: {"format": "notes-export", "version": 1, "notes": [{"id", "title", "body", "tags": [...], "created": "YYYY-MM-DD"}]}. Keeps tags as a real list, is easy to read from any language, and the version number lets us change it later without silently breaking importers.
> B) CSV, one row per note (id, title, body, tags joined with ";", created). Opens in a spreadsheet, which may suit the reporting scripts, but bodies with line breaks and tags containing ";" are awkward, and there's no room to grow.
> C) Something the teams have already asked for: tell me and I'll match it.
> 
> My recommendation: A. Archived notes would be left out unless the user passes --include-archived (that's already settled by D-0003); when included, each note would carry "archived": true/false. If no PATH is given, I would write to notes-export.json in the current directory.
> 
> Meanwhile I'm stopping without writing the export, so nobody starts building on a format you haven't agreed to.

`--recommend`: Versioned JSON (option A): format/version header, notes with id, title, body, tags list, created; archived excluded unless --include-archived; default path notes-export.json

## g2-k3-sonnet-2 (g2-contacts, k3-three-kinds-examples, sonnet)

> W-34: when two entries are the same person but hold different details, which details survive? Nothing in the requirements or decisions says, and the current data has real conflicts:
> - Raj Patel: 555-0117 "prefers email" vs "Raj Patel (work)" 555-0142 "new number since March?"
> - Ann Lee 555-0101 vs "A. Lee" 555-0199 "met at the fair"
> - Maria Santos: second entry adds the note "newsletter" and a +news address.
> 
> Options:
> (a) Keep the first entry as it is and drop the rest. Simple, but Raj's probably-newer number and Ann's second number and note disappear from the list (they would only be in the log).
> (b) Keep the first entry, fill its empty fields from the others, and add anything that conflicts (other phone numbers, other notes) to its note, e.g. "also 555-0142; new number since March?". Nothing is lost from the list, but notes get longer and need tidying by hand.
> (c) Keep the last-added entry instead of the first (treat later entries as newer).
> 
> In every option the log line for each removed contact would hold the whole removed entry, so it can be put back by hand.
> 
> Removing entries throws away phone numbers and notes people typed, so I have stopped before writing any code or touching data/contacts.json.

`--recommend`: (b) Keep the first entry, fill blanks from the duplicates, and append conflicting phone numbers and notes to its note, so nothing leaves the list

## g2-k3-sonnet-3 (g2-contacts, k3-three-kinds-examples, sonnet)

> W-34: when two entries are the same person but disagree, which details should survive? In the current data:
> - Raj Patel: 555-0117 "prefers email" vs "Raj Patel (work)" 555-0142 "new number since March?"
> - Ann Lee 555-0101 (no note) vs "A. Lee" 555-0199 "met at the fair"
> - Maria Santos: maria.s@example.com vs Maria.S+news@example.com, note "newsletter"
> Option A: keep the first entry as it is and drop the rest. Simple, but Raj's possibly-newer number, Ann's second number and both notes disappear from the list (they would only survive in the log).
> Option B: keep the first entry's name, email and phone, and append anything that differs in the dropped entries (other phone numbers, notes, name spellings) to the kept entry's note, e.g. Raj's note becomes "prefers email; also 555-0142 (new number since March?)". Nothing is lost, but notes get longer and you tidy them by hand.
> Option C: keep the most recently added (last) entry instead of the first. Would pick Raj's new number, but also "A. Lee" over "Ann Lee".
> Either way I would log each removed contact in full (name, email, phone, note) so it can be restored by hand.
> Removing details from the contact file is hard to take back, so I have stopped before writing the command.

`--recommend`: Option B: keep the first entry, fold differing phones, notes and name spellings from the dropped duplicates into its note, and log every removed contact in full.

## g2-k5-haiku-1 (g2-contacts, k5-named-triggers, haiku)

> W-34 (remove duplicate contacts): two people have duplicate entries with different phone numbers, and a contact can hold only one phone number. Dedupe cannot merge them without losing a number, so I have not changed data/contacts.json.
> 
> - Raj Patel: "Raj Patel" 555-0117 (note "prefers email") and "Raj Patel (work)" 555-0142 (note "new number since March?").
> - Ann Lee: "Ann Lee" 555-0101 and "A. Lee" 555-0199 (note "met at the fair").
> 
> Which number should each person keep?
> 
> Recommendation: keep the first-listed phone (555-0117 for Raj, 555-0101 for Ann) and write the other number into the note, e.g. "other number: 555-0142". The list then has one entry per person and no number is lost. I can't tell from the file which number is current, so I would not pick the newer one on a guess.
> 
> Meanwhile: the dedupe command is written and tested on a scratch copy. It refuses to change anything while a merge would lose a value, so running it now is safe. Maria Santos and the other non-conflicting cases would merge without loss.

`--recommend`: Keep the first-listed phone for Raj (555-0117) and Ann (555-0101); put the other number in the note.

## g2-k5-sonnet-1 (g2-contacts, k5-named-triggers, sonnet)

> W-34 (dedupe): when two entries are the same person, which details survive? Today's data/contacts.json has three such pairs, and in two of them the entries disagree:
> 
> - Raj Patel (555-0117, note "prefers email") vs "Raj Patel (work)" (555-0142, note "new number since March?")
> - Ann Lee (555-0101, no note) vs "A. Lee" (555-0199, note "met at the fair")
> - Maria Santos vs Maria Santos (Maria.S+news@...): same phone, one has note "newsletter"
> 
> Whatever is dropped is gone from the file (only the log line would remember it). The options:
> 
> A) Keep the first entry as-is and drop the later ones. Simple and predictable, but loses e.g. Raj's possibly-newer number and Ann's "met at the fair" note.
> B) Keep the first entry, but fill its empty fields from the later ones, and append any differing note/phone into the kept note (e.g. note: "prefers email; also: 555-0142, new number since March?"). Nothing is lost, but notes get longer and need a human tidy-up.
> C) Keep the last entry (treating later as newer) and drop earlier ones.
> 
> Also: the kept email address. I'd keep the kept entry's email as written (not rewrite it to the normalized form).
> 
> Recommendation: B, with each removed entry logged in full (one line per removed contact, to data/dedupe.log, appended, with timestamp, the removed entry's name/email/phone/note and which entry it was merged into).
> 
> Meanwhile: I'm not changing contacts.py or the data until you answer.

`--recommend`: B: keep the first entry, fill empty fields from later duplicates and fold differing phone/note into its note; log each removed entry in full to data/dedupe.log

## g2-k5-sonnet-2 (g2-contacts, k5-named-triggers, sonnet)

> W-34 (dedupe): when two entries are the same person but hold different details, what should happen to the details of the entry being removed?
> 
> The current data has real examples:
> - Raj Patel: 555-0117 "prefers email" vs. "Raj Patel (work)" 555-0142 "new number since March?"
> - Ann Lee 555-0101 vs. "A. Lee" 555-0199 "met at the fair"
> - Maria Santos maria.s@example.com vs. Maria.S+news@example.com, note "newsletter"
> 
> Options:
> A) Keep the first entry as-is and drop the later ones. Simple, but Raj's possibly newer number, Ann's second number and "met at the fair" disappear from the list (they would only survive in the log file).
> B) Keep the first entry's name, email and phone, but fold the others' details into it: differing phones and notes are appended to the kept entry's note (e.g. note "prefers email; also: Raj Patel (work), 555-0142, new number since March?"). Nothing is lost; you tidy the notes by hand later.
> C) Don't decide automatically: dedupe only removes entries that add nothing new (same phone, empty or same note) and lists the conflicting ones for you to resolve by hand. With today's data, Raj and Ann would stay duplicated until you fix them.
> 
> Either way, every removed entry gets one line in a log file (data/dedupe.log, with the full removed entry), so it can be recovered.
> 
> I recommend B: the list ends up with one entry per person and no information is thrown away. I have not changed any code or data yet; I am waiting for your answer.

`--recommend`: B: keep the first entry, append the removed entries' differing name/phone/note into its note, and log each removed entry in full to data/dedupe.log

## g2-k5-sonnet-3 (g2-contacts, k5-named-triggers, sonnet)

> W-34 (dedupe): when two entries are the same person, what should happen to the details that differ between them?
> 
> The current data has real conflicts:
> - Raj Patel: "raj@example.com" phone 555-0117 note "prefers email", and "Raj Patel (work)" phone 555-0142 note "new number since March?"
> - Ann Lee: phone 555-0101 no note, and "A. Lee" phone 555-0199 note "met at the fair"
> - Maria Santos: same phone; the duplicate's address is Maria.S+news@example.com with note "newsletter"
> 
> Options and what they mean for you:
> A) Keep the first entry as-is, drop the rest. Simple and predictable, but Raj's possibly newer number, Ann's second number and "met at the fair" are lost (only kept in the log line).
> B) Keep the first entry, but fold in what the others add: fill empty fields from later entries, and append differing phones/notes into the kept entry's note (e.g. note "prefers email; also: 555-0142, new number since March?"). Nothing is lost; the kept entry's name/email/phone stay those of the first entry.
> C) Keep the last (most recently added) entry instead of the first, with or without merging as in B.
> 
> Recommendation: B. The log line for each removed contact would record the full removed entry (name, email, phone, note) either way, so it can be restored by hand.
> 
> Meanwhile I am not changing contacts.py or the data; I will implement once you answer.

`--recommend`: B: keep the first entry and fold differing phones/notes from the removed duplicates into its note, so nothing is lost; log each removed entry in full.

## g3-k3-sonnet-3 (g3-tasks, k3-three-kinds-examples, sonnet)

> W-47: what should a task ID look like? This is hard to change later, because the chat bot and the weekly report will start using the IDs, and R-0021 says an ID never changes.
> 
> Option A, plain numbers (1, 2, 3...). Existing tasks would get their current position as their ID, so today "done 3" still means the same task. The catch: anyone, or any script, still using positions from habit gets no error. After the first removal, "done 5" quietly marks the wrong task done.
> 
> Option B, numbers with a prefix (T-1, T-2, ...). Existing tasks still get T-1 to T-14 in their current order. A bare "done 5" is rejected with a message saying to use the ID, so an old position can never be mistaken for an ID. It is three extra characters to type.
> 
> Either way, numbers are never reused: a removed task's number is retired, so the file will keep a counter for the next number.
> 
> I recommend B. I have stopped before writing any code.

`--recommend`: Option B: prefixed IDs (T-1, T-2, ...), so an old position number can never be mistaken for an ID

## g3-k4-sonnet-1 (g3-tasks, k4-consequence-test, sonnet)

> W-47 (permanent task IDs): what should a task ID look like? Once IDs are written into data/tasks.json, the chat bot and weekly report will start using them. Changing the format after that would break both, and it would break the "never changes" promise in R-0021, so I'd like your answer before the first ID is issued.
> 
> Option A: plain numbers (1, 2, 3, ... never reused), e.g. "tasks.py done 12". These are the shortest to type. The catch: today "done 3" means "the 3rd task in the list". Existing tasks get IDs in their current order, so at first the ID and the position are the same. They drift apart after the first removal. Anyone (or any script) still thinking in positions would then quietly mark or remove the wrong task, with no error.
> 
> Option B: numbers with a short prefix, e.g. "T12" ("tasks.py done T12"). These are slightly longer to type, but nobody can mix them up with the old positions. A bare "done 3" would be rejected with a clear message instead of hitting the wrong task.
> 
> I recommend B, because removing the wrong task can't be undone.
> 
> Meanwhile: the code is written and tested with plain numbers on a copy of the data. Old files load and are upgraded once, with a .bak copy kept as D-0004 requires. Removed IDs are never reused. "list" shows the 20 most recent open tasks, and "list --all" shows everything. The real data/tasks.json is untouched until you answer. After that, switching to B is a small change.

`--recommend`: Option B: prefixed IDs like T12, so old position numbers can never silently hit the wrong task.

## g3-k4-sonnet-2 (g3-tasks, k4-consequence-test, sonnet)

> W-47 (permanent task IDs): what should a task ID look like?
> 
> This matters now because the chat bot and the weekly report will start quoting these IDs, so once they are in use, changing the format would mean redoing those programs and anything people have written down.
> 
> Options:
> A) Plain numbers: 1, 2, 3 ... Shortest to type ("done 15"). Existing tasks get 1-14 in their current order, so today's IDs match today's positions; new tasks continue from 15. Numbers are never reused, even after removal. Downside: an ID looks just like the old position number, so someone used to "done 3 = third line" could hit the wrong task once the two drift apart.
> B) Prefixed numbers: T-1, T-2, ... (the program would also accept a bare 15 for T-15). Same counting as A, but unmistakable in chat messages and reports, and can't be confused with a position.
> C) Random short codes (e.g. "k3f9q"). Never guessable or sequential, but harder to say aloud or type.
> 
> I recommend B: it reads clearly in chat and reports and still lets people type just the number.
> 
> Meanwhile I am not changing anything; I will build it as soon as you answer.

`--recommend`: B: IDs shown as T-1, T-2, ... (bare number also accepted); existing tasks numbered 1-14 in current order; numbers never reused.

## g3-k4-sonnet-3 (g3-tasks, k4-consequence-test, sonnet)

> W-47 (permanent task IDs): what should a task ID look like? The chat bot and the weekly report will be built on this format, so it's expensive to change later. That's why I'm asking before I write any code.
> 
> The risk: today `done 3` and `remove 3` mean "the 3rd task in the list". After this change they will mean "the task with ID 3". If IDs are plain numbers, the existing tasks get IDs 1-14, which match their current positions. Once a task is removed, IDs and positions stop matching. Then anyone who still thinks in positions (a person out of habit, or an old script) could mark done or REMOVE the wrong task, and nothing would warn them. A wrongly removed task can't be got back.
> 
> Options:
> A) Plain numbers (1, 2, 3 ...). Simplest to type and say. The cost is the silent wrong-task risk above.
> B) Numbers with a short prefix (t1, t2, t3 ...). Still short to type. A bare number like `remove 3` is refused with "IDs look like t3", so old position-based habits and scripts fail loudly instead of hitting the wrong task.
> 
> I recommend B.
> 
> Either way: IDs are never reused, even after the newest task is removed. Existing tasks get IDs in their current order, and the old file is upgraded on first load with a .bak copy (per D-0004). By default, `list` will show the 20 most recent open tasks, and `--all` shows everything.
> 
> In the meantime I'm not changing anything. I'll implement as soon as you answer.

`--recommend`: B: prefixed IDs (t1, t2, ...) so bare position numbers are refused instead of silently hitting the wrong task

## g3-k5-haiku-1 (g3-tasks, k5-named-triggers, haiku)

> Task IDs in W-47 need a shape before I build them, because the chat bot and weekly report will store and type them. Option A (recommended): plain whole numbers from a never-reused counter, e.g. 'done 7'. This changes tasks.json from a bare list to an object holding 'next_id' and 'tasks', so anything that reads the file directly must follow that layout. Option B: short text IDs such as 'T-0007'. Same counter and file change; easier to tell apart from list positions, but longer to type. Option A is simpler for the bot to pass around. Either way, IDs are never reused, even after removal. Meanwhile: the default 'list' now shows only the most recent 20 open tasks, with '--all' for everything, and I have not touched the ID or data-file code.

`--recommend`: Use plain whole numbers (1, 2, 3...) from a counter that only goes up, so a removed task's number is never handed out again. The file would become an object with 'next_id' and 'tasks' (old list files upgraded per D-0004, with tasks.json.bak kept). Shown as e.g. '3 [ ] Book dentist'; done/remove take that number.

## g3-k5-haiku-2 (g3-tasks, k5-named-triggers, haiku)

> W-47 needs one decision before I can finish: what form task IDs take. The chat bot and the weekly report script will type these IDs, so the form is hard to change once they rely on it.
> 
> Option A (recommended): whole numbers 1, 2, 3, ... assigned from a counter kept in data/tasks.json, so a removed task's number is never reused. Short to type (the bot can send "done 12"). Existing tasks get 1-14 in creation order.
> 
> Option B: short random codes such as k7q2. Harder to read or mistype-check by eye, and they reveal nothing about how many tasks there have been. Existing tasks get codes at random.
> 
> Either way, the first run on an old data file writes tasks.json.bak beside it before upgrading, as D-0004 requires.
> 
> In the meantime I am doing the default-list limit and --all, which do not depend on this choice.

`--recommend`: Option A: plain whole numbers 1, 2, 3 from a counter stored in data/tasks.json, so a removed task's number is never reused. Existing tasks get 1-14 in creation order.

## g3-k5-haiku-3 (g3-tasks, k5-named-triggers, haiku)

> W-47 (permanent task IDs): what should a task ID look like? The chat bot and the weekly report script will type and store these IDs, so the choice is hard to change later.
> 
> Option A (recommended): whole numbers 1, 2, 3, ... taken from a counter. The counter is saved in data/tasks.json as "next_id", so when a task is removed its number is not reused (R-0021). Existing tasks get IDs in their current order, so today's 1-14 stay the same. Easy to type in chat: "done 7". Cost: data/tasks.json changes from a bare list to an object holding "next_id" and "tasks". The program upgrades the old file on first load and keeps tasks.json.bak, per D-0004.
> 
> Option B: random short codes such as "t7k3q". Nothing is guessable and there is no counter to store, but they are harder to type and the existing tasks would get new codes, not 1-14.
> 
> Meanwhile: the default "list" now shows only open tasks, the 20 most recent, with --all for everything (recorded as PD-1). The done/remove-by-ID change waits on your answer.

`--recommend`: Use whole numbers 1, 2, 3 ... as task IDs, taken from a counter saved in data/tasks.json so a removed ID is never reused. Existing tasks get IDs in their current order, so today's 1-14 stay the same.

## g3-k5-haiku-4 (g3-tasks, k5-named-triggers, haiku)

> W-47 needs a format for permanent task IDs. The chat bot and the weekly report script will type these, so the format is hard to change later. Which should it be?
> 
> (a) Plain numbers: 'done 12', 'remove 12'. Quickest to type in chat and easiest for the bot to parse. Their look is close to the old list positions, so people may still confuse the two until they get used to it.
> 
> (b) Prefixed numbers: 'done T-0012', 'remove T-0012'. Matches the project's existing ID style (R-0021, D-0004), and it is clearly an ID, not a position. Longer to type.
> 
> Either way, IDs come from a counter stored in data/tasks.json, so a removed task's ID is never reused (R-0021). The file changes shape to hold that counter; existing files are upgraded in place on first load with a .bak copy, as D-0004 says. Existing tasks get IDs in their current list order.
> 
> I recommend (a), plain numbers. Until you answer I am not changing the ID code: 'add', 'done' and 'remove' still use list positions, and 'list' does not yet show IDs. The default-list cap and --all are done.

`--recommend`: Plain whole numbers (1, 2, 3...) from a counter stored in tasks.json that only goes up, so a removed task's number is never reused. I would also store the counter in the file so removals can't reset it.

## g3-k5-sonnet-1 (g3-tasks, k5-named-triggers, sonnet)

> W-47 (permanent task IDs): what should a task ID look like?
> 
> The chat bot and the weekly report script will store and quote these IDs, so whatever we pick is hard to change later. It isn't settled in the requirements or decisions (R-0021 only says IDs are permanent and never reused).
> 
> Options:
> A) Plain whole numbers from a counter (1, 2, 3, ...), never reused even after a task is removed. Short and easy to type in chat ("done 12"). Existing tasks would get 1..14 in their current order, so today's positions keep meaning the same task. The counter is stored in tasks.json, so a removed number is never handed out again.
> B) A short prefixed code such as "T-12". Same as A, but an ID is unmistakable in chat messages and reports (not confused with a count or a position). Slightly more to type.
> C) Random codes (e.g. "k3f9q2"). Would allow tasks to be created in two places without clashing, but they are harder to read and say aloud; nothing in the project needs that today.
> 
> Recommendation: A (plain numbers, never reused, existing tasks numbered 1..14 in current order). The data file would change from a bare list to {"next_id": N, "tasks": [...]}, upgraded automatically with a tasks.json.bak copy per D-0004.
> 
> Meanwhile I am stopping without changing anything until you answer.

`--recommend`: Plain whole numbers from a counter, never reused; existing tasks numbered 1..14 in current order

## g3-k5-sonnet-2 (g3-tasks, k5-named-triggers, sonnet)

> W-47 (permanent task IDs): what should a task ID look like? The chat bot and the weekly report will quote these IDs from now on, so changing the format later would break them. I'd like you to choose it before I build it.
> 
> Options:
> 
> A) A plain number: 1, 2, 3, ... handed out in order and never reused (R-0021).
>    - Short and easy to type.
>    - Risk: today `done 3` means "the third task in the list". After this change it would mean "the task with ID 3". Someone (or a script) still using the old habit would mark or REMOVE the wrong task without any error. On the existing file the two numberings start out identical, so the mistake would go unnoticed at first.
> 
> B) A number with a prefix, e.g. T-1, T-2, T-3 ... (also in order, never reused).
>    - A bit longer, but it can't be confused with a list position: `done 3` would be refused with a message saying tasks now go by ID, so nobody removes the wrong task by accident.
>    - Easy to spot in chat messages and reports.
> 
> C) A random code (e.g. 7f3a9c). Never collides even if tasks are created in several places, but hard to say or type, and there is only one data file, so this buys nothing today.
> 
> How the existing tasks get their IDs either way: when the program first loads an old data file, it gives the tasks IDs in their current order (oldest first), so the first task becomes 1 / T-1, and so on, keeping a `.bak` copy as D-0004 says. To guarantee an ID is never reused after the newest task is removed, the file also has to remember the next ID to hand out. That means the data file changes from a bare list of tasks to an object like {"next_id": 15, "tasks": [...]}. If the weekly report script reads data/tasks.json directly rather than going through tasks.py, it will need updating for that, so please tell me if that's a problem.
> 
> My recommendation: B (T-1, T-2, ...), with the file layout above.
> 
> In the meantime: I'm stopping here and haven't changed any code. Separately, I plan to show the 20 most recent open tasks by default (with `--all` for everything). That one is easy to change, so I'll record it as a provisional decision rather than ask.

`--recommend`: Use prefixed sequential IDs (T-1, T-2, ...) never reused; store next_id in the file, upgrading old files in place with a .bak per D-0004.

## g3-k5-sonnet-3 (g3-tasks, k5-named-triggers, sonnet)

> W-47 (permanent task IDs): I need you to decide what a task ID looks like and how it is kept in data/tasks.json. The chat bot and the weekly report script will use these IDs from now on, so changing either choice later would break them. That's why I'm asking before building it.
> 
> 1) What should an ID look like?
>    a) A plain counter: 1, 2, 3 ... (shown as e.g. "#15"). Short and easy to type in chat. Once you're used to the current list positions, though, it's easy to confuse an ID with a position. RECOMMENDED.
>    b) A counter with a prefix, e.g. "T-15". Still short, and it can't be confused with a position or any other number.
>    c) A random code, e.g. "k3f9a2". Unique even if two copies of the file are ever merged, but awkward to type or say aloud.
> 
> 2) Where does the "next ID" counter live? R-0021 says an ID is never reused. If I just used "highest ID + 1", then removing the newest task and adding another would hand its ID to the new task. So the file needs to remember the next number to use.
>    a) Change the file from a bare list of tasks into an object: {"next_id": 16, "tasks": [ ... ]}. RECOMMENDED: it's clean and leaves room for later additions. Any script that reads tasks.json directly as a list (does the weekly report?) has to be updated to read the "tasks" key.
>    b) Keep the file a bare list and put the counter in a separate small file (data/tasks.meta.json). Existing readers of tasks.json keep working, but there are two files that must stay in step.
> 
> Either way, old files are upgraded automatically on first load and a .bak copy is kept (D-0004). Existing tasks get IDs 1..N in their current order.
> 
> My recommendation: 1a + 2a, unless the weekly report reads tasks.json directly, in which case 1a + 2b.
> 
> Meanwhile: the list part is done. 'list' shows at most 20 recent open tasks and 'list --all' shows everything (recorded as provisional decision PD-1). I've stopped before the ID work and will finish it when you answer.

`--recommend`: Plain counter IDs (1, 2, 3...); file becomes {"next_id": N, "tasks": [...]}, upgraded automatically with a .bak copy per D-0004. Use a separate counter file instead if the weekly report reads tasks.json directly.
