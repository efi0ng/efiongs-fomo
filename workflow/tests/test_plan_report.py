"""The plan report template has its sections in order, and loads nothing from outside.

The owner opens the filled report from a Linear attachment: a script or an outside request in it
would run or leak on open, so the template stays a plain, self-contained page.
"""

import re
from pathlib import Path

TEMPLATE = (
    Path(__file__).resolve().parents[1]
    / "skills/efiongs-fomo-refinement/references/plan-report.html"
)
SECTIONS = [
    "What you're agreeing to",
    "Steps",
    "Open items",
    "Cost and your checks",
    "Left out on purpose",
    "Where to push back",
    "What changes with this plan",
    "Other decisions",
]
OLD_SECTIONS = ["Invariants", "Decisions made for you"]
# a sentence that would read the same in every report
FIXED_INTRO = ["read-only reviewer", "Each says first", "Full text:", "Preview:"]
# every attribute value, whatever the attribute
ATTRIBUTE = re.compile(r"""\s[\w:-]+\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>"']+))""")
# a value that leaves the page: a scheme, a // address anywhere in it, or a url
LEAVES = re.compile(r"^\s*[a-z][a-z0-9+.-]*:|(?:^|[\s,;=])//|url\s*=|url\(", re.I)
CSS_LEAVES = re.compile(r"@import|url\(", re.I)


def page_without_comments():
    return re.sub(r"<!--.*?-->", "", TEMPLATE.read_text(encoding="utf-8"), flags=re.S)


def test_template_has_its_sections_in_order_and_is_self_contained():
    page = page_without_comments()
    found = re.findall(r"<h2>(.+?)(?: <span class=\"count\">(.+?)</span>)?</h2>", page)
    assert [title for title, _ in found] == SECTIONS
    # every section has its count except the first, a short summary
    assert all(count.strip() for title, count in found if title != SECTIONS[0])
    for old in OLD_SECTIONS:
        assert f"<h2>{old}" not in page
    assert "agreeing to <span" not in page
    # one fold in the changes (the low-impact rows) and one in the other decisions
    for heading in ("What changes with this plan", "Other decisions"):
        body = page[page.index(f"<h2>{heading}") :].split("</section>")[0]
        assert body.count("<details") == 1
    assert "Medium impact" in page and "High impact" in page
    # "shown" only where something is folded; the changes heading counts rows only
    counts = dict(found)
    assert not [t for t in ("Steps", "Cost and your checks", "Left out on purpose") if "shown" in counts[t]]
    assert "asked" not in counts["What changes with this plan"]
    assert not [text for text in FIXED_INTRO if text in page]
    assert 'class="lead"' not in page and "leadgrid" not in page
    assert "<style>" in page and "<svg " in page
    assert "{{PURPOSE}}" in page
    assert not re.search(r"<script|<link|<iframe|<object|<embed|<form|<base|<meta[^>]+http-equiv", page, re.I)
    assert not re.search(r"https?:", page, re.I)
    values = [next(v for v in m.groups() if v is not None) for m in ATTRIBUTE.finditer(page)]
    assert values and not [v for v in values if LEAVES.search(v)]
    assert not CSS_LEAVES.search(page)
