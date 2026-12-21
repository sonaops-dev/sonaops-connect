"""Validate the repository's bilingual Markdown layout without network access."""

import re
import subprocess
import sys
from pathlib import Path
from urllib.parse import unquote, urlsplit

ROOT = Path(__file__).resolve().parents[1]
DOCS = ROOT / "docs"
CHINESE = DOCS / "zh-CN"
FENCE = re.compile(r"^```([^\n]*)\n(.*?)^```$", re.MULTILINE | re.DOTALL)
LINK = re.compile(r"\]\(([^)\s]+)\)")
HEADING = re.compile(r"^(#{1,6}) (.+)$", re.MULTILINE)


def page_pairs(files):
    for path in files:
        if path.name == "AGENTS.md" or path.is_relative_to(ROOT / ".github"):
            continue
        if path.parent == ROOT:
            base = path.stem.removesuffix(".zh-CN")
            yield ROOT / f"{base}.md", ROOT / f"{base}.zh-CN.md"
        elif path.is_relative_to(DOCS):
            base = path.relative_to(CHINESE if path.is_relative_to(CHINESE) else DOCS)
            yield DOCS / base, CHINESE / base


def anchors(prose):
    result = set()
    for _, title in HEADING.findall(prose):
        slug = re.sub(r"[^\w -]", "", title.lower()).replace(" ", "-")
        candidate = slug
        count = 0
        while candidate in result:
            count += 1
            candidate = f"{slug}-{count}"
        result.add(candidate)
    return result


def main():
    names = subprocess.check_output(
        ["git", "ls-files", "--cached", "--others", "--exclude-standard", "--", "*.md"],
        cwd=ROOT,
        text=True,
    ).splitlines()
    pages = {ROOT / name: (ROOT / name).read_text() for name in names if (ROOT / name).is_file()}
    prose = {path: FENCE.sub("", body) for path, body in pages.items()}
    pairs = set(page_pairs(pages))
    errors = []
    links = {}
    for page, body in prose.items():
        name = page.relative_to(ROOT)
        if page.name.startswith("AGENTS.") and page.name != "AGENTS.md":
            errors.append(f"{name} must use AGENTS.md only")
        if page.name == "AGENTS.md" and re.search(r"[\u4e00-\u9fff]", body):
            errors.append(f"{name} must use English")
        if (
            page.name != "pull_request_template.md"
            and len(re.findall("^# ", body, re.MULTILINE)) != 1
        ):
            errors.append(f"{name} needs exactly one title")
        if "```" in body or re.search(r"[ \t]+$", pages[page], re.MULTILINE):
            errors.append(f"{name} has an unmatched fence or trailing whitespace")
        links[page] = set()
        for href in LINK.findall(re.sub(r"`[^`\n]+`", "", body)):
            url = urlsplit(href)
            if url.scheme or url.netloc:
                continue
            target = (page.parent / unquote(url.path)).resolve() if url.path else page
            links[page].add(target)
            if not target.is_relative_to(ROOT) or not target.exists():
                errors.append(f"{name} has a broken link to {href}")
            elif (
                url.fragment
                and target in prose
                and unquote(url.fragment) not in anchors(prose[target])
            ):
                errors.append(f"{name} has an unknown heading in {href}")

    index = DOCS / "README.md"
    english_pages = {en for en, _ in pairs}
    chinese_pages = {zh for _, zh in pairs}
    for english, chinese in sorted(pairs):
        for page, alternate in ((english, chinese), (chinese, english)):
            if page not in pages:
                errors.append(f"Missing {page.relative_to(ROOT)}")
            elif alternate not in links[page]:
                errors.append(f"Missing language switch in {page.relative_to(ROOT)}")
            local_index = index if page == english else CHINESE / "README.md"
            if (
                page.is_relative_to(DOCS)
                and page != local_index
                and page not in links.get(local_index, set())
            ):
                errors.append(f"Missing index entry for {page.relative_to(ROOT)}")
        if english not in pages or chinese not in pages:
            continue
        for page, alternate in ((english, chinese), (chinese, english)):
            other_language = chinese_pages if page == english else english_pages
            for target in (links[page] & other_language) - {alternate}:
                errors.append(f"Cross-language link from {page.name} to {target.name}")
        if set(re.findall(r"`([^`\n]+)`", prose[english])) != set(
            re.findall(r"`([^`\n]+)`", prose[chinese])
        ):
            errors.append(f"Inline code differs for {english.relative_to(ROOT)}")
        if FENCE.findall(pages[english]) != FENCE.findall(pages[chinese]):
            errors.append(f"Examples differ for {english.relative_to(ROOT)}")
        if [h for h, _ in HEADING.findall(prose[english])] != [
            h for h, _ in HEADING.findall(prose[chinese])
        ]:
            errors.append(f"Heading structure differs for {english.relative_to(ROOT)}")

    for required in (ROOT / "README.md", index):
        if required not in pages:
            errors.append(f"Missing {required}")
    if errors:
        sys.exit("\n".join(errors))
    print(f"Checked {len(pages)} Markdown files and {len(pairs)} language pairs.")


if __name__ == "__main__":
    main()
