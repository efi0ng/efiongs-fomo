import hashlib
import importlib.util
import json
import os
from pathlib import Path
from types import SimpleNamespace

import pytest

SCRIPTS = Path(__file__).parents[2] / "skills/efiongs-fomo-map/scripts"
spec = importlib.util.spec_from_file_location("tools_launcher", SCRIPTS / "tools.py")
tools = importlib.util.module_from_spec(spec)
spec.loader.exec_module(tools)

BINARY = b"fake map-check"


def manifest(version="1.0.0", sha=hashlib.sha256(BINARY).hexdigest(), suite="v0.20261128.0"):
    return {"suite": suite, "tools": {"map-check": {"version": version, "files": {
        "linux-amd64": {"name": "map-check-linux-amd64", "sha256": sha},
        "windows-amd64": {"name": "map-check-windows-amd64.exe", "sha256": sha}}}}}


class Fetch:
    def __init__(self, data=BINARY):
        self.data, self.urls = data, []

    def __call__(self, url):
        self.urls.append(url)
        return self.data


@pytest.mark.parametrize("system,machine,key", [
    ("Windows", "AMD64", "windows-amd64"),
    ("Linux", "x86_64", "linux-amd64"),
    ("Darwin", "arm64", "darwin-arm64"),
    ("FreeBSD", "amd64", None),
])
def test_the_platform_names_its_manifest_entry(system, machine, key):
    assert tools.platform_key(system, machine) == key


def test_the_first_run_downloads_checks_and_makes_the_binary_executable(tmp_path):
    fetch = Fetch()
    path = tools.ensure(manifest(), "map-check", tmp_path, "Linux", "x86_64", fetch)
    assert fetch.urls == ["https://github.com/efi0ng/efiongs-fomo/releases/download/v0.20261128.0/map-check-linux-amd64"]
    assert path == tmp_path / "v0.20261128.0" / "map-check-linux-amd64"
    assert path.read_bytes() == BINARY
    assert os.listdir(path.parent) == [path.name]  # no temp file left
    if os.name != "nt":
        assert os.access(path, os.X_OK)


def test_a_cached_binary_is_run_without_downloading(tmp_path):
    cached = tmp_path / "v0.20261128.0" / "map-check-windows-amd64.exe"
    cached.parent.mkdir()
    cached.write_bytes(BINARY)
    fetch, calls = Fetch(), []
    pin = tmp_path / "tools-manifest.json"
    pin.write_text(json.dumps(manifest()))
    code = tools.main(["run", "map-check", "check", "--root", "x"], manifest_path=pin, root=tmp_path,
                      system="Windows", machine="AMD64", fetch=fetch,
                      runner=lambda args: calls.append(args) or SimpleNamespace(returncode=1))
    assert (code, fetch.urls, calls) == (1, [], [[str(cached), "check", "--root", "x"]])


def test_a_cached_binary_with_the_wrong_sha256_is_never_returned_it_is_downloaded_again_or_refused(tmp_path):
    cached = tmp_path / "v0.20261128.0" / "map-check-linux-amd64"
    cached.parent.mkdir()
    cached.write_bytes(b"corrupt or swapped")
    fetch = Fetch()
    assert tools.ensure(manifest(), "map-check", tmp_path, "Linux", "x86_64", fetch) == cached
    assert fetch.urls and cached.read_bytes() == BINARY  # replaced by the pinned bytes
    tools.ensure(manifest(), "map-check", tmp_path, "Linux", "x86_64", fetch)
    assert len(fetch.urls) == 1  # a right file is not downloaded again
    cached.write_bytes(b"corrupt again")
    with pytest.raises(tools.Refusal, match="its sha256 is"):
        tools.ensure(manifest(), "map-check", tmp_path, "Linux", "x86_64", Fetch(b"still wrong"))


def test_a_wrong_cached_binary_that_cannot_be_replaced_is_refused_in_words(tmp_path, monkeypatch):
    cached = tmp_path / "v0.20261128.0" / "map-check-linux-amd64"
    cached.parent.mkdir()
    cached.write_bytes(b"corrupt")

    def in_use(src, dst):
        raise PermissionError("in use")
    monkeypatch.setattr(tools.os, "replace", in_use)
    with pytest.raises(tools.Refusal, match="does not have the pinned sha256 and could not be replaced"):
        tools.ensure(manifest(), "map-check", tmp_path, "Linux", "x86_64", Fetch())


def test_a_download_with_the_wrong_sha256_is_refused_and_not_kept(tmp_path):
    with pytest.raises(tools.Refusal, match=r"refused .*map-check-linux-amd64: its sha256 is \w+, the manifest says 00"):
        tools.ensure(manifest(sha="00"), "map-check", tmp_path, "Linux", "x86_64", Fetch())
    assert not (tmp_path / "v0.20261128.0").exists()


def test_a_platform_the_release_lacks_exits_2_naming_what_it_has(tmp_path, capsys):
    pin = tmp_path / "tools-manifest.json"
    pin.write_text(json.dumps(manifest()))
    fetch = Fetch()
    assert tools.main(["run", "map-check"], manifest_path=pin, root=tmp_path, system="Darwin", machine="x86_64",
                      fetch=fetch) == 2
    assert capsys.readouterr().err == (
        "tools.py: no map-check binary for Darwin x86_64; the pinned release has: linux-amd64, windows-amd64\n")
    assert fetch.urls == []


def test_pin_rewrites_the_manifest_verbatim_and_reports_each_version(tmp_path):
    pin = tmp_path / "tools-manifest.json"
    pin.write_text(json.dumps(manifest()))
    new = manifest(version="2.0.0", suite="v0.20261201.0")
    new["tools"]["other"] = {"version": "1.0.0", "files": {}}
    data = json.dumps(new, indent=2).encode()
    fetch = Fetch(data)
    assert tools.pin(pin, "latest", fetch) == [
        "suite v0.20261128.0 -> v0.20261201.0", "map-check 1.0.0 -> 2.0.0  MAJOR", "other (new) -> 1.0.0"]
    assert fetch.urls == ["https://github.com/efi0ng/efiongs-fomo/releases/latest/download/manifest.json"]
    assert pin.read_bytes() == data


def test_pin_to_a_tag_reads_that_release_and_marks_no_major_for_a_minor_step(tmp_path):
    pin = tmp_path / "tools-manifest.json"
    pin.write_text(json.dumps(manifest()))
    fetch = Fetch(json.dumps(manifest(version="1.1.0", suite="v0.20261201.0")).encode())
    assert tools.pin(pin, "v0.20261201.0", fetch)[1] == "map-check 1.0.0 -> 1.1.0"
    assert fetch.urls == ["https://github.com/efi0ng/efiongs-fomo/releases/download/v0.20261201.0/manifest.json"]


def test_pin_refuses_what_is_not_a_manifest_and_keeps_the_old_pin(tmp_path):
    pin = tmp_path / "tools-manifest.json"
    pin.write_text("old")
    with pytest.raises(tools.Refusal, match="is not a suite manifest"):
        tools.pin(pin, "latest", Fetch(b"<html>"))
    assert pin.read_text() == "old"


def test_version_prints_the_pinned_suite(tmp_path, capsys):
    pin = tmp_path / "tools-manifest.json"
    pin.write_text(json.dumps(manifest()))
    assert tools.main(["--version"], manifest_path=pin) == 0
    assert capsys.readouterr().out == "v0.20261128.0\n"


def test_the_cache_root_is_overridable_and_otherwise_per_user():
    assert tools.cache_root({"AFT_CACHE": "/c"}, "Linux") == Path("/c")
    assert tools.cache_root({"LOCALAPPDATA": "/l"}, "Windows") == Path("/l/efiongs-fomo")
    assert tools.cache_root({}, "Linux") == Path.home() / ".cache/efiongs-fomo"


def test_the_committed_pin_names_a_release_with_every_platform():
    pinned = json.loads((SCRIPTS / "tools-manifest.json").read_bytes())
    assert set(pinned["tools"]["map-check"]["files"]) == {"windows-amd64", "linux-amd64", "darwin-arm64"}


def write_pin(tmp_path, content=None):
    pin = tmp_path / "tools-manifest.json"
    pin.write_text(json.dumps(manifest()) if content is None else content)
    return pin


def leftovers(folder):
    return [name for name in os.listdir(folder) if name.startswith(".map-check-")] if folder.exists() else []


def test_an_unknown_tool_is_refused_naming_the_tools_the_pin_has(tmp_path):
    with pytest.raises(tools.Refusal, match=r"^tools.py: no tool nope in the pinned suite v0.20261128.0; it has: map-check$"):
        tools.ensure(manifest(), "nope", tmp_path, "Linux", "x86_64", Fetch())


def test_a_replace_refused_because_another_run_placed_the_binary_uses_that_binary(tmp_path, monkeypatch):
    target = tmp_path / "v0.20261128.0" / "map-check-linux-amd64"

    def raced(src, dst):
        Path(dst).write_bytes(BINARY)
        raise PermissionError("in use")
    monkeypatch.setattr(tools.os, "replace", raced)
    assert tools.ensure(manifest(), "map-check", tmp_path, "Linux", "x86_64", Fetch()) == target
    assert leftovers(target.parent) == []


def test_a_refused_replace_with_no_binary_in_place_is_raised_and_leaves_no_temp_file(tmp_path, monkeypatch):
    def refused(src, dst):
        raise PermissionError("denied")
    monkeypatch.setattr(tools.os, "replace", refused)
    with pytest.raises(PermissionError):
        tools.ensure(manifest(), "map-check", tmp_path, "Linux", "x86_64", Fetch())
    assert os.listdir(tmp_path / "v0.20261128.0") == []


def test_a_failed_chmod_leaves_no_temp_file(tmp_path, monkeypatch):
    def broken(path, mode):
        raise OSError("chmod failed")
    monkeypatch.setattr(tools.os, "chmod", broken)
    with pytest.raises(OSError, match="chmod failed"):
        tools.ensure(manifest(), "map-check", tmp_path, "Linux", "x86_64", Fetch())
    assert os.listdir(tmp_path / "v0.20261128.0") == []


@pytest.mark.parametrize("error", [tools.urllib.error.URLError("no route"), OSError("reset")])
def test_a_failed_download_is_a_refusal(monkeypatch, error):
    def urlopen(url, timeout):
        raise error
    monkeypatch.setattr(tools.urllib.request, "urlopen", urlopen)
    with pytest.raises(tools.Refusal, match=r"^tools.py: could not download https://x/y: "):
        tools.fetch("https://x/y")


def test_a_failed_download_exits_2_with_the_message(tmp_path, monkeypatch, capsys):
    def urlopen(url, timeout):
        raise tools.urllib.error.URLError("no route")
    monkeypatch.setattr(tools.urllib.request, "urlopen", urlopen)
    code = tools.main(["run", "map-check"], manifest_path=write_pin(tmp_path), root=tmp_path,
                      system="Linux", machine="x86_64")
    assert code == 2
    assert capsys.readouterr().err.startswith(
        "tools.py: could not download https://github.com/efi0ng/efiongs-fomo/releases/download/v0.20261128.0/map-check-linux-amd64:")


@pytest.mark.parametrize("argv", [[], ["run"], ["pin"], ["pin", "a", "b"], ["--version", "x"]])
def test_bad_usage_exits_2_with_the_usage(tmp_path, capsys, argv):
    assert tools.main(argv, manifest_path=write_pin(tmp_path), fetch=Fetch()) == 2
    assert "python tools.py run <tool> [args...]" in capsys.readouterr().err


@pytest.mark.parametrize("content", [None, "not json"])
def test_a_missing_or_unreadable_pin_exits_2(tmp_path, capsys, content):
    pin = tmp_path / "tools-manifest.json"
    if content is not None:
        pin.write_text(content)
    assert tools.main(["run", "map-check"], manifest_path=pin, root=tmp_path, fetch=Fetch()) == 2
    assert capsys.readouterr().err.startswith(f"tools.py: cannot read the pin {pin}:")


def test_main_pin_prints_the_report_and_rewrites_the_pin(tmp_path, capsys):
    pin = write_pin(tmp_path)
    data = json.dumps(manifest(version="1.0.1", suite="v0.20261201.0")).encode()
    assert tools.main(["pin", "latest"], manifest_path=pin, fetch=Fetch(data)) == 0
    assert capsys.readouterr().out == "suite v0.20261128.0 -> v0.20261201.0\nmap-check 1.0.0 -> 1.0.1\n"
    assert pin.read_bytes() == data


def test_the_report_names_a_removed_tool_and_a_first_pin():
    assert tools.pin_report(manifest(), {"suite": "v1", "tools": {}}) == [
        "suite v0.20261128.0 -> v1", "map-check 1.0.0 -> (removed)"]
    assert tools.pin_report({}, manifest())[0] == "suite (none) -> v0.20261128.0"


def test_the_committed_pin_has_what_the_launcher_reads():
    pin = tools.load(tools.MANIFEST)
    assert pin["suite"].startswith("v")
    assert pin["tools"]["map-check"]["version"]
    for tool in pin["tools"].values():
        assert len(tool["source_sha256"]) == 64
        assert set(tool["files"]) == {"darwin-arm64", "linux-amd64", "windows-amd64"}
        for entry in tool["files"].values():
            assert entry["name"] and len(entry["sha256"]) == 64 and int(entry["sha256"], 16) >= 0
