"""Drop any anime link in Yuuki's reply that was not in the catalog context.

A small model can invent a plausible slug, and an invented link is worse than none.
"""
import re

LIST_ITEM = re.compile(r"^\s*\d+\.\s")


def guard(reply: str, context: str, site_url: str, fallback: str) -> tuple[str, list[str]]:
    """Return (clean_reply, removed_links)."""
    link = re.compile(re.escape(site_url) + r"/anime/[^\s)\]]+")
    removed: list[str] = []
    out: list[str] = []
    for line in reply.split("\n"):
        bad = [u for u in link.findall(line) if u.rstrip(".,!?") not in context]
        if not bad:
            out.append(line)
            continue
        removed += bad
        if LIST_ITEM.match(line):
            continue  # a list entry built around a fake link: drop it whole
        for u in bad:
            line = line.replace(u, "")
        line = re.sub(r"[\s:—-]+$", "", line).rstrip()
        if line.strip():
            out.append(line)
    n = 0
    for i, line in enumerate(out):
        if LIST_ITEM.match(line):
            n += 1
            out[i] = LIST_ITEM.sub(f"{n}. ", line, count=1)
    text = "\n".join(out).strip()
    if removed and not text:
        text = fallback
    return text, removed
