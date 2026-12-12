"""Agent and skill headers must parse as YAML.

Claude Code drops an agent or skill whose front matter is not valid YAML without a word
(an unquoted `Tests: +A -R` in a description hid the step executor). PyYAML is not
installed, so this checks the subset of YAML these headers use:

* each line is `key: value`, or `key: >` / `key: |` followed by indented block-scalar lines;
* a key with no value opens a map: the more-indented `key: value` lines after it, at any depth;
* a key is plain or quoted ("git log*": allow);
* a plain (unquoted) value holds no `: ` and no ` #`, does not end with `:`, and does not start
  with a YAML indicator character (- ? : , [ ] { } # & * ! | > ' " % @ and backtick);
* a quoted value is well formed: '...' with inner quotes doubled, or "..." with backslash escapes;
* a skill has `name` and `description`; an agent (named by its file) has `description`.
"""

import re
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[1]
AGENTS = sorted(ROOT.glob("agents/*.md"))
SKILLS = sorted(ROOT.glob("skills/*/SKILL.md"))
ADAPTERS = sorted(ROOT.glob("adapters/*/*.md"))  # one folder per harness; test_package_layout checks their keys

SINGLE_QUOTED = r"'(?:[^']|'')*'"
DOUBLE_QUOTED = r'"(?:[^"\\]|\\.)*"'
KEY_LINE = re.compile(rf"^( *)([A-Za-z_][\w-]*|{SINGLE_QUOTED}|{DOUBLE_QUOTED}):(?: (.*))?$")
BLOCK_START = re.compile(r"^[>|][+-]?$")
INDICATORS = set("-?:,[]{}#&*!|>'\"%@`")


def value_problem(value):
    if value[0] in "'\"":
        quoted = SINGLE_QUOTED if value[0] == "'" else DOUBLE_QUOTED
        return None if re.fullmatch(quoted, value) else f"badly quoted {value[0]}...{value[0]} value"
    if value[0] in INDICATORS:
        return f"plain value starts with {value[0]!r}; quote it"
    if ": " in value or value.endswith(":"):
        return "plain value holds ': '; quote it"
    if " #" in value:
        return "plain value holds ' #' (a comment); quote it"
    return None


def header_problems(text, required=("name", "description")):
    lines = text.splitlines()
    if not lines or lines[0] != "---" or "---" not in lines[1:]:
        return ["no front matter between '---' lines"]
    problems, top_keys = [], set()
    levels = []  # indents of the open maps, outermost first
    block_indent = None  # indent of the key whose block scalar we are inside
    opener = None  # (line number, text) of a key with no value, waiting for its map
    for n, line in enumerate(lines[1 : lines.index("---", 1)], start=2):
        if block_indent is not None and (not line.strip() or len(line) - len(line.lstrip(" ")) > block_indent):
            continue
        block_indent = None
        match = KEY_LINE.match(line)
        if not match:
            problems.append(f"line {n}: not 'key: value': {line!r}")
            continue
        indent, key, value = len(match.group(1)), match.group(2), (match.group(3) or "").strip()
        if opener and indent <= levels[-1]:
            problems.append(f"line {opener[0]}: no value and no nested lines: {opener[1]!r}")
        elif not opener and levels and indent > levels[-1]:
            problems.append(f"line {n}: indented under a key that has a value: {line!r}")
            continue
        if opener and indent > levels[-1]:
            levels.append(indent)
        while levels and indent < levels[-1]:
            levels.pop()
        if not levels or indent != levels[-1]:
            if levels or indent:
                problems.append(f"line {n}: indentation matches no open map: {line!r}")
                continue
            levels.append(0)
        opener = None
        if indent == 0:
            top_keys.add(key)
        if not value:
            opener = (n, line)
            continue
        if BLOCK_START.match(value):
            block_indent = indent
        elif problem := value_problem(value):
            problems.append(f"line {n}: {problem}: {line!r}")
    if opener:
        problems.append(f"line {opener[0]}: no value and no nested lines: {opener[1]!r}")
    problems += [f"missing {key!r}" for key in required if key not in top_keys]
    return problems


@pytest.mark.parametrize(
    "path",
    AGENTS + SKILLS + ADAPTERS,
    ids=lambda p: p.relative_to(ROOT).as_posix(),
)
def test_header_parses(path):
    required = ("name", "description") if path in SKILLS else ("description",)
    assert header_problems(path.read_text(encoding="utf-8"), required) == []


def header(description):
    return f"---\nname: x\ndescription: {description}\nmodel: m\n---\nbody\n"


def with_extra(extra):
    return f"---\nname: x\ndescription: y\n{extra}\n---\n"


@pytest.mark.parametrize(
    ("text", "ok"),
    [
        # the header that hid the step executor
        (header("reports back with evidence, including `Tests: +A -R = net N (budget B)` and more."), False),
        (header("\"reports back with evidence, including `Tests: +A -R = net N (budget B)`.\""), True),
        (header("its net tests against its budget (`net:` line)"), True),
        (header("'it''s fine: quoted'"), True),
        (header("'unclosed"), False),
        (header('"bad " inner"'), False),
        (header('"escaped \\" inner"'), True),
        (header("text # a comment"), False),
        (header("`starts with a backtick`"), False),
        ("---\nname: x\ndescription: >\n  folded: text\n\n  more # here\n---\n", True),
        ("---\nname: x\n---\n", False),
        # valid YAML, but outside the subset: write a block scalar instead
        ("---\nname: x\ndescription: y\n  continued plain line\n---\n", False),
        # nested maps
        (with_extra('permission:\n  edit: deny\n  bash:\n    "*": deny\n    "git log*": allow\n    \'git *\': ask'), True),
        (with_extra("permission:\n  edit: deny\nmodel: m"), True),
        (with_extra("permission:\n  bash:\n    a: b: c"), False),
        (with_extra("permission:\n  edit: #deny"), False),
        (with_extra("permission:\n  bash:\n    git log*: allow"), False),
        (with_extra("permission:\n   edit: deny\n  bash: deny"), False),
        (with_extra("permission:\nmodel: m"), False),
        (with_extra("permission:\n  just text"), False),
        (with_extra("permission: x\n  edit: deny"), False),
    ],
)
def test_header_rule(text, ok):
    assert (header_problems(text) == []) is ok, header_problems(text)
