"""Runs the efiongs-fomo tools at the suite this project pins; standard library only.

    python tools.py run <tool> [args...]   run a tool, downloading it on first use
    python tools.py pin latest|<tag>       move the pin to another release
    python tools.py --version              print the pinned suite

The pin is tools-manifest.json beside this file: the release's manifest.json, copied verbatim.
Each release's binaries are cached per user in <cache>/<suite>/ (Windows: %LOCALAPPDATA%\\efiongs-fomo,
elsewhere ~/.cache/efiongs-fomo); the environment variable AFT_CACHE replaces <cache>.
Source and releases: https://github.com/efi0ng/efiongs-fomo (public).
"""
import hashlib
import json
import os
import platform
import subprocess
import sys
import tempfile
import urllib.request
from pathlib import Path

MANIFEST = Path(__file__).resolve().with_name("tools-manifest.json")
RELEASES = "https://github.com/efi0ng/efiongs-fomo/releases"
SYSTEMS = {"windows": "windows", "linux": "linux", "darwin": "darwin"}
ARCHITECTURES = {"amd64": "amd64", "x86_64": "amd64", "arm64": "arm64", "aarch64": "arm64"}


class Refusal(Exception):
    """A clear message for the user; the launcher exits 2."""


def cache_root(env=os.environ, system=platform.system()):
    if env.get("AFT_CACHE"):
        return Path(env["AFT_CACHE"])
    if system == "Windows" and env.get("LOCALAPPDATA"):
        return Path(env["LOCALAPPDATA"]) / "efiongs-fomo"
    return Path.home() / ".cache" / "efiongs-fomo"


def platform_key(system, machine):
    """The manifest's name for a platform (Windows reports AMD64, Linux x86_64, macOS arm64), or None."""
    os_name, arch = SYSTEMS.get(system.lower()), ARCHITECTURES.get(machine.lower())
    return f"{os_name}-{arch}" if os_name and arch else None


def asset_url(suite, name):
    return f"{RELEASES}/download/{suite}/{name}"


def fetch(url):
    try:
        with urllib.request.urlopen(url, timeout=60) as response:
            return response.read()
    except OSError as error:
        raise Refusal(f"tools.py: could not download {url}: {error}") from error


def has_sha256(path, expected):
    """Whether the file at ``path`` exists and its sha256 is ``expected``."""
    try:
        return hashlib.sha256(path.read_bytes()).hexdigest() == expected
    except OSError:
        return False


def ensure(manifest, tool, root, system, machine, fetch=fetch):
    """The path of the tool's binary for this platform, downloaded into the cache on first use. A cached file is used only
    when its sha256 is the pin's (checked on every use); otherwise it is downloaded again and replaced."""
    suite, tools = manifest["suite"], manifest["tools"]
    if tool not in tools:
        raise Refusal(f"tools.py: no tool {tool} in the pinned suite {suite}; it has: {', '.join(sorted(tools))}")
    files = tools[tool]["files"]
    key = platform_key(system, machine)
    if key not in files:
        raise Refusal(f"tools.py: no {tool} binary for {system} {machine}; the pinned release has: "
                      f"{', '.join(sorted(files)) or 'none'}")
    entry = files[key]
    path = root / suite / entry["name"]
    if has_sha256(path, entry["sha256"]):
        return path
    url = asset_url(suite, entry["name"])
    data = fetch(url)
    actual = hashlib.sha256(data).hexdigest()
    if actual != entry["sha256"]:
        raise Refusal(f"tools.py: refused {url}: its sha256 is {actual}, the manifest says {entry['sha256']}")
    path.parent.mkdir(parents=True, exist_ok=True)
    # A temp name and a rename: two runs at once can never leave or run half a file.
    handle, temp = tempfile.mkstemp(dir=path.parent, prefix=f".{entry['name']}.")
    try:
        with os.fdopen(handle, "wb") as out:
            out.write(data)
        os.chmod(temp, 0o755)  # Release assets carry no mode; the executable bit is ours to set.
        try:
            os.replace(temp, path)
        except PermissionError as error:
            if not path.is_file():
                raise
            if not has_sha256(path, entry["sha256"]):  # Windows: fine only if another run put the right file there and is running it.
                raise Refusal(f"tools.py: {path} does not have the pinned sha256 and could not be replaced ({error})") from error
    finally:
        if os.path.exists(temp):
            os.remove(temp)
    return path


def major(version):
    return version.split(".")[0] if version else None


def pin_report(old, new):
    """One line for the suite and one per tool: old and new version, MAJOR marked."""
    lines = [f"suite {old.get('suite', '(none)')} -> {new['suite']}"]
    old_tools, new_tools = old.get("tools", {}), new["tools"]
    for tool in sorted(old_tools.keys() | new_tools.keys()):
        before = old_tools.get(tool, {}).get("version")
        after = new_tools.get(tool, {}).get("version")
        line = f"{tool} {before or '(new)'} -> {after or '(removed)'}"
        if before and after and major(before) != major(after):
            line += "  MAJOR"
        lines.append(line)
    return lines


def pin(manifest_path, ref, fetch=fetch):
    """Rewrite the pin from a release's manifest.json; returns the report lines."""
    url = f"{RELEASES}/latest/download/manifest.json" if ref == "latest" else asset_url(ref, "manifest.json")
    data = fetch(url)
    try:
        new = json.loads(data)
    except ValueError:
        new = None
    if not (isinstance(new, dict) and isinstance(new.get("suite"), str) and isinstance(new.get("tools"), dict)):
        raise Refusal(f"tools.py: {url} is not a suite manifest")
    old = json.loads(manifest_path.read_bytes()) if manifest_path.is_file() else {}
    manifest_path.write_bytes(data)
    return pin_report(old, new)


def load(manifest_path):
    try:
        return json.loads(manifest_path.read_bytes())
    except (OSError, ValueError) as error:
        raise Refusal(f"tools.py: cannot read the pin {manifest_path}: {error}") from error


def main(argv=None, manifest_path=MANIFEST, root=None, system=None, machine=None, fetch=fetch, runner=subprocess.run):
    argv = sys.argv[1:] if argv is None else argv
    try:
        if argv == ["--version"]:
            print(load(manifest_path)["suite"])
            return 0
        if len(argv) >= 2 and argv[0] == "run":
            path = ensure(load(manifest_path), argv[1], root or cache_root(), system or platform.system(),
                          machine or platform.machine(), fetch)
            return runner([str(path), *argv[2:]]).returncode
        if len(argv) == 2 and argv[0] == "pin":
            print("\n".join(pin(manifest_path, argv[1], fetch)))
            return 0
        raise Refusal(__doc__.strip())
    except Refusal as refusal:
        print(refusal, file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
