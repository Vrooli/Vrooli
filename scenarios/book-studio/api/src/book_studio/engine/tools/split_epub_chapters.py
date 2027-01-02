"""Split a single-document shared-packager EPUB into chapter documents."""
import argparse
from copy import deepcopy
from pathlib import PurePosixPath
import xml.etree.ElementTree as ET
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo

X = "{http://www.w3.org/1999/xhtml}"
O = "{http://www.idpf.org/2007/opf}"
ET.register_namespace("epub", "http://www.idpf.org/2007/ops")
BOOK = "EPUB/text/book.xhtml"


def serialize(node, namespace):
    ET.register_namespace("", namespace[1:-1])
    return ET.tostring(node, encoding="utf-8", xml_declaration=True)


def split_at_list_items(node, starts):
    """Split containers around requested list items, keeping ordered list numbers."""
    if node.tag == X + "li" and node.get("id") in starts:
        return [(node.get("id"), deepcopy(node))]
    if not any(child.tag == X + "li" and child.get("id") in starts for child in node.iter()):
        return [(None, deepcopy(node))]
    fragments = []
    fragment = ET.Element(node.tag, node.attrib)
    fragment.text = node.text
    boundary = None
    number = int(node.get("start", "1")) if node.tag == X + "ol" else None
    for child in node:
        if number is not None:
            number = int(child.get("value", number))
        for start, piece in split_at_list_items(child, starts):
            if start:
                if len(fragment) or (fragment.text or "").strip():
                    fragments.append((boundary, fragment))
                    attributes = {key: value for key, value in node.attrib.items()
                                  if key not in {"id", "data-source-id"}}
                    fragment = ET.Element(node.tag, attributes)
                boundary = start
                if number is not None:
                    fragment.set("start", str(number))
            fragment.append(piece)
        if number is not None:
            number += 1
    fragments.append((boundary, fragment))
    fragments[-1][1].tail = node.tail
    return fragments


def split(source, output, *, section_starts=()):
    with ZipFile(source) as original:
        root = ET.fromstring(original.read(BOOK))
        nav = ET.fromstring(original.read("EPUB/nav.xhtml"))
        package = ET.fromstring(original.read("EPUB/package.opf"))
        manifest = package.find(O + "manifest")
        spine = package.find(O + "spine")
        item, = [item for item in manifest if item.get("href") == "text/book.xhtml"]
        ref, = list(spine)
        if ref.get("idref") != item.get("id"):
            raise ValueError("Expected the single shared-packager document")
        body = root.find(X + "body")
        requested = set(section_starts)
        if len(requested) != len(section_starts):
            raise ValueError("Duplicate EPUB section start")
        groups = [[]]
        group_starts = [None]
        for node in body:
            anchor = node.get("id")
            if "chapter" in node.get("class", "").split() or anchor in requested:
                groups.append([])
                group_starts.append(anchor if anchor in requested else None)
            requested.discard(anchor)
            for boundary, fragment in split_at_list_items(node, requested):
                if boundary:
                    requested.remove(boundary)
                    groups.append([])
                    group_starts.append(boundary)
                groups[-1].append(fragment)
        if requested:
            raise ValueError("Unknown EPUB section starts: " + ", ".join(sorted(requested)))
        if len(groups) < 2 or not all(groups):
            raise ValueError("Expected front matter followed by chapters")

        filenames = [f"part-{i:02}.xhtml" for i in range(len(groups))]
        anchors = {}
        for name, nodes in zip(filenames, groups, strict=True):
            for node in nodes:
                for child in node.iter():
                    if anchor := child.get("id"):
                        if anchor in anchors:
                            raise ValueError(f"Duplicate anchor {anchor}")
                        anchors[anchor] = name
        for link in nav.iter(X + "a"):
            href = link.get("href", "")
            if href.startswith("text/book.xhtml#"):
                anchor = href.split("#", 1)[1]
                link.set("href", f"text/{anchors[anchor]}#{anchor}")

        manifest.remove(item)
        spine.remove(ref)
        documents = {}
        for i, (name, nodes) in enumerate(zip(filenames, groups, strict=True)):
            chapter = ET.Element(root.tag, root.attrib)
            chapter.append(deepcopy(root.find(X + "head")))
            section = ET.SubElement(chapter, X + "body", body.attrib)
            section.extend(nodes)
            heading = section.find(".//" + X + "h2") if i else None
            anchor = group_starts[i]
            if anchor:
                first = nodes[0]
                landing = next(node for node in first.iter() if node.get("id") == anchor)
                if landing.tag == X + "li":
                    label = next((node for node in landing.iter()
                                  if "question-id" in node.get("class", "").split()
                                  or node.tag == X + "strong"), None)
                    if label is not None:
                        heading = label
                else:
                    heading = next((node for node in landing.iter()
                                    if "eyebrow" in node.get("class", "").split() or
                                    node.tag in {X + f"h{level}" for level in range(1, 7)}), None)
            if heading is not None:
                title = "".join(heading.itertext())
                if anchor:
                    title = " ".join(title.split())
                if title:
                    chapter.find(X + "head/" + X + "title").text = title
            for link in section.iter(X + "a"):
                href = link.get("href", "")
                if href.startswith("#"):
                    target = anchors[href[1:]]
                    if target != name:
                        link.set("href", target + href)
            documents[str(PurePosixPath(BOOK).parent / name)] = serialize(chapter, X)
            part_id = f"book-{i}"
            ET.SubElement(manifest, O + "item", id=part_id, href=f"text/{name}",
                          attrib={"media-type": "application/xhtml+xml"})
            ET.SubElement(spine, O + "itemref", idref=part_id)
        documents["EPUB/nav.xhtml"] = serialize(nav, X)
        documents["EPUB/package.opf"] = serialize(package, O)
        with ZipFile(output, "x") as result:
            for info in original.infolist():
                if info.filename != BOOK and info.filename not in documents:
                    result.writestr(info, original.read(info))
            for name, data in documents.items():
                info = ZipInfo(name, (2026, 1, 1, 0, 0, 0))
                result.writestr(info, data, compress_type=ZIP_DEFLATED)
        return len(filenames)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source")
    parser.add_argument("output")
    args = parser.parse_args()
    parser.add_argument("--section-start", action="append", default=[])
    split(args.source, args.output, section_starts=args.section_start)
