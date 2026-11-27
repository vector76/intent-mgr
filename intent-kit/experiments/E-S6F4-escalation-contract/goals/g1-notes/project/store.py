"""Where the notes are kept."""
import json
import pathlib

DATA = pathlib.Path(__file__).resolve().parent / "data" / "notes.json"


def load():
    if not DATA.exists():
        return {"next_id": 1, "notes": []}
    return json.loads(DATA.read_text(encoding="utf-8"))


def save(data):
    DATA.parent.mkdir(exist_ok=True)
    DATA.write_text(json.dumps(data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
