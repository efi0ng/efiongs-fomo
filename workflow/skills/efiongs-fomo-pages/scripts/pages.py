"""Publish agent pages (.html, .md) to a private git repository and print their links (standard library and git only)."""
import argparse
import contextlib
import os
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import tomllib
from dataclasses import dataclass
from pathlib import Path

SETTINGS_NAME = "efiongs-fomo-pages.toml"
KINDS = (".html", ".md")
PUSH_TRIES = 5
# No trailing dot: Windows drops it, so the page would not be where its link says.
PART = re.compile(r"[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9_-])?")
# Windows device names are refused on every system, so a page made here opens there.
RESERVED = re.compile(r"(con|prn|aux|nul|com[1-9]|lpt[1-9])(\..*)?", re.IGNORECASE)
REFUSED = ("rejected", "non-fast-forward", "fetch first")


class PagesError(Exception):
    """A bad request: exit 1."""


class NotPublished(Exception):
    """Nothing was published or changed: exit 3."""

    def __init__(self, reason, path=None):
        super().__init__(reason)
        self.path = path


@dataclass
class Settings:
    team: str
    repository: str
    base: str
    helper: str
    root: Path


def find_settings(start):
    for folder in [start, *start.parents]:
        if (folder / SETTINGS_NAME).is_file():
            return folder / SETTINGS_NAME
    raise NotPublished(f"no {SETTINGS_NAME} in {start} or above")


def load_settings(start=None):
    path = find_settings((start or Path.cwd()).resolve())
    try:
        data = tomllib.loads(path.read_text(encoding="utf-8"))
    except (OSError, tomllib.TOMLDecodeError) as e:
        raise NotPublished(f"cannot read {path.name}: {e}") from None
    missing = [k for k in ("team", "repository", "base") if not isinstance(data.get(k), str) or not data[k]]
    if missing:
        raise NotPublished(f"{path.name} lacks {', '.join(missing)}")
    if not PART.fullmatch(data["team"]):
        raise NotPublished(f"{path.name}: team is not a folder name")
    root = path.parent
    helper = data.get("credential_helper") or ""
    if not isinstance(helper, str):
        raise NotPublished(f"{path.name}: credential_helper is not a command (text)")
    helper = helper.replace("{checkout}", shlex.quote(root.as_posix())).replace(
        "{python}", shlex.quote(Path(sys.executable).as_posix()))
    return Settings(data["team"], data["repository"], data["base"].rstrip("/"), helper, root)


def parse_name(text, whole=True):
    """`ISSUE/NAME.ext` (or just `ISSUE` when not whole) with nothing that leaves its folder."""
    parts = text.split("/")
    if len(parts) != (2 if whole else 1) or not all(PART.fullmatch(p) for p in parts):
        raise PagesError(f"bad name {text!r}: use {'ISSUE/NAME.html' if whole else 'ISSUE'}, letters, digits, . _ - only")
    if any(RESERVED.fullmatch(p) for p in parts):
        raise PagesError(f"bad name {text!r}: a Windows device name (CON, NUL, COM1 ...) cannot be a file or folder name")
    if whole and not parts[1].lower().endswith(KINDS):
        raise PagesError(f"{parts[1]!r}: only {' and '.join(KINDS)} pages")
    return parts


def link(settings, issue, name):
    return f"{settings.base}/{settings.team}/{issue}/{name}"


def scrub(settings, text):
    """Output never carries the user part of an address or the helper command."""
    if settings.helper:
        text = text.replace(settings.helper, "<helper>")
    text = re.sub(r"(?<=://)[^/@\s]+@", "", text)
    # Header lines git may print (the user part of an address is gone above), and bare tokens.
    text = re.sub(r"(?i)((?:proxy-)?authorization\W*)(?:(?:basic|bearer|token)\s+)?[^\s'\"]+", r"\1<hidden>", text)
    text = re.sub(r"\b(?:gh[pousr]_[A-Za-z0-9]{16,}|github_pat_[A-Za-z0-9_]{16,})", "<hidden>", text)
    text = re.sub(r"(?i)\b(?:basic|bearer)\s+[A-Za-z0-9._~+/=-]{8,}", "<hidden>", text)
    return text.strip()


def git(settings, cwd, *args, check=True):
    # An empty credential.helper resets git's own list (the PC's system one would push as the owner).
    config = ["-c", "credential.helper=", "-c", "core.askPass=", "-c", "commit.gpgsign=false",
              "-c", "user.name=efiongs-fomo-pages", "-c", "user.email=pages@localhost"]
    if settings.helper:
        config += ["-c", "credential.helper=!" + settings.helper]
    # No GIT_* variable passes: tracing would print the credential, and a caller's repository, index or
    # config variables (a git hook's) would point git at the caller's repository or add a helper.
    inherited = {k: v for k, v in os.environ.items() if not k.upper().startswith("GIT_")}
    env = {**inherited, "GIT_TERMINAL_PROMPT": "0", "GIT_ASKPASS": "", "SSH_ASKPASS": "", "GCM_INTERACTIVE": "never"}
    try:
        done = subprocess.run(["git", *config, *args], cwd=cwd, env=env, stdin=subprocess.DEVNULL,
                              capture_output=True, text=True, encoding="utf-8", errors="replace")
    except OSError as e:
        raise NotPublished(f"cannot run git: {e.strerror or e}") from None
    if check and done.returncode:
        raise NotPublished(f"git {args[0]} failed: {scrub(settings, done.stderr) or done.returncode}")
    return done


@contextlib.contextmanager
def clone(settings):
    with tempfile.TemporaryDirectory(prefix="pages-", ignore_cleanup_errors=True) as tmp:
        work = Path(tmp) / "work"
        git(settings, tmp, "clone", "--quiet", "--depth", "1", "--", settings.repository, str(work))
        yield work


def push(settings, work):
    return git(settings, work, "push", "--quiet", "origin", "HEAD", check=False)


def change(settings, message, edit, dest):
    """Clone, let `edit` change the files, commit, push; a refused push starts again on the newer copy."""
    for _ in range(PUSH_TRIES):
        with clone(settings) as work:
            edit(work)
            git(settings, work, "add", "-A", "--", dest.as_posix())
            if git(settings, work, "diff", "--cached", "--quiet", check=False).returncode == 0:
                return
            git(settings, work, "commit", "--quiet", "-m", message, "--", dest.as_posix())
            done = push(settings, work)
            if done.returncode == 0:
                return
            if not any(word in done.stderr for word in REFUSED):
                raise NotPublished(f"git push failed: {scrub(settings, done.stderr) or done.returncode}")
    raise NotPublished(f"push refused {PUSH_TRIES} times: others publish at the same time")


def refuse_links(work, dest):
    """A link in the clone would let a page be written or removed somewhere else."""
    here = work
    for part in dest.parts:
        here = here / part
        if here.is_symlink():
            raise NotPublished(f"{here.relative_to(work).as_posix()} in the pages repository is a link; nothing was changed")


def cmd_publish(args):
    issue, name = parse_name(args.to)
    source = Path(args.file)
    if source.suffix.lower() not in KINDS:
        raise PagesError(f"{source.name!r}: only {' and '.join(KINDS)} pages")
    if not source.is_file():
        raise PagesError(f"no such file: {source}")
    try:
        settings = load_settings()
        dest = Path(settings.team, issue, name)

        def edit(work):
            refuse_links(work, dest)
            try:
                (work / dest).parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(source, work / dest)
            except OSError as e:
                raise NotPublished(f"cannot copy the page: {e.strerror or e}") from None

        change(settings, f"Publish {dest.as_posix()}", edit, dest)
    except NotPublished as e:
        e.path = source.resolve()
        raise
    return link(settings, issue, name)


def cmd_remove(args):
    issue, name = parse_name(args.name)
    settings = load_settings()
    dest = Path(settings.team, issue, name)

    def edit(work):
        refuse_links(work, dest)
        if not (work / dest).is_file():
            raise PagesError(f"no such page: {dest.as_posix()}")
        (work / dest).unlink()

    change(settings, f"Remove {dest.as_posix()}", edit, dest)
    return f"Removed {link(settings, issue, name)}"


def cmd_list(args):
    settings = load_settings()
    where = [parse_name(args.issue, whole=False)[0]] if args.issue else []
    with clone(settings) as work:
        base = work.joinpath(settings.team, *where)
        pages = sorted(p.relative_to(work / settings.team).as_posix() for p in base.rglob("*") if p.is_file())
    return "\n".join(f"{settings.base}/{settings.team}/{p}" for p in pages)


def build_parser():
    p = argparse.ArgumentParser(prog="pages.py", description="Publish agent pages to the project's pages repository.")
    sub = p.add_subparsers(dest="command", required=True)
    s = sub.add_parser("publish", help="publish a page and print its link")
    s.set_defaults(func=cmd_publish)
    s.add_argument("file")
    s.add_argument("--to", required=True, help="ISSUE/NAME.html or ISSUE/NAME.md")
    s = sub.add_parser("remove", help="remove a page")
    s.set_defaults(func=cmd_remove)
    s.add_argument("name", help="ISSUE/NAME.html")
    s = sub.add_parser("list", help="list the links of the team's pages, or of one issue's")
    s.set_defaults(func=cmd_list)
    s.add_argument("issue", nargs="?")
    return p


def main(argv=None):
    args = build_parser().parse_args(argv)
    try:
        out = args.func(args)
    except PagesError as e:
        print(f"error: {e}", file=sys.stderr)
        return 1
    except NotPublished as e:
        print(f"not published: {e}" + (f"\n{e.path}" if e.path else ""), file=sys.stderr)
        return 3
    if out:
        print(out)
    return 0


if __name__ == "__main__":
    sys.exit(main())
