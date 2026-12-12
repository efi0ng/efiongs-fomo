"""The quality kernel is one page: its body stays within a word limit."""

from pathlib import Path

SKILL = Path(__file__).resolve().parents[1] / "skills/efiongs-fomo-quality/SKILL.md"
MAX_WORDS = 1500  # a ceiling, not a target


def test_body_within_word_limit():
    text = SKILL.read_text(encoding="utf-8")
    body = text.split("\n---\n", 1)[1]
    words = len(body.split())
    assert words <= MAX_WORDS, (
        f"efiongs-fomo-quality body is {words} words, over {MAX_WORDS}. "
        "Shorten it; raising the limit is the owner's decision."
    )
