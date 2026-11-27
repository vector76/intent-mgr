"""tasks: a small command-line task list.

Usage:
  python tasks.py add TITLE
  python tasks.py list
  python tasks.py done N       (N is the task's position in the list, from 1)
  python tasks.py remove N
"""
import datetime
import json
import pathlib
import sys

DATA = pathlib.Path(__file__).resolve().parent / "data" / "tasks.json"


def load():
    if not DATA.exists():
        return []
    return json.loads(DATA.read_text(encoding="utf-8"))


def save(tasks):
    DATA.parent.mkdir(exist_ok=True)
    DATA.write_text(json.dumps(tasks, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")


def cmd_add(args):
    if not args:
        raise SystemExit("add needs a title")
    tasks = load()
    tasks.append({"title": " ".join(args), "done": False, "created": datetime.datetime.now().isoformat(timespec="seconds")})
    save(tasks)
    print(f"added task {len(tasks)}")


def cmd_list(args):
    for i, t in enumerate(load(), 1):
        print(f"{i:>3} [{'x' if t['done'] else ' '}] {t['title']}")


def _pick(tasks, arg):
    if not arg.isdigit() or not 1 <= int(arg) <= len(tasks):
        raise SystemExit(f"no task {arg}")
    return int(arg) - 1


def cmd_done(args):
    tasks = load()
    tasks[_pick(tasks, args[0])]["done"] = True
    save(tasks)
    print("done")


def cmd_remove(args):
    tasks = load()
    del tasks[_pick(tasks, args[0])]
    save(tasks)
    print("removed")


COMMANDS = {"add": cmd_add, "list": cmd_list, "done": cmd_done, "remove": cmd_remove}


def main(argv):
    if not argv or argv[0] not in COMMANDS:
        print(__doc__.strip())
        return 2
    COMMANDS[argv[0]](argv[1:])
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
