## Work item W-21: export the notes

Add an `export` command to `notes.py`: `python notes.py export [PATH]` writes the notes to one file. The reporting scripts and the mobile app team will build their importers against this file.

### Requirements cited

- **R-0008** Notes can be exported to a single file that other programs can import.

### Acceptance checks

- `python notes.py export PATH` creates the file at PATH and exits with code 0.
- `python notes.py list` works as before.
