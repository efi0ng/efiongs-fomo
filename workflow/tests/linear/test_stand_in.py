"""The real client (`linear.py`, unchanged) against a served stand-in on a free loopback port."""
import importlib.util
import json
import threading
import urllib.request
from pathlib import Path

import pytest

SCRIPTS = Path(__file__).parents[2] / "skills/efiongs-fomo-linear/scripts"


def _load(name):
    spec = importlib.util.spec_from_file_location(name, SCRIPTS / f"{name}.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


linear = _load("linear")
stand_in = _load("linear_stand_in")

PLAN = {
    "id": "p1", "identifier": "TST-1", "title": "A plan", "description": "Plan slug: a-plan\n\nWhy.",
    "url": "https://linear.example/TST-1", "priority": 3, "state": {"name": "In Progress"}, "team": {"key": "TST"},
    "labels": {"nodes": [{"name": "app"}]}, "parent": None, "delegate": {"name": "Agent Eve"},
    "project": None, "projectMilestone": None, "relations": {"nodes": [{"type": "related", "relatedIssue": {"identifier": "TST-50"}}]},
    "inverseRelations": {"nodes": [{"type": "blocks", "issue": {"identifier": "TST-51"}}]},
    "attachments": {"nodes": []},
    "children": {"nodes": [
        {"identifier": "TST-2", "title": "Step 1", "priority": 0, "prioritySortOrder": 1.0,
         "state": {"name": "Done", "type": "completed"}},
        {"identifier": "TST-3", "title": "Step 2", "priority": 0, "prioritySortOrder": 2.0,
         "state": {"name": "Todo", "type": "unstarted"}},
        {"identifier": "TST-4", "title": "Step 3", "priority": 0, "prioritySortOrder": 3.0,
         "state": {"name": "Todo", "type": "unstarted"}}]},
    "comments": {"nodes": [{"body": "first", "createdAt": "2026-01-01T00:00:00.000Z", "user": {"name": "Ann"}}]},
}
STEP = {**PLAN, "id": "s3", "identifier": "TST-3", "title": "Step 2", "description": "Do it.", "priority": 0,
        "state": {"name": "Todo"}, "labels": {"nodes": []}, "parent": {"identifier": "TST-1"}, "delegate": None,
        "children": {"nodes": []}, "comments": {"nodes": []}}
TEAM = {"id": "t1", "key": "TST", "name": "Test team",
        "states": {"nodes": [{"id": "st1", "name": "Todo", "type": "unstarted"},
                             {"id": "st2", "name": "In Progress", "type": "started"},
                             {"id": "st3", "name": "Done", "type": "completed"}]},
        "labels": {"nodes": [{"id": "lb1", "name": "app"}, {"id": "lb2", "name": "needs owner"}]}}


class Trial:
    """A state file, a served stand-in and the real client pointed at it."""

    def __init__(self, tmp_path, monkeypatch, capsys, team=None):
        team = team or TEAM
        self.tmp, self.capsys, self.monkeypatch = tmp_path, capsys, monkeypatch
        self.state = tmp_path / "state.json"
        exports = []
        for name, export in (("plan", PLAN), ("step", STEP), ("team", team)):
            (tmp_path / f"{name}.json").write_text(json.dumps(export), encoding="utf-8")
            exports.append(str(tmp_path / f"{name}.json"))
        stand_in.load(self.state, exports[:2], exports[2])
        self.server = None
        self.start()
        monkeypatch.chdir(tmp_path)  # no .env here: a login in one could send the client to the real address
        for name in ("LINEAR_CLIENT_ID", "LINEAR_CLIENT_SECRET"):
            monkeypatch.delenv(name, raising=False)
        for name in ("SECRETS_FILES", "SETTINGS_FILE"):
            monkeypatch.setenv(name, "")
        monkeypatch.setenv("LINEAR_API_KEY", "made-up")

    def start(self):
        self.server = stand_in.make_server(self.state)
        threading.Thread(target=self.server.serve_forever, daemon=True).start()
        self.url = f"http://127.0.0.1:{self.server.server_address[1]}/graphql"
        self.monkeypatch.setenv("LINEAR_API_URL", self.url)

    def stop(self):
        self.server.shutdown()
        self.server.server_close()

    def client(self, *argv):
        code = linear.main(list(argv))
        out = self.capsys.readouterr()
        return code, out.out, out.err

    def ok(self, *argv):
        code, out, err = self.client(*argv)
        assert code == 0, err
        return out

    def written(self):
        return json.loads(self.state.read_text(encoding="utf-8"))


@pytest.fixture
def trial(tmp_path, monkeypatch, capsys):
    t = Trial(tmp_path, monkeypatch, capsys)
    yield t
    t.stop()


def test_show_gives_back_the_loaded_plan_steps_labels_and_comments(trial):
    out = trial.ok("show", "TST-1")
    assert "TST-1  [In Progress]  A plan  (app)" in out and "Delegate: Agent Eve" in out
    assert "Plan slug: a-plan" in out and "Ann: first" in out
    assert "related to TST-50" in out and "blocked by TST-51" in out  # far ends the state does not hold
    assert out.index("TST-2  [Done]") < out.index("TST-3  [Todo]") < out.index("TST-4  [Todo]")
    assert "Do it." in trial.ok("show", "TST-3")
    assert trial.client("show", "TST-99")[2].strip() == "error: unknown issue: TST-99"


def test_status_sets_one_issue_or_all_open_steps(trial):
    assert trial.ok("status", "TST-3", "In Progress").strip() == "TST-3 is now In Progress"
    out = trial.ok("status", "TST-1", "Done", "--with-steps")
    assert out.splitlines() == ["TST-3 is now Done", "TST-4 is now Done", "TST-1 is now Done"]
    assert "TST-2  [Done]" in trial.ok("show", "TST-1") and trial.written()["issues"][0]["state"] == "Done"
    assert "unknown status 'Nope'" in trial.client("status", "TST-1", "Nope")[2]


def test_comment_and_labels_are_kept_in_the_state(trial):
    trial.ok("comment", "TST-3", "hello there")
    trial.ok("label-add", "TST-3", "needs owner")
    trial.ok("label-remove", "TST-1", "app")
    trial.ok("assign", "TST-3", "me")
    shown = trial.ok("show", "TST-3")
    assert "needs owner" in shown and "Stand-in: hello there" in shown
    assert "(app)" not in trial.ok("show", "TST-1")
    assert trial.written()["issues"][1]["assignee"] == "user-stand-in"


def test_create_with_parent_takes_the_next_number_and_options(trial):
    out = trial.ok("create", "--team", "TST", "New step", "--parent", "TST-1", "--label", "app",
                   "--priority", "high", "--description", "d")
    assert out.startswith("Created TST-5  New step")
    shown = trial.ok("show", "TST-5")
    assert "Parent: TST-1" in shown and "Priority: High" in shown and "(app)" in shown
    assert "TST-5  [Todo]" in trial.ok("show", "TST-1")


def test_list_filters_by_status_label_top_level_and_delegate(trial):
    assert trial.ok("list", "--team", "TST", "--status", "todo").splitlines() == [
        "TST-3  [Todo]  Step 2", "TST-4  [Todo]  Step 3"]
    assert trial.ok("list", "--team", "TST", "--label", "APP").startswith("TST-1  [In Progress]")
    assert len(trial.ok("list", "--team", "TST", "--top-level").splitlines()) == 1
    assert trial.ok("list", "--team", "TST", "--delegate", "eve").startswith("TST-1")
    assert trial.ok("list", "--team", "TST", "--delegate", "me").strip() == "(no issues)"


def test_an_unknown_operation_is_an_error_naming_it_and_projects_are_not_supported(trial):
    request = urllib.request.Request(trial.url, data=json.dumps(
        {"query": "mutation { issueArchive(id: \"x\") { success } }", "variables": {}}).encode())
    body = json.load(urllib.request.urlopen(request, timeout=10))
    assert "data" not in body and "issueArchive" in body["errors"][0]["message"]
    trial.ok("project-create", "P", "--team", "TST")
    before = trial.written()
    assert "not supported by the stand-in: project" in trial.client("milestones", "--project", "P")[2]
    assert trial.written() == before


def test_the_state_survives_a_restart(trial):
    trial.ok("comment", "TST-1", "kept")
    trial.stop()
    trial.start()
    assert "kept" in trial.ok("show", "TST-1")


def test_attach_uploads_to_a_loopback_address_and_relate_shows_both_ways(trial):
    note = trial.tmp / "note.txt"
    note.write_text("hi", encoding="utf-8")
    out = trial.ok("attach", "TST-1", str(note), "--title", "Note")
    assert "http://127.0.0.1:" in out and (trial.tmp / "state.json.files" / "1-note.txt").read_text() == "hi"
    assert "Note  http://127.0.0.1:" in trial.ok("show", "TST-1")
    trial.ok("relate", "TST-3", "TST-4", "--type", "blocks")
    assert "blocks TST-4" in trial.ok("show", "TST-3") and "blocked by TST-3" in trial.ok("show", "TST-4")


def test_link_run_twice_with_one_address_leaves_one_link(trial):
    url = "https://pages.example/ABC/ABC-1/report.html"
    assert trial.ok("link", "TST-1", url, "--title", "Report").splitlines() == ["Linked 'Report' to TST-1", url]
    trial.ok("link", "TST-1", url, "--title", "Report v2")
    trial.ok("link", "TST-1", url + "?other", "--title", "Other")
    shown = trial.ok("show", "TST-1")
    assert shown.count(url + "\n") == 1 and "Report v2  " + url in shown and "Report  " + url not in shown
    assert shown.count("Other  ") == 1


def test_every_query_the_client_holds_is_answered_or_listed_as_unsupported():
    queries = {n: v for n, v in vars(linear).items() if n.endswith("_Q") and isinstance(v, str)}
    assert len(queries) > 20
    for name, text in queries.items():
        for root, _ in stand_in.parse_selection(text):
            assert root in stand_in.OPERATIONS or root in stand_in.UNSUPPORTED, f"{name}: {root}"


def test_project_create_is_answered_from_the_state_file_and_a_file_without_projects_starts_empty(trial):
    assert trial.written()["projects"] == []
    state = trial.written()
    del state["projects"]
    trial.state.write_text(json.dumps(state), encoding="utf-8")
    out = json.loads(trial.ok("--json", "project-create", "Plan view", "--team", "TST", "--description", "Short"))
    assert out["name"] == "Plan view"
    (saved,) = trial.written()["projects"]
    assert (saved["name"], saved["teamIds"], saved["description"]) == ("Plan view", ["t1"], "Short")
    assert "already exists" in trial.client("project-create", "plan VIEW", "--team", "TST")[2]


@pytest.mark.parametrize("argv", [
    ("milestones", "--project", "P"), ("milestone-create", "--project", "P", "M"),
    ("create", "--team", "TST", "T", "--project", "P"), ("project", "TST-3", "P"), ("list", "--team", "TST", "--project", "P")])
def test_everything_else_about_a_project_still_stops_before_writing(trial, argv):
    trial.ok("project-create", "P", "--team", "TST")
    before = trial.written()
    code, _, err = trial.client(*argv)
    assert code == 1 and "stand-in" in err
    assert trial.written() == before


def _full_team(without_status=None, without_label=None):
    statuses = ("Backlog", "Todo", "Refined", "In Progress", "In Review", "Done", "Canceled")
    labels = ("refining", "needs owner", "escaped", "app")
    return {**TEAM, "states": {"nodes": [{"id": f"st{i}", "name": n, "type": "unstarted"}
                                         for i, n in enumerate(statuses) if n != without_status]},
            "labels": {"nodes": [{"id": f"lb{i}", "name": n} for i, n in enumerate(labels) if n != without_label]}}


def _setup_trial(tmp_path, monkeypatch, capsys, team):
    t = Trial(tmp_path, monkeypatch, capsys, team)
    monkeypatch.setenv("LINEAR_API_KEY", "secret-value-1234")
    return t


def test_check_setup_names_what_is_present_prints_no_secret_and_changes_nothing(tmp_path, monkeypatch, capsys):
    t = _setup_trial(tmp_path, monkeypatch, capsys, _full_team())
    try:
        before = t.state.read_bytes()
        code, out, err = t.client("check-setup", "--team", "TST", "--label", "app")
        assert code == 0, err
        assert "login works" in out and "Refined" in out and "escaped" in out and "app" in out
        assert "secret-value-1234" not in out + err and "stand-in" not in out.lower()
        assert t.state.read_bytes() == before  # a mutation would have saved the state
    finally:
        t.stop()


def test_check_setup_exits_1_naming_a_missing_status_or_label(tmp_path, monkeypatch, capsys):
    t = _setup_trial(tmp_path, monkeypatch, capsys, _full_team(without_status="Refined", without_label="escaped"))
    try:
        code, out, err = t.client("check-setup", "--team", "TST")
        assert code == 1 and out == ""
        assert "missing: status Refined, label escaped" in err
        code, _, err = t.client("check-setup", "--team", "TST", "--label", "no-such-label")
        assert code == 1 and "label no-such-label" in err
    finally:
        t.stop()


def test_check_setup_exits_1_naming_a_missing_project_label(tmp_path, monkeypatch, capsys):
    t = _setup_trial(tmp_path, monkeypatch, capsys, _full_team(without_label="app"))
    try:
        code, _, err = t.client("check-setup", "--team", "TST", "--label", "app")
        assert code == 1 and err.strip() == "error: team TST is missing: label app"
        assert t.client("check-setup", "--team", "TST")[0] == 0  # the project label is only checked when given
    finally:
        t.stop()


def test_check_setup_counts_a_workspace_label_by_name(tmp_path, monkeypatch, capsys):
    t = _setup_trial(tmp_path, monkeypatch, capsys, _full_team(without_label="app"))
    try:
        assert t.client("check-setup", "--team", "TST", "--label", "app")[0] == 1
        state = json.loads(t.state.read_text(encoding="utf-8"))
        t.state.write_text(json.dumps({**state, "workspace_labels": [{"id": "w1", "name": "App"}]}), encoding="utf-8")
        code, out, err = t.client("check-setup", "--team", "TST", "--label", "app")
        assert code == 0 and "app" in out, err
    finally:
        t.stop()


def test_check_setup_without_a_login_exits_1_and_says_which_setting(tmp_path, monkeypatch, capsys):
    monkeypatch.chdir(tmp_path)
    for name in ("LINEAR_API_URL", "LINEAR_API_KEY", "LINEAR_CLIENT_ID", "LINEAR_CLIENT_SECRET"):
        monkeypatch.delenv(name, raising=False)
    for name in ("SECRETS_FILES", "SETTINGS_FILE"):
        monkeypatch.setenv(name, "")
    code = linear.main(["check-setup", "--team", "TST"])
    assert code == 1 and "LINEAR_API_KEY is not set" in capsys.readouterr().err
