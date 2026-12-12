"""The pages client against a local bare repository the test makes."""
import base64
import http.server
import importlib.util
import os
import threading
import subprocess
import sys
from pathlib import Path

import pytest

SCRIPT = Path(__file__).parents[2] / "skills/efiongs-fomo-pages/scripts/pages.py"
spec = importlib.util.spec_from_file_location("pages", SCRIPT)
pages = importlib.util.module_from_spec(spec)
spec.loader.exec_module(pages)

BASE = "https://pages.example"


def git(*args, cwd):
    return subprocess.run(["git", *args], cwd=cwd, capture_output=True, text=True, check=True).stdout


class Trial:
    def __init__(self, tmp_path, monkeypatch, capsys):
        self.tmp, self.capsys = tmp_path, capsys
        self.bare = tmp_path / "pages.git"
        git("init", "--bare", "-b", "main", str(self.bare), cwd=tmp_path)
        self.project = tmp_path / "project"
        self.project.mkdir()
        self.settings(f'team = "TST"\nrepository = "{self.bare.as_posix()}"\nbase = "{BASE}/"\n')
        monkeypatch.chdir(self.project)

    def settings(self, text):
        (self.project / pages.SETTINGS_NAME).write_text(text, encoding="utf-8")

    def page(self, name, text="<p>hi</p>"):
        path = self.tmp / name
        path.write_text(text, encoding="utf-8")
        return str(path)

    def run(self, *argv):
        code = pages.main(list(argv))
        out = self.capsys.readouterr()
        return code, out.out, out.err

    def stored(self):
        if "main" not in git("branch", "--list", cwd=self.bare):
            return []
        return git("ls-tree", "-r", "--name-only", "main", cwd=self.bare).split()

    def commits(self):
        return int(git("rev-list", "--count", "main", cwd=self.bare)) if self.stored() else 0


@pytest.fixture
def trial(tmp_path, monkeypatch, capsys):
    return Trial(tmp_path, monkeypatch, capsys)


def test_publish_again_list_and_remove_on_a_local_bare_repository(trial):
    report = trial.page("report.html")
    code, out, _ = trial.run("publish", report, "--to", "TST-1/plan-report.html")
    link = f"{BASE}/TST/TST-1/plan-report.html"
    assert code == 0 and out.splitlines()[-1] == link and trial.stored() == ["TST/TST-1/plan-report.html"]
    assert trial.run("publish", report, "--to", "TST-1/plan-report.html")[1].splitlines()[-1] == link
    assert trial.commits() == 1  # an unchanged page is no new commit
    trial.run("publish", trial.page("n.md", "# notes"), "--to", "TST-2/notes.md")
    assert trial.run("list")[1].splitlines() == [link, f"{BASE}/TST/TST-2/notes.md"]
    assert trial.run("list", "TST-2")[1].splitlines() == [f"{BASE}/TST/TST-2/notes.md"]
    assert trial.run("remove", "TST-1/plan-report.html")[0] == 0
    assert trial.stored() == ["TST/TST-2/notes.md"]
    assert trial.run("remove", "TST-1/plan-report.html")[0] == 1


def test_a_refused_push_is_made_again_on_the_newer_copy_and_loses_no_other_page(trial, monkeypatch):
    real_push, rivals = pages.push, []

    def push_after_a_rival(settings, work):
        if not rivals:  # the rival's page lands between this clone and this push
            rivals.append(None)
            rivals[0] = pages.main(["publish", trial.page("rival.html"), "--to", "TST-9/rival.html"])
        return real_push(settings, work)

    monkeypatch.setattr(pages, "push", push_after_a_rival)
    code, out, _ = trial.run("publish", trial.page("mine.html"), "--to", "TST-1/mine.html")
    assert code == 0 and rivals == [0]
    assert trial.stored() == ["TST/TST-1/mine.html", "TST/TST-9/rival.html"]


@pytest.mark.parametrize("to, file", [
    ("TST-1/../x.html", "a.html"), ("../TST-1/x.html", "a.html"), ("TST-1/sub/x.html", "a.html"),
    ("/TST-1/x.html", "a.html"), ("TST-1\\x.html", "a.html"), ("TST-1/x.html", "a.txt"),
    ("TST-1/x.png", "a.html"), ("TST-1", "a.html"),
    ("TST-1/x.html.", "a.html"), ("TST-1./x.html", "a.html"), ("TST-1/x.md.", "a.html"), ("TST-1/x.html ", "a.html"),
    ("TST-1/NUL.html", "a.html"), ("TST-1/con.md", "a.html"), ("TST-1/com1.html", "a.html"), ("lpt9/x.html", "a.html"),
])
def test_a_name_that_leaves_its_folder_or_another_file_type_is_refused_before_any_push(trial, to, file):
    code, out, err = trial.run("publish", trial.page(file), "--to", to)
    assert code == 1 and out == "" and err.startswith("error:") and trial.stored() == []


def test_no_settings_file_gives_the_reason_the_files_path_and_exit_3_without_a_link(trial):
    (trial.project / pages.SETTINGS_NAME).unlink()
    path = trial.page("r.html")
    code, out, err = trial.run("publish", path, "--to", "TST-1/r.html")
    assert code == 3 and out == "" and pages.SETTINGS_NAME in err and err.splitlines()[-1] == str(Path(path).resolve())
    assert "http" not in err and trial.run("list")[0] == 3
    for mistyped in ("credential_helper = 123", "credential_helper = [1]"):  # a mistyped setting is not published, not a crash
        trial.settings(f'team = "TST"\nrepository = "{trial.bare.as_posix()}"\nbase = "{BASE}"\n{mistyped}\n')
        code, out, err = trial.run("publish", path, "--to", "TST-1/r.html")
        assert code == 3 and out == "" and "credential_helper" in err and err.splitlines()[-1] == str(Path(path).resolve())


def test_a_failed_push_prints_no_credential_and_no_link(trial):
    trial.settings('team = "TST"\nrepository = "https://x-token:TOKEN-IN-ADDRESS@127.0.0.1:9/none.git"\n'
                   'base = "https://pages.example"\ncredential_helper = "echo password=HELPER-SECRET"\n')
    path = trial.page("r.html")
    code, out, err = trial.run("publish", path, "--to", "TST-1/r.html")
    assert code == 3 and out == "" and err.splitlines()[-1] == str(Path(path).resolve())
    assert "pages.example" not in err
    assert "TOKEN-IN-ADDRESS" not in err and "HELPER-SECRET" not in err
    # git may echo either in its own words: what reaches the output is scrubbed
    echoed = "fatal: https://x-token:TOKEN-IN-ADDRESS@host/r.git, helper 'echo password=HELPER-SECRET' failed"
    shown = pages.scrub(pages.load_settings(), echoed)
    assert "TOKEN-IN-ADDRESS" not in shown and "HELPER-SECRET" not in shown
    bare = ["ghs_" + "0" * 36, "ghp_" + "a1" * 18, "gho_" + "b" * 36, "ghu_" + "c" * 36, "github_pat_" + "D1_" * 20]
    shown = pages.scrub(pages.load_settings(), "remote: invalid token " + " and ".join(bare))
    assert not any(token[:12] in shown for token in bare)


def test_the_callers_git_environment_is_not_used_and_the_caller_s_repository_is_not_touched(trial, monkeypatch):
    decoy = trial.tmp / "decoy.git"
    git("init", "--bare", str(decoy), cwd=trial.tmp)
    monkeypatch.setenv("GIT_DIR", str(decoy))
    monkeypatch.setenv("GIT_INDEX_FILE", str(trial.tmp / "other-index"))
    monkeypatch.setenv("GIT_OBJECT_DIRECTORY", str(decoy / "objects"))
    monkeypatch.setenv("GIT_CONFIG_COUNT", "1")
    monkeypatch.setenv("GIT_CONFIG_KEY_0", "credential.helper")
    monkeypatch.setenv("GIT_CONFIG_VALUE_0", "!echo password=LEAK")
    code, out, _ = trial.run("publish", trial.page("r.html"), "--to", "TST-1/r.html")
    for var in ("GIT_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY"):  # the checks below use git themselves
        monkeypatch.delenv(var)
    assert code == 0 and trial.stored() == ["TST/TST-1/r.html"]
    assert not (trial.tmp / "other-index").exists() and git("count-objects", cwd=decoy).startswith("0 objects")
    assert git("for-each-ref", cwd=decoy) == ""


def test_the_helper_command_gets_the_checkout_and_the_running_python(trial):
    trial.settings(f'team = "TST"\nrepository = "r"\nbase = "{BASE}"\ncredential_helper = "{{python}} {{checkout}}/h.py"\n')
    helper = pages.load_settings().helper
    assert helper == f"{Path(sys.executable).as_posix()} {trial.project.resolve().as_posix()}/h.py"


def test_git_tracing_in_the_environment_never_lets_a_credential_header_reach_the_output(trial, monkeypatch):
    class Refuse(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            self.send_response(401)
            self.send_header("WWW-Authenticate", 'Basic realm="x"')
            self.send_header("Content-Length", "0")
            self.end_headers()

        def log_message(self, *args):
            pass

    server = http.server.HTTPServer(("127.0.0.1", 0), Refuse)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    (trial.project / "h.py").write_text("print('username=user')\nprint('password=SYNTHETIC-PASSWORD')\n", encoding="utf-8")
    trial.settings(f'team = "TST"\nrepository = "http://127.0.0.1:{server.server_port}/r.git"\nbase = "{BASE}"\n'
                   'credential_helper = "{python} {checkout}/h.py"\n')
    for var in ("GIT_TRACE", "GIT_CURL_VERBOSE", "GIT_TRACE_CURL", "GIT_TRACE_PACKET"):
        monkeypatch.setenv(var, "1")
    try:
        code, out, err = trial.run("publish", trial.page("r.html"), "--to", "TST-1/r.html")
    finally:
        server.shutdown()
    assert code == 3 and out == ""
    assert "SYNTHETIC-PASSWORD" not in err and base64.b64encode(b"user:SYNTHETIC-PASSWORD").decode() not in err
    shown = pages.scrub(pages.load_settings(), "Authorization: Basic dXNlcjpwdw==\n> authorization: Bearer abcdefgh12345")
    assert "dXNlcjpwdw" not in shown and "abcdefgh12345" not in shown


@pytest.mark.skipif(os.name == "nt", reason="the store's links are made on a system that has them")
def test_a_link_in_the_store_is_not_followed_and_the_page_it_points_at_is_unchanged(trial):
    trial.run("publish", trial.page("a.html", "<p>original</p>"), "--to", "TST-1/a.html")
    seed = trial.tmp / "seed"
    git("clone", "--quiet", str(trial.bare), str(seed), cwd=trial.tmp)
    (seed / "TST/TST-2").mkdir()
    (seed / "TST/TST-2/alias.html").symlink_to("../TST-1/a.html")
    (seed / "TST/TST-3").symlink_to("TST-1")
    git("add", "-A", cwd=seed)
    git("-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "links", cwd=seed)
    git("push", "--quiet", "origin", "HEAD", cwd=seed)
    before = trial.commits()
    for to in ("TST-2/alias.html", "TST-3/a.html"):
        path = trial.page("other.html", "<p>overwritten</p>")
        code, out, err = trial.run("publish", path, "--to", to)
        assert code == 3 and out == "" and "link" in err and err.splitlines()[-1] == str(Path(path).resolve())
    assert trial.commits() == before
    assert git("show", "main:TST/TST-1/a.html", cwd=trial.bare) == "<p>original</p>"
