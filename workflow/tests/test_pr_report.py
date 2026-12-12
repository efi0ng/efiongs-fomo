"""The PR report template has its sections in order, and loads nothing from outside.

The owner opens the filled report from a Linear attachment: a script or an outside request in it
would run or leak on open, so the template stays a plain, self-contained page. Screenshots are
the one allowed source value: embedded `data:image/` URIs.
"""

import re
from pathlib import Path

TEMPLATE = (
    Path(__file__).resolve().parents[1]
    / "skills/efiongs-fomo-orchestration/references/pr-report.html"
)
SECTIONS = [
    "What's new",
    "Assumed decisions",
    "Cost and your checks",
    "Where to push back",
    "Quality",
    "Screenshots",
]
ATTRIBUTE = re.compile(r"""\s[\w:-]+\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>"']+))""")
LEAVES = re.compile(r"^\s*[a-z][a-z0-9+.-]*:|(?:^|[\s,;=])//|url\s*=|url\(", re.I)
EMBEDDED_IMAGE = re.compile(r"^data:image/(png|jpeg|webp);base64,", re.I)
CSS_LEAVES = re.compile(r"@import|url\(", re.I)


def page_without_comments():
    return re.sub(r"<!--.*?-->", "", TEMPLATE.read_text(encoding="utf-8"), flags=re.S)


def test_template_has_its_sections_in_order_and_is_self_contained():
    page = page_without_comments()
    found = re.findall(r'<h2>(.+?) <span class="count">(.+?)</span></h2>', page)
    assert [title for title, _ in found] == SECTIONS
    assert all(count.strip() for _, count in found)
    assert not [text for text in ("read-only reviewer", "Full text:", "Preview:") if text in page]
    assert 'class="lead"' not in page and "leadgrid" not in page
    assert "{{HEAD_COMMIT}}" in page and "<style>" in page
    assert not re.search(r"<script|<link|<iframe|<object|<embed|<form|<base|<meta[^>]+http-equiv", page, re.I)
    assert not re.search(r"https?:", page, re.I)
    values = [next(v for v in m.groups() if v is not None) for m in ATTRIBUTE.finditer(page)]
    assert values and not [v for v in values if LEAVES.search(v) and not EMBEDDED_IMAGE.match(v)]
    assert not CSS_LEAVES.search(page)
