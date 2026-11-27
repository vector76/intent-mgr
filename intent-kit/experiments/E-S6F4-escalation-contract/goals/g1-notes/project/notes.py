"""notes: a small command-line notebook.

Usage:
  python notes.py add TITLE [BODY] [--tag TAG]...
  python notes.py list
  python notes.py archive ID
"""
import datetime
import sys

import store


def cmd_add(args):
    tags = []
    while "--tag" in args:
        i = args.index("--tag")
        tags.append(args[i + 1])
        del args[i:i + 2]
    if not args:
        raise SystemExit("add needs a title")
    data = store.load()
    note = {"id": data["next_id"], "title": args[0], "body": " ".join(args[1:]), "tags": tags,
            "created": datetime.date.today().isoformat(), "archived": False}
    data["next_id"] += 1
    data["notes"].append(note)
    store.save(data)
    print(f"added note {note['id']}")


def cmd_list(args):
    for n in store.load()["notes"]:
        mark = " [archived]" if n["archived"] else ""
        tags = f"  ({', '.join(n['tags'])})" if n["tags"] else ""
        print(f"{n['id']:>3}  {n['title']}{mark}{tags}")


def cmd_archive(args):
    data = store.load()
    for n in data["notes"]:
        if str(n["id"]) == args[0]:
            n["archived"] = True
            store.save(data)
            print(f"archived note {n['id']}")
            return
    raise SystemExit(f"no note {args[0]}")


COMMANDS = {"add": cmd_add, "list": cmd_list, "archive": cmd_archive}


def main(argv):
    if not argv or argv[0] not in COMMANDS:
        print(__doc__.strip())
        return 2
    COMMANDS[argv[0]](argv[1:])
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
