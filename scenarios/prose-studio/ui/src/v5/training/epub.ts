import { importCopy, type ImportCopy } from "./importCopy";

import { readZip, textEntry } from "./epubZip";

const SKIP_TAGS = new Set([
  "script",
  "style",
  "head",
  "nav",
  "noscript",
  "template",
  "svg",
  "math",
]);
const BLOCK_TAGS = new Set([
  "p",
  "div",
  "section",
  "article",
  "li",
  "h1",
  "h2",
  "h3",
  "h4",
  "h5",
  "h6",
  "blockquote",
  "pre",
  "tr",
  "dt",
  "dd",
  "figcaption",
  "table",
  "ul",
  "ol",
  "body",
]);


function decodeHref(href: string, copy: ImportCopy): string {
  try {
    const withoutFragment = href.split(/[?#]/)[0] ?? "";
    return decodeURIComponent(withoutFragment);
  } catch {
    throw new Error(copy.epubInvalid);
  }
}

function badHrefPath(decoded: string): boolean {
  if (!decoded || decoded.startsWith("/") || decoded.includes("\\")) return true;
  return decoded.includes("\0");
}

function resolveHref(
  baseFile: string,
  href: string,
  copy: ImportCopy,
): string {
  const decoded = decodeHref(href, copy);
  if (badHrefPath(decoded)) throw new Error(copy.epubUnsafe);
  const stack = baseFile.split("/").slice(0, -1);
  for (const part of decoded.split("/")) {
    if (!part || part === ".") continue;
    if (part === "..") {
      if (!stack.length) throw new Error(copy.epubUnsafe);
      stack.pop();
      continue;
    }
    stack.push(part);
  }
  if (!stack.length) throw new Error(copy.epubUnsafe);
  return stack.join("/");
}

function parseXml(text: string, type: DOMParserSupportedType, copy: ImportCopy) {
  const doc = new DOMParser().parseFromString(text, type);
  if (doc.getElementsByTagName("parsererror").length > 0) {
    throw new Error(copy.epubInvalid);
  }
  return doc;
}

function elementsByLocalName(doc: Document, name: string): Element[] {
  return Array.from(doc.getElementsByTagName("*")).filter(
    (el) => el.localName.toLowerCase() === name,
  );
}

function containerPath(xml: string, copy: ImportCopy): string {
  const doc = parseXml(xml, "application/xml", copy);
  const root = elementsByLocalName(doc, "rootfile")[0];
  const fullPath = root?.getAttribute("full-path") ?? "";
  return resolveHref("container.xml", fullPath, copy);
}

function manifestMap(doc: Document) {
  const manifest = new Map<string, { href: string; type: string }>();
  for (const item of elementsByLocalName(doc, "item")) {
    const id = item.getAttribute("id") ?? "";
    const href = item.getAttribute("href") ?? "";
    const type = (item.getAttribute("media-type") ?? "").toLowerCase();
    if (id && href) manifest.set(id, { href, type });
  }
  return manifest;
}

function spineRefs(doc: Document): string[] {
  const refs: string[] = [];
  for (const ref of elementsByLocalName(doc, "itemref")) {
    if (ref.getAttribute("linear") === "no") continue;
    const idref = ref.getAttribute("idref") ?? "";
    if (idref) refs.push(idref);
  }
  return refs;
}

function spinePaths(opf: string, opfPath: string, copy: ImportCopy): string[] {
  const doc = parseXml(opf, "application/xml", copy);
  const manifest = manifestMap(doc);
  const paths: string[] = [];
  for (const idref of spineRefs(doc)) {
    const item = manifest.get(idref);
    if (!item) continue;
    if (item.type && !item.type.includes("html")) continue;
    paths.push(resolveHref(opfPath, item.href, copy));
  }
  if (!paths.length) throw new Error(copy.epubEmpty);
  return paths;
}

function parseMarkup(text: string): Document | undefined {
  const parser = new DOMParser();
  const xml = parser.parseFromString(text, "application/xhtml+xml");
  if (xml.getElementsByTagName("parsererror").length === 0) return xml;
  const html = parser.parseFromString(text, "text/html");
  if (html.getElementsByTagName("parsererror").length === 0) return html;
  return undefined;
}

type ParagraphState = {
  stack: (Node | null)[];
  out: string[];
  current: string;
};

function flushParagraph(state: ParagraphState) {
  const text = state.current.replace(/\s+/g, " ").trim();
  if (text) state.out.push(text);
  state.current = "";
}

function pushChildren(stack: (Node | null)[], element: Element) {
  const children = Array.from(element.childNodes);
  for (let i = children.length - 1; i >= 0; i -= 1) {
    const child = children[i];
    if (child) stack.push(child);
  }
}

function consumeNode(state: ParagraphState, item: Node | null) {
  if (!item) {
    flushParagraph(state);
    return;
  }
  if (item.nodeType === 3) {
    state.current += item.nodeValue ?? "";
    return;
  }
  if (item.nodeType !== 1) return;
  const element = item as Element;
  const tag = element.localName.toLowerCase();
  if (SKIP_TAGS.has(tag)) return;
  if (tag === "br") {
    state.current += " ";
    return;
  }
  if (BLOCK_TAGS.has(tag)) {
    flushParagraph(state);
    state.stack.push(null);
  }
  pushChildren(state.stack, element);
}

function pagesToParagraphs(doc: Document): string[] {
  const body = elementsByLocalName(doc, "body")[0] ?? doc.documentElement;
  const state: ParagraphState = { stack: [body], out: [], current: "" };
  while (state.stack.length) consumeNode(state, state.stack.pop() ?? null);
  flushParagraph(state);
  return state.out;
}

function chapterParagraphs(xhtml: string, copy: ImportCopy): string[] {
  const doc = parseMarkup(xhtml);
  if (!doc) throw new Error(copy.epubInvalid);
  return pagesToParagraphs(doc);
}

/** Extract ordered, paragraph-separated text from a bounded EPUB archive. */
export async function epubText(
  buffer: ArrayBuffer,
  copy: ImportCopy = importCopy(),
): Promise<string> {
  const archive = readZip(buffer, copy);
  const zone = { used: 0 };
  const container = await textEntry(
    archive,
    "META-INF/container.xml",
    zone,
    copy,
  );
  const opfPath = containerPath(container, copy);
  const opf = await textEntry(archive, opfPath, zone, copy);
  const paths = spinePaths(opf, opfPath, copy);
  const chapters: string[] = [];
  for (const path of paths) {
    const xhtml = await textEntry(archive, path, zone, copy);
    const paragraphs = chapterParagraphs(xhtml, copy);
    if (paragraphs.length) chapters.push(paragraphs.join("\n\n"));
  }
  if (!chapters.length) throw new Error(copy.epubEmpty);
  return chapters.join("\n\n");
}
