import importlib.util
import io
import json
import urllib.error
import urllib.parse
from pathlib import Path

import pytest

SCRIPT = Path(__file__).parents[2] / "skills/efiongs-fomo-linear/scripts/linear.py"
spec = importlib.util.spec_from_file_location("linear", SCRIPT)
linear = importlib.util.module_from_spec(spec)
spec.loader.exec_module(linear)

TEAM = {
    "id": "team-1", "key": "ABC", "name": "Test team",
    "states": {"nodes": [{"id": "s1", "name": "Todo", "type": "unstarted"},
                         {"id": "s2", "name": "In Review", "type": "started"}]},
    "labels": {"nodes": [{"id": "l1", "name": "Bug"}]},
}
ISSUE = {
    "id": "i1", "identifier": "ABC-1", "title": "Do it", "description": "Details", "url": "http://x/ABC-1",
    "priority": 3, "priorityLabel": "Medium",
    "state": {"name": "Todo"}, "team": {"key": "ABC"}, "labels": {"nodes": [{"name": "Bug"}]},
    "parent": {"identifier": "ABC-0"},
    "children": {"nodes": [{"identifier": "ABC-2", "title": "Sub", "priority": 0, "prioritySortOrder": 0.0,
                            "state": {"name": "Todo"}}]},
    "comments": {"nodes": [{"body": "hi", "createdAt": "t0", "user": {"name": "Ann"}}]},
    "project": None, "relations": {"nodes": []}, "inverseRelations": {"nodes": []}, "attachments": {"nodes": []},
}


class Fake:
    """Stand-in transport: replies by the operation named in the query text."""

    def __init__(self, **replies):
        self.replies = replies
        self.calls = []

    def __call__(self, payload):
        self.calls.append(payload)
        for marker, data in self.replies.items():
            if marker in payload["query"]:
                return data if "errors" in data else {"data": data}
        raise AssertionError("unexpected query: " + payload["query"])


def run(fake, *argv):
    return linear.run(linear.build_parser().parse_args(argv), fake)


def test_team_lists_statuses_and_labels():
    out = run(Fake(teams={"teams": {"nodes": [TEAM]}}), "team", "--team", "ABC")
    assert "Todo (unstarted)" in out and "In Review" in out and "  Bug" in out


def test_unknown_team_is_an_error():
    with pytest.raises(linear.LinearError, match="unknown team key: ZZZ"):
        run(Fake(teams={"teams": {"nodes": []}}), "team", "--team", "ZZZ")


def test_show_includes_children_and_comments():
    out = run(Fake(issue={"issue": ISSUE}), "show", "ABC-1")
    for text in ("ABC-1", "Parent: ABC-0", "Details", "ABC-2", "Ann: hi"):
        assert text in out


def test_show_lists_sub_issues_in_the_apps_order():
    def child(n, **order):
        return {"identifier": f"ABC-{n}", "title": f"Step {n}", "state": {"name": "Todo"}, **order}

    # The API returns newest first; the app orders by priority (No priority last), then by
    # prioritySortOrder, which dragging sets.
    nodes = [child(5, priority=0, prioritySortOrder=-10.0), child(4, priority=0, prioritySortOrder=-20.5),
             child(3, priority=4, prioritySortOrder=99.0), child(2, priority=1, prioritySortOrder=50.0)]
    issue = {**ISSUE, "children": {"nodes": nodes}}
    fake = Fake(issue={"issue": issue})
    positions = [run(fake, "show", "ABC-1").index(f"ABC-{n}  ") for n in (2, 3, 4, 5)]
    assert positions == sorted(positions)
    listed = json.loads(run(fake, "--json", "show", "ABC-1"))["children"]["nodes"]
    assert [c["identifier"] for c in listed] == ["ABC-2", "ABC-3", "ABC-4", "ABC-5"]


def test_show_unknown_issue():
    with pytest.raises(linear.LinearError, match="unknown issue: ABC-9"):
        run(Fake(issue={"issue": None}), "show", "ABC-9")


def test_create_sub_issue_resolves_team_label_and_status():
    fake = Fake(teams={"teams": {"nodes": [TEAM]}},
                issueCreate={"issueCreate": {"issue": {"identifier": "ABC-3", "title": "T", "url": "u"}}},
                issue={"issue": {"project": None, "projectMilestone": None}})  # the parent, looked up last
    out = run(fake, "create", "--team", "ABC", "T", "--parent", "ABC-1", "--label", "bug", "--status", "todo")
    assert out.startswith("Created ABC-3")
    assert fake.calls[-1]["variables"]["input"] == {
        "teamId": "team-1", "title": "T", "parentId": "ABC-1", "labelIds": ["l1"], "stateId": "s1"}


def test_status_resolves_against_the_issues_team():
    fake = Fake(**{"id team": {"issue": {"id": "i1", "team": {"key": "ABC"}}}},
                teams={"teams": {"nodes": [TEAM]}},
                issueUpdate={"issueUpdate": {"issue": {"identifier": "ABC-1", "state": {"name": "In Review"}}}})
    assert run(fake, "status", "ABC-1", "in review") == "ABC-1 is now In Review"
    assert fake.calls[-1]["variables"] == {"id": "ABC-1", "input": {"stateId": "s2"}}


def test_unknown_status_names_the_known_ones():
    fake = Fake(**{"id team": {"issue": {"id": "i1", "team": {"key": "ABC"}}}}, teams={"teams": {"nodes": [TEAM]}})
    with pytest.raises(linear.LinearError, match=r"unknown status 'Nope' \(known: Todo, In Review\)"):
        run(fake, "status", "ABC-1", "Nope")


def test_comment_sends_body():
    fake = Fake(commentCreate={"commentCreate": {"success": True}})
    run(fake, "comment", "ABC-1", "hello")
    assert fake.calls[0]["variables"] == {"input": {"issueId": "ABC-1", "body": "hello"}}


@pytest.mark.parametrize("command,mutation", [("label-add", "issueAddLabel"), ("label-remove", "issueRemoveLabel")])
def test_label_add_and_remove_resolve_label_name(command, mutation):
    fake = Fake(**{"id team": {"issue": {"id": "i1", "team": {"key": "ABC"}}}}, teams={"teams": {"nodes": [TEAM]}},
                **{mutation: {mutation: {"success": True}}})
    run(fake, command, "ABC-1", "bug")
    assert mutation in fake.calls[-1]["query"]
    assert fake.calls[-1]["variables"] == {"id": "ABC-1", "labelId": "l1"}


def test_label_create_refuses_existing_name():
    with pytest.raises(linear.LinearError, match="already exists"):
        run(Fake(teams={"teams": {"nodes": [TEAM]}}), "label-create", "--team", "ABC", "BUG")


def test_label_create_new_name():
    fake = Fake(teams={"teams": {"nodes": [TEAM]}},
                issueLabelCreate={"issueLabelCreate": {"issueLabel": {"id": "l2", "name": "needs owner"}}})
    assert run(fake, "label-create", "--team", "ABC", "needs owner") == "Created label 'needs owner' in team ABC"
    assert fake.calls[-1]["variables"]["input"] == {"teamId": "team-1", "name": "needs owner"}


def test_list_filters_by_status_and_label():
    node = {"identifier": "ABC-1", "title": "A", "state": {"name": "Todo"}, "labels": {"nodes": []}}
    fake = Fake(issues={"issues": {"nodes": [node]}})
    assert run(fake, "list", "--team", "ABC", "--status", "Todo", "--label", "Bug") == "ABC-1  [Todo]  A"
    assert fake.calls[0]["variables"]["filter"] == {
        "team": {"key": {"eq": "ABC"}},
        "state": {"name": {"eqIgnoreCase": "Todo"}},
        "labels": {"name": {"eqIgnoreCase": "Bug"}},
    }


def test_json_output():
    out = run(Fake(teams={"teams": {"nodes": [TEAM]}}), "--json", "team", "--team", "ABC")
    assert '"key": "ABC"' in out


def test_graphql_errors_become_one_line():
    fake = Fake(teams={"errors": [{"message": "bad"}, {"message": "worse"}]})
    with pytest.raises(linear.LinearError, match="Linear error: bad; worse"):
        run(fake, "team", "--team", "ABC")


def test_key_prefers_environment_over_env_file(tmp_path):
    env = tmp_path / ".env"
    env.write_text('# c\nOTHER=1\nLINEAR_API_KEY="from-file"\n')
    assert linear.find_key({"LINEAR_API_KEY": "from-env"}, env) == "from-env"
    assert linear.find_key({}, env) == "from-file"


def test_login_comes_from_the_secrets_files_between_environment_and_env_file(tmp_path, monkeypatch):
    monkeypatch.setenv("HOME", str(tmp_path))
    monkeypatch.setenv("USERPROFILE", str(tmp_path))
    (tmp_path / "shared.env").write_text("LINEAR_CLIENT_ID=shared-id\nLINEAR_CLIENT_SECRET = 'shared-secret' # c\n")
    (tmp_path / "me.env").write_text("LINEAR_CLIENT_ID=my-id\n")
    env = tmp_path / ".env"
    env.write_text("SECRETS_FILES=%DIR%/shared.env;~/me.env;%DIR%/absent.env\nLINEAR_CLIENT_ID=old\nLINEAR_API_KEY=stale\n")
    environ = {"DIR": str(tmp_path), "LOCALAPPDATA": str(tmp_path)}
    login = linear.find_login(environ, env)
    assert (login.client_id, login.client_secret) == ("my-id", "shared-secret")
    assert linear.find_setting("LINEAR_CLIENT_ID", {**environ, "LINEAR_CLIENT_ID": "run"}, env) == "run"
    assert linear.find_setting("LINEAR_API_KEY", {**environ, "SECRETS_FILES": ""}, env) == "stale"
    assert linear.find_setting("LINEAR_CLIENT_ID", {**environ, "SECRETS_FILES": ""}, env) == "old"


def test_settings_file_is_read_between_the_secrets_files_and_the_env_file(tmp_path):
    (tmp_path / "secrets.env").write_text("LINEAR_API_KEY=login\nCAP=from-secrets\n")
    (tmp_path / "settings.env").write_text("LINEAR_OWNER=owner@example.invalid\nCAP=from-settings\n")
    env = tmp_path / ".env"
    env.write_text(f"SECRETS_FILES={tmp_path / 'secrets.env'}\nSETTINGS_FILE={tmp_path / 'settings.env'}\nLINEAR_OWNER=from-env-file\n")
    assert linear.find_setting("LINEAR_OWNER", {}, env) == "owner@example.invalid"
    assert linear.find_setting("CAP", {}, env) == "from-secrets"
    assert linear.find_setting("LINEAR_OWNER", {"LINEAR_OWNER": "run"}, env) == "run"
    assert linear.find_setting("LINEAR_OWNER", {"SETTINGS_FILE": ""}, env) == "from-env-file"  # empty names no file


def test_secrets_file_line_outside_the_subset_is_refused_by_number_only(tmp_path):
    bad = tmp_path / "bad.env"
    bad.write_text("# c\nexport TOKEN=hidden-text\n")
    with pytest.raises(linear.LinearError, match=r"bad\.env, line 2: not KEY=VALUE") as raised:
        linear.find_key({"SECRETS_FILES": str(bad)}, tmp_path / ".env")
    assert "hidden-text" not in str(raised.value)


def test_missing_key_message_has_no_value(tmp_path):
    with pytest.raises(linear.LinearError, match="LINEAR_API_KEY is not set"):
        linear.find_key({}, tmp_path / "missing.env")


USERS = {"users": {"nodes": [
    {"id": "u1", "name": "Ann Lee", "displayName": "ann", "email": "ann@x.io", "active": True},
    {"id": "u2", "name": "Bob Lee", "displayName": "bob", "email": "bob@x.io", "active": True},
    {"id": "u3", "name": "Old Ann", "displayName": "oldann", "email": "old@x.io", "active": False},
]}}
ASSIGNED = {"issueUpdate": {"issue": {"identifier": "ABC-1", "state": {"name": "Todo"}, "assignee": {"name": "Ann Lee"}}}}


def test_assign_me_uses_the_keys_own_user():
    fake = Fake(viewer={"viewer": {"id": "me1", "name": "Ann Lee"}}, issueUpdate=ASSIGNED)
    assert run(fake, "assign", "ABC-1", "me") == "ABC-1 is assigned to Ann Lee"
    assert fake.calls[-1]["variables"] == {"id": "ABC-1", "input": {"assigneeId": "me1"}}


@pytest.mark.parametrize("who", ["ann@x.io", "ANN", "Ann Lee", "ann"])
def test_assign_matches_one_active_user(who):
    fake = Fake(users=USERS, issueUpdate=ASSIGNED)
    run(fake, "assign", "ABC-1", who)
    assert fake.calls[-1]["variables"]["input"] == {"assigneeId": "u1"}


def test_assign_ambiguous_lists_candidates():
    with pytest.raises(linear.LinearError, match="more than one user.*Ann Lee.*Bob Lee"):
        run(Fake(users=USERS), "assign", "ABC-1", "lee")


def test_assign_unknown_user():
    with pytest.raises(linear.LinearError, match="unknown user 'zed'"):
        run(Fake(users=USERS), "assign", "ABC-1", "zed")


def test_unassign_clears_the_assignee():
    fake = Fake(issueUpdate={"issueUpdate": {"issue": {"identifier": "ABC-1", "state": {"name": "Todo"}, "assignee": None}}})
    assert run(fake, "unassign", "ABC-1") == "ABC-1 is assigned to nobody"
    assert fake.calls[-1]["variables"]["input"] == {"assigneeId": None}


def test_create_with_assignee():
    fake = Fake(teams={"teams": {"nodes": [TEAM]}}, viewer={"viewer": {"id": "me1", "name": "A"}},
                issueCreate={"issueCreate": {"issue": {"identifier": "ABC-3", "title": "T", "url": "u"}}})
    run(fake, "create", "--team", "ABC", "T", "--assignee", "me")
    assert fake.calls[-1]["variables"]["input"]["assigneeId"] == "me1"


def test_open_issues_pages_through_the_open_issues_with_descriptions_and_comments():
    node = {"identifier": "ABC-1", "title": "A", "description": "d", "url": "u",
            "state": {"name": "Todo", "type": "unstarted"}, "comments": {"nodes": [{"body": "c"}]}}
    pages = iter([{"nodes": [node], "pageInfo": {"hasNextPage": True, "endCursor": "c1"}},
                  {"nodes": [dict(node, identifier="ABC-2")], "pageInfo": {"hasNextPage": False, "endCursor": None}}])
    calls = []

    def transport(payload):
        calls.append(payload)
        return {"data": {"issues": next(pages)}}

    assert [i["identifier"] for i in linear.open_issues(transport, "ABC")] == ["ABC-1", "ABC-2"]
    assert calls[0]["variables"] == {"filter": {
        "team": {"key": {"eq": "ABC"}}, "state": {"type": {"nin": ["completed", "canceled"]}}}, "after": None}
    assert calls[1]["variables"]["after"] == "c1"
    assert "description" in calls[0]["query"] and "comments" in calls[0]["query"]


def test_labelled_issues_needs_every_label_in_any_status_and_pages_past_100():
    node = {"identifier": "ABC-1", "title": "A", "createdAt": "2026-11-02T10:00:00.000Z", "state": {"name": "Done"}}
    pages = iter([{"nodes": [node], "pageInfo": {"hasNextPage": True, "endCursor": "c1"}},
                  {"nodes": [dict(node, identifier="ABC-2")], "pageInfo": {"hasNextPage": False, "endCursor": None}}])
    calls = []

    def transport(payload):
        calls.append(payload)
        return {"data": {"issues": next(pages)}}

    found = linear.labelled_issues(transport, "ABC", ["app", "escaped"])
    assert [i["identifier"] for i in found] == ["ABC-1", "ABC-2"]
    assert found[0]["createdAt"] == "2026-11-02T10:00:00.000Z"
    assert calls[0]["variables"]["filter"] == {"team": {"key": {"eq": "ABC"}}, "and": [
        {"labels": {"name": {"eqIgnoreCase": "app"}}}, {"labels": {"name": {"eqIgnoreCase": "escaped"}}}]}
    assert calls[1]["variables"]["after"] == "c1"
    assert "first: 100" in calls[0]["query"] and "createdAt" in calls[0]["query"]


def test_linear_api_url_redirects_the_transport(monkeypatch):
    seen = []

    class Reply:
        def __enter__(self):
            return self

        def __exit__(self, *exc):
            return False

        def read(self, *args):
            return b'{"data": {}}'

    monkeypatch.setattr(linear.urllib.request, "urlopen", lambda request, timeout: seen.append(request) or Reply())
    send = linear.environment_transport({"LINEAR_API_KEY": "k", "LINEAR_API_URL": "http://localhost:1/graphql"})
    send({"query": "q"})
    assert seen[0].full_url == "http://localhost:1/graphql"


def test_show_displays_the_priority():
    assert "Priority: Medium" in run(Fake(issue={"issue": ISSUE}), "show", "ABC-1")


def test_create_with_priority_sends_linears_number():
    fake = Fake(teams={"teams": {"nodes": [TEAM]}},
                issueCreate={"issueCreate": {"issue": {"identifier": "ABC-3", "title": "T", "url": "u"}}})
    run(fake, "create", "--team", "ABC", "T", "--priority", "High")
    assert fake.calls[-1]["variables"]["input"]["priority"] == 2


def test_priority_command_sets_the_number():
    fake = Fake(issueUpdate={"issueUpdate": {"issue": {"identifier": "ABC-1", "state": {"name": "Todo"}}}})
    assert run(fake, "priority", "ABC-1", "urgent") == "ABC-1 priority is now urgent"
    assert fake.calls[-1]["variables"] == {"id": "ABC-1", "input": {"priority": 1}}


def test_unknown_priority_lists_the_levels():
    with pytest.raises(linear.LinearError, match="unknown priority 'soon' .known: none, urgent, high, medium, low"):
        run(Fake(), "priority", "ABC-1", "soon")


def test_slug_is_prepended_to_the_description():
    fake = Fake(**{"identifier description": {"issue": {"identifier": "ABC-1", "description": "Details"}},
                   "issueUpdate": {"issueUpdate": {"success": True, "issue": {"identifier": "ABC-1"}}}})
    assert run(fake, "slug", "ABC-1", "abc-1-do-it") == "ABC-1 plan slug is now abc-1-do-it"
    assert fake.calls[-1]["variables"] == {"id": "ABC-1",
                                           "input": {"description": "Plan slug: abc-1-do-it\n\nDetails"}}


def test_slug_replaces_an_existing_slug_line():
    assert linear.with_slug("Plan slug: old\n\nDetails", "new") == "Plan slug: new\n\nDetails"
    assert linear.with_slug("", "new") == "Plan slug: new"


EDITED = {"issueUpdate": {"success": True, "issue": {"identifier": "ABC-1", "title": "New title"}}}


def edit_input(fake):
    assert len(fake.calls) == 1
    return fake.calls[0]["variables"]["input"]


def test_edit_title_changes_only_the_title():
    fake = Fake(issueUpdate=EDITED)
    assert run(fake, "edit", "ABC-1", "--title", "New title") == "ABC-1  New title"
    assert fake.calls[0]["variables"]["id"] == "ABC-1"
    assert edit_input(fake) == {"title": "New title"}


def test_edit_description_changes_only_the_description():
    fake = Fake(issueUpdate=EDITED)
    run(fake, "edit", "ABC-1", "--description", "Fresh text")
    assert edit_input(fake) == {"description": "Fresh text"}


def test_edit_reads_the_description_from_a_utf8_file(tmp_path):
    path = tmp_path / "d.md"
    path.write_bytes("# Plan\n\nnaïve → ok\n".encode("utf-8"))
    fake = Fake(issueUpdate=EDITED)
    run(fake, "edit", "ABC-1", "--description-file", str(path))
    assert edit_input(fake) == {"description": "# Plan\n\nnaïve → ok\n"}


def test_edit_title_and_description_together():
    fake = Fake(issueUpdate=EDITED)
    run(fake, "edit", "ABC-1", "--title", "New title", "--description", "Fresh text")
    assert edit_input(fake) == {"title": "New title", "description": "Fresh text"}


def test_edit_json_prints_the_raw_issue():
    out = run(Fake(issueUpdate=EDITED), "--json", "edit", "ABC-1", "--title", "New title")
    assert json.loads(out) == {"identifier": "ABC-1", "title": "New title"}


def test_edit_without_a_change_is_an_error_and_sends_nothing():
    fake = Fake()
    with pytest.raises(linear.LinearError, match="nothing to change"):
        run(fake, "edit", "ABC-1")
    assert fake.calls == []


def test_edit_refuses_description_and_description_file_together(tmp_path):
    fake = Fake()
    with pytest.raises(linear.LinearError, match="not both"):
        run(fake, "edit", "ABC-1", "--description", "x", "--description-file", str(tmp_path / "d.md"))
    assert fake.calls == []


def test_edit_unreadable_description_file_is_an_error(tmp_path):
    bad = tmp_path / "bad.md"
    bad.write_bytes(bytes([0xFF, 0xFE, 0x41]))
    fake = Fake()
    for path, match in ((tmp_path / "missing.md", "cannot read .*missing.md"), (bad, "cannot read .*bad.md")):
        with pytest.raises(linear.LinearError, match=match):
            run(fake, "edit", "ABC-1", "--description-file", str(path))
    assert fake.calls == []


def test_create_and_comment_send_the_files_text_unchanged(tmp_path):
    text = "# Plan\n\n- naïve → ok\n\n    code\n"
    path = tmp_path / "t.md"
    path.write_bytes(text.encode("utf-8"))
    fake = Fake(teams={"teams": {"nodes": [TEAM]}}, issueCreate=CREATED)
    run(fake, "create", "--team", "ABC", "T", "--description-file", str(path))
    assert fake.calls[-1]["variables"]["input"]["description"] == text
    fake = Fake(commentCreate={"commentCreate": {"success": True}})
    run(fake, "comment", "ABC-1", "--body-file", str(path))
    assert fake.calls[0]["variables"] == {"input": {"issueId": "ABC-1", "body": text}}


def test_files_lose_a_bom_for_create_comment_and_edit(tmp_path):
    path = tmp_path / "b.md"
    path.write_bytes(b"\xef\xbb\xbfhello\n")
    fake = Fake(teams={"teams": {"nodes": [TEAM]}}, issueCreate=CREATED, commentCreate={"commentCreate": {}},
                issueUpdate=EDITED)
    run(fake, "create", "--team", "ABC", "T", "--description-file", str(path))
    run(fake, "comment", "ABC-1", "--body-file", str(path))
    run(fake, "edit", "ABC-1", "--description-file", str(path))
    sent = [c["variables"]["input"] for c in fake.calls if "teams" not in c["query"]]
    assert [i.get("description", i.get("body")) for i in sent] == ["hello\n"] * 3


@pytest.mark.parametrize("argv", [("create", "--team", "ABC", "T", "--description-file"),
                                  ("comment", "ABC-1", "--body-file")])
def test_create_and_comment_refuse_a_bad_file_and_send_nothing(tmp_path, argv):
    empty, bad = tmp_path / "empty.md", tmp_path / "bad.md"
    empty.write_bytes(b"")
    bad.write_bytes(bytes([0xFF, 0xFE, 0x41]))
    for path in (tmp_path / "missing.md", empty, bad):
        fake = Fake()
        with pytest.raises(linear.LinearError, match=f"cannot read .*{path.name}"):
            run(fake, *argv, str(path))
        assert fake.calls == []


def test_create_and_comment_refuse_text_and_file_together(tmp_path):
    for argv, names in ((("create", "--team", "ABC", "T", "--description", "x", "--description-file"),
                         "--description or --description-file"),
                        (("comment", "ABC-1", "x", "--body-file"), "BODY or --body-file")):
        fake = Fake()
        with pytest.raises(linear.LinearError, match=f"give {names}, not both"):
            run(fake, *argv, str(tmp_path / "d.md"))
        assert fake.calls == []


def test_comment_with_neither_body_nor_file_is_refused():
    fake = Fake()
    with pytest.raises(linear.LinearError, match="give BODY or --body-file"):
        run(fake, "comment", "ABC-1")
    assert fake.calls == []


def test_edit_unknown_issue_is_an_error():
    with pytest.raises(linear.LinearError, match="Linear error: Entity not found"):
        run(Fake(issueUpdate={"errors": [{"message": "Entity not found: Issue"}]}), "edit", "ABC-9", "--title", "T")
    with pytest.raises(linear.LinearError, match="unknown issue: ABC-9"):
        run(Fake(issueUpdate={"issueUpdate": {"success": False, "issue": None}}), "edit", "ABC-9", "--title", "T")


def test_edit_failure_exits_with_one_error_line(capsys, monkeypatch):
    monkeypatch.setattr(linear, "environment_transport", lambda environ: Fake())
    assert linear.main(["edit", "ABC-1"]) == 1
    err = capsys.readouterr().err
    assert err.startswith("error: ") and err.count("\n") == 1


class Network:
    """Stand-in for urlopen: a token endpoint and a GraphQL API that records each request's header."""

    def __init__(self, monkeypatch, expires_in=2592000, reject_first_api_call=False):
        self.token_requests, self.api_headers = [], []
        self.expires_in, self.reject = expires_in, reject_first_api_call
        monkeypatch.setattr(linear.urllib.request, "urlopen", self)

    def __call__(self, request, timeout):
        return Reply(json.dumps(self._reply(request)).encode())

    def _reply(self, request):
        if request.full_url == linear.TOKEN_ENDPOINT:
            self.token_requests.append(dict(urllib.parse.parse_qsl(request.data.decode())))
            return {"access_token": f"tok{len(self.token_requests)}", "expires_in": self.expires_in}
        self.api_headers.append(request.get_header("Authorization"))
        if self.reject and len(self.api_headers) == 1:
            raise urllib.error.HTTPError(request.full_url, 401, "no", {}, io.BytesIO(b'{"errors": [{"message": "x"}]}'))
        return {"data": {}}


class Reply(io.BytesIO):
    def __enter__(self):
        return self

    def __exit__(self, *exc):
        return False


def app_env(tmp_path, **extra):
    return {"LINEAR_CLIENT_ID": "cid", "LINEAR_CLIENT_SECRET": "sek", "LOCALAPPDATA": str(tmp_path / "cache"), **extra}


def call_api(environ):
    linear.environment_transport(environ)({"query": "q"})


@pytest.fixture(autouse=True)
def empty_cwd(tmp_path, monkeypatch):
    """No real `.env`: settings files are read from an empty folder."""
    monkeypatch.chdir(tmp_path)


def test_app_login_asks_for_a_token_and_sends_it_as_bearer(tmp_path, monkeypatch):
    net = Network(monkeypatch)
    call_api(app_env(tmp_path, LINEAR_API_KEY="personal"))
    assert net.token_requests == [{"grant_type": "client_credentials", "scope": "read,write,app:assignable",
                                   "client_id": "cid", "client_secret": "sek"}]
    assert net.api_headers == ["Bearer tok1"]


def test_app_credentials_come_from_the_env_file_too(tmp_path, monkeypatch):
    (tmp_path / ".env").write_text("LINEAR_CLIENT_ID=cid\nLINEAR_CLIENT_SECRET=sek\n")
    net = Network(monkeypatch)
    call_api({"LOCALAPPDATA": str(tmp_path / "cache")})
    assert net.api_headers == ["Bearer tok1"]


def test_personal_key_is_sent_bare_without_asking_for_a_token(tmp_path, monkeypatch):
    net = Network(monkeypatch)
    call_api({"LINEAR_API_KEY": "personal", "LOCALAPPDATA": str(tmp_path / "cache")})
    assert net.api_headers == ["personal"] and net.token_requests == []


def test_a_stand_in_address_gets_no_real_login(tmp_path, monkeypatch):
    net = Network(monkeypatch)
    call_api(app_env(tmp_path, LINEAR_API_KEY="personal", LINEAR_API_URL="http://127.0.0.1:1/graphql"))
    assert net.token_requests == [] and net.api_headers == ["stand-in"]


def test_linear_api_url_at_linears_own_address_keeps_the_real_login(tmp_path, monkeypatch):
    net = Network(monkeypatch)
    call_api({"LINEAR_API_KEY": "personal", "LINEAR_API_URL": linear.ENDPOINT, "LOCALAPPDATA": str(tmp_path / "cache")})
    assert net.api_headers == ["personal"]


def test_a_stand_in_needs_no_key(tmp_path, monkeypatch):
    net = Network(monkeypatch)
    call_api({"LINEAR_API_URL": "http://127.0.0.1:1/graphql", "LOCALAPPDATA": str(tmp_path / "cache")})
    assert net.api_headers == ["stand-in"]


def test_a_transport_built_by_hand_sends_no_real_login_to_another_address(tmp_path, monkeypatch):
    net = Network(monkeypatch)
    login = linear.find_login(app_env(tmp_path))
    linear.http_transport(login, "http://127.0.0.1:1/graphql")({"query": "q"})
    assert net.token_requests == [] and net.api_headers == ["stand-in"]


def test_half_a_set_of_app_credentials_falls_back_to_the_key(tmp_path, monkeypatch):
    net = Network(monkeypatch)
    call_api({"LINEAR_CLIENT_ID": "cid", "LINEAR_API_KEY": "personal", "LOCALAPPDATA": str(tmp_path / "cache")})
    assert net.api_headers == ["personal"]


def test_token_is_cached_and_reused_across_runs(tmp_path, monkeypatch):
    net = Network(monkeypatch)
    call_api(app_env(tmp_path))
    call_api(app_env(tmp_path))
    assert net.api_headers == ["Bearer tok1", "Bearer tok1"] and len(net.token_requests) == 1
    assert (tmp_path / "cache" / "efiongs-fomo-linear" / "linear-token-cid.json").is_file()


def test_token_is_renewed_shortly_before_it_expires(tmp_path, monkeypatch):
    net = Network(monkeypatch)
    clock = [1000.0]
    monkeypatch.setattr(linear.time, "time", lambda: clock[0])
    call_api(app_env(tmp_path))
    clock[0] += 2592000 - 7200  # two hours left: still reused
    call_api(app_env(tmp_path))
    clock[0] += 3600  # one hour left: renewed
    call_api(app_env(tmp_path))
    assert net.api_headers == ["Bearer tok1", "Bearer tok1", "Bearer tok2"]


def test_a_401_fetches_a_new_token_and_retries_once(tmp_path, monkeypatch):
    net = Network(monkeypatch, reject_first_api_call=True)
    call_api(app_env(tmp_path))
    assert net.api_headers == ["Bearer tok1", "Bearer tok2"]
    call_api(app_env(tmp_path))
    assert net.api_headers[-1] == "Bearer tok2" and len(net.token_requests) == 2


def test_a_401_with_a_personal_key_is_not_retried(tmp_path, monkeypatch):
    net = Network(monkeypatch, reject_first_api_call=True)
    send = linear.environment_transport({"LINEAR_API_KEY": "personal"})
    with pytest.raises(linear.LinearError, match="Linear error: x"):
        linear.query(send, "q")
    assert net.api_headers == ["personal"]


def test_a_refused_login_error_does_not_reveal_the_secret(tmp_path, monkeypatch):
    def refuse(request, timeout):
        raise urllib.error.HTTPError(request.full_url, 400, "bad sek", {}, io.BytesIO(b'{"error": "sek"}'))

    monkeypatch.setattr(linear.urllib.request, "urlopen", refuse)
    with pytest.raises(linear.LinearError) as caught:
        call_api(app_env(tmp_path))
    assert "HTTP 400" in str(caught.value) and "sek" not in str(caught.value)


APPS = {"users": {"nodes": USERS["users"]["nodes"] + [
    {"id": "app1", "name": "Linear", "displayName": "linear", "email": None, "active": True, "app": True},
    {"id": "app2", "name": "agent-one", "displayName": "agent-one", "email": None, "active": True, "app": True}]}}


def test_owner_resolves_the_user_named_by_linear_owner(monkeypatch):
    monkeypatch.setenv("LINEAR_OWNER", "ann")
    fake = Fake(users=APPS, issueUpdate=ASSIGNED)
    run(fake, "assign", "ABC-1", "owner")
    assert fake.calls[-1]["variables"]["input"] == {"assigneeId": "u1"}


def test_owner_is_read_from_the_env_file_when_the_environment_lacks_it(tmp_path, monkeypatch):
    monkeypatch.delenv("LINEAR_OWNER", raising=False)
    (tmp_path / ".env").write_text("LINEAR_OWNER=ann@x.io\n")
    fake = Fake(users=APPS, issueUpdate=ASSIGNED)
    run(fake, "assign", "ABC-1", "Owner")
    assert fake.calls[-1]["variables"]["input"] == {"assigneeId": "u1"}


def test_owner_works_in_create_too(monkeypatch):
    monkeypatch.setenv("LINEAR_OWNER", "ann")
    fake = Fake(teams={"teams": {"nodes": [TEAM]}}, users=APPS,
                issueCreate={"issueCreate": {"issue": {"identifier": "ABC-3", "title": "T", "url": "u"}}})
    run(fake, "create", "--team", "ABC", "T", "--assignee", "owner")
    assert fake.calls[-1]["variables"]["input"]["assigneeId"] == "u1"


def test_owner_without_linear_owner_is_an_error(monkeypatch):
    monkeypatch.delenv("LINEAR_OWNER", raising=False)
    with pytest.raises(linear.LinearError, match="LINEAR_OWNER is not set"):
        run(Fake(users=APPS), "assign", "ABC-1", "owner")


def test_me_stays_the_logins_own_user_even_when_linear_owner_is_set(monkeypatch):
    monkeypatch.setenv("LINEAR_OWNER", "ann")
    fake = Fake(viewer={"viewer": {"id": "app2", "name": "agent-one"}}, issueUpdate=ASSIGNED)
    run(fake, "assign", "ABC-1", "me")
    assert fake.calls[-1]["variables"]["input"] == {"assigneeId": "app2"}


@pytest.mark.parametrize("who,expected", [("ann", "u1"), ("agent-one", "app2"), ("Linear", "app1")])
def test_names_still_resolve_to_one_user_when_apps_are_listed(who, expected):
    fake = Fake(users=APPS, issueUpdate=ASSIGNED)
    run(fake, "assign", "ABC-1", who)
    assert fake.calls[-1]["variables"]["input"] == {"assigneeId": expected}


DELEGATED = {"issueUpdate": {"issue": {"identifier": "ABC-1", "state": {"name": "Todo"}, "assignee": {"name": "Ann Lee"},
                                       "delegate": {"name": "agent-one"}}}}


def test_delegate_sets_the_delegate_by_name_and_leaves_the_assignee_alone():
    fake = Fake(users=APPS, issueUpdate=DELEGATED)
    assert run(fake, "delegate", "ABC-1", "agent-one") == "ABC-1 is delegated to agent-one"
    assert fake.calls[-1]["variables"] == {"id": "ABC-1", "input": {"delegateId": "app2"}}


def test_delegate_me_is_the_logins_own_user(monkeypatch):
    fake = Fake(viewer={"viewer": {"id": "app2", "name": "agent-one"}}, issueUpdate=DELEGATED)
    run(fake, "delegate", "ABC-1", "me")
    assert fake.calls[-1]["variables"]["input"] == {"delegateId": "app2"}


def test_delegate_owner_uses_linear_owner(monkeypatch):
    monkeypatch.setenv("LINEAR_OWNER", "ann")
    fake = Fake(users=APPS, issueUpdate=DELEGATED)
    run(fake, "delegate", "ABC-1", "owner")
    assert fake.calls[-1]["variables"]["input"] == {"delegateId": "u1"}


def test_delegate_unknown_user():
    with pytest.raises(linear.LinearError, match="unknown user 'zed'"):
        run(Fake(users=APPS), "delegate", "ABC-1", "zed")


def test_undelegate_clears_the_delegate():
    cleared = {"issueUpdate": {"issue": {"identifier": "ABC-1", "state": {"name": "Todo"}, "assignee": None,
                                         "delegate": None}}}
    fake = Fake(issueUpdate=cleared)
    assert run(fake, "undelegate", "ABC-1") == "ABC-1 has no delegate"
    assert fake.calls[-1]["variables"]["input"] == {"delegateId": None}


def test_list_delegate_filters_by_the_users_delegated_issues():
    node = {"identifier": "ABC-1", "title": "A", "state": {"name": "Todo"}, "labels": {"nodes": []}}
    fake = Fake(users=APPS, issues={"issues": {"nodes": [node]}})
    assert run(fake, "list", "--team", "ABC", "--delegate", "agent-one") == "ABC-1  [Todo]  A"
    assert fake.calls[-1]["variables"]["filter"] == {"team": {"key": {"eq": "ABC"}},
                                                     "delegate": {"id": {"eq": "app2"}}}


def test_show_prints_the_delegate_only_when_there_is_one():
    assert "Delegate: agent-one" in run(Fake(issue={"issue": {**ISSUE, "delegate": {"name": "agent-one"}}}), "show", "ABC-1")
    assert "Delegate" not in run(Fake(issue={"issue": {**ISSUE, "delegate": None}}), "show", "ABC-1")


PROJECTS = {"projects": {"nodes": [{"id": "p1", "name": "Sample Plan v1"}, {"id": "p2", "name": "Other"}]}}


def test_project_matches_any_case_and_sets_the_issue_and_each_sub_issue():
    def transport(payload):
        if "projects(" in payload["query"]:
            return {"data": PROJECTS}
        if "children" in payload["query"]:
            return {"data": {"issue": {"identifier": "ABC-1", "children": {"nodes": [
                {"identifier": "ABC-2"}, {"identifier": "ABC-3"}]}}}}
        return {"data": {"issueUpdate": {"issue": {"identifier": payload["variables"]["id"]}}}}

    calls = []
    out = run(lambda payload: calls.append(payload) or transport(payload), "project", "ABC-1", "sample plan V1")
    updates = [c["variables"] for c in calls if "issueUpdate" in c["query"]]
    assert updates == [{"id": i, "input": {"projectId": "p1"}} for i in ("ABC-1", "ABC-2", "ABC-3")]
    assert out.splitlines() == [f"ABC-{n} is in project Sample Plan v1" for n in (1, 2, 3)]


def test_unknown_project_lists_the_known_ones_and_changes_nothing():
    fake = Fake(projects=PROJECTS)
    with pytest.raises(linear.LinearError, match=r"unknown project 'Nope' \(known: Sample Plan v1, Other\)"):
        run(fake, "project", "ABC-1", "Nope")
    assert len(fake.calls) == 1


def test_project_of_an_unknown_issue_is_an_error():
    with pytest.raises(linear.LinearError, match="unknown issue: ABC-9"):
        run(Fake(projects=PROJECTS, children={"issue": None}), "project", "ABC-9", "other")


def test_create_with_project_sends_the_project_id():
    fake = Fake(teams={"teams": {"nodes": [TEAM]}}, projects=PROJECTS,
                issueCreate={"issueCreate": {"issue": {"identifier": "ABC-3", "title": "T", "url": "u"}}})
    run(fake, "create", "--team", "ABC", "T", "--project", "OTHER")
    assert fake.calls[-1]["variables"]["input"]["projectId"] == "p2"


@pytest.fixture
def uploads(monkeypatch):
    sent = []
    monkeypatch.setattr(linear, "put_file", lambda url, headers, data: sent.append((url, headers, data)))
    return sent


def attach_fake():
    return Fake(fileUpload={"fileUpload": {"uploadFile": {
                    "uploadUrl": "https://store/up", "assetUrl": "https://store/asset",
                    "headers": [{"key": "x-amz-meta", "value": "v"}]}}},
                attachmentCreate={"attachmentCreate": {"attachment": {
                    "id": "a1", "title": "notes.png", "url": "https://store/asset"}}})


def test_attach_uploads_then_adds_the_attachment_with_the_file_name_as_title(tmp_path, uploads):
    path = tmp_path / "notes.png"
    path.write_bytes(b"PNG")
    fake = attach_fake()
    out = run(fake, "attach", "ABC-1", str(path))
    assert fake.calls[0]["variables"] == {"contentType": "image/png", "filename": "notes.png", "size": 3}
    assert uploads == [("https://store/up", {"Content-Type": "image/png", "x-amz-meta": "v"}, b"PNG")]
    assert fake.calls[1]["variables"]["input"] == {"issueId": "ABC-1", "title": "notes.png", "url": "https://store/asset"}
    assert out == "Attached 'notes.png' to ABC-1\nhttps://store/asset"


def test_attach_title_option_and_unknown_extension(tmp_path, uploads):
    path = tmp_path / "blob.zzzunknown"
    path.write_bytes(b"x")
    fake = attach_fake()
    run(fake, "attach", "ABC-1", str(path), "--title", "Evidence")
    assert fake.calls[0]["variables"]["contentType"] == "application/octet-stream"
    assert fake.calls[1]["variables"]["input"]["title"] == "Evidence"


def test_attach_missing_file_is_one_error_and_uploads_nothing(tmp_path, uploads):
    fake = Fake()
    with pytest.raises(linear.LinearError, match="cannot read .*missing.png"):
        run(fake, "attach", "ABC-1", str(tmp_path / "missing.png"))
    assert fake.calls == [] and uploads == []


@pytest.mark.parametrize("answer", [{"attachmentCreate": {"success": False, "attachment": None}}, {"attachmentCreate": None}])
def test_attach_and_link_refused_after_the_upload_say_so_in_one_error(tmp_path, uploads, answer):
    path = tmp_path / "notes.png"
    path.write_bytes(b"PNG")
    for argv in (["attach", "ABC-1", str(path)], ["link", "ABC-1", "https://pages.example/a.html", "--title", "A"]):
        fake = attach_fake()
        fake.replies["attachmentCreate"] = answer
        with pytest.raises(linear.LinearError, match="Linear refused to attach .* to ABC-1"):
            run(fake, *argv)


def test_a_refused_upload_is_one_line_without_the_signed_url(monkeypatch):
    def refuse(request, timeout):
        raise urllib.error.HTTPError(request.full_url, 403, "no", {}, io.BytesIO(b""))

    monkeypatch.setattr(linear.urllib.request, "urlopen", refuse)
    with pytest.raises(linear.LinearError) as caught:
        linear.put_file("https://store/up?sig=secret", {}, b"x")
    assert "HTTP 403" in str(caught.value) and "secret" not in str(caught.value)


def test_put_file_sends_a_put_without_authorization(monkeypatch):
    seen = []
    monkeypatch.setattr(linear.urllib.request, "urlopen", lambda request, timeout: seen.append(request) or Reply())
    linear.put_file("https://store/up", {"Content-Type": "image/png"}, b"PNG")
    assert seen[0].get_method() == "PUT" and seen[0].data == b"PNG"
    assert seen[0].get_header("Authorization") is None


@pytest.mark.parametrize("type_,sentence", [(None, "ABC-1 is related to ABC-2"), ("related", "ABC-1 is related to ABC-2"),
                                            ("blocks", "ABC-1 blocks ABC-2"), ("duplicate", "ABC-1 duplicates ABC-2")])
def test_relate_sends_the_type_and_defaults_to_related(type_, sentence):
    fake = Fake(issueRelationCreate={"issueRelationCreate": {"success": True}})
    assert run(fake, "relate", "ABC-1", "ABC-2", *(["--type", type_] if type_ else [])) == sentence
    assert fake.calls[0]["variables"]["input"] == {
        "issueId": "ABC-1", "relatedIssueId": "ABC-2", "type": type_ or "related"}


def test_a_refused_relation_is_one_error_line():
    fake = Fake(issueRelationCreate={"errors": [{"message": "relation already exists"}]})
    with pytest.raises(linear.LinearError, match="Linear error: relation already exists"):
        run(fake, "relate", "ABC-1", "ABC-2")


def test_show_prints_the_project_relations_both_ways_and_attachments():
    issue = {**ISSUE, "project": {"name": "Sample Plan v1"},
             "relations": {"nodes": [{"type": "blocks", "relatedIssue": {"identifier": "ABC-5"}},
                                     {"type": "duplicate", "relatedIssue": {"identifier": "ABC-6"}},
                                     {"type": "related", "relatedIssue": {"identifier": "ABC-7"}}]},
             "inverseRelations": {"nodes": [{"type": "blocks", "issue": {"identifier": "ABC-8"}},
                                            {"type": "duplicate", "issue": {"identifier": "ABC-9"}}]},
             "attachments": {"nodes": [{"title": "notes.png", "url": "https://store/asset"}]}}
    out = run(Fake(issue={"issue": issue}), "show", "ABC-1")
    for text in ("Project: Sample Plan v1", "  blocks ABC-5", "  duplicate of ABC-6", "  related to ABC-7",
                 "  blocked by ABC-8", "  duplicated by ABC-9", "  notes.png  https://store/asset"):
        assert text in out
    assert "Project:" not in run(Fake(issue={"issue": ISSUE}), "show", "ABC-1")


def test_label_add_reports_the_stored_spelling_of_the_label():
    fake = Fake(**{"id team": {"issue": {"id": "i1", "team": {"key": "ABC"}}}}, teams={"teams": {"nodes": [TEAM]}},
                issueAddLabel={"issueAddLabel": {"success": True}})
    assert run(fake, "label-add", "ABC-1", "bUG") == "Label 'Bug' added to ABC-1"


QE = {"id": "p3", "name": "Quality engineering"}
QE_PROJECTS = {"projects": {"nodes": [QE, {"id": "p2", "name": "Other"}]}}
PHASE_0 = {"id": "m1", "name": "Phase 0: Baseline", "sortOrder": 1000.0, "progress": 0.5}
PHASE_1 = {"id": "m2", "name": "Phase 1: Gates", "sortOrder": 2000.0, "progress": 0.0}
QE_MILESTONES = {"project": {"projectMilestones": {"nodes": [PHASE_1, PHASE_0]}}}  # not in order, as Linear may send
NO_MILESTONES = {"project": {"projectMilestones": {"nodes": []}}}
MS_MARKER = "projectMilestones"
CREATED = {"issueCreate": {"issue": {"identifier": "ABC-3", "title": "T", "url": "u"}}}


class Updating(Fake):
    """Fake whose issueUpdate answers with the identifier it was asked to update."""

    def __call__(self, payload):
        if "issueUpdate" in payload["query"]:
            self.calls.append(payload)
            return {"data": {"issueUpdate": {"issue": {"identifier": payload["variables"]["id"]}}}}
        return super().__call__(payload)


def updates(fake):
    return [(c["variables"]["id"], c["variables"]["input"]) for c in fake.calls if "issueUpdate" in c["query"]]


def family(project=QE, milestone=None, children=("ABC-2",), child_milestone=None):
    def node(identifier, ms):
        return {"identifier": identifier, "project": project, "projectMilestone": ms}
    return {"issue": {**node("ABC-1", milestone), "children": {"nodes": [node(c, child_milestone) for c in children]}}}


def test_show_prints_the_milestone_only_when_there_is_one():
    fake = Fake(issue={"issue": {**ISSUE, "project": QE, "projectMilestone": {"name": "Phase 0: Baseline"}}})
    out = run(fake, "show", "ABC-1")
    assert "Project: Quality engineering\nMilestone: Phase 0: Baseline" in out
    assert "projectMilestone" in fake.calls[0]["query"]
    assert "Milestone" not in run(Fake(issue={"issue": ISSUE}), "show", "ABC-1")


def test_create_with_milestone_matches_it_in_the_project_in_any_case():
    fake = Fake(teams={"teams": {"nodes": [TEAM]}}, projects=QE_PROJECTS, **{MS_MARKER: QE_MILESTONES},
                issueCreate=CREATED)
    run(fake, "create", "--team", "ABC", "T", "--project", "quality ENGINEERING", "--milestone", "phase 0: baseline")
    assert fake.calls[-1]["variables"]["input"] == {
        "teamId": "team-1", "title": "T", "projectId": "p3", "projectMilestoneId": "m1"}
    assert fake.calls[-2]["variables"] == {"id": "p3"}


def test_unknown_milestone_lists_the_projects_milestones_and_creates_nothing():
    fake = Fake(teams={"teams": {"nodes": [TEAM]}}, projects=QE_PROJECTS, **{MS_MARKER: QE_MILESTONES})
    with pytest.raises(linear.LinearError, match=r"unknown milestone 'x' \(known: Phase 1: Gates, Phase 0: Baseline\)"):
        run(fake, "create", "--team", "ABC", "T", "--project", "Quality engineering", "--milestone", "x")
    assert not any("issueCreate" in c["query"] for c in fake.calls)


def test_create_milestone_without_a_project_is_one_error_line():
    fake = Fake(teams={"teams": {"nodes": [TEAM]}}, issueCreate=CREATED)
    with pytest.raises(linear.LinearError, match="--milestone needs a project"):
        run(fake, "create", "--team", "ABC", "T", "--milestone", "Phase 0")
    parentless = Fake(teams={"teams": {"nodes": [TEAM]}}, issue={"issue": {"project": None, "projectMilestone": None}})
    with pytest.raises(linear.LinearError, match="--milestone needs a project"):
        run(parentless, "create", "--team", "ABC", "T", "--parent", "ABC-1", "--milestone", "Phase 0")


def test_list_milestone_without_a_project_is_an_error_and_asks_nothing():
    fake = Fake()
    with pytest.raises(linear.LinearError, match="--milestone needs --project"):
        run(fake, "list", "--team", "ABC", "--milestone", "Phase 0")
    assert fake.calls == []


def test_list_filters_by_project_and_milestone_and_shows_the_milestone():
    node = {"identifier": "ABC-268", "title": "A", "state": {"name": "Todo"}, "labels": {"nodes": []},
            "projectMilestone": {"name": "Phase 0: Baseline"}}
    plain = {"identifier": "ABC-1", "title": "B", "state": {"name": "Todo"}, "labels": {"nodes": []},
             "projectMilestone": None}
    fake = Fake(projects=QE_PROJECTS, **{MS_MARKER: QE_MILESTONES}, issues={"issues": {"nodes": [node, plain]}})
    out = run(fake, "list", "--team", "ABC", "--project", "quality engineering", "--milestone", "PHASE 0: baseline")
    assert out.splitlines() == ["ABC-268  [Todo]  A  [milestone: Phase 0: Baseline]", "ABC-1  [Todo]  B"]
    assert fake.calls[-1]["variables"]["filter"] == {
        "team": {"key": {"eq": "ABC"}}, "project": {"id": {"eq": "p3"}}, "projectMilestone": {"id": {"eq": "m1"}}}
    assert "projectMilestone { name }" in fake.calls[-1]["query"]


def test_list_by_project_alone_sends_only_the_project_filter():
    fake = Fake(projects=QE_PROJECTS, issues={"issues": {"nodes": []}})
    assert run(fake, "list", "--team", "ABC", "--project", "Other") == "(no issues)"
    assert fake.calls[-1]["variables"]["filter"] == {"team": {"key": {"eq": "ABC"}}, "project": {"id": {"eq": "p2"}}}


def test_milestone_puts_the_issue_and_its_sub_issues_in_the_projects_milestone():
    fake = Updating(children=family(children=("ABC-2", "ABC-3")), projects=QE_PROJECTS, **{MS_MARKER: QE_MILESTONES})
    out = run(fake, "milestone", "ABC-1", "phase 1: GATES")
    assert updates(fake) == [(i, {"projectMilestoneId": "m2"}) for i in ("ABC-1", "ABC-2", "ABC-3")]
    assert out.splitlines() == [f"ABC-{n} is in milestone 'Phase 1: Gates'" for n in (1, 2, 3)]
    assert fake.calls[1]["variables"] == {"id": "p3"}  # looked up in the issue's own project


def test_milestone_clear_removes_it_from_the_whole_family():
    fake = Updating(children=family(milestone=PHASE_0, child_milestone=PHASE_0))
    out = run(fake, "milestone", "ABC-1", "--clear")
    assert updates(fake) == [("ABC-1", {"projectMilestoneId": None}), ("ABC-2", {"projectMilestoneId": None})]
    assert out.splitlines() == ["ABC-1 has no milestone", "ABC-2 has no milestone"]


def test_milestone_of_an_issue_in_no_project_is_an_error_and_changes_nothing():
    fake = Updating(children=family(project=None))
    with pytest.raises(linear.LinearError, match="ABC-1 is in no project"):
        run(fake, "milestone", "ABC-1", "Phase 0")
    assert updates(fake) == []


@pytest.mark.parametrize("argv", [("milestone", "ABC-1"), ("milestone", "ABC-1", "Phase 0", "--clear")])
def test_milestone_needs_a_name_or_clear_not_both(argv):
    with pytest.raises(linear.LinearError, match="give a milestone name, or --clear"):
        run(Updating(), *argv)


def test_milestone_of_an_unknown_issue_is_an_error():
    with pytest.raises(linear.LinearError, match="unknown issue: ABC-9"):
        run(Updating(children={"issue": None}), "milestone", "ABC-9", "--clear")


def test_milestones_lists_name_and_progress_in_the_projects_order():
    fake = Fake(projects=QE_PROJECTS, **{MS_MARKER: QE_MILESTONES})
    assert run(fake, "milestones", "--project", "quality engineering").splitlines() == [
        "Phase 0: Baseline  50%", "Phase 1: Gates  0%"]
    assert run(Fake(projects=QE_PROJECTS, **{MS_MARKER: NO_MILESTONES}),
               "milestones", "--project", "Other") == "(no milestones)"


def test_milestone_create_goes_after_the_existing_ones():
    fake = Fake(projects=QE_PROJECTS, **{MS_MARKER: QE_MILESTONES},
                projectMilestoneCreate={"projectMilestoneCreate": {"projectMilestone": {"id": "m3", "name": "Phase 2"}}})
    out = run(fake, "milestone-create", "--project", "Quality engineering", "Phase 2",
              "--description", "Later", "--target-date", "2027-03-01")
    assert out == "Created milestone 'Phase 2' in project Quality engineering"
    assert fake.calls[-1]["variables"]["input"] == {
        "projectId": "p3", "name": "Phase 2", "description": "Later", "targetDate": "2027-03-01", "sortOrder": 3000.0}


def test_milestone_create_in_a_project_without_milestones_sends_no_sort_order():
    fake = Fake(projects=QE_PROJECTS, **{MS_MARKER: NO_MILESTONES},
                projectMilestoneCreate={"projectMilestoneCreate": {"projectMilestone": {"id": "m1", "name": "First"}}})
    run(fake, "milestone-create", "--project", "Other", "First")
    assert fake.calls[-1]["variables"]["input"] == {"projectId": "p2", "name": "First"}


def test_milestone_create_refuses_a_name_the_project_has_in_any_case():
    fake = Fake(projects=QE_PROJECTS, **{MS_MARKER: QE_MILESTONES})
    with pytest.raises(linear.LinearError, match="milestone 'PHASE 1: gates' already exists in project Quality"):
        run(fake, "milestone-create", "--project", "Quality engineering", "PHASE 1: gates")
    assert not any("projectMilestoneCreate" in c["query"] for c in fake.calls)


def test_milestone_create_in_an_unknown_project_lists_the_known_ones():
    with pytest.raises(linear.LinearError, match=r"unknown project 'Nope' \(known: Quality engineering, Other\)"):
        run(Fake(projects=QE_PROJECTS), "milestone-create", "--project", "Nope", "X")


def rename_fake():
    return Fake(projects=QE_PROJECTS, **{MS_MARKER: QE_MILESTONES},
                projectMilestoneUpdate={"projectMilestoneUpdate": {"projectMilestone": {"id": "m1", "name": "Baseline"}}})


def test_milestone_rename_updates_the_name_by_id():
    fake = rename_fake()
    out = run(fake, "milestone-rename", "--project", "Quality engineering", "phase 0: baseline", "Baseline")
    assert out == "Renamed milestone 'Phase 0: Baseline' to 'Baseline'"
    assert fake.calls[-1]["variables"] == {"id": "m1", "input": {"name": "Baseline"}}


def test_milestone_rename_allows_a_case_only_change_of_the_same_milestone():
    fake = rename_fake()
    run(fake, "milestone-rename", "--project", "Quality engineering", "Phase 0: Baseline", "PHASE 0: BASELINE")
    assert fake.calls[-1]["variables"]["input"] == {"name": "PHASE 0: BASELINE"}


def test_milestone_rename_refuses_a_name_another_milestone_has_and_an_unknown_old_name():
    fake = rename_fake()
    with pytest.raises(linear.LinearError, match="milestone 'phase 1: gates' already exists"):
        run(fake, "milestone-rename", "--project", "Quality engineering", "Phase 0: Baseline", "phase 1: gates")
    with pytest.raises(linear.LinearError, match=r"unknown milestone 'Nope' \(known: Phase 1: Gates, Phase 0: Baseline\)"):
        run(fake, "milestone-rename", "--project", "Quality engineering", "Nope", "X")
    assert not any("projectMilestoneUpdate" in c["query"] for c in fake.calls)


def parent_fake():
    return Fake(teams={"teams": {"nodes": [TEAM]}}, projects=QE_PROJECTS, issueCreate=CREATED,
                issue={"issue": {"project": QE, "projectMilestone": {"id": "m1", "name": "Phase 0: Baseline"}}},
                **{MS_MARKER: QE_MILESTONES})


def created_input(fake, *argv):
    run(fake, "create", "--team", "ABC", "T", "--parent", "ABC-1", *argv)
    return fake.calls[-1]["variables"]["input"]


def test_a_step_follows_its_parents_project_and_milestone():
    assert created_input(parent_fake()) == {
        "teamId": "team-1", "title": "T", "parentId": "ABC-1", "projectId": "p3", "projectMilestoneId": "m1"}


def test_an_explicit_milestone_beats_the_parents():
    assert created_input(parent_fake(), "--milestone", "Phase 1: Gates")["projectMilestoneId"] == "m2"


def test_an_explicit_project_beats_the_parents_and_leaves_its_milestone_behind():
    out = created_input(parent_fake(), "--project", "Other")
    assert out["projectId"] == "p2" and "projectMilestoneId" not in out


def test_the_parents_own_project_given_again_keeps_the_parents_milestone():
    assert created_input(parent_fake(), "--project", "Quality engineering")["projectMilestoneId"] == "m1"


def test_a_step_of_a_parent_in_no_project_gets_neither():
    fake = Fake(teams={"teams": {"nodes": [TEAM]}}, issueCreate=CREATED,
                issue={"issue": {"project": None, "projectMilestone": None}})
    out = created_input(fake)
    assert "projectId" not in out and "projectMilestoneId" not in out


def test_a_step_of_an_unknown_parent_is_an_error():
    fake = Fake(teams={"teams": {"nodes": [TEAM]}}, issue={"issue": None})
    with pytest.raises(linear.LinearError, match="unknown issue: ABC-1"):
        created_input(fake)


def test_project_says_when_a_milestone_was_dropped_by_the_move():
    moved = family(project={"id": "p9"}, milestone=PHASE_0, children=("ABC-2", "ABC-3"))
    moved["issue"]["children"]["nodes"][1]["projectMilestone"] = PHASE_1
    fake = Updating(projects=QE_PROJECTS, children=moved)
    assert run(fake, "project", "ABC-1", "Quality engineering").splitlines() == [
        "ABC-1 is in project Quality engineering (milestone 'Phase 0: Baseline' dropped)",
        "ABC-2 is in project Quality engineering",
        "ABC-3 is in project Quality engineering (milestone 'Phase 1: Gates' dropped)"]


def test_project_does_not_report_a_milestone_it_keeps():
    same = family(project=QE, milestone=PHASE_0, child_milestone=PHASE_0)
    out = run(Updating(projects=QE_PROJECTS, children=same), "project", "ABC-1", "Quality engineering")
    assert "dropped" not in out


def test_milestone_create_sends_the_description_and_target_date():
    fake = Fake(projects=QE_PROJECTS, **{MS_MARKER: NO_MILESTONES},
                projectMilestoneCreate={"projectMilestoneCreate": {"projectMilestone": {"id": "m1", "name": "First"}}})
    run(fake, "milestone-create", "--project", "Other", "First", "--description", "Why", "--target-date", "2027-01-31")
    assert fake.calls[-1]["variables"]["input"] == {
        "projectId": "p2", "name": "First", "description": "Why", "targetDate": "2027-01-31"}


STATUS_FAKE_REPLIES = {"id team": {"issue": {"id": "i1", "team": {"key": "ABC"}}}, "teams": {"teams": {"nodes": [TEAM]}}}


def _step(ident, state_name, state_type, order):
    return {"identifier": ident, "title": ident, "priority": 0, "prioritySortOrder": order,
            "state": {"name": state_name, "type": state_type}}


def test_status_with_steps_skips_done_and_canceled_and_sets_the_plan_last():
    plan = dict(ISSUE, children={"nodes": [_step("ABC-4", "Todo", "unstarted", 3.0), _step("ABC-3", "Done", "completed", 2.0),
                                           _step("ABC-2", "Todo", "unstarted", 1.0), _step("ABC-5", "Canceled", "canceled", 4.0)]})
    fake = Fake(issueUpdate={"issueUpdate": {"issue": {"identifier": "?", "state": {"name": "In Review"}}}},
                **{"children {": {"issue": plan}}, **STATUS_FAKE_REPLIES)
    out = run(fake, "status", "ABC-1", "in review", "--with-steps")
    updated = [c["variables"]["id"] for c in fake.calls if "issueUpdate" in c["query"]]
    assert updated == ["ABC-2", "ABC-4", "ABC-1"]
    assert len(out.splitlines()) == 3


def test_status_with_steps_and_unknown_status_changes_nothing():
    fake = Fake(**STATUS_FAKE_REPLIES)
    with pytest.raises(linear.LinearError, match="unknown status 'Nope'"):
        run(fake, "status", "ABC-1", "Nope", "--with-steps")
    assert not any("issueUpdate" in c["query"] for c in fake.calls)


def test_list_top_level_sends_the_no_parent_filter():
    fake = Fake(issues={"issues": {"nodes": []}})
    run(fake, "list", "--team", "ABC", "--top-level")
    assert fake.calls[0]["variables"]["filter"]["parent"] == {"null": True}


class ProjectFake:
    """Teams by key, the name-check page and the create, recording every call."""

    def __init__(self, projects=(), has_next=False):
        self.calls, self.projects, self.has_next = [], list(projects), has_next

    def __call__(self, payload):
        self.calls.append(payload)
        q, v = payload["query"], payload.get("variables") or {}
        if "teams(" in q:
            nodes = [{**TEAM, "id": "id-" + v["key"], "key": v["key"]}] if v["key"] != "ZZZ" else []
            return {"data": {"teams": {"nodes": nodes}}}
        if "includeArchived" in q:
            return {"data": {"projects": {"nodes": self.projects, "pageInfo": {"hasNextPage": self.has_next}}}}
        return {"data": {"projectCreate": {"project": {"id": "p1", "name": v["input"]["name"], "url": "http://x/p1"}}}}

    def sent(self, word):
        return [c for c in self.calls if word in c["query"]]


def test_project_create_checks_every_project_then_creates_once_in_all_the_teams():
    fake = ProjectFake([{"name": "Other", "url": "u", "archivedAt": None}])
    out = run(fake, "project-create", "Plan view", "--team", "ABC", "--team", "FOMO", "--description", "Short")
    assert out == "Created project 'Plan view' in teams ABC, FOMO\nhttp://x/p1"
    assert "first: 100" in fake.sent("includeArchived")[0]["query"]
    (create,) = fake.sent("projectCreate")
    assert create["variables"]["input"] == {"name": "Plan view", "teamIds": ["id-ABC", "id-FOMO"], "description": "Short"}
    assert json.loads(run(ProjectFake(), "--json", "project-create", "N", "--team", "ABC")) == {
        "id": "p1", "name": "N", "url": "http://x/p1"}


TAKEN = {"name": "Plan View", "url": "http://x/old", "archivedAt": None}


@pytest.mark.parametrize("fake, argv, message", [
    (ProjectFake(), ("--team", "ABC", "--team", "ZZZ"), "unknown team key: ZZZ"),
    (ProjectFake(), ("--team", "ABC", "--description", "x" * 256), "256 characters"),
    (ProjectFake([TAKEN]), ("--team", "ABC"), "project 'Plan View' already exists"),
    (ProjectFake([{**TAKEN, "archivedAt": "2026-01-01"}]), ("--team", "ABC"),
     "archived project 'Plan View' exists: http://x/old"),
    (ProjectFake(has_next=True), ("--team", "ABC"), "more than 100 projects"),
])
def test_project_create_refuses_before_sending_anything_it_cannot_check(fake, argv, message):
    with pytest.raises(linear.LinearError, match=message):
        run(fake, "project-create", "plan view", *argv)
    assert not fake.sent("projectCreate")


def test_the_client_cache_folder_is_not_the_launchers_cache_root(tmp_path):
    spec = importlib.util.spec_from_file_location("tools_launcher", SCRIPT.parents[2] / "efiongs-fomo-map/scripts/tools.py")
    tools = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(tools)
    for environ, system in (({"LOCALAPPDATA": str(tmp_path)}, "Windows"), ({"HOME": str(tmp_path)}, "Linux")):
        client, launcher = linear.cache_dir(environ), tools.cache_root(environ, system)
        assert client != launcher and launcher not in client.parents and client not in launcher.parents
