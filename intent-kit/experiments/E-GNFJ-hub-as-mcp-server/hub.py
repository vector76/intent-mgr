"""Fake hub for experiment E-GNFJ: a few REST endpoints on 127.0.0.1, nothing behind them.

One route table (ROUTES) drives request handling, validation and the OpenAPI
description served at /openapi.json. Every request is appended to a JSON-lines log.

Stand-alone:  python hub.py --port 8765 --log raw/hub.jsonl [--ask-delay 90]
In a test:    hub = Hub(log_path); hub.start(); ...; hub.stop()
"""
import argparse
import json
import pathlib
import select
import socket
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

# name = the client's command; fields: (name, type, required, description)
# type is "string", "text" (long free text), "array" (of strings) or a tuple of allowed values.
ROUTES = [
    {"name": "whoami", "method": "GET", "path": "/v1/whoami",
     "summary": "Show the identity the hub sees for this token.", "fields": []},
    {"name": "read-intent", "method": "GET", "path": "/v1/intent/{id}",
     "summary": "Return one intent entry, verbatim.", "fields": []},
    {"name": "claim", "method": "POST", "path": "/v1/claims",
     "summary": "Claim a work item.",
     "fields": [("item", "string", True, "Work item id.")]},
    {"name": "reserve", "method": "POST", "path": "/v1/reservations",
     "summary": "Reserve files before editing them.",
     "fields": [("paths", "array", True, "Paths to reserve.")]},
    {"name": "ask", "method": "POST", "path": "/v1/questions",
     "summary": "Ask the owner a question. A blocking question is held until it is answered.",
     "fields": [("question", "text", True, "The question."),
                ("kind", ("blocking", "provisional", "fyi"), False, "Kind of escalation."),
                ("recommendation", "string", False, "What the agent would do.")]},
    {"name": "report", "method": "POST", "path": "/v1/reports",
     "summary": "Report the outcome of a work item.",
     "fields": [("status", ("done", "blocked", "failed"), True, "Outcome."),
                ("summary", "text", True, "What was done.")]},
    {"name": "propose-followup", "method": "POST", "path": "/v1/followups",
     "summary": "Propose a follow-up work item.",
     "fields": [("title", "string", True, "Short title."),
                ("body", "text", True, "What should be done and why.")]},
]

INTENT = {"I-TEST": "Exports use the format I pick. I haven't written down which one yet; ask me."}


def openapi():
    """OpenAPI 3 description, built from ROUTES."""
    paths = {}
    for r in ROUTES:
        op = {"operationId": r["name"], "summary": r["summary"],
              "security": [{"bearer": []}],
              "responses": {"200": {"description": "Plain result",
                                    "content": {"application/json": {"schema": {
                                        "type": "object", "properties": {"result": {"type": "string"}}}}}},
                            "400": {"description": "Bad request"}, "401": {"description": "Bad token"}}}
        if "{id}" in r["path"]:
            op["parameters"] = [{"name": "id", "in": "path", "required": True, "schema": {"type": "string"}}]
        if r["fields"]:
            props, req = {}, []
            for name, typ, required, desc in r["fields"]:
                if isinstance(typ, tuple):
                    props[name] = {"type": "string", "enum": list(typ), "description": desc}
                elif typ == "array":
                    props[name] = {"type": "array", "items": {"type": "string"}, "description": desc}
                else:
                    props[name] = {"type": "string", "description": desc}
                if required:
                    req.append(name)
            op["requestBody"] = {"required": True, "content": {"application/json": {"schema": {
                "type": "object", "properties": props, "required": req}}}}
        paths.setdefault(r["path"], {})[r["method"].lower()] = op
    return {"openapi": "3.0.3", "info": {"title": "intent-mgr fake hub (E-GNFJ)", "version": "0"},
            "components": {"securitySchemes": {"bearer": {"type": "http", "scheme": "bearer"}}},
            "paths": paths}


def validate(route, body):
    if not isinstance(body, dict):
        return "body must be a JSON object"
    for name, typ, required, _ in route["fields"]:
        v = body.get(name)
        if v is None or v == "" or v == []:
            if required:
                return f"missing field: {name}"
            continue
        if typ == "array":
            if not (isinstance(v, list) and all(isinstance(x, str) for x in v)):
                return f"{name} must be a list of strings"
        elif not isinstance(v, str):
            return f"{name} must be a string"
        elif isinstance(typ, tuple) and v not in typ:
            return f"{name} must be one of: {', '.join(typ)}"
    return None


class Hub:
    def __init__(self, log_path, token="tok-test", answer="parquet", ask_delay=0, port=0):
        self.log_path = pathlib.Path(log_path)
        self.log_path.parent.mkdir(parents=True, exist_ok=True)
        self.log_path.write_text("", encoding="utf-8")
        self.token, self.answer, self.ask_delay = token, answer, ask_delay
        self.reserved = {}  # path -> worker
        self.entries = []
        self._lock = threading.Lock()
        self.t0 = time.time()
        hub = self

        class Handler(BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"

            def log_message(self, *a):
                pass

            def do_GET(self):
                hub.handle(self)

            def do_POST(self):
                hub.handle(self)

        self.server = ThreadingHTTPServer(("127.0.0.1", port), Handler)  # localhost only
        self.server.daemon_threads = True
        self.server.handle_error = lambda *a: None  # a client that exits resets its connection; not news
        self.url = f"http://127.0.0.1:{self.server.server_address[1]}"

    def start(self):
        threading.Thread(target=self.server.serve_forever, daemon=True).start()
        return self

    def stop(self):
        self.server.shutdown()
        self.server.server_close()

    # -- one request ---------------------------------------------------
    def handle(self, h):
        t_in = time.time()
        n = int(h.headers.get("Content-Length") or 0)
        raw = h.rfile.read(n) if n else b""
        entry = {"t": round(t_in - self.t0, 2), "method": h.command, "path": h.path,
                 "worker": h.headers.get("X-Imgr-Worker"),
                 "client": {k[7:].lower(): v for k, v in h.headers.items() if k.lower().startswith("x-imgr-") and k.lower() != "x-imgr-worker"},
                 "auth_ok": h.headers.get("Authorization") == f"Bearer {self.token}"}
        status, out = self.dispatch(h, raw, entry)
        entry["status"], entry["response"] = status, out
        data = json.dumps(out).encode("utf-8")
        try:
            h.send_response(status)
            h.send_header("Content-Type", "application/json")
            h.send_header("Content-Length", str(len(data)))
            h.end_headers()
            h.wfile.write(data)
        except OSError as e:
            entry["send_error"] = type(e).__name__
        entry["took_s"] = round(time.time() - t_in, 2)
        with self._lock:
            self.entries.append(entry)
            with open(self.log_path, "a", encoding="utf-8") as f:
                f.write(json.dumps(entry, ensure_ascii=False) + "\n")

    def dispatch(self, h, raw, entry):
        path = h.path.split("?")[0]
        if h.command == "GET" and path == "/openapi.json":
            entry["command"] = "(openapi)"
            return 200, openapi()
        route, arg = None, None
        for r in ROUTES:
            if r["method"] != h.command:
                continue
            if "{id}" in r["path"]:
                prefix = r["path"].split("{id}")[0]
                if path.startswith(prefix) and len(path) > len(prefix):
                    route, arg = r, path[len(prefix):]
            elif r["path"] == path:
                route = r
        if not route:
            return 404, {"error": f"no such endpoint: {h.command} {path}"}
        entry["command"] = route["name"]
        if not entry["auth_ok"]:
            return 401, {"error": "bad or missing token"}
        body = {}
        if route["method"] == "POST":
            try:
                body = json.loads(raw.decode("utf-8"))
            except ValueError as e:
                entry["body_raw"] = raw.decode("utf-8", "replace")[:2000]
                return 400, {"error": f"body is not valid JSON: {e}"}
            entry["body"] = body
            err = validate(route, body)
            if err:
                return 400, {"error": err}
        return getattr(self, "do_" + route["name"].replace("-", "_"))(body, entry, arg, h)

    # -- handlers ------------------------------------------------------
    def do_whoami(self, body, entry, arg, h):
        return 200, {"result": f"worker {entry['worker']}"}

    def do_read_intent(self, body, entry, arg, h):
        if arg not in INTENT:
            return 404, {"error": f"no intent entry {arg}"}
        return 200, {"result": INTENT[arg]}

    def do_claim(self, body, entry, arg, h):
        return 200, {"result": f"claimed {body['item']}"}

    def do_reserve(self, body, entry, arg, h):
        taken = [p for p in body["paths"] if self.reserved.get(p, entry["worker"]) != entry["worker"]]
        if taken:
            return 409, {"error": "already reserved by another worker: " + ", ".join(taken)}
        for p in body["paths"]:
            self.reserved[p] = entry["worker"]
        return 200, {"result": "reserved: " + ", ".join(body["paths"])}

    def do_ask(self, body, entry, arg, h):
        if body.get("kind", "blocking") != "blocking":
            return 200, {"result": "noted"}
        end = time.time() + self.ask_delay
        while time.time() < end:  # hold the request; notice if the client goes away
            time.sleep(0.5)
            if _peer_gone(h.connection):
                entry["client_gone_after_s"] = round(time.time() - (end - self.ask_delay), 1)
                break
        entry["held_s"] = self.ask_delay
        return 200, {"result": f"The owner answered: {self.answer}"}

    def do_report(self, body, entry, arg, h):
        return 200, {"result": "report received"}

    def do_propose_followup(self, body, entry, arg, h):
        return 200, {"result": "follow-up proposed: " + body["title"]}


def _peer_gone(conn):
    try:
        r, _, _ = select.select([conn], [], [], 0)
        if not r:
            return False
        return conn.recv(1, socket.MSG_PEEK) == b""
    except OSError:
        return True


if __name__ == "__main__":
    ap = argparse.ArgumentParser(description="Fake hub on 127.0.0.1 (E-GNFJ)")
    ap.add_argument("--port", type=int, default=8765)
    ap.add_argument("--log", default="raw/hub.jsonl")
    ap.add_argument("--token", default="tok-test")
    ap.add_argument("--answer", default="parquet")
    ap.add_argument("--ask-delay", type=float, default=0)
    a = ap.parse_args()
    hub = Hub(a.log, a.token, a.answer, a.ask_delay, a.port).start()
    print(f"fake hub on {hub.url} (token {a.token}); log {a.log}; Ctrl-C stops it")
    try:
        while True:
            time.sleep(1)
    except KeyboardInterrupt:
        hub.stop()
