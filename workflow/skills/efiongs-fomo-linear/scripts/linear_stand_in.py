"""A stand-in for Linear's GraphQL API that `linear.py` talks to unchanged (standard library only).

For trials and whole-session checks, never real work. `load` fills a JSON state file from the output of the real
client's `--json show` (a plan, then its steps); `serve` answers on loopback the operations `linear.py` sends and no
others. The client sends unnamed operations, so the stand-in answers by root field and by the fields the query
selects. The state file after a run is the record of what the run wrote.

    python linear_stand_in.py load --state S.json --from plan.json --from step.json [--team-from team.json]
    python linear_stand_in.py serve --state S.json [--port N]
"""
import argparse
import json
import os
import re
import sys
import threading
from datetime import datetime, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

PRIORITY_LABELS = ["No priority", "Urgent", "High", "Medium", "Low"]
VIEWER = {"id": "user-stand-in", "name": "Stand-in", "displayName": "stand-in", "email": "stand-in@localhost",
          "active": True}
# What the client may send that the stand-in does not model; each answers "not supported", never an empty success.
UNSUPPORTED = {"project", "projectMilestoneCreate", "projectMilestoneUpdate"}


class StandInError(Exception):
    """Shown to the client as a GraphQL error."""


def now():
    return datetime.now(timezone.utc).isoformat(timespec="milliseconds").replace("+00:00", "Z")


def _state_type(name):
    return {"done": "completed", "canceled": "canceled", "backlog": "backlog"}.get(name.lower(), "started")


class Issue:
    """One stored issue seen through the fields a query may select."""

    def __init__(self, db, record):
        self.db, self.r = db, record

    def _user(self, uid):
        return next((u for u in self.db.users() if u["id"] == uid), None)

    def field(self, name):
        r, db = self.r, self.db
        simple = ("id", "identifier", "title", "description", "url", "priority", "prioritySortOrder", "createdAt",
                  "updatedAt")
        if name in simple:
            return r[name]
        computed = {
            "priorityLabel": lambda: PRIORITY_LABELS[r["priority"]],
            "state": lambda: db.state(r["state"]),
            "team": lambda: {"key": db.data["team"]["key"], "id": db.data["team"]["id"]},
            "labels": lambda: {"nodes": [{"name": n} for n in r["labels"]]},
            "parent": lambda: db.issue(r["parent"]) if r["parent"] else None,
            "delegate": lambda: self._user(r["delegate"]),
            "assignee": lambda: self._user(r["assignee"]),
            "project": lambda: None,
            "projectMilestone": lambda: None,
            "relations": lambda: {"nodes": [{"type": x["type"], "relatedIssue": db.issue(x["to"], stub=True)}
                                            for x in db.data["relations"] if x["from"] == r["identifier"]]},
            "inverseRelations": lambda: {"nodes": [{"type": x["type"], "issue": db.issue(x["from"], stub=True)}
                                                   for x in db.data["relations"] if x["to"] == r["identifier"]]},
            "attachments": lambda: {"nodes": r["attachments"]},
            "children": lambda: {"nodes": [Issue(db, c) for c in db.data["issues"] if c["parent"] == r["identifier"]]},
            "comments": lambda: {"nodes": [{**c, "user": {"name": c["user"]}} for c in r["comments"]]},
        }
        if name not in computed:
            raise StandInError(f"the stand-in has no issue field: {name}")
        return computed[name]()


class Db:
    """The state file's content and every change to it."""

    def __init__(self, path):
        self.path, self.base_url = Path(path), None
        try:
            self.data = json.loads(self.path.read_text(encoding="utf-8"))
        except OSError:
            raise StandInError(f"cannot read the state file {self.path}: run `load` first") from None

    def save(self):
        tmp = self.path.with_suffix(self.path.suffix + ".tmp")
        tmp.write_text(json.dumps(self.data, indent=2), encoding="utf-8")
        os.replace(tmp, self.path)

    def users(self):
        return [VIEWER, *self.data["users"]]

    def state(self, name):
        for s in self.data["team"]["states"]:
            if s["name"].lower() == name.lower():
                return s
        raise StandInError(f"unknown status: {name}")

    def find(self, ident):
        return next((r for r in self.data["issues"] if ident in (r["identifier"], r["id"])), None)

    def issue(self, ident, stub=False):
        """The issue; with `stub`, an issue the state does not hold (a relation's far end in an export) is just its
        identifier."""
        record = self.find(ident)
        return Issue(self, record) if record else ({"identifier": ident} if stub else None)

    def need(self, ident):
        record = self.find(ident)
        if record is None:
            raise StandInError(f"unknown issue: {ident}")
        return record

    def by_id(self, kind, ident):
        for item in self.data["team"][kind]:
            if item["id"] == ident:
                return item
        raise StandInError(f"unknown {kind[:-1]} id: {ident}")

    def touch(self, record):
        record["updatedAt"] = now()

    def next_id(self, prefix):
        self.data["counter"] += 1
        return f"{prefix}-{self.data['counter']}"


# --- GraphQL selection sets -------------------------------------------------

_TOKEN = re.compile(r"[A-Za-z_]\w*|[{}()]")


def parse_selection(text):
    """The root field selections of a query as nested `(name, sub or None)` lists. Arguments are skipped:
    the client passes everything that matters in the variables."""
    tokens = _TOKEN.findall(text[text.index("{"):])
    pos = 0

    def block():
        nonlocal pos
        pos += 1  # the "{"
        fields = []
        while tokens[pos] != "}":
            name = tokens[pos]
            pos += 1
            if tokens[pos] == "(":
                depth = 0
                while True:
                    depth += {"(": 1, ")": -1}.get(tokens[pos], 0)
                    pos += 1
                    if depth == 0:
                        break
            sub = None
            if tokens[pos] == "{":
                sub = block()
            fields.append((name, sub))
        pos += 1
        return fields
    return block()


def project(value, sub):
    if value is None or sub is None:
        return value
    if isinstance(value, list):
        return [project(v, sub) for v in value]
    out = {}
    for name, inner in sub:
        if isinstance(value, Issue):
            got = value.field(name)
        elif name in value:
            got = value[name]
        else:
            raise StandInError(f"the stand-in has no field: {name}")
        out[name] = project(got, inner)
    return out


# --- filters ----------------------------------------------------------------

def _ops(value, cond):
    for op, arg in cond.items():
        if op == "eq":
            ok = value == arg
        elif op == "eqIgnoreCase":
            ok = (value or "").lower() == arg.lower()
        elif op == "nin":
            ok = value not in arg
        elif op == "null":
            ok = (value is None) == arg
        else:
            raise StandInError(f"the stand-in does not filter with: {op}")
        if not ok:
            return False
    return True


def matches(db, record, flt):
    for key, cond in flt.items():
        if key == "and":
            ok = all(matches(db, record, c) for c in cond)
        elif key == "team":
            ok = _ops(db.data["team"]["key"], cond["key"])
        elif key == "state":
            field, test = next(iter(cond.items()))
            ok = _ops(record["state"] if field == "name" else db.state(record["state"])["type"], test)
        elif key == "labels":
            ok = any(_ops(n, cond["name"]) for n in record["labels"])
        elif key == "parent":
            ok = _ops(record["parent"], cond)
        elif key == "delegate":
            ok = _ops(record["delegate"], cond["id"])
        else:
            raise StandInError(f"the stand-in does not filter on: {key}")
        if not ok:
            return False
    return True


# --- operations, by root field ---------------------------------------------

def op_teams(db, v):
    team = db.data["team"]
    nodes = [{"id": team["id"], "key": team["key"], "name": team["name"], "states": {"nodes": team["states"]},
              "labels": {"nodes": team["labels"]}}] if team["key"] == v["key"] else []
    return {"nodes": nodes}


def op_issueLabels(db, v):
    """The workspace's labels (those with no team), from the state's `workspace_labels`; the filter is not read."""
    return {"nodes": db.data.get("workspace_labels", [])}


def op_projects(db, v):
    return {"nodes": db.data.get("projects", []), "pageInfo": {"hasNextPage": False, "endCursor": None}}


def op_projectCreate(db, v):
    data = v["input"]
    team = db.data["team"]  # one team: a create in two is shown on the client's Fake only
    if data["teamIds"] != [team["id"]]:
        raise StandInError(f"unknown team ids: {data['teamIds']}")
    n = len(db.data.setdefault("projects", [])) + 1
    record = {"id": f"project-{n}", "name": data["name"], "url": f"stand-in://project-{n}", "archivedAt": None,
              "description": data.get("description", ""), "teamIds": data["teamIds"]}
    db.data["projects"].append(record)
    return {"success": True, "project": record}


def op_issues(db, v):
    found = [Issue(db, r) for r in db.data["issues"] if matches(db, r, v.get("filter") or {})]
    return {"nodes": found, "pageInfo": {"hasNextPage": False, "endCursor": None}}  # one page: the client's asks fit


def op_issue(db, v):
    return db.issue(v["id"])


def op_viewer(db, v):
    return VIEWER


def op_users(db, v):
    return {"nodes": db.users()}


def _user_id(db, uid):
    if uid is not None and not any(u["id"] == uid for u in db.users()):
        raise StandInError(f"unknown user id: {uid}")
    return uid


def _apply(db, record, changes):
    handlers = {
        "title": lambda x: x, "description": lambda x: x, "priority": lambda x: x,
        "stateId": lambda x: db.by_id("states", x)["name"],
        "assigneeId": lambda x: _user_id(db, x), "delegateId": lambda x: _user_id(db, x),
        "labelIds": lambda x: [db.by_id("labels", i)["name"] for i in x],
        "parentId": lambda x: db.need(x)["identifier"],
    }
    target = {"stateId": "state", "assigneeId": "assignee", "delegateId": "delegate", "labelIds": "labels",
              "parentId": "parent"}
    for key, value in changes.items():
        if key not in handlers:
            raise StandInError(f"the stand-in does not take the issue field: {key}")
        record[target.get(key, key)] = handlers[key](value)
    db.touch(record)


def op_issueCreate(db, v):
    data = v["input"]
    unsupported = [k for k in ("projectId", "projectMilestoneId") if data.get(k)]
    if unsupported:
        raise StandInError(f"not supported by the stand-in: {unsupported[0]}")
    team = db.data["team"]
    identifier = db.next_id(team["key"])
    stamp = now()
    record = {"id": "issue-" + identifier.lower(), "identifier": identifier, "title": data["title"],
              "description": "", "url": "stand-in://" + identifier, "priority": 0,
              "prioritySortOrder": float(db.data["counter"]),
              "state": next((s["name"] for s in team["states"] if s["type"] == "backlog"), team["states"][0]["name"]),
              "labels": [], "parent": None, "assignee": None, "delegate": None, "attachments": [], "comments": [],
              "createdAt": stamp, "updatedAt": stamp}
    _apply(db, record, {k: x for k, x in data.items() if k not in ("teamId", "projectId", "projectMilestoneId")})
    db.data["issues"].append(record)
    return {"success": True, "issue": Issue(db, record)}


def op_issueUpdate(db, v):
    record = db.need(v["id"])
    _apply(db, record, v["input"])
    return {"success": True, "issue": Issue(db, record)}


def op_commentCreate(db, v):
    data = v["input"]
    record = db.need(data["issueId"])
    comment = {"id": f"comment-{len(record['comments']) + 1}", "body": data["body"], "createdAt": now(),
               "user": VIEWER["name"]}
    record["comments"].append(comment)
    db.touch(record)
    return {"success": True, "comment": {"id": comment["id"]}}


def _label_op(add):
    def op(db, v):
        record, label = db.need(v["id"]), db.by_id("labels", v["labelId"])["name"]
        if add and label not in record["labels"]:
            record["labels"].append(label)
        if not add and label in record["labels"]:
            record["labels"].remove(label)
        db.touch(record)
        return {"success": True}
    return op


def op_issueLabelCreate(db, v):
    data = v["input"]
    label = {"id": "label-" + str(len(db.data["team"]["labels"]) + 1), "name": data["name"]}
    db.data["team"]["labels"].append(label)
    return {"success": True, "issueLabel": label}


def op_issueRelationCreate(db, v):
    data = v["input"]
    first, second = db.need(data["issueId"]), db.need(data["relatedIssueId"])
    relation = {"type": data["type"], "from": first["identifier"], "to": second["identifier"]}
    db.data["relations"].append(relation)
    db.touch(first)
    db.touch(second)
    return {"success": True, "issueRelation": {"id": f"relation-{len(db.data['relations'])}", "type": data["type"]}}


def op_fileUpload(db, v):
    db.data["uploads"] += 1
    slot = f"{db.data['uploads']}/{Path(v['filename']).name}"
    base = db.base_url
    return {"success": True, "uploadFile": {"uploadUrl": f"{base}/upload/{slot}", "assetUrl": f"{base}/files/{slot}",
                                            "headers": []}}


def op_attachmentCreate(db, v):
    data = v["input"]
    record = db.need(data["issueId"])
    attachment = next((a for a in record["attachments"] if a["url"] == data["url"]), None)  # Linear: one per issue and address
    if attachment:
        attachment["title"] = data["title"]
    else:
        attachment = {"id": f"attachment-{len(record['attachments']) + 1}", "title": data["title"], "url": data["url"]}
        record["attachments"].append(attachment)
    db.touch(record)
    return {"success": True, "attachment": attachment}


OPERATIONS = {name[3:]: func for name, func in list(globals().items()) if name.startswith("op_")}
OPERATIONS["issueAddLabel"] = _label_op(True)
OPERATIONS["issueRemoveLabel"] = _label_op(False)


def answer(db, payload):
    """The `data` for one request; the state is saved if it was a mutation."""
    text, variables = payload["query"], payload.get("variables") or {}
    data = {}
    for name, sub in parse_selection(text):
        if name in UNSUPPORTED:
            raise StandInError(f"not supported by the stand-in: {name}")
        if name not in OPERATIONS:
            raise StandInError(f"the stand-in does not know the operation: {name}")
        data[name] = project(OPERATIONS[name](db, variables), sub)
    if text.lstrip().startswith("mutation"):
        db.save()
    return data


# --- load -------------------------------------------------------------------

def _names(connection):
    return [n["name"] for n in (connection or {}).get("nodes", [])]


def _record(export, stamp, order):
    ident = export["identifier"]
    return {"id": export.get("id") or "issue-" + ident.lower(), "identifier": ident, "title": export["title"],
            "description": export.get("description") or "", "url": export.get("url") or "stand-in://" + ident,
            "priority": export.get("priority") or 0, "prioritySortOrder": export.get("prioritySortOrder", order),
            "state": export["state"]["name"], "labels": _names(export.get("labels")),
            "parent": (export.get("parent") or {}).get("identifier"), "assignee": None, "delegate": None,
            "attachments": [{"id": f"attachment-{i}", "title": a["title"], "url": a["url"]}
                            for i, a in enumerate((export.get("attachments") or {}).get("nodes", []), 1)],
            "comments": [{"id": f"comment-{i}", "body": c["body"], "createdAt": c["createdAt"],
                          "user": (c.get("user") or {}).get("name", "unknown")}
                         for i, c in enumerate((export.get("comments") or {}).get("nodes", []), 1)],
            "createdAt": stamp, "updatedAt": stamp}


def build_state(exports, team_export=None):
    """The state from `--json show` outputs (a plan, then its steps), and from `--json team` for the statuses and
    labels (else those the exports name)."""
    stamp = now()
    records, children, relations, users = {}, {}, [], {}
    for export in exports:
        record = _record(export, stamp, float(len(records)))
        records[record["identifier"]] = record
        for child in (export.get("children") or {}).get("nodes", []):
            children.setdefault(child["identifier"], (record["identifier"], child))
        delegate = (export.get("delegate") or {}).get("name")
        if delegate:
            record["delegate"] = users.setdefault(delegate, {"id": "user-" + re.sub(r"\W+", "-", delegate.lower()),
                                                             "name": delegate, "displayName": delegate,
                                                             "email": None, "active": True})["id"]
        for c in record["comments"]:
            users.setdefault(c["user"], {"id": "user-" + re.sub(r"\W+", "-", c["user"].lower()), "name": c["user"],
                                         "displayName": c["user"], "email": None, "active": True})
        for rel in (export.get("relations") or {}).get("nodes", []):
            relations.append({"type": rel["type"], "from": record["identifier"], "to": rel["relatedIssue"]["identifier"]})
        for rel in (export.get("inverseRelations") or {}).get("nodes", []):
            relations.append({"type": rel["type"], "from": rel["issue"]["identifier"], "to": record["identifier"]})
    for ident, (parent, child) in children.items():
        if ident not in records:
            summary = {**child, "parent": {"identifier": parent}}
            records[ident] = _record(summary, stamp, child.get("prioritySortOrder", float(len(records))))
        # the parent's list is where `show` gives a step's place in the order
        records[ident].update(parent=records[ident]["parent"] or parent,
                              prioritySortOrder=child.get("prioritySortOrder", records[ident]["prioritySortOrder"]))
    if not records:
        raise StandInError("nothing to load")
    unique = [dict(t) for t in {tuple(sorted(r.items())) for r in relations}]
    key = next(iter(records)).rsplit("-", 1)[0]
    team = {"id": "team-" + key.lower(), "key": key, "name": key, "states": [], "labels": []}
    if team_export:
        team.update(id=team_export["id"], key=team_export["key"], name=team_export["name"],
                    states=[dict(s) for s in team_export["states"]["nodes"]],
                    labels=[dict(l) for l in team_export["labels"]["nodes"]])
    else:
        seen = {r["state"] for r in records.values()}
        team["states"] = [{"id": "state-" + n.lower().replace(" ", "-"), "name": n, "type": _state_type(n)}
                          for n in sorted(seen)]
        names = sorted({n for r in records.values() for n in r["labels"]})
        team["labels"] = [{"id": f"label-{i}", "name": n} for i, n in enumerate(names, 1)]
    numbers = [int(i.rsplit("-", 1)[1]) for i in records]
    return {"team": team, "users": list(users.values()), "issues": list(records.values()), "relations": unique,
            "counter": max(numbers), "uploads": 0, "projects": []}


def load(state, froms, team_from=None):
    exports = [json.loads(Path(f).read_text(encoding="utf-8")) for f in froms]
    team = json.loads(Path(team_from).read_text(encoding="utf-8")) if team_from else None
    Path(state).write_text(json.dumps(build_state(exports, team), indent=2), encoding="utf-8")


# --- server -----------------------------------------------------------------

def make_server(state, port=0):
    lock = threading.Lock()
    files = Path(str(state) + ".files")

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def _send(self, code, body):
            data = json.dumps(body).encode()
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def _body(self):
            return self.rfile.read(int(self.headers.get("Content-Length") or 0))

        def do_POST(self):
            if self.path != "/graphql":
                return self._send(404, {"errors": [{"message": "the stand-in answers /graphql only"}]})
            with lock:
                try:
                    db = Db(state)
                    db.base_url = f"http://127.0.0.1:{self.server.server_address[1]}"
                    self._send(200, {"data": answer(db, json.loads(self._body()))})
                except StandInError as e:
                    self._send(200, {"errors": [{"message": str(e)}]})

        def do_PUT(self):
            parts = self.path.split("/")
            if len(parts) != 4 or parts[1] != "upload" or ".." in parts:
                return self._send(404, {"errors": [{"message": "the stand-in takes uploads at /upload/N/NAME only"}]})
            files.mkdir(exist_ok=True)
            (files / f"{parts[2]}-{parts[3]}").write_bytes(self._body())
            self._send(200, {})

    return ThreadingHTTPServer(("127.0.0.1", port), Handler)


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    sub = p.add_subparsers(dest="command", required=True)
    s = sub.add_parser("load", help="fill the state file from `linear.py --json show` outputs")
    s.add_argument("--state", required=True)
    s.add_argument("--from", dest="froms", action="append", required=True, help="an export; repeat for the steps")
    s.add_argument("--team-from", help="`linear.py --json team --team KEY` output: the real statuses and labels")
    s = sub.add_parser("serve", help="answer on loopback until stopped")
    s.add_argument("--state", required=True)
    s.add_argument("--port", type=int, default=0)
    args = p.parse_args(argv)
    try:
        if args.command == "load":
            load(args.state, args.froms, args.team_from)
            return 0
        Db(args.state)  # the file must exist before the first request
        server = make_server(args.state, args.port)
    except (StandInError, OSError, ValueError, KeyError) as e:
        print(f"error: {e}", file=sys.stderr)
        return 1
    print(f"listening on http://127.0.0.1:{server.server_address[1]}/graphql", flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    return 0


if __name__ == "__main__":
    sys.exit(main())
