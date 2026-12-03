#!/usr/bin/env python3
"""Check generated GoCDM HTML links, anchors and local assets under /gocdm/."""
import sys
from html.parser import HTMLParser
from pathlib import Path
from urllib.parse import unquote, urljoin, urlsplit


class Page(HTMLParser):
    def __init__(self):
        super().__init__()
        self.ids = set()
        self.links = []

    def handle_starttag(self, tag, attributes):
        attributes = dict(attributes)
        if attributes.get("id"):
            self.ids.add(attributes["id"])
        for key in ("href", "src"):
            if attributes.get(key):
                self.links.append(attributes[key])


def check(root):
    pages = {}
    for file in sorted(root.rglob("*.html")):
        page = Page()
        page.feed(file.read_text())
        pages[file] = page
    if not pages:
        return ["No generated HTML found"]
    failures = []
    for source, page in pages.items():
        relative = source.relative_to(root).as_posix()
        source_url = "https://arran4.github.io/gocdm/" + relative
        for link in page.links:
            target = urlsplit(urljoin(source_url, link))
            if target.scheme not in ("http", "https") or target.netloc != "arran4.github.io":
                continue
            if not target.path.startswith("/gocdm/"):
                failures.append(f"{relative}: link leaves project path: {link}")
                continue
            destination = root / unquote(target.path[len("/gocdm/"):])
            if destination.is_dir():
                destination /= "index.html"
            if not destination.is_file():
                failures.append(f"{relative}: missing target: {link}")
            elif target.fragment and destination in pages and unquote(target.fragment) not in pages[destination].ids:
                failures.append(f"{relative}: missing anchor: {link}")
    return failures


if __name__ == "__main__":
    failures = check(Path(sys.argv[1] if len(sys.argv) > 1 else "docs/public").resolve())
    if failures:
        print("\n".join(failures), file=sys.stderr)
        sys.exit(1)
    print("Generated HTML links, anchors and local assets passed")
