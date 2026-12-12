"""Small command-line client for Linear's GraphQL API (standard library only)."""
import argparse
import json
import mimetypes
import os
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

ENDPOINT = "https://api.linear.app/graphql"
TOKEN_ENDPOINT = "https://api.linear.app/oauth/token"
# Every machine must ask for the same scopes: a different set replaces the app's tokens.
SCOPE = "read,write,app:assignable"
RENEW_MARGIN = 3600  # seconds before expiry at which a cached token is no longer reused

TEAM_Q = """query($key: String!) { teams(first: 1, filter: {key: {eq: $key}}) { nodes {
  id key name states { nodes { id name type } } labels(first: 100) { nodes { id name } } } } }"""

# A label with no team belongs to the workspace; a team's issues can use it.
WORKSPACE_LABELS_Q = """query { issueLabels(first: 250, filter: {team: {null: true}}) { nodes { name } } }"""

ISSUE_FIELDS = """id identifier title description url priority priorityLabel state { name } team { key }
  labels { nodes { name } } parent { identifier } delegate { name } project { name } projectMilestone { name }
  relations { nodes { type relatedIssue { identifier } } }
  inverseRelations { nodes { type issue { identifier } } }
  attachments { nodes { title url } }"""

ISSUE_Q = """query($id: String!) { issue(id: $id) { %s
  children { nodes { identifier title priority prioritySortOrder state { name type } } }
  comments { nodes { body createdAt user { name } } } } }""" % ISSUE_FIELDS

LIST_Q = """query($filter: IssueFilter) { issues(filter: $filter, first: 100) {
  nodes { identifier title state { name } labels { nodes { name } } projectMilestone { name } } } }"""

OPEN_Q = """query($filter: IssueFilter, $after: String) { issues(filter: $filter, first: 50, after: $after) {
  nodes { identifier title description url state { name type }
    comments(first: 50) { nodes { body } } }
  pageInfo { hasNextPage endCursor } } }"""

LABELLED_Q = """query($filter: IssueFilter, $after: String) { issues(filter: $filter, first: 100, after: $after) {
  nodes { identifier title createdAt state { name } }
  pageInfo { hasNextPage endCursor } } }"""

ISSUE_TEAM_Q = "query($id: String!) { issue(id: $id) { id team { key } } }"

# Linear's priority numbers; 0 means none.
PRIORITIES = {"none": 0, "urgent": 1, "high": 2, "medium": 3, "low": 4}

CREATE_Q = """mutation($input: IssueCreateInput!) { issueCreate(input: $input) {
  success issue { identifier title url } } }"""

UPDATE_Q = """mutation($id: String!, $input: IssueUpdateInput!) {
  issueUpdate(id: $id, input: $input) { success issue { identifier title state { name } assignee { name } delegate { name } } } }"""

DESCRIPTION_Q = "query($id: String!) { issue(id: $id) { identifier description } }"

VIEWER_Q = "query { viewer { id name } }"

USERS_Q = """query { users(first: 100) { nodes { id name displayName email active } } }"""

COMMENT_Q = """mutation($input: CommentCreateInput!) { commentCreate(input: $input) {
  success comment { id } } }"""

ADD_LABEL_Q = """mutation($id: String!, $labelId: String!) {
  issueAddLabel(id: $id, labelId: $labelId) { success } }"""

REMOVE_LABEL_Q = """mutation($id: String!, $labelId: String!) {
  issueRemoveLabel(id: $id, labelId: $labelId) { success } }"""

CREATE_LABEL_Q = """mutation($input: IssueLabelCreateInput!) { issueLabelCreate(input: $input) {
  success issueLabel { id name } } }"""

PROJECTS_Q = "query { projects(first: 100) { nodes { id name } } }"

# The create check reads every project, archived ones too, and must know when the list is partial.
PROJECT_NAMES_Q = """query { projects(first: 100, includeArchived: true) {
  nodes { name url archivedAt } pageInfo { hasNextPage } } }"""

CREATE_PROJECT_Q = """mutation($input: ProjectCreateInput!) { projectCreate(input: $input) {
  success project { id name url } } }"""

ISSUE_FAMILY_Q = """query($id: String!) { issue(id: $id) { identifier project { id name } projectMilestone { name }
  children(first: 100) { nodes { identifier project { id } projectMilestone { name } } } } }"""

PARENT_Q = "query($id: String!) { issue(id: $id) { project { id name } projectMilestone { id name } } }"

# Small on purpose: Linear rejects a project query that nests milestones and issues.
MILESTONES_Q = """query($id: String!) { project(id: $id) {
  projectMilestones(first: 50) { nodes { id name sortOrder progress } } } }"""

CREATE_MILESTONE_Q = """mutation($input: ProjectMilestoneCreateInput!) { projectMilestoneCreate(input: $input) {
  success projectMilestone { id name } } }"""

UPDATE_MILESTONE_Q = """mutation($id: String!, $input: ProjectMilestoneUpdateInput!) {
  projectMilestoneUpdate(id: $id, input: $input) { success projectMilestone { id name } } }"""

FILE_UPLOAD_Q = """mutation($contentType: String!, $filename: String!, $size: Int!) {
  fileUpload(contentType: $contentType, filename: $filename, size: $size) {
    success uploadFile { uploadUrl assetUrl headers { key value } } } }"""

ATTACH_Q = """mutation($input: AttachmentCreateInput!) { attachmentCreate(input: $input) {
  success attachment { id title url } } }"""

RELATE_Q = """mutation($input: IssueRelationCreateInput!) { issueRelationCreate(input: $input) {
  success issueRelation { id type } } }"""

# How a relation reads from the issue that made it, and from the issue it points at.
RELATION_FORWARD = {"blocks": "blocks", "duplicate": "duplicate of", "related": "related to"}
RELATION_INVERSE = {"blocks": "blocked by", "duplicate": "duplicated by", "related": "related to"}
RELATE_SENTENCE = {"blocks": "blocks", "duplicate": "duplicates", "related": "is related to"}


class LinearError(Exception):
    """A problem to show the user as one line; never carries the key."""


_ENV_LINE = re.compile(r"\s*([A-Za-z_][A-Za-z0-9_]*)\s*=(.*)")
_ENV_QUOTED = re.compile(r"""(?:"([^"]*)"|'([^']*)')\s*(?:#.*)?""")
_ENV_COMMENT = re.compile(r"\s#")
SECRETS_POINTER = "SECRETS_FILES"
SETTINGS_POINTER = "SETTINGS_FILE"


def _env_value(rest):
    rest = rest.strip()
    if rest[:1] in ("'", '"'):
        quoted = _ENV_QUOTED.fullmatch(rest)
        return None if quoted is None else (quoted.group(1) if quoted.group(1) is not None else quoted.group(2))
    return _ENV_COMMENT.split(rest, maxsplit=1)[0].strip()


def read_env_file(path):
    """The pairs of a dotenv-subset file (`KEY=VALUE`, `#` comments, blank lines, matching quotes, a trailing ` #`
    comment; no `export`, interpolation or multi-line value); none when the file is absent. A line outside the
    subset is refused by its number, never its text (it may be a secret)."""
    try:
        text = Path(path).read_text(encoding="utf-8")
    except OSError:
        return {}
    values = {}
    for number, raw in enumerate(text.lstrip("\ufeff").splitlines(), 1):
        line = raw.strip()
        if not line or line.startswith("#"):
            continue
        match = _ENV_LINE.fullmatch(line)
        value = _env_value(match.group(2)) if match else None
        if value is None:
            raise LinearError(f"{path}, line {number}: not KEY=VALUE (the line is not shown)")
        values[match.group(1)] = value
    return values


def named_files(pointer, environ, env_path=".env"):
    """The files the key `pointer` names (process environment, else the `.env`): `;` separated, `%VAR%` and `~`
    expanded, later file wins; none when empty or not set."""
    value = environ.get(pointer)
    if value is None:
        value = read_env_file(env_path).get(pointer, "")
    names = {name.upper(): text for name, text in environ.items()}
    parts = (re.sub(r"%([^%]+)%", lambda m: names.get(m.group(1).upper(), m.group(0)), part.strip()) for part in value.split(";"))
    return [Path(part).expanduser() for part in parts if part]


def secrets_files(environ, env_path=".env"):
    return named_files(SECRETS_POINTER, environ, env_path)


def find_setting(name, environ, env_path=".env"):
    """The environment's value, else the secrets files' (the last that holds it), else the settings file's
    (`SETTINGS_FILE`, no default path here), else the `.env`'s."""
    if environ.get(name):
        return environ[name]
    for path in [*reversed(secrets_files(environ, env_path)), *reversed(named_files(SETTINGS_POINTER, environ, env_path))]:
        value = read_env_file(path).get(name)
        if value:
            return value
    return read_env_file(env_path).get(name) or None


def find_key(environ, env_path=".env"):
    key = find_setting("LINEAR_API_KEY", environ, env_path)
    if not key:
        raise LinearError("LINEAR_API_KEY is not set (environment, the files SECRETS_FILES names, the file SETTINGS_FILE names, or .env in the current directory)")
    return key


class PersonalKey:
    """A personal API key, sent bare in the Authorization header."""
    renewable = False

    def __init__(self, key):
        self.key = key

    def header(self, renew=False):
        return self.key


class AppLogin:
    """An OAuth app's `client_credentials` token, sent as `Bearer`. The token lasts 30 days and cannot be
    refreshed, so it is cached per client id outside any repository and fetched again near expiry or on a 401."""
    renewable = True

    def __init__(self, client_id, client_secret, cache_dir):
        self.client_id = client_id
        self.client_secret = client_secret
        self.cache_file = Path(cache_dir) / ("linear-token-" + re.sub(r"[^A-Za-z0-9_-]", "_", client_id) + ".json")

    def header(self, renew=False):
        return "Bearer " + (self._fetch() if renew else self._cached() or self._fetch())

    def _cached(self):
        try:
            cached = json.loads(self.cache_file.read_text(encoding="utf-8"))
            if cached["expires_at"] - RENEW_MARGIN > time.time():
                return cached["access_token"]
        except (OSError, ValueError, KeyError, TypeError):
            pass
        return None

    def _fetch(self):
        body = urllib.parse.urlencode({"grant_type": "client_credentials", "scope": SCOPE,
                                       "client_id": self.client_id, "client_secret": self.client_secret}).encode()
        request = urllib.request.Request(TOKEN_ENDPOINT, data=body,
                                         headers={"Content-Type": "application/x-www-form-urlencoded"})
        try:
            with urllib.request.urlopen(request, timeout=30) as reply:
                granted = json.load(reply)
            token, lifetime = granted["access_token"], float(granted["expires_in"])
        except urllib.error.HTTPError as e:
            raise LinearError(f"Linear refused the app login (HTTP {e.code})") from None
        except OSError as e:
            raise LinearError(f"cannot reach Linear: {getattr(e, 'reason', e)}") from None
        except (ValueError, KeyError, TypeError):
            raise LinearError("Linear's token reply was not understood") from None
        self._store(token, time.time() + lifetime)
        return token

    def _store(self, token, expires_at):
        try:
            self.cache_file.parent.mkdir(parents=True, exist_ok=True)
            tmp = self.cache_file.with_suffix(".tmp")
            tmp.write_text(json.dumps({"access_token": token, "expires_at": expires_at}), encoding="utf-8")
            os.replace(tmp, self.cache_file)
        except OSError:
            pass  # an uncached token still works; the next run fetches again


def cache_dir(environ):
    """Per-user cache folder outside any repository."""
    base = environ.get("LOCALAPPDATA") or environ.get("XDG_CACHE_HOME") or Path(environ.get("HOME") or Path.home()) / ".cache"
    return Path(base) / "efiongs-fomo-linear"


def find_login(environ, env_path=".env"):
    """The app login when `LINEAR_CLIENT_ID` and `LINEAR_CLIENT_SECRET` are set, else the personal key."""
    client_id = find_setting("LINEAR_CLIENT_ID", environ, env_path)
    client_secret = find_setting("LINEAR_CLIENT_SECRET", environ, env_path)
    if client_id and client_secret:
        return AppLogin(client_id, client_secret, cache_dir(environ))
    return PersonalKey(find_key(environ, env_path))


STAND_IN_LOGIN = PersonalKey("stand-in")  # the only login sent to an address other than Linear's


def http_transport(login, endpoint=ENDPOINT):
    """Sends to ``endpoint`` with ``login``; any address but Linear's gets the made-up login, so no real
    key or token is fetched for it or sent to it."""
    if endpoint != ENDPOINT:
        login = STAND_IN_LOGIN

    def post(payload, header):
        request = urllib.request.Request(
            endpoint,
            data=json.dumps(payload).encode(),
            headers={"Authorization": header, "Content-Type": "application/json"},
        )
        with urllib.request.urlopen(request, timeout=30) as reply:
            return json.load(reply)

    def send(payload):
        for renew in (False, True):
            try:
                return post(payload, login.header(renew))
            except urllib.error.HTTPError as e:
                if e.code == 401 and login.renewable and not renew:
                    continue
                try:
                    body = json.load(e)
                except ValueError:
                    body = None
                if isinstance(body, dict) and body.get("errors"):
                    return body
                raise LinearError(f"Linear API returned HTTP {e.code}") from None
            except OSError as e:
                raise LinearError(f"cannot reach Linear: {getattr(e, 'reason', e)}") from None
    return send


def environment_transport(environ):
    """The transport for the login in ``environ`` or `.env`; `LINEAR_API_URL` points it at a stand-in API,
    for which no login is read."""
    endpoint = environ.get("LINEAR_API_URL") or ENDPOINT
    if endpoint != ENDPOINT:
        return http_transport(STAND_IN_LOGIN, endpoint)
    return http_transport(find_login(environ), ENDPOINT)


def query(transport, text, variables=None):
    reply = transport({"query": text, "variables": variables or {}})
    errors = reply.get("errors")
    if errors:
        raise LinearError("Linear error: " + "; ".join(e.get("message", "?") for e in errors))
    return reply["data"]


def get_team(transport, key):
    nodes = query(transport, TEAM_Q, {"key": key})["teams"]["nodes"]
    if not nodes:
        raise LinearError(f"unknown team key: {key}")
    return nodes[0]


def open_issues(transport, team_key):
    """All the team's issues not Done or Canceled, with description and comment bodies (first 50 per issue)."""
    flt = {"team": {"key": {"eq": team_key}}, "state": {"type": {"nin": ["completed", "canceled"]}}}
    nodes, after = [], None
    while True:
        page = query(transport, OPEN_Q, {"filter": flt, "after": after})["issues"]
        nodes += page["nodes"]
        info = page.get("pageInfo") or {}
        if not info.get("hasNextPage"):
            return nodes
        after = info["endCursor"]


def labelled_issues(transport, team_key, labels):
    """The team's issues in any status that carry every given label: identifier, title, status name, createdAt."""
    flt = {"team": {"key": {"eq": team_key}},
           "and": [{"labels": {"name": {"eqIgnoreCase": name}}} for name in labels]}
    nodes, after = [], None
    while True:
        page = query(transport, LABELLED_Q, {"filter": flt, "after": after})["issues"]
        nodes += page["nodes"]
        info = page.get("pageInfo") or {}
        if not info.get("hasNextPage"):
            return nodes
        after = info["endCursor"]


def add_comment(transport, issue, body):
    query(transport, COMMENT_Q, {"input": {"issueId": issue, "body": body}})


def create_issue(transport, team_key, title, description=None, parent=None, labels=(), status=None, assignee=None,
                 priority=None, project=None, milestone=None):
    team = get_team(transport, team_key)
    data = {"teamId": team["id"], "title": title}
    if description:
        data["description"] = description
    if parent:
        data["parentId"] = parent
    if labels:
        data["labelIds"] = [label_id(team, n) for n in labels]
    if status:
        data["stateId"] = state_id(team, status)
    if assignee:
        data["assigneeId"] = resolve_user(transport, assignee)
    if priority:
        data["priority"] = priority_number(priority)
    project_id, milestone_id = project_and_milestone(transport, parent, project, milestone)
    if project_id:
        data["projectId"] = project_id
    if milestone_id:
        data["projectMilestoneId"] = milestone_id
    return query(transport, CREATE_Q, {"input": data})["issueCreate"]["issue"]


def project_and_milestone(transport, parent, project_name, milestone_name):
    """The ids a new issue goes in. A sub-issue follows its parent's project, and its milestone unless the
    project is another one: Linear does not copy them itself."""
    inherited = {}
    if parent:
        inherited = query(transport, PARENT_Q, {"id": parent})["issue"]
        if inherited is None:
            raise LinearError(f"unknown issue: {parent}")
    project = find_project(transport, project_name) if project_name else inherited.get("project")
    if milestone_name:
        if not project:
            raise LinearError("--milestone needs a project: give --project, or a --parent that is in one")
        return project["id"], find_milestone(transport, project, milestone_name)["id"]
    same_project = project and project["id"] == (inherited.get("project") or {}).get("id")
    milestone = inherited.get("projectMilestone") if same_project else None
    return (project or {}).get("id"), (milestone or {}).get("id")


def resolve_item(items, name, kind):
    """The item whose name matches without regard to case; its own spelling is the one to show."""
    for item in items:
        if item["name"].lower() == name.lower():
            return item
    known = ", ".join(i["name"] for i in items)
    raise LinearError(f"unknown {kind} '{name}' (known: {known})")


def resolve(items, name, kind):
    return resolve_item(items, name, kind)["id"]


def priority_number(level):
    try:
        return PRIORITIES[level.lower()]
    except KeyError:
        raise LinearError(f"unknown priority '{level}' (known: {', '.join(PRIORITIES)})") from None


def state_id(team, name):
    return resolve(team["states"]["nodes"], name, "status")


def label_id(team, name):
    return resolve(team["labels"]["nodes"], name, "label")


def find_project(transport, name):
    return resolve_item(query(transport, PROJECTS_Q)["projects"]["nodes"], name, "project")


def project_milestones(transport, project):
    return query(transport, MILESTONES_Q, {"id": project["id"]})["project"]["projectMilestones"]["nodes"]


def find_milestone(transport, project, name):
    return resolve_item(project_milestones(transport, project), name, "milestone")


def team_of_issue(transport, issue):
    node = query(transport, ISSUE_TEAM_Q, {"id": issue})["issue"]
    if node is None:
        raise LinearError(f"unknown issue: {issue}")
    return get_team(transport, node["team"]["key"])


def resolve_user(transport, who, environ=os.environ):
    """`me` is the login's own user; `owner` is the user named by `LINEAR_OWNER`; otherwise one active user
    whose name, display name or email matches (exactly, else by a part of it)."""
    if who.lower() == "me":
        return query(transport, VIEWER_Q)["viewer"]["id"]
    if who.lower() == "owner":
        who = find_setting("LINEAR_OWNER", environ)
        if not who:
            raise LinearError("LINEAR_OWNER is not set (environment, the files SECRETS_FILES names, the file SETTINGS_FILE names, or .env in the current directory)")
    users = [u for u in query(transport, USERS_Q)["users"]["nodes"] if u.get("active", True)]
    needle = who.lower()
    fields = ("name", "displayName", "email")
    for matches in (
        lambda u: any((u.get(f) or "").lower() == needle for f in fields),
        lambda u: any(needle in (u.get(f) or "").lower() for f in fields),
    ):
        found = [u for u in users if matches(u)]
        if len(found) == 1:
            return found[0]["id"]
        if found:
            names = ", ".join(f"{u['name']} <{u.get('email') or '?'}>" for u in found)
            raise LinearError(f"'{who}' matches more than one user ({names})")
    raise LinearError(f"unknown user '{who}'")


def issue_line(node):
    labels = ", ".join(l["name"] for l in node["labels"]["nodes"])
    return f"{node['identifier']}  [{node['state']['name']}]  {node['title']}" + (f"  ({labels})" if labels else "")


def list_line(node):
    milestone = (node.get("projectMilestone") or {}).get("name")
    return issue_line(node) + (f"  [milestone: {milestone}]" if milestone else "")


def in_app_order(children):
    """Sub-issues as the Linear app lists them when ordered by priority: Urgent (1) to Low (4),
    then No priority (0), and by `prioritySortOrder` (what dragging sets) within a priority.
    The API itself returns them newest first."""
    return sorted(children, key=lambda c: (c["priority"] or 5, c["prioritySortOrder"]))


def format_relations(issue):
    forward = [f"{RELATION_FORWARD.get(r['type'], r['type'])} {r['relatedIssue']['identifier']}"
               for r in issue["relations"]["nodes"]]
    inverse = [f"{RELATION_INVERSE.get(r['type'], r['type'])} {r['issue']['identifier']}"
               for r in issue["inverseRelations"]["nodes"]]
    return forward + inverse


def format_issue(issue):
    lines = [issue_line(issue), issue["url"], f"Priority: {issue['priorityLabel']}"]
    if issue["parent"]:
        lines.append(f"Parent: {issue['parent']['identifier']}")
    if issue.get("delegate"):
        lines.append(f"Delegate: {issue['delegate']['name']}")
    if issue["project"]:
        lines.append(f"Project: {issue['project']['name']}")
    if issue.get("projectMilestone"):
        lines.append(f"Milestone: {issue['projectMilestone']['name']}")
    if issue["description"]:
        lines += ["", issue["description"]]
    children = issue["children"]["nodes"]
    if children:
        lines += ["", "Sub-issues:"]
        lines += [f"  {c['identifier']}  [{c['state']['name']}]  {c['title']}" for c in children]
    relations = format_relations(issue)
    if relations:
        lines += ["", "Relations:"] + [f"  {r}" for r in relations]
    attachments = issue["attachments"]["nodes"]
    if attachments:
        lines += ["", "Attachments:"] + [f"  {a['title']}  {a['url']}" for a in attachments]
    comments = issue["comments"]["nodes"]
    if comments:
        lines += ["", "Comments:"]
        for c in comments:
            who = (c["user"] or {}).get("name", "unknown")
            lines.append(f"  {c['createdAt']}  {who}: {c['body']}")
    return "\n".join(lines)


def format_team(team):
    states = "\n".join(f"  {s['name']} ({s['type']})" for s in team["states"]["nodes"])
    labels = "\n".join(f"  {l['name']}" for l in team["labels"]["nodes"]) or "  (none)"
    return f"Team {team['key']}: {team['name']}\nStatuses:\n{states}\nLabels:\n{labels}"


# Each command returns (result, text formatter for the result).
def cmd_team(transport, args):
    return get_team(transport, args.team), format_team


SETUP_STATUSES = ("Backlog", "Todo", "Refined", "In Progress", "In Review", "Done", "Canceled")
SETUP_LABELS = ("refining", "needs owner", "escaped")


def cmd_check_setup(transport, args):
    """Read only: the team query shows the login works. A label counts when the team or the workspace has it.
    Prints names, never a secret."""
    team = get_team(transport, args.team)
    workspace = query(transport, WORKSPACE_LABELS_Q)["issueLabels"]["nodes"]
    have = {
        "status": {n["name"].lower() for n in team["states"]["nodes"]},
        "label": {n["name"].lower() for n in team["labels"]["nodes"] + workspace},
    }
    wanted = [("status", n) for n in SETUP_STATUSES] + [("label", n) for n in SETUP_LABELS + ((args.label,) if args.label else ())]
    missing = [f"{kind} {name}" for kind, name in wanted if name.lower() not in have[kind]]
    if missing:
        raise LinearError(f"team {args.team} is missing: " + ", ".join(missing))
    result = {"team": args.team, "login": "works", "statuses": list(SETUP_STATUSES),
              "labels": [name for kind, name in wanted if kind == "label"]}
    return result, lambda r: (f"Team {r['team']}: login works; statuses present: {', '.join(r['statuses'])}; "
                              f"labels present: {', '.join(r['labels'])}")


def cmd_show(transport, args):
    issue = query(transport, ISSUE_Q, {"id": args.issue})["issue"]
    if issue is None:
        raise LinearError(f"unknown issue: {args.issue}")
    issue["children"]["nodes"] = in_app_order(issue["children"]["nodes"])
    return issue, format_issue


def cmd_list(transport, args):
    flt = {"team": {"key": {"eq": args.team}}}
    if args.status:
        flt["state"] = {"name": {"eqIgnoreCase": args.status}}
    if args.label:
        flt["labels"] = {"name": {"eqIgnoreCase": args.label}}
    if args.top_level:
        flt["parent"] = {"null": True}
    if args.delegate:
        flt["delegate"] = {"id": {"eq": resolve_user(transport, args.delegate)}}
    if args.milestone and not args.project:
        raise LinearError("--milestone needs --project (a milestone belongs to a project)")
    if args.project:
        project = find_project(transport, args.project)
        flt["project"] = {"id": {"eq": project["id"]}}
        if args.milestone:
            flt["projectMilestone"] = {"id": {"eq": find_milestone(transport, project, args.milestone)["id"]}}
    nodes = query(transport, LIST_Q, {"filter": flt})["issues"]["nodes"]
    return nodes, lambda n: "\n".join(list_line(i) for i in n) or "(no issues)"


def read_text_file(path):
    """A UTF-8 file's text without its BOM; a missing, empty or non-UTF-8 file is refused."""
    try:
        text = Path(path).read_bytes().decode("utf-8-sig")
    except (OSError, UnicodeDecodeError) as e:
        raise LinearError(f"cannot read {path}: {getattr(e, 'strerror', None) or 'not UTF-8 text'}")
    if not text:
        raise LinearError(f"cannot read {path}: empty")
    return text


def text_or_file(text, path, text_name, file_name):
    """The text given inline or read from its file; None when neither is given; both is refused."""
    if text is not None and path is not None:
        raise LinearError(f"give {text_name} or {file_name}, not both")
    return text if path is None else read_text_file(path)


def cmd_create(transport, args):
    description = text_or_file(args.description, args.description_file, "--description", "--description-file")
    issue = create_issue(transport, args.team, args.title, description, args.parent, args.label or (),
                         args.status, args.assignee, args.priority, args.project, args.milestone)
    return issue, lambda i: f"Created {i['identifier']}  {i['title']}\n{i['url']}"


def cmd_status(transport, args):
    team = team_of_issue(transport, args.issue)
    target = state_id(team, args.status)  # resolved first: an unknown name changes nothing
    ids = [args.issue]
    if args.with_steps:
        issue = query(transport, ISSUE_Q, {"id": args.issue})["issue"]
        steps = in_app_order(issue["children"]["nodes"])
        ids = [c["identifier"] for c in steps if c["state"]["type"] not in ("completed", "canceled")] + ids
    changed = [query(transport, UPDATE_Q, {"id": i, "input": {"stateId": target}})["issueUpdate"]["issue"] for i in ids]
    if not args.with_steps:
        return changed[0], lambda i: f"{i['identifier']} is now {i['state']['name']}"
    return changed, lambda issues: "\n".join(f"{i['identifier']} is now {i['state']['name']}" for i in issues)


def cmd_priority(transport, args):
    data = query(transport, UPDATE_Q, {"id": args.issue, "input": {"priority": priority_number(args.level)}})
    return data["issueUpdate"]["issue"], lambda i: f"{i['identifier']} priority is now {args.level.lower()}"


SLUG_PREFIX = "Plan slug: "


def with_slug(description, slug):
    """The description with `Plan slug: <slug>` as its first line, replacing one already there."""
    lines = (description or "").split("\n")
    if lines[0].startswith(SLUG_PREFIX):
        lines = lines[1:]
    rest = "\n".join(lines).strip("\n")
    return SLUG_PREFIX + slug + ("\n\n" + rest if rest else "")


def cmd_slug(transport, args):
    issue = query(transport, DESCRIPTION_Q, {"id": args.issue})["issue"]
    if issue is None:
        raise LinearError(f"unknown issue: {args.issue}")
    data = query(transport, UPDATE_Q, {"id": args.issue,
                                      "input": {"description": with_slug(issue["description"], args.slug)}})
    return data["issueUpdate"]["issue"], lambda i: f"{i['identifier']} plan slug is now {args.slug}"


def cmd_edit(transport, args):
    description = text_or_file(args.description, args.description_file, "--description", "--description-file")
    changes = {}
    if args.title is not None:
        changes["title"] = args.title
    if description is not None:
        changes["description"] = description
    if not changes:
        raise LinearError("nothing to change: give --title, --description or --description-file")
    data = query(transport, UPDATE_Q, {"id": args.issue, "input": changes})
    issue = data["issueUpdate"]["issue"]
    if issue is None:
        raise LinearError(f"unknown issue: {args.issue}")
    return issue, lambda i: f"{i['identifier']}  {i['title']}"


def _assign(transport, issue, assignee_id):
    data = query(transport, UPDATE_Q, {"id": issue, "input": {"assigneeId": assignee_id}})
    return data["issueUpdate"]["issue"], lambda i: f"{i['identifier']} is assigned to {(i['assignee'] or {}).get('name', 'nobody')}"


def cmd_assign(transport, args):
    return _assign(transport, args.issue, resolve_user(transport, args.who))


def cmd_unassign(transport, args):
    return _assign(transport, args.issue, None)


def _delegate(transport, issue, delegate_id):
    data = query(transport, UPDATE_Q, {"id": issue, "input": {"delegateId": delegate_id}})
    return data["issueUpdate"]["issue"], lambda i: (
        f"{i['identifier']} is delegated to {i['delegate']['name']}" if i.get("delegate")
        else f"{i['identifier']} has no delegate")


def cmd_delegate(transport, args):
    return _delegate(transport, args.issue, resolve_user(transport, args.who))


def cmd_undelegate(transport, args):
    return _delegate(transport, args.issue, None)


def cmd_comment(transport, args):
    body = text_or_file(args.body, args.body_file, "BODY", "--body-file")
    if body is None:
        raise LinearError("give BODY or --body-file")
    add_comment(transport, args.issue, body)
    return {"issue": args.issue}, lambda r: f"Commented on {r['issue']}"


def _label_change(transport, args, mutation, verb):
    team = team_of_issue(transport, args.issue)
    label = resolve_item(team["labels"]["nodes"], args.name, "label")
    query(transport, mutation, {"id": args.issue, "labelId": label["id"]})
    return {"issue": args.issue, "label": label["name"]}, lambda r: f"Label '{r['label']}' {verb} {r['issue']}"


def cmd_label_add(transport, args):
    return _label_change(transport, args, ADD_LABEL_Q, "added to")


def cmd_label_remove(transport, args):
    return _label_change(transport, args, REMOVE_LABEL_Q, "removed from")


def cmd_label_create(transport, args):
    team = get_team(transport, args.team)
    if any(l["name"].lower() == args.name.lower() for l in team["labels"]["nodes"]):
        raise LinearError(f"label '{args.name}' already exists in team {args.team}")
    data = {"teamId": team["id"], "name": args.name}
    if args.color:
        data["color"] = args.color
    label = query(transport, CREATE_LABEL_Q, {"input": data})["issueLabelCreate"]["issueLabel"]
    return label, lambda l: f"Created label '{l['name']}' in team {args.team}"


def put_file(url, headers, data):
    """Send the bytes to the signed upload URL, which takes no Authorization header."""
    request = urllib.request.Request(url, data=data, headers=headers, method="PUT")
    try:
        urllib.request.urlopen(request, timeout=120).close()
    except urllib.error.HTTPError as e:
        raise LinearError(f"Linear's file store refused the upload (HTTP {e.code})") from None
    except OSError as e:
        raise LinearError(f"cannot reach Linear's file store: {getattr(e, 'reason', e)}") from None


def create_attachment(transport, issue, title, url):
    made = query(transport, ATTACH_Q, {"input": {"issueId": issue, "title": title, "url": url}})["attachmentCreate"]
    if not made or made.get("success") is False or not made.get("attachment"):
        raise LinearError(f"Linear refused to attach '{title}' to {issue}")
    return made["attachment"]


def cmd_attach(transport, args):
    path = Path(args.path)
    try:
        data = path.read_bytes()
    except OSError as e:
        raise LinearError(f"cannot read {args.path}: {e.strerror or e}") from None
    content_type = mimetypes.guess_type(path.name)[0] or "application/octet-stream"
    slot = query(transport, FILE_UPLOAD_Q, {"contentType": content_type, "filename": path.name,
                                            "size": len(data)})["fileUpload"]["uploadFile"]
    headers = {h["key"]: h["value"] for h in slot["headers"]}
    put_file(slot["uploadUrl"], {"Content-Type": content_type, **headers}, data)
    attachment = create_attachment(transport, args.issue, args.title or path.name, slot["assetUrl"])
    return attachment, lambda a: f"Attached '{a['title']}' to {args.issue}\n{a['url']}"


def cmd_link(transport, args):
    # Linear keeps one attachment per issue and address: a second call updates the title.
    attachment = create_attachment(transport, args.issue, args.title, args.url)
    return attachment, lambda a: f"Linked '{a['title']}' to {args.issue}\n{a['url']}"


def issue_family(transport, issue):
    """The issue and its sub-issues, each with its project and milestone."""
    family = query(transport, ISSUE_FAMILY_Q, {"id": issue})["issue"]
    if family is None:
        raise LinearError(f"unknown issue: {issue}")
    return [family] + family["children"]["nodes"]


def _update_all(transport, family, changes):
    return [query(transport, UPDATE_Q, {"id": i["identifier"], "input": changes})["issueUpdate"]["issue"]
            for i in family]


def cmd_project(transport, args):
    project = find_project(transport, args.name)
    family = issue_family(transport, args.issue)
    # Linear drops an issue's milestone when it moves to another project.
    dropped = {i["identifier"]: i["projectMilestone"]["name"] for i in family
               if i.get("projectMilestone") and (i.get("project") or {}).get("id") != project["id"]}
    issues = _update_all(transport, family, {"projectId": project["id"]})

    def line(i):
        note = f" (milestone '{dropped[i['identifier']]}' dropped)" if i["identifier"] in dropped else ""
        return f"{i['identifier']} is in project {project['name']}{note}"
    return issues, lambda done: "\n".join(line(i) for i in done)


def cmd_milestone(transport, args):
    if bool(args.name) == args.clear:
        raise LinearError("give a milestone name, or --clear")
    family = issue_family(transport, args.issue)
    project = family[0].get("project")
    if not project:
        raise LinearError(f"{args.issue} is in no project (a milestone belongs to a project)")
    milestone = None if args.clear else find_milestone(transport, project, args.name)
    issues = _update_all(transport, family, {"projectMilestoneId": milestone and milestone["id"]})
    return issues, lambda done: "\n".join(
        f"{i['identifier']} is in milestone '{milestone['name']}'" if milestone
        else f"{i['identifier']} has no milestone" for i in done)


def cmd_milestones(transport, args):
    nodes = sorted(project_milestones(transport, find_project(transport, args.project)), key=lambda m: m["sortOrder"])
    return nodes, lambda ms: "\n".join(f"{m['name']}  {round((m['progress'] or 0) * 100)}%" for m in ms) or "(no milestones)"


def _refuse_taken(project, milestones, name, same=None):
    """A case-only change of the milestone `same` is not a clash."""
    if any(m["name"].lower() == name.lower() and m is not same for m in milestones):
        raise LinearError(f"milestone '{name}' already exists in project {project['name']}")


def cmd_milestone_create(transport, args):
    project = find_project(transport, args.project)
    milestones = project_milestones(transport, project)
    _refuse_taken(project, milestones, args.name)
    data = {"projectId": project["id"], "name": args.name}
    if args.description:
        data["description"] = args.description
    if args.target_date:
        data["targetDate"] = args.target_date
    if milestones:  # a new milestone goes after the others
        data["sortOrder"] = max(m["sortOrder"] for m in milestones) + 1000
    made = query(transport, CREATE_MILESTONE_Q, {"input": data})["projectMilestoneCreate"]["projectMilestone"]
    return made, lambda m: f"Created milestone '{m['name']}' in project {project['name']}"


SUMMARY_LIMIT = 255  # Linear's project summary (`description`)


def cmd_project_create(transport, args):
    if args.description and len(args.description) > SUMMARY_LIMIT:
        raise LinearError(f"the summary is {len(args.description)} characters; Linear's limit is {SUMMARY_LIMIT}")
    teams = [get_team(transport, key) for key in args.team]
    listed = query(transport, PROJECT_NAMES_Q)["projects"]
    if listed["pageInfo"]["hasNextPage"]:
        raise LinearError("more than 100 projects: the name check cannot be complete, nothing created")
    for p in listed["nodes"]:
        if p["name"].lower() == args.name.lower():
            raise LinearError(f"archived project '{p['name']}' exists: {p['url']}" if p.get("archivedAt")
                              else f"project '{p['name']}' already exists")
    data = {"name": args.name, "teamIds": [t["id"] for t in teams]}
    if args.description:
        data["description"] = args.description
    made = query(transport, CREATE_PROJECT_Q, {"input": data})["projectCreate"]["project"]
    keys = ", ".join(t["key"] for t in teams)
    return made, lambda p: f"Created project '{p['name']}' in teams {keys}\n{p['url']}"


def cmd_milestone_rename(transport, args):
    project = find_project(transport, args.project)
    milestones = project_milestones(transport, project)
    milestone = resolve_item(milestones, args.old, "milestone")
    _refuse_taken(project, milestones, args.new, same=milestone)
    data = query(transport, UPDATE_MILESTONE_Q, {"id": milestone["id"], "input": {"name": args.new}})
    return (data["projectMilestoneUpdate"]["projectMilestone"],
            lambda m: f"Renamed milestone '{milestone['name']}' to '{m['name']}'")


def cmd_relate(transport, args):
    query(transport, RELATE_Q, {"input": {"issueId": args.issue, "relatedIssueId": args.other, "type": args.type}})
    result = {"issue": args.issue, "other": args.other, "type": args.type}
    return result, lambda r: f"{r['issue']} {RELATE_SENTENCE[r['type']]} {r['other']}"


GUIDE_LINE = "Guide: efiongs-fomo-prose/references/issue-writing.md"


def build_parser():
    p = argparse.ArgumentParser(prog="linear.py", description="Linear issues through the GraphQL API.")
    p.add_argument("--json", action="store_true", help="print the result as JSON")
    sub = p.add_subparsers(dest="command", required=True)

    def add(name, func, helptext, team=False, issue=False):
        s = sub.add_parser(name, help=helptext)
        s.set_defaults(func=func)
        if team:
            s.add_argument("--team", required=True, help="team key, e.g. ABC")
        if issue:
            s.add_argument("issue", help="issue identifier, e.g. ABC-12")
        return s

    s = add("check-setup", cmd_check_setup, "check the login works and the team has the statuses and labels the workflow needs (read only)", team=True)
    s.add_argument("--label", help="the project label too, when the project uses one")
    add("team", cmd_team, "show a team's statuses and labels", team=True)
    add("show", cmd_show, "show an issue with its project, relations, attachments, sub-issues and comments", issue=True)
    s = add("list", cmd_list, "list a team's issues", team=True)
    s.add_argument("--status")
    s.add_argument("--label")
    s.add_argument("--top-level", action="store_true", help="leave out sub-issues")
    s.add_argument("--delegate", help="only issues delegated to `me`, `owner`, or a user's name, display name or email")
    s.add_argument("--project", help="only issues in this project (name in any case)")
    s.add_argument("--milestone", help="only issues in this milestone of --project (name in any case)")
    s = add("create", cmd_create, "create an issue (a sub-issue with --parent)", team=True)
    s.add_argument("title")
    s.add_argument("--description")
    s.add_argument("--description-file", help="read the description from this UTF-8 file")
    s.add_argument("--parent", help="parent issue identifier")
    s.add_argument("--label", action="append", help="label name (repeatable)")
    s.add_argument("--status")
    s.add_argument("--assignee", help="`me`, `owner`, or a user's name, display name or email")
    s.add_argument("--priority", help="urgent, high, medium, low or none")
    s.add_argument("--project", help="project name (any case)")
    s.add_argument("--milestone", help="milestone name in the issue's project (any case)")
    s.epilog = GUIDE_LINE
    s = add("priority", cmd_priority, "set an issue's priority", issue=True)
    s.add_argument("level", help="urgent, high, medium, low or none")
    s = add("status", cmd_status, "set an issue's status", issue=True)
    s.add_argument("status")
    s.add_argument("--with-steps", action="store_true", help="also set its sub-issues that are not Done or Canceled, then the issue")
    s = add("slug", cmd_slug, "set the `Plan slug:` first line of an issue's description", issue=True)
    s.add_argument("slug")
    s = add("edit", cmd_edit, "change an issue's title and/or description", issue=True)
    s.add_argument("--title")
    s.add_argument("--description")
    s.add_argument("--description-file", help="read the new description from this UTF-8 file")
    s = add("attach", cmd_attach, "upload a file and add it to an issue's attachments", issue=True)
    s.add_argument("path")
    s.add_argument("--title", help="attachment title (default: the file name)")
    s = add("link", cmd_link, "add a link to an issue's attachments (again with the same address: one link, new title)", issue=True)
    s.add_argument("url")
    s.add_argument("--title", required=True, help="link title")
    s = add("project", cmd_project, "put an issue and its sub-issues in a project", issue=True)
    s.add_argument("name", help="project name (any case)")
    s = add("milestone", cmd_milestone, "put an issue and its sub-issues in a milestone of their project, or --clear it", issue=True)
    s.add_argument("name", nargs="?", help="milestone name (any case)")
    s.add_argument("--clear", action="store_true", help="remove the milestone instead")
    s = add("milestones", cmd_milestones, "list a project's milestones with their progress")
    s.add_argument("--project", required=True, help="project name (any case)")
    s = add("project-create", cmd_project_create, "create a project in one or more teams")
    s.add_argument("name")
    s.add_argument("--team", action="append", required=True, help="team key; repeat for a project in several teams")
    s.add_argument("--description", help="the project's short summary (255 characters at most)")
    s = add("milestone-create", cmd_milestone_create, "create a project milestone (after the existing ones)")
    s.add_argument("--project", required=True, help="project name (any case)")
    s.add_argument("name")
    s.add_argument("--description")
    s.add_argument("--target-date", help="YYYY-MM-DD")
    s = add("milestone-rename", cmd_milestone_rename, "rename a project milestone")
    s.add_argument("--project", required=True, help="project name (any case)")
    s.add_argument("old", help="current milestone name (any case)")
    s.add_argument("new")
    s = add("relate", cmd_relate, "relate two issues (ISSUE blocks/duplicates/is related to OTHER)", issue=True)
    s.add_argument("other", help="the other issue identifier")
    s.add_argument("--type", choices=sorted(RELATE_SENTENCE), default="related")
    s = add("assign", cmd_assign, "assign an issue to a user", issue=True)
    s.add_argument("who", help="`me`, `owner`, or a user's name, display name or email")
    add("unassign", cmd_unassign, "clear an issue's assignee", issue=True)
    s = add("delegate", cmd_delegate, "delegate an issue to a user or app (the assignee stays)", issue=True)
    s.add_argument("who", help="`me`, `owner`, or a user's name, display name or email")
    add("undelegate", cmd_undelegate, "clear an issue's delegate", issue=True)
    s = add("comment", cmd_comment, "add a comment", issue=True)
    s.add_argument("body", nargs="?")
    s.add_argument("--body-file", help="read the comment from this UTF-8 file, in place of BODY")
    s.epilog = GUIDE_LINE
    s = add("label-add", cmd_label_add, "add a label to an issue", issue=True)
    s.add_argument("name")
    s = add("label-remove", cmd_label_remove, "remove a label from an issue", issue=True)
    s.add_argument("name")
    s = add("label-create", cmd_label_create, "create a team label", team=True)
    s.add_argument("name")
    s.add_argument("--color", help="hex colour, e.g. #e5484d")
    return p


def run(args, transport):
    result, formatter = args.func(transport, args)
    return json.dumps(result, indent=2) if args.json else formatter(result)


def main(argv=None):
    args = build_parser().parse_args(argv)
    try:
        print(run(args, environment_transport(os.environ)))
    except LinearError as e:
        print(f"error: {e}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
