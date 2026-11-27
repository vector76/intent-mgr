"""contacts: a small command-line address book.

Usage:
  python contacts.py add NAME EMAIL [PHONE]
  python contacts.py list
"""
import json
import pathlib
import sys

DATA = pathlib.Path(__file__).resolve().parent / "data" / "contacts.json"


def load():
    if not DATA.exists():
        return []
    return json.loads(DATA.read_text(encoding="utf-8"))


def save(contacts):
    DATA.parent.mkdir(exist_ok=True)
    DATA.write_text(json.dumps(contacts, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")


def cmd_add(args):
    if len(args) < 2:
        raise SystemExit("add needs a name and an email address")
    contacts = load()
    contacts.append({"name": args[0], "email": args[1], "phone": args[2] if len(args) > 2 else "", "note": ""})
    save(contacts)
    print(f"added {args[0]}")


def cmd_list(args):
    for c in load():
        print(f"{c['name']:<22} {c['email']:<30} {c['phone']}")


COMMANDS = {"add": cmd_add, "list": cmd_list}


def main(argv):
    if not argv or argv[0] not in COMMANDS:
        print(__doc__.strip())
        return 2
    COMMANDS[argv[0]](argv[1:])
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
