"""The agents' bodies, their per-harness adapters and the skills' bundled-file paths hold together.

A body carries the work; `adapters/<harness>/` carries only what that harness needs to run it. A
missing adapter, a `model` in one, or a path to a file that is not there fails without a word at
the user's end (Claude Code and PI drop an agent without a `name`), so both are checked here.
"""

import re
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[1]
SKILLS = ROOT / "skills"
BODIES = {p.stem: p for p in sorted((ROOT / "agents").glob("*.md"))}

# The header keys each harness needs, and the folder it keeps its skills in.
HARNESS_KEYS = {
    "claude": {"name", "description", "tools"},
    "pi": {"name", "description"},
    "opencode": {"description", "mode", "permission"},
}
SKILLS_FOLDER = {"claude": ".claude/skills", "pi": ".pi/skills", "opencode": ".opencode/skills"}


def top_level(path):
    """The header's top-level keys and their one-line values."""
    lines = path.read_text(encoding="utf-8").splitlines()
    header = lines[1 : lines.index("---", 1)]
    pairs = (re.match(r"^([A-Za-z_][\w-]*):(?: (.*))?$", line) for line in header if not line.startswith(" "))
    return {m.group(1): (m.group(2) or "") for m in pairs if m}


@pytest.mark.parametrize("harness", sorted(HARNESS_KEYS))
def test_adapters_are_complete_and_point_at_their_body(harness):
    adapters = {p.stem: p for p in sorted((ROOT / "adapters" / harness).glob("*.md"))}
    assert set(adapters) == set(BODIES), f"{harness} has no adapter for an agent, or one for no agent"
    for name, adapter in adapters.items():
        assert set(top_level(BODIES[name])) == {"description"}, f"{name}: mode, model and permission belong to an adapter"
        keys = top_level(adapter)
        assert set(keys) == HARNESS_KEYS[harness], f"{harness}/{name}: header keys {sorted(keys)}"
        if "name" in keys:
            assert keys["name"] == name
        assert keys["description"] == top_level(BODIES[name])["description"], f"{harness}/{name}: description drifted"
        text = adapter.read_text(encoding="utf-8")
        assert f"`.skillshare/agents/{name}.md`" in text
        assert f"`{SKILLS_FOLDER[harness]}/<skill name>/`" in text


PATH = r"(?:references|scripts)/[\w./-]*\w/?"
# A skill's name, with the path after it if it has one; or a path with no skill in front.
BUNDLED = re.compile(rf"(?P<skill>efiongs-fomo-[a-z-]*[a-z])(?:/(?P<own>{PATH}))?|(?<![\w/.<-])(?P<bare>{PATH})")


def unresolved(text, own_skill):
    """Bundled-file paths in text that name no file. A path with no skill in front belongs to
    own_skill; in a body (own_skill None) it belongs to the last skill the text named before it."""
    missing, last = [], own_skill
    for match in BUNDLED.finditer(text):
        if match["bare"]:
            skill, path = last, match["bare"]
        else:
            if own_skill is None and (SKILLS / match["skill"]).is_dir():
                last = match["skill"]
            skill, path = match["skill"], match["own"]
        if path and (skill is None or not (SKILLS / skill / path).exists()):
            missing.append(f"{skill}/{path}")
    return missing


def test_bundled_file_paths_resolve():
    """Every path in a skill or a body resolves from the skills folder. The examples are left
    out: they are samples of another project's text, with paths of its own."""
    problems = []
    texts = [p for p in sorted(SKILLS.glob("*/**/*.md")) if "examples" not in p.parts] + list(BODIES.values())
    for md in texts:
        own = md.relative_to(SKILLS).parts[0] if md.is_relative_to(SKILLS) else None
        problems += [f"{md.relative_to(ROOT).as_posix()}: {p}" for p in unresolved(md.read_text(encoding="utf-8"), own)]
    assert problems == []
