#!/usr/bin/env python3
"""Inventory EPUB spine, navigation and image-description evidence."""
import argparse
import hashlib
from pathlib import Path
import json
import posixpath
from urllib.parse import unquote, urlsplit
from xml.etree import ElementTree as ET
from zipfile import ZipFile


def target(base, href):
    return posixpath.normpath(posixpath.join(posixpath.dirname(base), unquote(urlsplit(href).path)))


def answer_link_findings(documents, question_ids):
    anchors = {f"{prefix}-{question}": [] for question in question_ids for prefix in ("exercise", "answer")}
    for path, document in documents.items():
        for element in document.iter():
            if (anchor := element.get("id")) in anchors:
                anchors[anchor].append((path, element))

    findings = []
    for question in question_ids:
        for origin, destination in (("exercise", "answer"), ("answer", "exercise")):
            start = f"{origin}-{question}"
            end = f"{destination}-{question}"
            if len(anchors[start]) != 1 or len(anchors[end]) != 1:
                findings.append(f"{start} and {end} must each appear once in the reading order")
                continue
            document, element = anchors[start][0]
            target_document, _ = anchors[end][0]
            shortcuts = [link.get("href", "") for link in element.findall(".//{*}a")
                         if f"{destination}-shortcut" in link.get("class", "").split()]
            if len(shortcuts) == 1:
                link = urlsplit(shortcuts[0])
                resolved = target(document, shortcuts[0]) if link.path else document
                if not (link.scheme or link.netloc or link.query) and (resolved, unquote(link.fragment)) == (target_document, end):
                    continue
            findings.append(f"{start} shortcut must point to {end} in {target_document}")
    return findings


def audit(path, *, question_ids=()):
    with path.open("rb") as stream:
        digest = hashlib.file_digest(stream, "sha256").hexdigest()
    with ZipFile(path) as archive:
        def xml(name):
            return ET.fromstring(archive.read(name))

        errors = []
        container = xml("META-INF/container.xml")
        package = container.find(".//{*}rootfile").attrib["full-path"]
        opf = xml(package)
        items = {item.attrib["id"]: item.attrib for item in opf.findall("{*}manifest/{*}item")}
        spine = [target(package, items[ref.attrib["idref"]]["href"])
                 for ref in opf.findall("{*}spine/{*}itemref")]
        if not spine:
            errors.append("empty spine")
        nav_items = [target(package, item["href"]) for item in items.values()
                     if "nav" in item.get("properties", "").split()]
        navigation = {}
        for nav_path in nav_items:
            for nav in xml(nav_path).findall(".//{*}nav"):
                for kind in nav.get("{http://www.idpf.org/2007/ops}type", "").split():
                    hrefs = [link.attrib["href"] for link in nav.findall(".//{*}a")]
                    for href in hrefs:
                        if not urlsplit(href).scheme and target(nav_path, href) not in archive.namelist():
                            errors.append(f"broken {kind} target: {href}")
                    navigation[kind] = len(hrefs)
        if len(nav_items) != 1 or not navigation.get("toc"):
            errors.append("missing unique navigation document with contents")

        images = []
        documents = {page: xml(page) for page in spine}
        for index, page in enumerate(spine, 1):
            document = documents[page]
            if not (document.get("lang") or document.get("{http://www.w3.org/XML/1998/namespace}lang")):
                errors.append(f"spine document has no language: {page}")
            for image in document.findall(".//{*}img"):
                alt = image.get("alt")
                href = image.get("src", "")
                if alt is None or (alt and not alt.strip()):
                    errors.append(f"missing or whitespace-only alt on {page}: {href}")
                images.append({"spine_position": index, "document": page, "image": href, "alt": alt})
        report = {"sha256": digest, "spine_documents": len(spine), "navigation": navigation,
                  "images": images, "findings": errors}
        if question_ids:
            report["answer_link_findings"] = answer_link_findings(documents, question_ids)
        return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("epubs", nargs="+", type=Path)
    args = parser.parse_args()
    reports = {}
    for path in args.epubs:
        try:
            reports[str(path)] = audit(path)
        except (KeyError, AttributeError, ET.ParseError, OSError, ValueError) as exc:
            reports[str(path)] = {"findings": [f"could not audit EPUB: {exc}"]}
    print(json.dumps(reports, ensure_ascii=False, indent=2))
    return int(any(report["findings"] for report in reports.values()))


if __name__ == "__main__":
    raise SystemExit(main())
